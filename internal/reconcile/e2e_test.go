package reconcile

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	dwconfig "github.com/xj16/driftwatch/internal/config"
	"github.com/xj16/driftwatch/internal/provider"
)

// initGitRepo creates a working git repo with one commit and returns its path.
func initGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	repo, err := git.PlainInit(dir, false)
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	wt, _ := repo.Worktree()
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# infra\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Add("README.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Commit("init", &git.CommitOptions{
		Author: &object.Signature{Name: "t", Email: "t@t", When: time.Now()},
	}); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestReconcileEndToEndPushesAndOpens is the flagship happy-path test: drift is
// detected, recorded on a fingerprint-named branch, PUSHED to a real (bare)
// remote, and a merge request is opened referencing that pushed branch. It
// closes the gap where push was dead code and the end-to-end path was untested.
func TestReconcileEndToEndPushesAndOpens(t *testing.T) {
	repoDir := initGitRepo(t)

	// Committed IaC lives inside the working repo.
	tfDir := filepath.Join(repoDir, "terraform")
	if err := os.MkdirAll(tfDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tfDir, "main.tf"),
		[]byte(`resource "libvirt_domain" "web" { vcpu = 2 }`), 0o644); err != nil {
		t.Fatal(err)
	}
	// Live state drifts: vcpu 2 -> 4.
	statePath := filepath.Join(repoDir, "state.json")
	if err := os.WriteFile(statePath,
		[]byte(`{"resources":[{"address":"libvirt_domain.web","attributes":{"vcpu":"4"}}]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// A bare repo as the remote, wired as "origin".
	bareDir := t.TempDir()
	if _, err := git.PlainInit(bareDir, true); err != nil {
		t.Fatal(err)
	}
	work, _ := git.PlainOpen(repoDir)
	if _, err := work.CreateRemote(&config.RemoteConfig{Name: "origin", URLs: []string{bareDir}}); err != nil {
		t.Fatal(err)
	}

	cfg := dwconfig.Config{
		TerraformDir: tfDir,
		StateFile:    statePath,
		Provider:     "local",
		RepoDir:      repoDir,
		Remote:       "origin",
		BaseBranch:   "main",
	}

	opener := &captureOpener{}
	r, err := New(cfg, Options{
		Provider: provider.NewLocalProvider(statePath),
		Opener:   opener,
		Logger:   testLogger(),
		OpenMR:   true,
	})
	if err != nil {
		t.Fatal(err)
	}

	res, err := r.Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !res.MROpened {
		t.Fatal("expected MR to be opened")
	}
	if opener.opened == nil {
		t.Fatal("opener was not called")
	}

	// Branch name must be the deterministic fingerprint form.
	branch := opener.opened.Branch
	if !strings.HasPrefix(branch, "driftwatch/") {
		t.Errorf("branch = %q, want driftwatch/<fingerprint>", branch)
	}
	if strings.Contains(branch, "/1") && len(branch) < len("driftwatch/")+12 {
		t.Errorf("branch %q looks timestamp-based, want a content fingerprint", branch)
	}

	// The MR body must be a real unified diff.
	if !strings.Contains(opener.opened.Body, "--- a/libvirt_domain.web") {
		t.Errorf("MR body is not a unified diff:\n%s", opener.opened.Body)
	}

	// The branch must actually exist on the bare remote.
	bare, _ := git.PlainOpen(bareDir)
	if _, err := bare.Reference(plumbing.NewBranchReferenceName(branch), true); err != nil {
		t.Fatalf("pushed branch %q not found on remote: %v", branch, err)
	}
}

// TestReconcileDedupStableBranch asserts the same drift yields the same branch
// name across runs (idempotent), so a persistent drift reuses one PR.
func TestReconcileDedupStableBranch(t *testing.T) {
	run := func() string {
		repoDir := initGitRepo(t)
		tfDir := filepath.Join(repoDir, "tf")
		_ = os.MkdirAll(tfDir, 0o755)
		_ = os.WriteFile(filepath.Join(tfDir, "main.tf"),
			[]byte(`resource "libvirt_domain" "web" { vcpu = 2 }`), 0o644)
		statePath := filepath.Join(repoDir, "state.json")
		_ = os.WriteFile(statePath,
			[]byte(`{"resources":[{"address":"libvirt_domain.web","attributes":{"vcpu":"4"}}]}`), 0o644)

		cfg := dwconfig.Config{
			TerraformDir: tfDir, StateFile: statePath, Provider: "local",
			RepoDir: repoDir, BaseBranch: "main", // no remote => no push
		}
		opener := &captureOpener{}
		r, err := New(cfg, Options{Provider: provider.NewLocalProvider(statePath), Opener: opener, Logger: testLogger(), OpenMR: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.Run(context.Background()); err != nil {
			t.Fatal(err)
		}
		return opener.opened.Branch
	}
	b1, b2 := run(), run()
	if b1 != b2 {
		t.Errorf("dedup broken: same drift produced different branches %q vs %q", b1, b2)
	}
}
