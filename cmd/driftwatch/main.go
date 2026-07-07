// Command driftwatch detects infrastructure drift by diffing committed
// Terraform/Ansible definitions against live provider state, and can open a
// GitHub/GitLab merge request carrying the diff.
//
// Subcommands:
//
//	driftwatch check   [-config path]   run one cycle, print the report, exit
//	                                     non-zero if drift is found (CI gate)
//	driftwatch once    [-config path]   run one cycle and open an MR on drift
//	driftwatch run     [-config path]   run continuously on the cron schedule
//	driftwatch version                  print version and exit
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/xj16/driftwatch/internal/config"
	"github.com/xj16/driftwatch/internal/metrics"
	"github.com/xj16/driftwatch/internal/reconcile"
	"github.com/xj16/driftwatch/internal/scheduler"
)

// version is overridable at build time via -ldflags "-X main.version=...".
var version = "0.2.0"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	cmd := os.Args[1]
	args := os.Args[2:]

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	var err error
	switch cmd {
	case "check":
		err = runCheck(args, logger)
	case "once":
		err = runOnce(args, logger)
	case "run":
		err = runContinuous(args, logger)
	case "version":
		fmt.Printf("driftwatch %s\n", version)
		return
	case "-h", "--help", "help":
		usage()
		return
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", cmd)
		usage()
		os.Exit(2)
	}

	if err != nil {
		logger.Error("driftwatch failed", "error", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `driftwatch - infrastructure drift detector

Usage:
  driftwatch check [-config path]   Run one cycle, print report, exit 1 on drift
  driftwatch once  [-config path]   Run one cycle and open an MR on drift
  driftwatch run   [-config path]   Run continuously on the cron schedule
  driftwatch version                Print version

Flags:
  -config path   Path to the YAML config file (default "driftwatch.yaml")
`)
}

// loadConfig parses the shared -config flag and loads the config file.
func loadConfig(args []string) (config.Config, error) {
	fs := flag.NewFlagSet("driftwatch", flag.ContinueOnError)
	path := fs.String("config", "driftwatch.yaml", "path to YAML config file")
	if err := fs.Parse(args); err != nil {
		return config.Config{}, err
	}
	return config.Load(*path)
}

// runCheck runs one cycle and exits non-zero if drift is found. It never opens
// a merge request, making it a safe CI gate.
func runCheck(args []string, logger *slog.Logger) error {
	cfg, err := loadConfig(args)
	if err != nil {
		return err
	}
	r, err := reconcile.New(cfg, reconcile.Options{Logger: logger, OpenMR: false})
	if err != nil {
		return err
	}
	res, err := r.Run(context.Background())
	if err != nil {
		return err
	}
	if res.Report.HasDrift() {
		fmt.Println(res.Report.UnifiedDiff())
		return fmt.Errorf("drift detected: %s", res.Report.Summary())
	}
	fmt.Println("no drift detected")
	return nil
}

// runOnce runs one cycle and opens a merge request when drift is found.
func runOnce(args []string, logger *slog.Logger) error {
	cfg, err := loadConfig(args)
	if err != nil {
		return err
	}
	r, err := reconcile.New(cfg, reconcile.Options{Logger: logger, OpenMR: true})
	if err != nil {
		return err
	}
	res, err := r.Run(context.Background())
	if err != nil {
		return err
	}
	if res.MROpened {
		fmt.Printf("merge request opened: %s\n", res.MRURL)
	} else if res.Report.HasDrift() {
		fmt.Println(res.Report.UnifiedDiff())
	} else {
		fmt.Println("no drift detected")
	}
	return nil
}

// runContinuous schedules the reconcile-and-open cycle on the cron spec and
// runs until interrupted (SIGINT/SIGTERM).
func runContinuous(args []string, logger *slog.Logger) error {
	cfg, err := loadConfig(args)
	if err != nil {
		return err
	}
	r, err := reconcile.New(cfg, reconcile.Options{Logger: logger, OpenMR: true})
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Expose operational metrics + a liveness probe for the long-running
	// service. Disabled when metrics_addr is empty.
	reg := metrics.NewRegistry()
	if cfg.MetricsAddr != "" {
		srv := metrics.NewServer(cfg.MetricsAddr, reg)
		go func() {
			logger.Info("metrics server listening", "addr", cfg.MetricsAddr,
				"endpoints", "/metrics /healthz")
			if err := srv.Serve(ctx); err != nil {
				logger.Error("metrics server error", "error", err)
			}
		}()
	}

	sched := scheduler.New(logger)
	job := func(ctx context.Context) error {
		res, err := r.Run(ctx)
		reg.ObserveRun(len(res.Report.Changed()), res.MROpened, err)
		return err
	}
	return sched.Run(ctx, cfg.Schedule, job)
}
