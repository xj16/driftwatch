package gitops

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// initRepo creates a temporary git repo with one initial commit on "main" and
// returns its path.
func initRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()

	repo, err := git.PlainInit(dir, false)
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("worktree: %v", err)
	}

	readme := filepath.Join(dir, "README.md")
	if err := os.WriteFile(readme, []byte("# test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Add("README.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Commit("initial", &git.CommitOptions{
		Author: &object.Signature{Name: "t", Email: "t@t", When: time.Now()},
	}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestRecordDrift(t *testing.T) {
	dir := initRepo(t)
	r, err := Open(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}

	hash, err := r.RecordDrift(
		"driftwatch/test",
		"reports/drift.diff",
		"~ resource libvirt_domain.web\n",
		"chore(drift): record",
		Committer{Name: "driftwatch", Email: "d@localhost"},
	)
	if err != nil {
		t.Fatalf("RecordDrift: %v", err)
	}
	if hash == plumbing.ZeroHash {
		t.Fatal("got zero hash")
	}

	// The branch must now exist and the file must be committed.
	branch, err := r.CurrentBranch()
	if err != nil {
		t.Fatal(err)
	}
	if branch != "driftwatch/test" {
		t.Errorf("current branch = %q, want driftwatch/test", branch)
	}

	content, err := os.ReadFile(filepath.Join(dir, "reports", "drift.diff"))
	if err != nil {
		t.Fatalf("reading committed report: %v", err)
	}
	if string(content) != "~ resource libvirt_domain.web\n" {
		t.Errorf("report content = %q", content)
	}
}

func TestCurrentBranch(t *testing.T) {
	dir := initRepo(t)
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	branch, err := r.CurrentBranch()
	if err != nil {
		t.Fatal(err)
	}
	if branch != "master" && branch != "main" {
		t.Errorf("unexpected default branch %q", branch)
	}
}

func TestOpenNonRepo(t *testing.T) {
	if _, err := Open(t.TempDir()); err == nil {
		t.Fatal("want error opening non-repo dir, got nil")
	}
}
