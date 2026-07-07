# Driftwatch

**Catch the config change nobody told you about — before it becomes an incident.**

Driftwatch is a small Go service that continuously diffs your *committed*
infrastructure-as-code (Terraform HCL + Ansible playbooks) against the *live*
state of your infrastructure. When they disagree, it records the drift in Git and
opens a **GitHub Pull Request or GitLab Merge Request** carrying a real unified
diff — turning "someone changed prod by hand at 3am" into a review you approve or
revert.

<p>
  <a href="https://github.com/xj16/driftwatch/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/xj16/driftwatch/actions/workflows/ci.yml/badge.svg" /></a>
  <a href="https://codecov.io/gh/xj16/driftwatch"><img alt="coverage" src="https://codecov.io/gh/xj16/driftwatch/branch/main/graph/badge.svg" /></a>
  <a href="https://xj16.github.io/driftwatch/"><img alt="live demo" src="https://img.shields.io/badge/demo-playground-4fd1c5" /></a>
  <img alt="Go" src="https://img.shields.io/badge/Go-1.22-00ADD8?logo=go&logoColor=white" />
  <a href="LICENSE"><img alt="license" src="https://img.shields.io/badge/license-MIT-green" /></a>
</p>

> **▶ Try it in your browser — no install:** the
> [**Driftwatch playground**](https://xj16.github.io/driftwatch/) runs the *real*
> Go drift engine compiled to WebAssembly. Edit Terraform, Ansible and live-state
> JSON and watch the drift report recompute live, entirely client-side.

```text
   Git (source of truth)                Live infrastructure
   ┌────────────────────┐               ┌────────────────────┐
   │ *.tf  (Terraform)  │               │ tfstate / libvirt /│
   │ *.yml (Ansible)    │               │ local state file   │
   └─────────┬──────────┘               └─────────┬──────────┘
             │ parse                              │ read (provider)
             ▼                                    ▼
        declared resources  ─► normalize ─► DIFF ◄─  observed resources
                                             │
                                     drift detected?
                                             │ yes
                        ┌────────────────────┴─────────────────────┐
                        ▼                                           ▼
             go-git: branch + commit + push            open GitHub PR / GitLab MR
                the unified drift diff                    with the diff in the body
```

---

## Why

Terraform `plan` and Ansible `--check` tell you about drift *if you remember to
run them*, from a machine that has provider credentials, at the moment you happen
to look. Drift that appears at 3am — a hand-edited security group, a resized VM, a
stopped service — sits undetected until it causes an incident.

Driftwatch runs **continuously on a cron schedule** as a service. When reality
diverges from what's committed, it doesn't just log a warning that scrolls away —
it **opens a merge request** so the drift lands in your normal review queue with a
human-readable diff. You either accept reality into Git or revert it.

## Features

- **Real Terraform-state drift** — the `tfstate` provider ingests a `.tfstate`
  file or `terraform show -json` and diffs committed HCL against the reality
  Terraform recorded, across nested modules and `count`/`for_each` instances.
- **False-positive-free comparison** — a normalization layer folds type- and
  format-only differences (`2` == `2.0` == `"2"`, `true` == `yes`, libvirt KiB
  vs Terraform MiB) so only *real* drift is reported.
- **True unified diffs** — drift renders as a syntactically valid Git-style
  unified diff that highlights in a PR/MR body, plus a compact `+/-/~` summary.
- **End-to-end GitOps** — go-git creates the drift branch, commits the report,
  and **pushes it to the remote** before opening the PR/MR, so the request
  references a branch the server can see. Persistent drift is **deduplicated**
  onto a stable `driftwatch/<fingerprint>` branch instead of a new PR per tick.
- **Pluggable live-state providers** — `tfstate`, `libvirt` (real VM state via
  `virsh`, with graceful fallback), and `local` (a JSON snapshot, so the whole
  thing runs **offline with zero credentials**).
- **GitHub & GitLab** — opens a PR or MR through the platform REST API; no token
  configured degrades gracefully to a **dry run**.
- **Operational surface** — `driftwatch run` serves Prometheus `/metrics` and a
  `/healthz` probe, so the long-running detector is observable.
- **Interactive WASM playground** + a composite **GitHub Action** so any repo can
  add a drift gate in a few lines.
- **Cron scheduling** with overlap protection and graceful SIGINT/SIGTERM
  shutdown, ships CI for GitHub **and** GitLab, and a static non-root Docker
  image.

## Architecture

```text
cmd/
  driftwatch/          CLI entrypoint (check / once / run / version)
  driftwatch-wasm/     GOOS=js GOARCH=wasm entrypoint for the browser playground
internal/
  config/              YAML config loading, validation, env-based tokens
  drift/               core model + differ + unified-diff/patch renderers + fingerprint
  normalize/           attribute canonicalization (numbers, bools, memory units)
  parse/               Terraform (HCL) and Ansible (YAML) parsers
  provider/            live-state providers: tfstate, libvirt (virsh), local (JSON)
  vcs/                 GitHub / GitLab MR openers + dry run
  gitops/              go-git branch/commit/push of drift reports
  metrics/             Prometheus /metrics + /healthz for `run`
  scheduler/           robfig/cron scheduling with overlap protection
  reconcile/           orchestration of the full cycle
web/                   the WASM playground (index.html + driftwatch.wasm)
examples/              sample Terraform, Ansible, a .tfstate, and a drifting state file
```

Every layer speaks one provider-agnostic `drift.Resource` (address, type, name,
stringified attributes). Both the declared side (parsed IaC) and the observed
side (a provider) are expressed as `Resource`s, so the differ compares them
uniformly and new providers are a single interface method away.

## Quickstart

Requires **Go 1.22+** (or just Docker).

```bash
git clone https://github.com/xj16/driftwatch.git
cd driftwatch
go build -o driftwatch ./cmd/driftwatch

# The bundled example intentionally drifts, so this prints a diff and exits 1:
./driftwatch check
```

Expected output (exit code 1 — drift found):

```diff
+ resource "ansible_package.redis" (present live, undeclared in Git)
~ resource "ansible_service.nginx"
    - state = "started"
    + state = "stopped"
+ resource "libvirt_domain.cache" (present live, undeclared in Git)
~ resource "libvirt_domain.web"
    - vcpu = "2"
    + vcpu = "4"
- resource "libvirt_network.app_net" (declared in Git, missing live)
```

`check` never opens a merge request, which makes it a safe **CI gate**: fail the
pipeline whenever live infrastructure drifts from `main`.

With Docker (no Go toolchain needed):

```bash
docker build -t driftwatch .
docker run --rm driftwatch check
```

## Usage

Driftwatch is driven by a YAML config (default `driftwatch.yaml`) with four
subcommands:

```bash
driftwatch check   [-config path]   # run once, print report, exit 1 on drift (CI gate)
driftwatch once    [-config path]   # run once and open a PR/MR on drift
driftwatch run     [-config path]   # run continuously on the cron schedule (+ /metrics, /healthz)
driftwatch version                  # print version
```

### As a GitHub Action

Add a drift gate to any repo:

```yaml
- uses: xj16/driftwatch@main
  with:
    config: driftwatch.yaml
```

## Configuration

```yaml
# driftwatch.yaml
terraform_dir: examples/terraform   # committed Terraform (source of truth)
ansible_dir:   examples/ansible     # committed Ansible playbooks

provider:   local                   # "local" | "libvirt" | "tfstate"
state_file: examples/state.json     # snapshot / .tfstate depending on provider

schedule:     "@every 15m"          # cron spec or @hourly/@daily/@every descriptors
metrics_addr: ":9090"               # /metrics + /healthz for `run` ("" disables)
repo_dir:     .                     # working tree the drift branch is created in
remote:       origin                # git remote to push the drift branch to ("" = no push)
base_branch:  main                  # branch the PR/MR targets

vcs:
  platform:  ""                     # "github" | "gitlab" | "" (dry run)
  owner:     xj16                   # GitHub owner
  repo:      driftwatch             # GitHub repo
  project:   ""                     # GitLab "namespace/project"
  token_env: DRIFTWATCH_TOKEN       # env var holding the API token (never in this file)
```

### Diffing against real Terraform state (`tfstate` provider)

Point Driftwatch at a state file — either a raw `.tfstate` or the output of
`terraform show -json` — to compare committed HCL against Terraform's own record
of reality:

```yaml
provider:   tfstate
state_file: terraform.tfstate       # or: terraform show -json > show.json
# Optional: only compare the attributes you manage (Terraform state carries
# many computed attributes like ids/timestamps that aren't in your HCL).
tfstate_attributes: [name, vcpu, memory, running]
```

### Using the libvirt provider

Set `provider: libvirt` to read live VM state from a local libvirt daemon
(`virsh` on `PATH`). Each domain becomes a `libvirt_domain.<name>` resource with
`vcpu`, `memory` (canonicalized to MiB), and `running`. If `virsh` isn't
installed, Driftwatch falls back to the `state_file` snapshot.

### Wiring it to GitHub / GitLab

```yaml
vcs: { platform: github, owner: your-org, repo: your-infra, token_env: DRIFTWATCH_TOKEN }
```

```bash
export DRIFTWATCH_TOKEN=ghp_xxx      # PAT with `repo` scope
driftwatch once
```

For GitLab, set `platform: gitlab` and `project: your-group/your-infra`, and use a
project access token with `api` scope.

## Observability

`driftwatch run` exposes:

- `GET /healthz` — liveness probe, returns `ok`.
- `GET /metrics` — Prometheus text format:
  `driftwatch_last_run_timestamp_seconds`, `driftwatch_drift_resources`,
  `driftwatch_reconcile_runs_total`, `driftwatch_reconcile_errors_total`,
  `driftwatch_merge_requests_opened_total`, `driftwatch_drift_detected`,
  `driftwatch_uptime_seconds`.

## Development

```bash
go test ./...                                   # table-driven suite
go test -race ./...                             # with the race detector (as CI does)
go test ./internal/reconcile -run TestGolden -update   # regenerate golden files
go test -run=xxx -fuzz=FuzzTerraform ./internal/parse  # fuzz the parsers
go vet ./... && gofmt -l .                      # should print nothing

# Rebuild the WASM playground:
GOOS=js GOARCH=wasm go build -o web/driftwatch.wasm ./cmd/driftwatch-wasm
cp "$(go env GOROOT)/misc/wasm/wasm_exec.js" web/wasm_exec.js
python -m http.server -d web 8080               # then open http://localhost:8080
```

## Tech stack

Go 1.22 · [hashicorp/hcl](https://github.com/hashicorp/hcl) ·
[go-git](https://github.com/go-git/go-git) ·
[sergi/go-diff](https://github.com/sergi/go-diff) ·
[robfig/cron](https://github.com/robfig/cron) ·
[go-cty](https://github.com/zclconf/go-cty) · gopkg.in/yaml.v3 · WebAssembly ·
Terraform · Ansible · libvirt/virsh · Docker · GitHub Actions · GitLab CI.

## License

MIT © 2026 xj16. See [LICENSE](LICENSE).
