package vcs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// GitLabOpener opens merge requests via the GitLab REST API. It requires a
// project access token with `api` scope.
type GitLabOpener struct {
	// Project is the URL-encoded "namespace/project" path or numeric ID.
	Project string
	// Token authenticates the API call.
	Token string
	// BaseURL defaults to gitlab.com; override for self-hosted instances.
	BaseURL string
	// HTTPClient is overridable for testing.
	HTTPClient *http.Client
}

// NewGitLabOpener constructs a GitLabOpener for the given project path.
func NewGitLabOpener(project, token string) *GitLabOpener {
	return &GitLabOpener{
		Project:    project,
		Token:      token,
		BaseURL:    "https://gitlab.com",
		HTTPClient: &http.Client{Timeout: 30 * time.Second},
	}
}

// Name implements Opener.
func (g *GitLabOpener) Name() string { return "gitlab" }

// Open implements Opener by POSTing to the merge_requests endpoint.
func (g *GitLabOpener) Open(ctx context.Context, mr MergeRequest) (Result, error) {
	base := strings.TrimSuffix(g.BaseURL, "/")
	if base == "" {
		base = "https://gitlab.com"
	}
	proj := url.PathEscape(g.Project)
	endpoint := fmt.Sprintf("%s/api/v4/projects/%s/merge_requests", base, proj)

	payload := map[string]string{
		"source_branch": mr.Branch,
		"target_branch": mr.Base,
		"title":         mr.Title,
		"description":   mr.Body,
	}
	buf, err := json.Marshal(payload)
	if err != nil {
		return Result{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(buf))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("PRIVATE-TOKEN", g.Token)
	req.Header.Set("Content-Type", "application/json")

	client := g.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return Result{}, fmt.Errorf("gitlab merge_requests request: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Result{}, fmt.Errorf("gitlab merge_requests returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var out struct {
		IID    int    `json:"iid"`
		WebURL string `json:"web_url"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return Result{}, fmt.Errorf("decoding gitlab response: %w", err)
	}
	return Result{URL: out.WebURL, Number: out.IID}, nil
}
