package scheduler

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestValidateSpec(t *testing.T) {
	tests := []struct {
		spec    string
		wantErr bool
	}{
		{"@hourly", false},
		{"@every 1h", false},
		{"*/5 * * * *", false},
		{"0 0 * * *", false},
		{"not-a-cron", true},
		{"", true},
	}
	for _, tt := range tests {
		t.Run(tt.spec, func(t *testing.T) {
			err := ValidateSpec(tt.spec)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateSpec(%q) error = %v, wantErr %v", tt.spec, err, tt.wantErr)
			}
		})
	}
}

func TestSchedulerRunsJobAndStops(t *testing.T) {
	var count int32
	job := func(ctx context.Context) error {
		atomic.AddInt32(&count, 1)
		return nil
	}

	s := New(nil)
	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan error, 1)
	go func() {
		done <- s.Run(ctx, "@every 100ms", job)
	}()

	// Let a couple of ticks fire, then cancel.
	time.Sleep(350 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("scheduler did not stop after context cancellation")
	}

	if atomic.LoadInt32(&count) < 1 {
		t.Errorf("job ran %d times, want at least 1", count)
	}
}

func TestSchedulerRejectsBadSpec(t *testing.T) {
	s := New(nil)
	err := s.Run(context.Background(), "garbage", func(context.Context) error { return nil })
	if err == nil {
		t.Fatal("want error for bad spec, got nil")
	}
}
