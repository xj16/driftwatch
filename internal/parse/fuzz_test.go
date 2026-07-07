package parse

import "testing"

// FuzzTerraform asserts the Terraform parser never panics, whatever bytes it is
// fed. A drift detector runs unattended against operator-authored files, so a
// panic on malformed HCL would take the whole service down — the parser must
// only ever return (resources, nil) or (nil, err).
//
// Run locally with: go test -run=xxx -fuzz=FuzzTerraform ./internal/parse
func FuzzTerraform(f *testing.F) {
	seeds := []string{
		``,
		`resource "libvirt_domain" "web" { vcpu = 2 }`,
		`resource "x" "y" { a = var.foo }`,
		`resource "x" "y" { list = [1,2,3] obj = { k = "v" } }`,
		`resource "x" "y" {`, // unterminated
		`not hcl at all @@@`,
		`variable "v" {}`,
		`resource "only_one_label" { }`,
		"resource \"a\" \"b\" {\n  n = 1.5\n  b = true\n  s = \"x\"\n}",
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		// Must not panic. Errors are fine; a nil-error result must be usable.
		res, err := TerraformBytes(data, "fuzz.tf")
		if err == nil {
			for _, r := range res {
				if r.Attributes == nil {
					t.Fatalf("nil attribute map for %q", r.Address)
				}
			}
		}
	})
}

// FuzzAnsible asserts the Ansible YAML parser never panics on arbitrary input.
//
// Run locally with: go test -run=xxx -fuzz=FuzzAnsible ./internal/parse
func FuzzAnsible(f *testing.F) {
	seeds := []string{
		``,
		"- hosts: all\n  tasks:\n  - service: {name: nginx, state: started}\n",
		"- hosts: all\n  tasks:\n  - package: curl\n",
		"- hosts: all\n  tasks:\n  - name: t\n    file: {path: /etc/x, state: directory}\n",
		"not: [valid, yaml", // malformed
		"- {}\n",
		"just a scalar",
		"- hosts: all\n  tasks:\n  - unknown_module: whatever\n",
		"42",
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		res, err := AnsibleBytes(data, "fuzz.yml")
		if err == nil {
			for _, r := range res {
				if r.Attributes == nil {
					t.Fatalf("nil attribute map for %q", r.Address)
				}
			}
		}
	})
}
