package vcs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// GitHubOpener opens pull requests via the GitHub REST API. It requires a
// personal-access token with `repo` scope, supplied out of band (env var).
type GitHubOpener struct {
	// Owner and Repo identify the target repository.
	Owner string
	Repo  string
	// Token authenticates the API call.
	Token string
	// BaseURL defaults to the public API; override for GitHub Enterprise.
	BaseURL string
	// HTTPClient is overridable for testing.
	HTTPClient *http.Client
}

// NewGitHubOpener constructs a GitHubOpener for owner/repo authenticated with
// token.
func NewGitHubOpener(owner, repo, token string) *GitHubOpener {
	return &GitHubOpener{
		Owner:      owner,
		Repo:       repo,
		Token:      token,
		BaseURL:    "https://api.github.com",
		HTTPClient: &http.Client{Timeout: 30 * time.Second},
	}
}

// Name implements Opener.
func (g *GitHubOpener) Name() string { return "github" }

// Open implements Opener by POSTing to the pulls endpoint.
func (g *GitHubOpener) Open(ctx context.Context, mr MergeRequest) (Result, error) {
	base := strings.TrimSuffix(g.BaseURL, "/")
	if base == "" {
		base = "https://api.github.com"
	}
	url := fmt.Sprintf("%s/repos/%s/%s/pulls", base, g.Owner, g.Repo)

	payload := map[string]string{
		"title": mr.Title,
		"body":  mr.Body,
		"head":  mr.Branch,
		"base":  mr.Base,
	}
	buf, err := json.Marshal(payload)
	if err != nil {
		return Result{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(buf))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Authorization", "Bearer "+g.Token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/json")

	client := g.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return Result{}, fmt.Errorf("github pulls request: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Result{}, fmt.Errorf("github pulls returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var out struct {
		Number  int    `json:"number"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return Result{}, fmt.Errorf("decoding github response: %w", err)
	}
	return Result{URL: out.HTMLURL, Number: out.Number}, nil
}
