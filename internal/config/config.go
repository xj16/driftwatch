// Package config loads Driftwatch's runtime configuration from a YAML file and
// resolves secret tokens from the environment (never from the file itself).
package config

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config is the top-level Driftwatch configuration.
type Config struct {
	// TerraformDir is the directory of committed *.tf files to reconcile.
	TerraformDir string `yaml:"terraform_dir"`
	// AnsibleDir is the directory of committed playbooks to reconcile.
	AnsibleDir string `yaml:"ansible_dir"`
	// StateFile is the LocalProvider JSON snapshot of live state.
	StateFile string `yaml:"state_file"`
	// Schedule is a cron expression (robfig/cron) controlling reconcile ticks.
	Schedule string `yaml:"schedule"`
	// RepoDir is the working tree the drift record branch is created in.
	RepoDir string `yaml:"repo_dir"`
	// BaseBranch is the branch merge requests target.
	BaseBranch string `yaml:"base_branch"`
	// Provider selects the live-state source: "local" or "libvirt".
	Provider string `yaml:"provider"`
	// VCS configures the merge-request platform.
	VCS VCSConfig `yaml:"vcs"`
}

// VCSConfig configures which hosting platform receives drift merge requests.
type VCSConfig struct {
	// Platform is "github", "gitlab", or "" (dry run).
	Platform string `yaml:"platform"`
	// Owner is the GitHub owner (org/user); unused for GitLab.
	Owner string `yaml:"owner"`
	// Repo is the GitHub repo name; unused for GitLab.
	Repo string `yaml:"repo"`
	// Project is the GitLab "namespace/project" path; unused for GitHub.
	Project string `yaml:"project"`
	// TokenEnv names the environment variable holding the API token. The token
	// value itself is never stored in the config file.
	TokenEnv string `yaml:"token_env"`
}

// Default returns a config with sensible zero-dependency defaults suitable for
// the bundled example (local provider, dry-run VCS, hourly schedule).
func Default() Config {
	return Config{
		TerraformDir: "examples/terraform",
		AnsibleDir:   "examples/ansible",
		StateFile:    "examples/state.json",
		Schedule:     "@hourly",
		RepoDir:      ".",
		BaseBranch:   "main",
		Provider:     "local",
		VCS:          VCSConfig{Platform: ""},
	}
}

// Load reads and validates a YAML config file, applying defaults for any unset
// field.
func Load(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("reading config %s: %w", path, err)
	}
	cfg := Default()
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return Config{}, fmt.Errorf("parsing config %s: %w", path, err)
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate checks that the configuration is internally consistent.
func (c Config) Validate() error {
	if c.TerraformDir == "" && c.AnsibleDir == "" {
		return fmt.Errorf("config: at least one of terraform_dir or ansible_dir must be set")
	}
	if c.Provider != "local" && c.Provider != "libvirt" {
		return fmt.Errorf("config: provider must be \"local\" or \"libvirt\", got %q", c.Provider)
	}
	if c.Provider == "local" && c.StateFile == "" {
		return fmt.Errorf("config: state_file is required when provider is \"local\"")
	}
	switch c.VCS.Platform {
	case "", "github", "gitlab":
	default:
		return fmt.Errorf("config: vcs.platform must be \"github\", \"gitlab\", or empty, got %q", c.VCS.Platform)
	}
	return nil
}

// Token resolves the VCS API token from the environment variable named by
// TokenEnv. An empty result means the caller should fall back to a dry run.
func (c Config) Token() string {
	if c.VCS.TokenEnv == "" {
		return ""
	}
	return strings.TrimSpace(os.Getenv(c.VCS.TokenEnv))
}
