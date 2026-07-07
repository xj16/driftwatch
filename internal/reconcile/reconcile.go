// Package reconcile orchestrates a full Driftwatch cycle: parse committed IaC,
// read live state, diff them, and — when drift is found — record it in Git and
// open a merge request.
package reconcile

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/xj16/driftwatch/internal/config"
	"github.com/xj16/driftwatch/internal/drift"
	"github.com/xj16/driftwatch/internal/gitops"
	"github.com/xj16/driftwatch/internal/parse"
	"github.com/xj16/driftwatch/internal/provider"
	"github.com/xj16/driftwatch/internal/vcs"
)

// Reconciler performs one drift-detection cycle per Run call. It is safe to call
// Run repeatedly (the scheduler does so on each cron tick).
type Reconciler struct {
	cfg      config.Config
	provider provider.Provider
	opener   vcs.Opener
	logger   *slog.Logger
	// openMR controls whether a merge request is opened on drift. When false
	// (the default for dry runs) the cycle stops after computing the report.
	openMR bool
}

// Options configures a Reconciler.
type Options struct {
	// Provider overrides the provider selected by config (used in tests).
	Provider provider.Provider
	// Opener overrides the VCS opener selected by config (used in tests).
	Opener vcs.Opener
	// Logger receives structured logs; defaults to slog.Default().
	Logger *slog.Logger
	// OpenMR enables opening a merge request when drift is detected.
	OpenMR bool
}

// New builds a Reconciler from config, wiring the provider and VCS opener unless
// explicitly overridden via Options.
func New(cfg config.Config, opts Options) (*Reconciler, error) {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}

	p := opts.Provider
	if p == nil {
		var err error
		p, err = buildProvider(cfg)
		if err != nil {
			return nil, err
		}
	}

	o := opts.Opener
	if o == nil {
		o = buildOpener(cfg, logger)
	}

	return &Reconciler{
		cfg:      cfg,
		provider: p,
		opener:   o,
		logger:   logger,
		openMR:   opts.OpenMR,
	}, nil
}

func buildProvider(cfg config.Config) (provider.Provider, error) {
	switch cfg.Provider {
	case "libvirt":
		if provider.Available() {
			return provider.NewLibvirtProvider(""), nil
		}
		// Graceful fallback: libvirt unavailable → use the state snapshot.
		if cfg.StateFile == "" {
			return nil, fmt.Errorf("provider libvirt unavailable and no state_file fallback configured")
		}
		return provider.NewLocalProvider(cfg.StateFile), nil
	case "tfstate":
		if cfg.StateFile == "" {
			return nil, fmt.Errorf("provider tfstate requires state_file (a .tfstate or `terraform show -json` output)")
		}
		return provider.NewTFStateProvider(cfg.StateFile, cfg.TFStateAttributes...), nil
	case "local", "":
		return provider.NewLocalProvider(cfg.StateFile), nil
	default:
		return nil, fmt.Errorf("unknown provider %q", cfg.Provider)
	}
}

func buildOpener(cfg config.Config, logger *slog.Logger) vcs.Opener {
	token := cfg.Token()
	switch cfg.VCS.Platform {
	case "github":
		if token == "" {
			logger.Warn("github token not set; falling back to dry-run", "token_env", cfg.VCS.TokenEnv)
			return vcs.DryRunOpener{}
		}
		return vcs.NewGitHubOpener(cfg.VCS.Owner, cfg.VCS.Repo, token)
	case "gitlab":
		if token == "" {
			logger.Warn("gitlab token not set; falling back to dry-run", "token_env", cfg.VCS.TokenEnv)
			return vcs.DryRunOpener{}
		}
		return vcs.NewGitLabOpener(cfg.VCS.Project, token)
	default:
		return vcs.DryRunOpener{}
	}
}

// Result summarizes one reconciliation cycle.
type Result struct {
	Report   drift.Report
	MRURL    string
	MROpened bool
}

// Run executes a single reconciliation cycle and returns its result.
func (r *Reconciler) Run(ctx context.Context) (Result, error) {
	declared, err := r.parseDeclared()
	if err != nil {
		return Result{}, err
	}
	r.logger.Info("parsed declared resources", "count", len(declared))

	observed, err := r.provider.Read(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("reading live state: %w", err)
	}
	r.logger.Info("read live resources", "provider", r.provider.Name(), "count", len(observed))

	report := drift.Diff(declared, observed)
	res := Result{Report: report}

	if !report.HasDrift() {
		r.logger.Info("no drift detected")
		return res, nil
	}
	r.logger.Info("drift detected", "summary", report.Summary())

	if !r.openMR {
		return res, nil
	}

	url, err := r.recordAndOpen(ctx, report)
	if err != nil {
		return res, err
	}
	res.MRURL = url
	res.MROpened = true
	r.logger.Info("merge request opened", "url", url)
	return res, nil
}

// parseDeclared parses the configured Terraform and Ansible directories.
func (r *Reconciler) parseDeclared() ([]drift.Resource, error) {
	var declared []drift.Resource
	if r.cfg.TerraformDir != "" {
		tf, err := parse.TerraformDir(r.cfg.TerraformDir)
		if err != nil {
			return nil, err
		}
		declared = append(declared, tf...)
	}
	if r.cfg.AnsibleDir != "" {
		an, err := parse.AnsibleDir(r.cfg.AnsibleDir)
		if err != nil {
			return nil, err
		}
		declared = append(declared, an...)
	}
	return declared, nil
}

// recordAndOpen writes the drift report into a new Git branch and opens a merge
// request against the base branch.
func (r *Reconciler) recordAndOpen(ctx context.Context, report drift.Report) (string, error) {
	repo, err := gitops.Open(r.cfg.RepoDir)
	if err != nil {
		return "", err
	}

	// Dedup: derive a stable branch name from the drift content so that a
	// persistent drift reuses one branch/PR instead of spawning a fresh
	// timestamped one on every tick. The fingerprint is over the canonical
	// unified patch, which is deterministic for identical drift.
	fingerprint := report.Fingerprint()
	branch := fmt.Sprintf("driftwatch/%s", fingerprint)
	relPath := "driftwatch-report.diff"
	reportBody := report.UnifiedDiff() // compact human summary, committed to the branch
	patchBody := report.Patch()        // true unified diff, used for the MR body
	msg := "chore(drift): record infrastructure drift\n\n" + report.Summary()

	if _, err := repo.RecordDrift(branch, relPath, reportBody, msg, gitops.DefaultCommitter); err != nil {
		return "", err
	}

	// Push the drift branch to the remote before opening the MR, so the PR/MR
	// references a ref the server can actually see. Skipped only when no remote
	// is configured (e.g. a throwaway local demo repo), in which case the dry
	// run still exercises the full local path.
	if r.cfg.Remote != "" {
		if err := repo.Push(r.cfg.Remote, branch); err != nil {
			return "", fmt.Errorf("pushing drift branch %q to %q: %w", branch, r.cfg.Remote, err)
		}
		r.logger.Info("pushed drift branch", "remote", r.cfg.Remote, "branch", branch)
	}

	mr := vcs.MergeRequest{
		Title:  "Infrastructure drift detected: " + report.Summary(),
		Body:   "```diff\n" + patchBody + "```",
		Branch: branch,
		Base:   r.cfg.BaseBranch,
	}
	result, err := r.opener.Open(ctx, mr)
	if err != nil {
		return "", fmt.Errorf("opening merge request: %w", err)
	}
	return result.URL, nil
}
