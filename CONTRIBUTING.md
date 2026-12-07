# Contributing to gcrun

Thanks for looking. gcrun is a small tool with a strict rule: **it runs with
someone's production `gcloud` credentials, so it must stay boring and explicit.**

## Getting set up

```sh
git clone https://github.com/zitrocy/gcrun.git
cd gcrun
go build -o gcrun .
go test ./...
```

Go 1.26.11+ is enough. No service account, no test project: the test suite stubs
`gcloud` and never reaches Google.

## What a good change looks like

- **Tests come with the code.** `go test ./...` must pass. A behaviour change
  without a test is usually sent back.
- **Writes stay guarded.** Anything that moves traffic (`rollback`, `canary`
  steps, traffic splits) needs a confirmation showing the exact `gcloud`
  command. Do not add a path that skips it.
- **No new dependencies without a reason.** The TUI uses Bubble Tea, Bubbles and
  Lip Gloss and that is the whole list.
- **No telemetry.** gcrun never phones home.
- **Comments explain why.** The code already reads in Korean and English; either
  is fine, but keep new comments to the language of the file.

## Pull requests

1. One topic per PR, with a short "what changes and why".
2. If it touches credentials or a destructive write, say so in the description —
   those get a slower review.
3. Run `gofmt -w` on the files you changed.

## Reporting a bug

Open an issue with the version (`gcrun --version`), the OS, the command you ran,
and what you expected. Redact project ids, service URLs and anything from
`~/.config/gcrun/` before pasting.
