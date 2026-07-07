# Changelog

All notable changes to Driftwatch are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project
adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.2.0] - 2026-07-07

A substantial capability + correctness pass: a real Terraform-state provider, an
attribute normalization layer that eliminates false-positive drift, an
end-to-end reconcile flow that actually pushes the drift branch, operational
metrics, and an in-browser WebAssembly playground running the real engine.

### Added

- **`tfstate` provider** — ingests a raw `.tfstate` file or the output of
  `terraform show -json` and maps its managed resource instances (across nested
  modules and `count`/`for_each` index keys) into the drift model. Driftwatch
  can now diff committed HCL against the reality Terraform itself recorded,
  instead of only a hand-maintained snapshot. Optional attribute allowlist keeps
  the comparison to the attributes an operator actually manages.
- **Attribute normalization layer** (`internal/normalize`) — numeric
  equivalence (`2` == `2.0` == `"2"`), boolean spelling folding
  (`true`/`yes`/`on`), quote/whitespace trimming, and libvirt memory-unit
  canonicalization to MiB. Type- and format-only differences no longer report as
  drift.
- **True unified diff** (`Report.Patch`) — renders drift as a syntactically
  valid Git-style unified diff (via `sergi/go-diff`) that highlights in a GitHub
  PR / GitLab MR body, alongside the existing compact `+/-/~` human summary.
- **Push wired into reconcile** — the drift branch is now pushed to the
  configured remote *before* the PR/MR is opened, so the request references a ref
  the server can actually see. Remote is configurable via `remote:` in the
  config; empty disables the push for local/demo repos.
- **Drift dedup** — the drift branch is named `driftwatch/<fingerprint>` from a
  content hash of the report, so a persistent drift reuses one branch/PR instead
  of spamming a fresh timestamped PR on every scheduler tick.
- **Metrics & health endpoints** — `driftwatch run` now serves `/metrics`
  (Prometheus text format: last-run timestamp, drift resource count, reconcile
  run/error counters, MRs opened, uptime) and `/healthz`, on `metrics_addr`
  (default `:9090`). Dependency-free.
- **WebAssembly playground** (`web/`, `cmd/driftwatch-wasm`) — the real
  `parse` + `drift` + `normalize` packages compiled to WASM and driven by a
  single-page app with editable Terraform / Ansible / live-state panes and a live
  colorized diff. Fully client-side; no server, no credentials.
- **Composite GitHub Action** (`action.yml`) — add a drift gate to any repo in a
  few lines.
- **Tests** — flagship end-to-end reconcile test that pushes to a bare remote and
  asserts the ref arrives; push integration tests; `tfstate` and `normalize`
  table-driven suites; metrics tests; golden-file tests over the bundled
  example's report and patch; and `go test -fuzz` targets proving the Terraform
  and Ansible parsers never panic on malformed input.
- **CI** — coverage total printed in the job summary and uploaded to Codecov; a
  `demo.yml` workflow builds the WASM bundle and publishes it to GitHub Pages.

### Changed

- The differ now compares normalized attribute values, and reports the canonical
  forms in its output.
- The libvirt provider canonicalizes domain memory to whole MiB so it compares
  cleanly against the Terraform libvirt provider's declared `memory`.
- README overhauled: badge row, feature list, architecture blurb, live-demo link,
  and `tfstate` / metrics / normalization documentation.

### Fixed

- Eliminated a class of false-positive drift caused by type-only value
  differences between the declared and observed sides.
- Removed the dead-code `gitops.Push` path by wiring it into the reconcile flow
  and covering it end-to-end.
- Made the scheduler test deterministic (was timing-flaky under load).

## [0.1.0] - 2026-06

Initial release.

### Added

- Terraform HCL parsing (HashiCorp `hcl/v2`) and Ansible playbook parsing.
- Provider-agnostic drift engine with added/removed/modified classification.
- `local` (JSON snapshot) and `libvirt` (virsh) live-state providers.
- GitHub PR / GitLab MR openers with graceful dry-run fallback.
- go-git branch/commit of drift reports; `robfig/cron` scheduling with overlap
  protection and graceful shutdown.
- `check` / `once` / `run` / `version` subcommands.
- GitHub Actions + GitLab CI, multi-stage Dockerfile, table-driven tests.

[0.2.0]: https://github.com/xj16/driftwatch/releases/tag/v0.2.0
[0.1.0]: https://github.com/xj16/driftwatch/releases/tag/v0.1.0
