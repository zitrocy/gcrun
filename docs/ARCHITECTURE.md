# gcrun architecture

gcrun is one Go binary with no background service and no network listener: it
shells out to `gcloud`, parses what comes back, and draws it. This document
covers how the pieces fit and the rules the code follows.

---

## 1. One data layer

```
TUI (internal/ui) ──┐
CLI (internal/cli) ─┼──▶ internal/gcloud ──exec──▶ gcloud ──▶ Cloud Run
canary/watch/advisor┘
```

`internal/gcloud` is the only package that runs `gcloud` or parses its output.
The TUI, the CLI subcommands and the shared engines all call it, so a screen and
a command can never disagree about what a service looks like.

- `gcloud.go` — the client (project, region, impersonation) and the calls that
  list services, read a service, revisions, traffic and YAML.
- `monitoring.go` — Cloud Monitoring time series (requests, 5xx, latency, CPU,
  memory, instances).
- `health.go` — the per-revision health window the canary gates on.
- `net.go`, `lb.go` — VPC/load-balancer topology and connectivity probing.
- `jobs.go` — Cloud Run Jobs and executions.
- `write.go` — the mutating calls (traffic split, rollback, deploy, scale, env,
  image), each of which also renders the equivalent `gcloud` command.
- `config.go` — gcloud profiles and the active project.

Everything is parsed from `--format=json` output; no screen scrapes human
output, so a `gcloud` restyle cannot silently break the UI.

## 2. The TUI (`internal/ui`)

Bubble Tea model, one file per screen (`services`, `detail`, `revisions`, `logs`,
`monitoring`, `network`, `bastion`, `jobs`, `yaml`, `help`, `palette`, `write`),
with `app.go` holding the state machine and message routing.

- **State, not routes.** `viewServices`, `viewDetail`, `viewLogs`, … are states on
  one model; `Esc` always pops back to the previous state and never quits.
- **One loading spinner per screen.** Long calls are `tea Cmd`s so the UI keeps
  redrawing while `gcloud` runs.
- **Writes are dialogs.** `internal/ui/write.go` builds the exact command,
  shows it, and only then runs it — the dialog *is* the guard.
- **Preferences persist** (project, region, impersonation, monitor window) in the
  OS config directory via `state.go`.

## 3. The shared engines

| Package | Used by | Contract |
|---|---|---|
| `internal/canary` | `gcrun canary`, TUI | `Controller` (snapshot, set split, rollback, wait ready) + `Prober` (health) interfaces, so the step/threshold/rollback logic is unit-testable without GCP |
| `internal/watch` | `gcrun watch`, TUI | `Sampler` interface (`gcloud_sampler.go` in production), rule evaluation, per-rule cooldown, webhook senders |
| `internal/advisor` | `gcrun advisor --export`, TUI | Severity-ranked checks plus Markdown/JSON rendering |

A canary observes each step for `--interval` (60s by default), so it can run for
over ten minutes. That is why it lives as a loop with an explicit step log rather
than a single call: every step is printed as it happens, and a breach rolls the
service back to the last stable revision before exiting non-zero.

## 4. Exit codes

| Code | Meaning |
|---|---|
| 0 | success |
| 1 | runtime error (gcloud failed, service not found, …) |
| 2 | usage error (bad flag, missing service name) |

## 5. What is deliberately not here

The Chrome side panel and the local JSON bridge it drives (`gcrun serve`) are a
separate, closed-source add-on. They reuse this same core through the extension's
own build; nothing in this repository opens a listening socket.
