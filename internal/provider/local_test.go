package provider

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writing temp state: %v", err)
	}
	return path
}

func TestLocalProviderRead(t *testing.T) {
	tests := []struct {
		name      string
		content   string
		wantCount int
		wantErr   bool
		checkAddr string
		checkKey  string
		checkVal  string
	}{
		{
			name: "explicit address",
			content: `{"resources":[
				{"address":"libvirt_domain.web","type":"libvirt_domain","name":"web","attributes":{"vcpu":"4"}}
			]}`,
			wantCount: 1,
			checkAddr: "libvirt_domain.web",
			checkKey:  "vcpu",
			checkVal:  "4",
		},
		{
			name: "derived address from type and name",
			content: `{"resources":[
				{"type":"ansible_service","name":"nginx","attributes":{"state":"started"}}
			]}`,
			wantCount: 1,
			checkAddr: "ansible_service.nginx",
			checkKey:  "state",
			checkVal:  "started",
		},
		{
			name:      "empty resources",
			content:   `{"resources":[]}`,
			wantCount: 0,
		},
		{
			name:    "invalid json",
			content: `{not json`,
			wantErr: true,
		},
		{
			name: "sorted by address",
			content: `{"resources":[
				{"address":"z.two"},{"address":"a.one"}
			]}`,
			wantCount: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeTemp(t, tt.content)
			p := NewLocalProvider(path)
			got, err := p.Read(context.Background())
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
				t.Fatalf("count = %d, want %d", len(got), tt.wantCount)
			}
			if tt.name == "sorted by address" {
				if got[0].Address != "a.one" || got[1].Address != "z.two" {
					t.Errorf("not sorted: %s, %s", got[0].Address, got[1].Address)
				}
			}
			if tt.checkAddr != "" {
				if got[0].Address != tt.checkAddr {
					t.Errorf("address = %q, want %q", got[0].Address, tt.checkAddr)
				}
				if got[0].Attributes[tt.checkKey] != tt.checkVal {
					t.Errorf("attr %s = %q, want %q", tt.checkKey, got[0].Attributes[tt.checkKey], tt.checkVal)
				}
			}
		})
	}
}

func TestLocalProviderReadMissingFile(t *testing.T) {
	p := NewLocalProvider(filepath.Join(t.TempDir(), "does-not-exist.json"))
	if _, err := p.Read(context.Background()); err == nil {
		t.Fatal("want error for missing file, got nil")
	}
}

func TestLocalProviderContextCancelled(t *testing.T) {
	path := writeTemp(t, `{"resources":[]}`)
	p := NewLocalProvider(path)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Read(ctx); err == nil {
		t.Fatal("want context error, got nil")
	}
}
