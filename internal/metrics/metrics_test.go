package metrics

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestRegistryRenderReflectsObservations(t *testing.T) {
	reg := NewRegistry()

	// A successful run with drift that opened an MR.
	reg.ObserveRun(3, true, nil)
	out := reg.render()

	wants := []string{
		"driftwatch_drift_resources 3",
		"driftwatch_reconcile_runs_total 1",
		"driftwatch_reconcile_errors_total 0",
		"driftwatch_merge_requests_opened_total 1",
		"driftwatch_drift_detected 1",
		"# TYPE driftwatch_reconcile_runs_total counter",
		"# HELP driftwatch_drift_resources",
	}
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Errorf("metrics output missing %q:\n%s", w, out)
		}
	}

	// An errored run bumps totals + errors but not success/drift gauges.
	reg.ObserveRun(0, false, errors.New("boom"))
	out = reg.render()
	if !strings.Contains(out, "driftwatch_reconcile_runs_total 2") {
		t.Errorf("expected runs_total=2:\n%s", out)
	}
	if !strings.Contains(out, "driftwatch_reconcile_errors_total 1") {
		t.Errorf("expected errors_total=1:\n%s", out)
	}
	// drift_resources should still reflect the last *successful* run (3).
	if !strings.Contains(out, "driftwatch_drift_resources 3") {
		t.Errorf("errored run should not overwrite last-success drift gauge:\n%s", out)
	}
}

func TestNoDriftClearsDetectedFlag(t *testing.T) {
	reg := NewRegistry()
	reg.ObserveRun(2, true, nil)
	reg.ObserveRun(0, false, nil) // clean run
	out := reg.render()
	if !strings.Contains(out, "driftwatch_drift_detected 0") {
		t.Errorf("expected drift_detected=0 after clean run:\n%s", out)
	}
	if !strings.Contains(out, "driftwatch_drift_resources 0") {
		t.Errorf("expected drift_resources=0 after clean run:\n%s", out)
	}
}

func TestServerServesEndpoints(t *testing.T) {
	reg := NewRegistry()
	reg.ObserveRun(1, false, nil)
	srv := NewServer("127.0.0.1:0", reg)

	ctx, cancel := context.WithCancel(context.Background())
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ctx) }()

	// Wait for the listener to bind.
	deadline := time.Now().Add(2 * time.Second)
	for srv.Addr() == "127.0.0.1:0" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	base := "http://" + srv.Addr()

	// /healthz
	body := get(t, base+"/healthz")
	if strings.TrimSpace(body) != "ok" {
		t.Errorf("/healthz = %q, want ok", body)
	}

	// /metrics
	body = get(t, base+"/metrics")
	if !strings.Contains(body, "driftwatch_drift_resources 1") {
		t.Errorf("/metrics missing gauge:\n%s", body)
	}

	cancel()
	select {
	case err := <-serveErr:
		if err != nil {
			t.Fatalf("Serve returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("server did not shut down after cancel")
	}
}

func get(t *testing.T, url string) string {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s status %d", url, resp.StatusCode)
	}
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}
