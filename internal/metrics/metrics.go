// Package metrics provides the operational surface a long-running Driftwatch
// service is expected to expose: a Prometheus-compatible /metrics endpoint and
// a /healthz liveness probe. It is deliberately dependency-free — the metric
// set is small and fixed, so hand-rendering the Prometheus text exposition
// format keeps the binary lean and avoids pulling in the client library.
package metrics

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Registry holds Driftwatch's runtime metrics. All methods are safe for
// concurrent use: the scheduler updates them from the reconcile goroutine while
// Prometheus scrapes /metrics from the HTTP server goroutine.
type Registry struct {
	mu sync.RWMutex

	lastRunUnix       int64
	lastSuccessUnix   int64
	driftResources    int64
	reconcileTotal    int64
	reconcileErrors   int64
	mrOpenedTotal     int64
	lastDriftDetected bool
	startedAt         time.Time
}

// NewRegistry returns a Registry with its start time set to now.
func NewRegistry() *Registry {
	return &Registry{startedAt: time.Now()}
}

// ObserveRun records the outcome of one reconciliation cycle: whether it
// errored, how many resources drifted, and whether a merge request was opened.
func (r *Registry) ObserveRun(driftResources int, mrOpened bool, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := time.Now().Unix()
	r.lastRunUnix = now
	r.reconcileTotal++
	if err != nil {
		r.reconcileErrors++
		return
	}
	r.lastSuccessUnix = now
	r.driftResources = int64(driftResources)
	r.lastDriftDetected = driftResources > 0
	if mrOpened {
		r.mrOpenedTotal++
	}
}

// Handler returns an http.Handler serving the Prometheus exposition format at
// the configured path. It renders the current snapshot on each scrape.
func (r *Registry) render() string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var b strings.Builder
	metric := func(name, help, typ string, value int64) {
		fmt.Fprintf(&b, "# HELP %s %s\n", name, help)
		fmt.Fprintf(&b, "# TYPE %s %s\n", name, typ)
		fmt.Fprintf(&b, "%s %d\n", name, value)
	}

	metric("driftwatch_last_run_timestamp_seconds",
		"Unix timestamp of the last reconciliation attempt.", "gauge", r.lastRunUnix)
	metric("driftwatch_last_success_timestamp_seconds",
		"Unix timestamp of the last successful reconciliation.", "gauge", r.lastSuccessUnix)
	metric("driftwatch_drift_resources",
		"Number of drifted resources observed in the last successful run.", "gauge", r.driftResources)
	metric("driftwatch_reconcile_runs_total",
		"Total number of reconciliation cycles executed.", "counter", r.reconcileTotal)
	metric("driftwatch_reconcile_errors_total",
		"Total number of reconciliation cycles that errored.", "counter", r.reconcileErrors)
	metric("driftwatch_merge_requests_opened_total",
		"Total number of merge/pull requests opened for drift.", "counter", r.mrOpenedTotal)

	drifting := int64(0)
	if r.lastDriftDetected {
		drifting = 1
	}
	metric("driftwatch_drift_detected",
		"1 if the last successful run detected drift, else 0.", "gauge", drifting)
	metric("driftwatch_uptime_seconds",
		"Seconds since the Driftwatch process started.", "gauge", int64(time.Since(r.startedAt).Seconds()))

	return b.String()
}

// Server binds the metrics/health endpoints and serves them until the context
// is cancelled. It is a thin wrapper so main and tests can start/stop it
// cleanly.
type Server struct {
	reg  *Registry
	http *http.Server

	mu sync.Mutex
	ln net.Listener // guarded by mu; set once Serve binds the listener
}

// NewServer builds a metrics Server listening on addr (e.g. ":9090"). It does
// not start serving until Serve is called.
func NewServer(addr string, reg *Registry) *Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = w.Write([]byte(reg.render()))
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	return &Server{
		reg:  reg,
		http: &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second},
	}
}

// Addr returns the actual listening address, resolved after Serve binds the
// listener (useful when the caller passed ":0").
func (s *Server) Addr() string {
	s.mu.Lock()
	ln := s.ln
	s.mu.Unlock()
	if ln != nil {
		return ln.Addr().String()
	}
	return s.http.Addr
}

// Serve binds the listener and serves until ctx is cancelled, then gracefully
// shuts the HTTP server down. It returns nil on a clean shutdown.
func (s *Server) Serve(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.http.Addr)
	if err != nil {
		return fmt.Errorf("metrics listen on %s: %w", s.http.Addr, err)
	}
	s.mu.Lock()
	s.ln = ln
	s.mu.Unlock()

	errCh := make(chan error, 1)
	go func() {
		if err := s.http.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.http.Shutdown(shutdownCtx)
		return nil
	case err := <-errCh:
		return err
	}
}
