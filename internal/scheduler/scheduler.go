// Package scheduler runs a reconciliation function on a cron schedule using
// robfig/cron, with graceful shutdown on context cancellation.
package scheduler

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/robfig/cron/v3"
)

// Job is the unit of work executed on each cron tick.
type Job func(ctx context.Context) error

// Scheduler wraps a cron engine and runs a single Job on the configured spec.
type Scheduler struct {
	cron   *cron.Cron
	logger *slog.Logger
}

// New constructs a Scheduler. The cron spec supports both standard 5-field
// expressions and the @every / @hourly / @daily descriptors.
func New(logger *slog.Logger) *Scheduler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Scheduler{
		cron:   cron.New(),
		logger: logger,
	}
}

// ValidateSpec reports whether spec is a valid cron expression without
// scheduling anything.
func ValidateSpec(spec string) error {
	_, err := cron.ParseStandard(spec)
	if err != nil {
		return fmt.Errorf("invalid schedule %q: %w", spec, err)
	}
	return nil
}

// Run schedules job on spec and blocks until ctx is cancelled, then stops the
// cron engine and waits for the in-flight job (if any) to finish.
func (s *Scheduler) Run(ctx context.Context, spec string, job Job) error {
	if err := ValidateSpec(spec); err != nil {
		return err
	}

	var mu sync.Mutex
	// wrapped guards against overlapping runs: if a tick fires while the
	// previous run is still in progress, it is skipped rather than stacked.
	wrapped := func() {
		if !mu.TryLock() {
			s.logger.Warn("skipping tick: previous reconciliation still running")
			return
		}
		defer mu.Unlock()
		if err := job(ctx); err != nil {
			s.logger.Error("reconciliation failed", "error", err)
		}
	}

	if _, err := s.cron.AddFunc(spec, wrapped); err != nil {
		return fmt.Errorf("scheduling job: %w", err)
	}

	s.logger.Info("scheduler started", "spec", spec)
	s.cron.Start()

	<-ctx.Done()
	s.logger.Info("scheduler stopping")
	stopCtx := s.cron.Stop()
	<-stopCtx.Done()
	return nil
}
