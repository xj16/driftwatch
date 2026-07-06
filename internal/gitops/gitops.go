// Package gitops uses go-git to record a drift report inside the target
// repository: it creates a branch, writes the report to a tracked file, and
// commits it. The resulting branch is what a merge request is opened against.
package gitops

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// Committer identifies the author of drift-record commits.
type Committer struct {
	Name  string
	Email string
}

// DefaultCommitter is used when no committer is configured.
var DefaultCommitter = Committer{Name: "driftwatch", Email: "driftwatch@localhost"}

// Repo wraps a go-git repository opened from a working tree.
type Repo struct {
	repo *git.Repository
	root string
}

// Open opens an existing Git repository rooted at path.
func Open(path string) (*Repo, error) {
	r, err := git.PlainOpen(path)
	if err != nil {
		return nil, fmt.Errorf("opening git repo at %s: %w", path, err)
	}
	return &Repo{repo: r, root: path}, nil
}

// CurrentBranch returns the short name of the checked-out branch.
func (r *Repo) CurrentBranch() (string, error) {
	head, err := r.repo.Head()
	if err != nil {
		return "", fmt.Errorf("reading HEAD: %w", err)
	}
	return head.Name().Short(), nil
}

// RecordDrift creates branch, writes content to relPath within the working
// tree, stages it, and commits with message. It returns the new commit hash.
// If the branch already exists it is reused. The working tree must be a valid
// checkout; the branch is created from the current HEAD.
func (r *Repo) RecordDrift(branch, relPath, content, message string, c Committer) (plumbing.Hash, error) {
	if c.Name == "" {
		c = DefaultCommitter
	}

	wt, err := r.repo.Worktree()
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("worktree: %w", err)
	}

	head, err := r.repo.Head()
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("reading HEAD: %w", err)
	}

	branchRef := plumbing.NewBranchReferenceName(branch)
	if err := r.repo.Storer.SetReference(plumbing.NewHashReference(branchRef, head.Hash())); err != nil {
		return plumbing.ZeroHash, fmt.Errorf("creating branch ref: %w", err)
	}

	if err := wt.Checkout(&git.CheckoutOptions{Branch: branchRef}); err != nil {
		return plumbing.ZeroHash, fmt.Errorf("checking out %s: %w", branch, err)
	}

	abs := filepath.Join(r.root, relPath)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return plumbing.ZeroHash, fmt.Errorf("creating report dir: %w", err)
	}
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		return plumbing.ZeroHash, fmt.Errorf("writing report: %w", err)
	}

	if _, err := wt.Add(relPath); err != nil {
		return plumbing.ZeroHash, fmt.Errorf("staging %s: %w", relPath, err)
	}

	hash, err := wt.Commit(message, &git.CommitOptions{
		Author: &object.Signature{
			Name:  c.Name,
			Email: c.Email,
			When:  time.Now(),
		},
	})
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("committing: %w", err)
	}
	return hash, nil
}

// Push pushes the given branch to the named remote using the provided
// credentials-less transport (relies on the ambient git credential helper).
func (r *Repo) Push(remote, branch string) error {
	refspec := config.RefSpec(fmt.Sprintf("refs/heads/%s:refs/heads/%s", branch, branch))
	err := r.repo.Push(&git.PushOptions{
		RemoteName: remote,
		RefSpecs:   []config.RefSpec{refspec},
	})
	if err != nil && err != git.NoErrAlreadyUpToDate {
		return fmt.Errorf("pushing %s to %s: %w", branch, remote, err)
	}
	return nil
}
