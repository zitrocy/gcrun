![gcrun — Cloud Run, from your terminal](assets/readme-header.png)

# gcrun — a Cloud Run TUI for your terminal

A fast terminal UI for Google Cloud Run: drill into services, tail logs live,
inspect revisions/traffic/env, view raw YAML, move traffic between revisions, and
run a guarded canary — all without leaving the terminal. Authentication reuses
your existing `gcloud` login.

[한국어 README](README.ko.md)

Three things tools like `gcon` get wrong, fixed:

- **Esc never quits.** Esc always goes back one level; quitting is `q` or `Ctrl+C` at the top.
- **`?` is a real help screen.** Every key on the current screen, grouped.
- **A dedicated log viewer.** Live tail, severity filter, search highlight, wrap/timestamp toggles.

![gcrun tour](assets/shots/gcrun-tour.gif)

**MIT-licensed, no license key, no paid tier, no telemetry.** The TUI and every
CLI command (`canary`, `watch`, `advisor`) are in this repository and free.

The Chrome side panel — a companion that sits next to the GCP console and drives
a local bridge — is a **separate add-on** (`gcrun Pro`). It is not part of this
repository; see [Chrome side panel (Pro)](#chrome-side-panel-pro).

## Requirements

- Go 1.26.11+ (only to build from source)
- Google Cloud CLI (`gcloud`), logged in with a principal that can read Cloud Run
- (optional) bastion access: `roles/iap.tunnelResourceAccessor`, OS Login, IAP firewall (`35.235.240.0/20:22`)

## Install

Prebuilt binaries (macOS/Linux, arm64/amd64) with `checksums.txt`:

```sh
# macOS Apple Silicon
curl -L -o gcrun https://github.com/zitrocy/gcrun/releases/latest/download/gcrun-darwin-arm64 && chmod +x gcrun
sudo mv gcrun /usr/local/bin/

# Linux x86_64
curl -L -o gcrun https://github.com/zitrocy/gcrun/releases/latest/download/gcrun-linux-amd64 && chmod +x gcrun
sudo mv gcrun /usr/local/bin/
```

### Homebrew

```sh
brew install zitrocy/tap/gcrun
```

macOS and Linux, Apple Silicon/arm64 and Intel/amd64 — the tap installs the
native release binary, nothing is built locally. Each release publishes
`Formula/gcrun.rb` to the [`zitrocy/homebrew-tap`](https://github.com/zitrocy/homebrew-tap)
tap, so `brew update && brew upgrade gcrun` picks up new versions. Tapping first
works too: `brew tap zitrocy/tap && brew install gcrun`.

From source:

```sh
git clone https://github.com/zitrocy/gcrun.git && cd gcrun
go build -o gcrun .        # or: go install github.com/zitrocy/gcrun@latest
```

> macOS (Apple Silicon): build straight to the destination (`go build -o <path>`).
> Copying a binary with `cp` strips the ad-hoc signature and the kernel kills it (exit 137).

## Run

```sh
gcrun                 # uses the active gcloud project
gcrun -p my-project   # explicit project
gcrun --version
```

## CLI

| Command | What it does |
|---------|--------------|
| `gcrun` | Services, revisions, logs and metrics in a TUI |
| `gcrun canary -s api` | Traffic 10% → 30% → 100%, checking 5xx/p95 at each step, auto-rolling back to the last stable revision on a breach |
| `gcrun watch -s api` | Watches 5xx, instance spikes and Ready drops; alerts to Slack/Discord/any JSON webhook (cooldown-deduplicated) |
| `gcrun advisor -s api --export md` | Writes the advisor diagnosis as Markdown/JSON (`--all` for every service) |

```sh
gcrun canary -s api --dry-run                       # plan only
gcrun canary -s api --steps 5,25,100 --interval 90s --max-error-rate 2
gcrun watch -s api --slack-url https://hooks.slack.com/...
gcrun watch -s api --once --json --fail-on-alert    # cron-friendly
gcrun advisor -s api --export md -o report.md
```

## Keys

| Screen | Keys | Action |
|--------|------|--------|
| Global | `?` `q` `Esc` `r` | Help / quit / back / refresh |
| List | `Enter` `L` `y` `o` `/` | Detail / logs / YAML / browser / filter |
| Detail | `v` `L` `y` `t` | Revisions / logs / YAML / traffic → latest |
| Revisions | `R` | Roll traffic to the selected revision (confirmed) |
| Logs | `f` `s` `/` `w` `T` `c` | Tail / severity / search / wrap / time / clear |
| Shell | `b` `p` `S` | Bastion (IAP SSH) / proxy / context shell |
| VPC | `Enter` `a` | IAP SSH into the selected instance / terminal topology animation |

## Chrome side panel (Pro)

A separate, closed-source product: an MV3 side panel that sits next to the Cloud
Run console and drives a local bridge (`gcrun serve`) on `127.0.0.1`.

| Feature |
|---------|
| Bridge status and the project/region/service detected from the console URL |
| Current revision, traffic split, Ready state, image summary |
| Copy-ready CLI commands for the service on screen |
| One-click canary (steps, thresholds, dry-run, live step log) |
| One-click rollback (pick a revision → 100% traffic) |
| Live 5xx / p95 / instance watch panel |
| Multi-project, multi-region Fleet check |
| Advisor / Fleet report export (md, json) |

- Chrome Web Store: <https://chromewebstore.google.com/detail/mobcbebnjeigolmbdalkbbipdibpilpo>
- Product page and Pro builds: <https://zitrocy.github.io/gcrun-releases/>

It collects nothing: every request goes to `127.0.0.1`, and GCP credentials stay
in the `gcloud` login the CLI already uses.

## Layout

```
main.go                  version, subcommand dispatch, TUI bootstrap
internal/cli/            canary, watch, advisor
internal/canary/         traffic steps, thresholds, auto rollback
internal/watch/          rule evaluation, cooldown, Slack/Discord/webhook alerts
internal/advisor/        diagnosis + Markdown/JSON reports (shared with the TUI)
internal/gcloud/         gcloud wrapper + Knative JSON parsing (net, lb, monitoring, jobs, write, health)
internal/ui/             Bubble Tea model, one file per screen
```

Writes (rollback, traffic, canary steps) always go through a confirmation dialog
that shows the exact `gcloud` command.

## Tests

```sh
go test ./...                      # 7 packages, no network, no test project
```

The suite stubs `gcloud`, so it never reaches Google.

## Configuration

`gcrun` remembers the last project, region, impersonation account and monitoring
window in the OS config directory (`$XDG_CONFIG_HOME` or macOS
`~/Library/Application Support`). It never stores credentials — `gcloud` owns
authentication.

| Variable | Purpose |
|----------|---------|
| `GCRUN_SLACK_WEBHOOK` / `GCRUN_DISCORD_WEBHOOK` / `GCRUN_WEBHOOK_URL` | default `watch` webhook |

## Contributing

Issues and pull requests are welcome — see [CONTRIBUTING.md](CONTRIBUTING.md).
For anything that touches credentials or a destructive write, read
[SECURITY.md](SECURITY.md) first.

## License

MIT — see [LICENSE](LICENSE). Bundled Go dependencies keep their own licenses
(Bubble Tea, Bubbles, Lip Gloss and friends are MIT/BSD).
