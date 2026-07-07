package gitops

import (
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
)

// TestPushDeliversBranchToBareRemote is the end-to-end proof that the reconcile
// flow's push step actually lands a branch on a remote the MR opener can then
// reference. It wires a working repo to a bare "remote" repo on disk, records a
// drift branch, pushes it, and asserts the ref arrived on the remote — the path
// that was previously dead code (Push existed but reconcile never called it).
func TestPushDeliversBranchToBareRemote(t *testing.T) {
	// A bare repo stands in for the GitHub/GitLab server-side repository.
	bareDir := t.TempDir()
	if _, err := git.PlainInit(bareDir, true); err != nil {
		t.Fatalf("init bare: %v", err)
	}

	// A normal working repo with an initial commit on the default branch.
	workDir := initRepo(t)

	// Register the bare repo as the "origin" remote of the working repo.
	work, err := git.PlainOpen(workDir)
	if err != nil {
		t.Fatalf("open work: %v", err)
	}
	if _, err := work.CreateRemote(&config.RemoteConfig{
		Name: "origin",
		URLs: []string{bareDir},
	}); err != nil {
		t.Fatalf("create remote: %v", err)
	}

	// Record a drift branch, then push it — exactly what recordAndOpen does.
	repo, err := Open(workDir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	const branch = "driftwatch/abc123def456"
	if _, err := repo.RecordDrift(branch, "driftwatch-report.diff", "~ drift\n", "chore(drift): record", DefaultCommitter); err != nil {
		t.Fatalf("RecordDrift: %v", err)
	}
	if err := repo.Push("origin", branch); err != nil {
		t.Fatalf("Push: %v", err)
	}

	// The bare remote must now carry the pushed branch ref.
	bare, err := git.PlainOpen(bareDir)
	if err != nil {
		t.Fatalf("open bare: %v", err)
	}
	ref, err := bare.Reference(plumbing.NewBranchReferenceName(branch), true)
	if err != nil {
		t.Fatalf("branch %q not found on remote: %v", branch, err)
	}
	if ref.Hash().IsZero() {
		t.Fatalf("branch %q on remote has zero hash", branch)
	}

	// Pushing the same branch again must be a no-op (already up to date), not an
	// error — the dedup path re-pushes a stable branch on every tick.
	if err := repo.Push("origin", branch); err != nil {
		t.Fatalf("idempotent re-push failed: %v", err)
	}
}

// TestPushUnknownRemoteErrors ensures a misconfigured remote surfaces an error
// rather than silently succeeding.
func TestPushUnknownRemoteErrors(t *testing.T) {
	repo, err := Open(initRepo(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.RecordDrift("driftwatch/x", "r.diff", "d\n", "m", DefaultCommitter); err != nil {
		t.Fatal(err)
	}
	if err := repo.Push("nonexistent-remote", "driftwatch/x"); err == nil {
		t.Fatal("expected error pushing to unknown remote, got nil")
	}
}
