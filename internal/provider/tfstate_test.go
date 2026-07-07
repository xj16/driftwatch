package provider

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

const rawTFState = `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {
      "mode": "managed",
      "type": "libvirt_domain",
      "name": "web",
      "instances": [
        { "attributes": { "name": "web-server", "vcpu": 4, "memory": 2048, "running": true } }
      ]
    },
    {
      "mode": "managed",
      "type": "libvirt_network",
      "name": "app_net",
      "instances": [
        { "attributes": { "name": "app-net", "mode": "nat" } }
      ]
    },
    {
      "mode": "data",
      "type": "libvirt_pool",
      "name": "ignored",
      "instances": [ { "attributes": { "name": "default" } } ]
    }
  ]
}`

const showJSON = `{
  "format_version": "1.0",
  "values": {
    "root_module": {
      "resources": [
        {
          "address": "libvirt_domain.web",
          "mode": "managed",
          "type": "libvirt_domain",
          "name": "web",
          "values": { "name": "web-server", "vcpu": 4, "memory": 2048, "running": true }
        }
      ],
      "child_modules": [
        {
          "address": "module.net",
          "resources": [
            {
              "address": "module.net.libvirt_network.app_net",
              "mode": "managed",
              "type": "libvirt_network",
              "name": "app_net",
              "values": { "name": "app-net", "mode": "nat" }
            }
          ]
        }
      ]
    }
  }
}`

func TestTFStateRawFormat(t *testing.T) {
	p := &TFStateProvider{Path: "test.tfstate"}
	res, err := p.parse([]byte(rawTFState))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(res) != 2 {
		t.Fatalf("want 2 managed resources (data source excluded), got %d: %+v", len(res), res)
	}
	byAddr := map[string]map[string]string{}
	for _, r := range res {
		byAddr[r.Address] = r.Attributes
	}
	web, ok := byAddr["libvirt_domain.web"]
	if !ok {
		t.Fatalf("missing libvirt_domain.web, got %v", byAddr)
	}
	if web["vcpu"] != "4" {
		t.Errorf("vcpu = %q, want 4 (number stringified)", web["vcpu"])
	}
	if web["running"] != "true" {
		t.Errorf("running = %q, want true", web["running"])
	}
	if _, ok := byAddr["libvirt_network.app_net"]; !ok {
		t.Errorf("missing libvirt_network.app_net")
	}
}

func TestTFStateShowJSONFormat(t *testing.T) {
	p := &TFStateProvider{Path: "show.json"}
	res, err := p.parse([]byte(showJSON))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(res) != 2 {
		t.Fatalf("want 2 resources across modules, got %d: %+v", len(res), res)
	}
	found := map[string]bool{}
	for _, r := range res {
		found[r.Address] = true
	}
	if !found["libvirt_domain.web"] {
		t.Error("missing root-module resource libvirt_domain.web")
	}
	if !found["module.net.libvirt_network.app_net"] {
		t.Error("missing child-module resource module.net.libvirt_network.app_net")
	}
}

func TestTFStateAttributeAllowlist(t *testing.T) {
	p := &TFStateProvider{Path: "x", AttributeAllowlist: []string{"vcpu"}}
	res, err := p.parse([]byte(rawTFState))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		if r.Type == "libvirt_domain" {
			if _, ok := r.Attributes["vcpu"]; !ok {
				t.Error("allowlisted vcpu missing")
			}
			if _, ok := r.Attributes["memory"]; ok {
				t.Error("non-allowlisted memory should be excluded")
			}
		}
	}
}

func TestTFStateIndexKey(t *testing.T) {
	state := `{"version":4,"resources":[
      {"mode":"managed","type":"aws_instance","name":"web","instances":[
        {"index_key":0,"attributes":{"ami":"ami-1"}},
        {"index_key":"blue","attributes":{"ami":"ami-2"}}
      ]}
    ]}`
	p := &TFStateProvider{Path: "x"}
	res, err := p.parse([]byte(state))
	if err != nil {
		t.Fatal(err)
	}
	addrs := map[string]bool{}
	for _, r := range res {
		addrs[r.Address] = true
	}
	if !addrs["aws_instance.web[0]"] {
		t.Errorf("missing count index address, got %v", addrs)
	}
	if !addrs[`aws_instance.web["blue"]`] {
		t.Errorf("missing for_each index address, got %v", addrs)
	}
}

func TestTFStateReadFromFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "terraform.tfstate")
	if err := os.WriteFile(path, []byte(rawTFState), 0o644); err != nil {
		t.Fatal(err)
	}
	p := NewTFStateProvider(path)
	if p.Name() != "tfstate" {
		t.Errorf("Name() = %q", p.Name())
	}
	res, err := p.Read(context.Background())
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(res) != 2 {
		t.Errorf("want 2 resources, got %d", len(res))
	}
	// sorted by address
	if res[0].Address > res[1].Address {
		t.Error("resources not sorted by address")
	}
}

func TestTFStateBadJSON(t *testing.T) {
	p := &TFStateProvider{Path: "x"}
	if _, err := p.parse([]byte("{not json")); err == nil {
		t.Fatal("expected parse error")
	}
}
