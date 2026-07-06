// Package vcs opens merge/pull requests carrying a drift report. It provides a
// GitHub and a GitLab implementation over a shared interface, plus a no-op dry
// run so Driftwatch can be demonstrated without any token.
package vcs

import (
	"context"
	"fmt"
)

// MergeRequest describes a proposed change to record drift.
type MergeRequest struct {
	// Title is the MR/PR title.
	Title string
	// Body is the MR/PR description, typically the unified drift diff.
	Body string
	// Branch is the source branch carrying the drift record commit.
	Branch string
	// Base is the target branch the MR/PR merges into (e.g. "main").
	Base string
}

// Result is returned after successfully opening a merge request.
type Result struct {
	URL    string
	Number int
}

// Opener opens a merge/pull request on a hosting platform.
type Opener interface {
	// Name identifies the platform ("github", "gitlab", "dry-run").
	Name() string
	// Open creates the merge request and returns a link to it.
	Open(ctx context.Context, mr MergeRequest) (Result, error)
}

// DryRunOpener implements Opener without any network calls. It is the default
// when no token is configured, so `driftwatch run` always works out of the box.
type DryRunOpener struct{}

// Name implements Opener.
func (DryRunOpener) Name() string { return "dry-run" }

// Open implements Opener by returning a synthetic result and no error.
func (DryRunOpener) Open(_ context.Context, mr MergeRequest) (Result, error) {
	return Result{
		URL:    fmt.Sprintf("dry-run://merge-request/%s", mr.Branch),
		Number: 0,
	}, nil
}
