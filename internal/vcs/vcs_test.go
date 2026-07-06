package vcs

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDryRunOpener(t *testing.T) {
	o := DryRunOpener{}
	if o.Name() != "dry-run" {
		t.Errorf("Name() = %q, want dry-run", o.Name())
	}
	res, err := o.Open(context.Background(), MergeRequest{Branch: "driftwatch/123"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.URL != "dry-run://merge-request/driftwatch/123" {
		t.Errorf("URL = %q", res.URL)
	}
}

func TestGitHubOpenerOpen(t *testing.T) {
	var gotBody map[string]string
	var gotAuth, gotPath string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotBody)
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]any{
			"number":   42,
			"html_url": "https://github.com/xj16/driftwatch/pull/42",
		})
	}))
	defer srv.Close()

	o := NewGitHubOpener("xj16", "driftwatch", "tok123")
	o.BaseURL = srv.URL
	o.HTTPClient = srv.Client()

	res, err := o.Open(context.Background(), MergeRequest{
		Title:  "drift",
		Body:   "diff body",
		Branch: "driftwatch/1",
		Base:   "main",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Number != 42 {
		t.Errorf("Number = %d, want 42", res.Number)
	}
	if res.URL != "https://github.com/xj16/driftwatch/pull/42" {
		t.Errorf("URL = %q", res.URL)
	}
	if gotAuth != "Bearer tok123" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if gotPath != "/repos/xj16/driftwatch/pulls" {
		t.Errorf("path = %q", gotPath)
	}
	if gotBody["head"] != "driftwatch/1" || gotBody["base"] != "main" {
		t.Errorf("body = %+v", gotBody)
	}
}

func TestGitHubOpenerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		io.WriteString(w, `{"message":"validation failed"}`)
	}))
	defer srv.Close()

	o := NewGitHubOpener("xj16", "driftwatch", "tok")
	o.BaseURL = srv.URL
	o.HTTPClient = srv.Client()

	if _, err := o.Open(context.Background(), MergeRequest{Branch: "b", Base: "main"}); err == nil {
		t.Fatal("want error on 422, got nil")
	}
}

func TestGitLabOpenerOpen(t *testing.T) {
	var gotToken, gotPath string
	var gotBody map[string]string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotToken = r.Header.Get("PRIVATE-TOKEN")
		// RequestURI preserves the wire form; the GitLab API requires the
		// project path's slash to arrive percent-encoded (%2F).
		gotPath = r.RequestURI
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotBody)
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]any{
			"iid":     7,
			"web_url": "https://gitlab.com/group/proj/-/merge_requests/7",
		})
	}))
	defer srv.Close()

	o := NewGitLabOpener("group/proj", "glpat-xyz")
	o.BaseURL = srv.URL
	o.HTTPClient = srv.Client()

	res, err := o.Open(context.Background(), MergeRequest{
		Title:  "drift",
		Body:   "desc",
		Branch: "driftwatch/1",
		Base:   "main",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Number != 7 {
		t.Errorf("Number = %d, want 7", res.Number)
	}
	if gotToken != "glpat-xyz" {
		t.Errorf("PRIVATE-TOKEN = %q", gotToken)
	}
	if gotPath != "/api/v4/projects/group%2Fproj/merge_requests" {
		t.Errorf("path = %q", gotPath)
	}
	if gotBody["source_branch"] != "driftwatch/1" || gotBody["target_branch"] != "main" {
		t.Errorf("body = %+v", gotBody)
	}
}
