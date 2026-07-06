package provider

import (
	"context"
	"strings"
	"testing"
)

const sampleDomainXML = `
<domain type='kvm'>
  <name>web</name>
  <memory unit='KiB'>2097152</memory>
  <vcpu placement='static'>4</vcpu>
</domain>`

func TestParseDomainXML(t *testing.T) {
	dom, err := parseDomainXML([]byte(sampleDomainXML))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if dom.Name != "web" {
		t.Errorf("name = %q, want web", dom.Name)
	}
	if dom.VCPU != 4 {
		t.Errorf("vcpu = %d, want 4", dom.VCPU)
	}
	if dom.Memory.Value != 2097152 {
		t.Errorf("memory = %d, want 2097152", dom.Memory.Value)
	}
}

// fakeRunner returns canned virsh output keyed by the first argument.
func fakeRunner(responses map[string]string) commandRunner {
	return func(_ context.Context, name string, args ...string) ([]byte, error) {
		// Strip a leading connection flag if present.
		if len(args) >= 2 && args[0] == "-c" {
			args = args[2:]
		}
		key := strings.Join(args, " ")
		for prefix, out := range responses {
			if strings.HasPrefix(key, prefix) {
				return []byte(out), nil
			}
		}
		return nil, nil
	}
}

func TestLibvirtProviderRead(t *testing.T) {
	p := &LibvirtProvider{
		runner: fakeRunner(map[string]string{
			"list":         "web\ndb\n",
			"dumpxml web":  sampleDomainXML,
			"dumpxml db":   `<domain><name>db</name><memory unit='KiB'>1048576</memory><vcpu>2</vcpu></domain>`,
			"domstate web": "running",
			"domstate db":  "shut off",
		}),
	}

	got, err := p.Read(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("want 2 domains, got %d", len(got))
	}

	byAddr := map[string]map[string]string{}
	for _, r := range got {
		byAddr[r.Address] = r.Attributes
	}

	web, ok := byAddr["libvirt_domain.web"]
	if !ok {
		t.Fatal("missing libvirt_domain.web")
	}
	if web["vcpu"] != "4" {
		t.Errorf("web vcpu = %q, want 4", web["vcpu"])
	}
	if web["running"] != "true" {
		t.Errorf("web running = %q, want true", web["running"])
	}

	db := byAddr["libvirt_domain.db"]
	if db["running"] != "false" {
		t.Errorf("db running = %q, want false", db["running"])
	}
}
