# Driftwatch

**Infrastructure drift detector for Terraform & Ansible.**

Driftwatch is a small Go service that periodically diffs your *committed*
infrastructure-as-code (Terraform HCL + Ansible playbooks) against the *live*
state of your infrastructure, and — when they disagree — records the drift in
Git and opens a **GitHub Pull Request or GitLab Merge Request** carrying the
diff. It turns "someone changed prod by hand and nobody noticed" into a review
you can approve or reject.

```text
   Git (source of truth)                Live infrastructure
   ┌────────────────────┐               ┌────────────────────┐
   │ *.tf  (Terraform)  │               │ libvirt / cloud /  │
   │ *.yml (Ansible)    │               │ local state file   │
   └─────────┬──────────┘               └─────────┬──────────┘
             │ parse                              │ read (provider)
             ▼                                    ▼
        declared resources  ───► DIFF ◄───  observed resources
                                  │
                          drift detected?
                                  │ yes
                     ┌────────────┴─────────────┐
                     ▼                           ▼
            go-git: branch + commit      open GitHub PR / GitLab MR
             the unified drift diff        with the diff in the body
```

---

## Why

Terraform `plan` and Ansible `--check` tell you drift *if you remember to run
them*, from a machine that has provider credentials, at the moment you happen to
look. Drift that appears at 3am — a hand-edited security group, a resized VM, a
stopped service — sits undetected until it causes an incident.

Driftwatch runs **continuously on a cron schedule** as a service. When reality
diverges from what's committed, it doesn't just log a warning that scrolls away
— it **opens a merge request** so the drift lands in your normal review queue
with a human-readable diff. You either accept reality into Git or revert it.

## Features

- **Terraform HCL parsing** via HashiCorp's official `hcl/v2` — resources,
  scalar/list/map/object attributes, and unresolved expressions (e.g.
  `var.foo`) captured as raw source instead of failing.
- **Ansible playbook parsing** for the common modules (`service`, `package`,
  `file`, `user`, and their `ansible.builtin.*` fully-qualified forms), in both
  shorthand (`package: curl`) and full-mapping form.
- **Provider-agnostic drift engine** — declared vs. observed resources are
  compared by address; output classifies each as *added*, *removed*, *modified*
  (with per-attribute detail), and renders a deterministic unified diff.
- **Pluggable live-state providers**:
  - `local` — a JSON snapshot on disk, so the whole thing runs **offline with
    zero credentials** (great for demos, tests, and CI).
  - `libvirt` — reads real VM state from a local libvirt daemon via `virsh`,
    with automatic fallback to the local snapshot when `virsh` is absent.
- **GitHub & GitLab support** — opens a PR or MR through the platform REST API.
  No token configured? Driftwatch degrades gracefully to a **dry run**.
- **go-git integration** — creates the drift branch, writes the report, and
  commits it with a pure-Go Git implementation (no `git` binary required).
- **Cron scheduling** via `robfig/cron` with overlap protection and graceful
  shutdown on SIGINT/SIGTERM.
- **Ships CI for both platforms** — GitHub Actions and GitLab CI — plus a
  multi-stage **Dockerfile** producing a static, non-root image.
- **Table-driven tests** across every package, run with `-race` in CI.

## How it works

1. **Parse** every `*.tf` in `terraform_dir` and every `*.yml`/`*.yaml` in
   `ansible_dir` into a normalized `Resource` (address, type, name, stringified
   attributes).
2. **Read** live state from the configured provider into the same `Resource`
   shape.
3. **Diff** the two sets by address. Attribute values are stringified on both
   sides so HCL numbers, YAML booleans, and provider strings compare cleanly.
4. If there's drift and you ran `once`/`run`, **record** it: go-git creates a
   `driftwatch/<timestamp>` branch, writes the unified diff to
   `driftwatch-report.diff`, and commits it.
5. **Open** a GitHub PR / GitLab MR whose body is the fenced diff.

## Install / Build

Requires **Go 1.22+**.

```bash
git clone https://github.com/xj16/driftwatch.git
cd driftwatch
go build -o driftwatch ./cmd/driftwatch
```

Or with Docker (no Go toolchain needed):

```bash
docker build -t driftwatch .
docker run --rm driftwatch check      # one-shot drift check
```

## Usage

Driftwatch is driven by a YAML config (default `driftwatch.yaml`) and has four
subcommands:

```bash
driftwatch check   [-config path]   # run once, print report, exit 1 on drift (CI gate)
driftwatch once    [-config path]   # run once and open a PR/MR on drift
driftwatch run     [-config path]   # run continuously on the cron schedule
driftwatch version                  # print version
```

### Try it offline (no credentials, no cloud)

The repo ships an example where the committed IaC and the "live" state file
**intentionally disagree**, so you can see a real diff immediately:

```bash
go build -o driftwatch ./cmd/driftwatch
./driftwatch check
```

Expected output (exit code 1 — drift found):

```diff
+ resource "libvirt_domain.cache" (present live, undeclared in Git)
+ resource "ansible_package.redis" (present live, undeclared in Git)
- resource "libvirt_network.app_net" (declared in Git, missing live)
~ resource "ansible_service.nginx"
    - state = "started"
    + state = "stopped"
~ resource "libvirt_domain.web"
    - vcpu = "2"
    + vcpu = "4"
```

`check` never opens a merge request, which makes it a safe **CI gate**: fail the
pipeline whenever live infrastructure drifts from `main`.

## Configuration

```yaml
# driftwatch.yaml
terraform_dir: examples/terraform   # committed Terraform (source of truth)
ansible_dir:   examples/ansible     # committed Ansible playbooks

provider:   local                   # "local" (JSON snapshot) or "libvirt"
state_file: examples/state.json     # live-state snapshot for the local provider

schedule:    "@every 15m"           # cron spec or @hourly/@daily/@every descriptors
repo_dir:    .                      # working tree the drift branch is created in
base_branch: main                   # branch the PR/MR targets

vcs:
  platform:  ""                     # "github" | "gitlab" | "" (dry run)
  owner:     xj16                   # GitHub owner
  repo:      driftwatch             # GitHub repo
  project:   ""                     # GitLab "namespace/project"
  token_env: DRIFTWATCH_TOKEN       # env var holding the API token (never in this file)
```

### Wiring it to GitHub

```yaml
vcs:
  platform:  github
  owner:     your-org
  repo:      your-infra
  token_env: DRIFTWATCH_TOKEN
```

```bash
export DRIFTWATCH_TOKEN=ghp_xxx      # PAT with `repo` scope
driftwatch once
```

### Wiring it to GitLab

```yaml
vcs:
  platform:  gitlab
  project:   your-group/your-infra
  token_env: DRIFTWATCH_TOKEN
```

```bash
export DRIFTWATCH_TOKEN=glpat_xxx    # project access token with `api` scope
driftwatch once
```

### Using the libvirt provider

Set `provider: libvirt` to read live VM state from a local libvirt daemon
(`virsh` must be on `PATH`). Each domain becomes a
`libvirt_domain.<name>` resource with `vcpu`, `memory`, and `running`
attributes. If `virsh` isn't installed, Driftwatch falls back to the
`state_file` snapshot so a run never hard-fails on a missing dependency.

## Live-state snapshot format (local provider)

`state_file` is JSON shaped like the internal resource model — trivial to
generate from a real inventory or edit by hand:

```json
{
  "resources": [
    {
      "address": "libvirt_domain.web",
      "type": "libvirt_domain",
      "name": "web",
      "attributes": { "vcpu": "4", "memory": "2048", "running": "true" }
    }
  ]
}
```

## Project layout

```text
cmd/driftwatch/        CLI entrypoint (check / once / run / version)
internal/
  config/              YAML config loading, validation, env-based tokens
  drift/               core model + differ + unified-diff renderer
  parse/               Terraform (HCL) and Ansible (YAML) parsers
  provider/            live-state providers: local (JSON), libvirt (virsh)
  vcs/                 GitHub / GitLab MR openers + dry run
  gitops/              go-git branch/commit of drift reports
  scheduler/           robfig/cron scheduling with overlap protection
  reconcile/           orchestration of the full cycle
examples/              sample Terraform, Ansible, and a drifting state file
```

## Development

```bash
go test ./...              # run the table-driven test suite
go test -race ./...        # with the race detector (as CI does)
go vet ./...
gofmt -l .                 # should print nothing
```

## Tech stack

Go 1.22 · [hashicorp/hcl](https://github.com/hashicorp/hcl) ·
[go-git](https://github.com/go-git/go-git) ·
[robfig/cron](https://github.com/robfig/cron) ·
[go-cty](https://github.com/zclconf/go-cty) · gopkg.in/yaml.v3 ·
Terraform · Ansible · libvirt/virsh · Docker · GitHub Actions · GitLab CI.

## License

MIT © 2026 xj16. See [LICENSE](LICENSE).
