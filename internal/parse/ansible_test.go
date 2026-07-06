package parse

import (
	"testing"
)

func TestParseAnsible(t *testing.T) {
	tests := []struct {
		name      string
		src       string
		wantCount int
		wantAddr  string
		wantAttrs map[string]string
		wantErr   bool
	}{
		{
			name: "service task",
			src: `
- name: web play
  hosts: all
  tasks:
    - name: ensure nginx running
      service:
        name: nginx
        state: started
        enabled: true`,
			wantCount: 1,
			wantAddr:  "ansible_service.nginx",
			wantAttrs: map[string]string{
				"name":    "nginx",
				"state":   "started",
				"enabled": "true",
			},
		},
		{
			name: "package shorthand string",
			src: `
- hosts: all
  tasks:
    - name: install curl
      package: curl`,
			wantCount: 1,
			wantAddr:  "ansible_package.curl",
			wantAttrs: map[string]string{"name": "curl"},
		},
		{
			name: "fully qualified module name",
			src: `
- hosts: all
  tasks:
    - name: make dir
      ansible.builtin.file:
        path: /etc/app
        state: directory`,
			wantCount: 1,
			wantAddr:  "ansible_file.etc_app",
			wantAttrs: map[string]string{"state": "directory"},
		},
		{
			name: "unknown module skipped",
			src: `
- hosts: all
  tasks:
    - name: debug msg
      debug:
        msg: hello`,
			wantCount: 0,
		},
		{
			name: "multiple tasks and plays",
			src: `
- hosts: web
  tasks:
    - name: nginx
      service:
        name: nginx
        state: started
- hosts: db
  tasks:
    - name: postgres
      service:
        name: postgres
        state: started`,
			wantCount: 2,
		},
		{
			name:    "invalid yaml",
			src:     "- hosts: all\n  tasks:\n  - : :bad",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseAnsible([]byte(tt.src), "test.yml")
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
				t.Fatalf("resource count = %d, want %d (%+v)", len(got), tt.wantCount, got)
			}
			if tt.wantAddr == "" {
				return
			}
			found := false
			for i := range got {
				if got[i].Address == tt.wantAddr {
					found = true
					for k, want := range tt.wantAttrs {
						if got[i].Attributes[k] != want {
							t.Errorf("attr %s = %q, want %q", k, got[i].Attributes[k], want)
						}
					}
				}
			}
			if !found {
				t.Errorf("resource %s not found in %+v", tt.wantAddr, got)
			}
		})
	}
}
