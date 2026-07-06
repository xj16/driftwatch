package reconcile

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/xj16/driftwatch/internal/config"
	"github.com/xj16/driftwatch/internal/drift"
	"github.com/xj16/driftwatch/internal/provider"
	"github.com/xj16/driftwatch/internal/vcs"
)

// captureOpener records the last merge request it was asked to open.
type captureOpener struct {
	opened *vcs.MergeRequest
}

func (c *captureOpener) Name() string { return "capture" }
func (c *captureOpener) Open(_ context.Context, mr vcs.MergeRequest) (vcs.Result, error) {
	c.opened = &mr
	return vcs.Result{URL: "capture://mr/1", Number: 1}, nil
}

// writeFixtures lays down a terraform dir, ansible dir and a state file, then
// returns a config pointing at them.
func writeFixtures(t *testing.T, tf, state string) config.Config {
	t.Helper()
	root := t.TempDir()

	tfDir := filepath.Join(root, "tf")
	if err := os.MkdirAll(tfDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tfDir, "main.tf"), []byte(tf), 0o644); err != nil {
		t.Fatal(err)
	}

	statePath := filepath.Join(root, "state.json")
	if err := os.WriteFile(statePath, []byte(state), 0o644); err != nil {
		t.Fatal(err)
	}

	return config.Config{
		TerraformDir: tfDir,
		StateFile:    statePath,
		Provider:     "local",
		BaseBranch:   "main",
		RepoDir:      root,
	}
}

func TestReconcileNoDrift(t *testing.T) {
	tf := `resource "libvirt_domain" "web" { vcpu = 2 }`
	state := `{"resources":[{"address":"libvirt_domain.web","attributes":{"vcpu":"2"}}]}`
	cfg := writeFixtures(t, tf, state)

	opener := &captureOpener{}
	r, err := New(cfg, Options{Provider: provider.NewLocalProvider(cfg.StateFile), Opener: opener, OpenMR: true})
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.Run(context.Background())
	if err != nil {
		t.Fatalf("Run error: %v", err)
	}
	if res.Report.HasDrift() {
		t.Errorf("expected no drift, got %s", res.Report.Summary())
	}
	if opener.opened != nil {
		t.Error("MR opened despite no drift")
	}
}

func TestReconcileDetectsDrift(t *testing.T) {
	// Declared vcpu=2, live vcpu=8 → modified drift.
	tf := `resource "libvirt_domain" "web" { vcpu = 2 }`
	state := `{"resources":[{"address":"libvirt_domain.web","attributes":{"vcpu":"8"}}]}`
	cfg := writeFixtures(t, tf, state)

	opener := &captureOpener{}
	r, err := New(cfg, Options{Provider: provider.NewLocalProvider(cfg.StateFile), Opener: opener, OpenMR: false})
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.Run(context.Background())
	if err != nil {
		t.Fatalf("Run error: %v", err)
	}
	if !res.Report.HasDrift() {
		t.Fatal("expected drift, got none")
	}
	changed := res.Report.Changed()
	if len(changed) != 1 || changed[0].Kind != drift.Modified {
		t.Errorf("want 1 modified diff, got %+v", changed)
	}
	// OpenMR was false → no MR should be opened.
	if opener.opened != nil {
		t.Error("MR opened when OpenMR=false")
	}
}

func TestReconcileParseError(t *testing.T) {
	tf := `resource "libvirt_domain" "web" {` // unterminated
	state := `{"resources":[]}`
	cfg := writeFixtures(t, tf, state)

	r, err := New(cfg, Options{Provider: provider.NewLocalProvider(cfg.StateFile), Opener: &captureOpener{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Run(context.Background()); err == nil {
		t.Fatal("expected parse error, got nil")
	}
}

func TestBuildOpenerFallsBackToDryRun(t *testing.T) {
	cfg := config.Config{VCS: config.VCSConfig{Platform: "github", TokenEnv: "UNSET_TOKEN_XYZ"}}
	o := buildOpener(cfg, testLogger())
	if o.Name() != "dry-run" {
		t.Errorf("expected dry-run fallback, got %q", o.Name())
	}
}
