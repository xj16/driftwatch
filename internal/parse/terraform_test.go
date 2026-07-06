package parse

import (
	"testing"
)

func TestParseTerraform(t *testing.T) {
	tests := []struct {
		name      string
		src       string
		wantCount int
		wantAddr  string
		wantAttrs map[string]string
		wantErr   bool
	}{
		{
			name: "single resource with scalar attrs",
			src: `
resource "libvirt_domain" "web" {
  name   = "web-server"
  vcpu   = 2
  memory = 1024
  running = true
}`,
			wantCount: 1,
			wantAddr:  "libvirt_domain.web",
			wantAttrs: map[string]string{
				"name":    "web-server",
				"vcpu":    "2",
				"memory":  "1024",
				"running": "true",
			},
		},
		{
			name: "list attribute",
			src: `
resource "libvirt_network" "net" {
  addresses = ["10.0.0.0/24", "10.0.1.0/24"]
}`,
			wantCount: 1,
			wantAddr:  "libvirt_network.net",
			wantAttrs: map[string]string{
				"addresses": "[10.0.0.0/24,10.0.1.0/24]",
			},
		},
		{
			name: "multiple resources",
			src: `
resource "libvirt_domain" "a" { vcpu = 1 }
resource "libvirt_domain" "b" { vcpu = 2 }`,
			wantCount: 2,
		},
		{
			name:      "non-resource blocks ignored",
			src:       `variable "x" { default = "y" }` + "\n" + `provider "libvirt" { uri = "qemu:///system" }`,
			wantCount: 0,
		},
		{
			name:    "syntax error",
			src:     `resource "libvirt_domain" "bad" {`,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseTerraform([]byte(tt.src), "test.tf")
			if tt.wantErr {
				if err == nil {
					t.Fatal("want error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != tt.wantCount {
				t.Fatalf("resource count = %d, want %d", len(got), tt.wantCount)
			}
			if tt.wantAddr == "" {
				return
			}
			var found *bool
			for i := range got {
				if got[i].Address == tt.wantAddr {
					b := true
					found = &b
					for k, want := range tt.wantAttrs {
						if got[i].Attributes[k] != want {
							t.Errorf("attr %s = %q, want %q", k, got[i].Attributes[k], want)
						}
					}
				}
			}
			if found == nil {
				t.Errorf("resource %s not found", tt.wantAddr)
			}
		})
	}
}

func TestParseTerraformUnresolvedExpr(t *testing.T) {
	// References that can't be resolved statically must not fail the parse;
	// their raw source text is captured instead.
	src := `
resource "libvirt_domain" "web" {
  name = var.hostname
}`
	got, err := parseTerraform([]byte(src), "test.tf")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("want 1 resource, got %d", len(got))
	}
	if got[0].Attributes["name"] != "var.hostname" {
		t.Errorf("name = %q, want raw %q", got[0].Attributes["name"], "var.hostname")
	}
}
