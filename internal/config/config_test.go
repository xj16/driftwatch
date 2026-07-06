package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		cfg     Config
		wantErr bool
	}{
		{
			name:    "valid local",
			cfg:     Config{TerraformDir: "tf", Provider: "local", StateFile: "s.json"},
			wantErr: false,
		},
		{
			name:    "valid libvirt without state",
			cfg:     Config{AnsibleDir: "a", Provider: "libvirt"},
			wantErr: false,
		},
		{
			name:    "no source dirs",
			cfg:     Config{Provider: "local", StateFile: "s.json"},
			wantErr: true,
		},
		{
			name:    "unknown provider",
			cfg:     Config{TerraformDir: "tf", Provider: "aws"},
			wantErr: true,
		},
		{
			name:    "local without state file",
			cfg:     Config{TerraformDir: "tf", Provider: "local"},
			wantErr: true,
		},
		{
			name:    "invalid vcs platform",
			cfg:     Config{TerraformDir: "tf", Provider: "local", StateFile: "s.json", VCS: VCSConfig{Platform: "bitbucket"}},
			wantErr: true,
		},
		{
			name:    "valid github platform",
			cfg:     Config{TerraformDir: "tf", Provider: "local", StateFile: "s.json", VCS: VCSConfig{Platform: "github"}},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.cfg.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestLoadAppliesDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "driftwatch.yaml")
	content := `terraform_dir: my/tf
provider: local
state_file: my/state.json
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.TerraformDir != "my/tf" {
		t.Errorf("TerraformDir = %q, want my/tf", cfg.TerraformDir)
	}
	// Defaults should fill unset fields.
	if cfg.Schedule != "@hourly" {
		t.Errorf("Schedule = %q, want default @hourly", cfg.Schedule)
	}
	if cfg.BaseBranch != "main" {
		t.Errorf("BaseBranch = %q, want default main", cfg.BaseBranch)
	}
}

func TestToken(t *testing.T) {
	cfg := Config{VCS: VCSConfig{TokenEnv: "DRIFTWATCH_TEST_TOKEN"}}
	if cfg.Token() != "" {
		t.Errorf("Token() = %q, want empty when env unset", cfg.Token())
	}
	t.Setenv("DRIFTWATCH_TEST_TOKEN", "  secret  ")
	if got := cfg.Token(); got != "secret" {
		t.Errorf("Token() = %q, want trimmed secret", got)
	}

	empty := Config{}
	if empty.Token() != "" {
		t.Errorf("Token() with no TokenEnv = %q, want empty", empty.Token())
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "nope.yaml")); err == nil {
		t.Fatal("want error for missing config, got nil")
	}
}
