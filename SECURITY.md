# Security policy

gcrun runs locally with the credentials of the `gcloud` login on the machine, and
its canary and rollback commands move production traffic. Security reports are
taken seriously.

## Reporting

Report vulnerabilities only through GitHub private vulnerability reporting
(Security Advisories). On this repository, open the Security tab and choose
**Report a vulnerability**. Do not open a public issue for a security report.

Include the version (`gcrun --version`), platform, reproduction steps and impact.
You will get an acknowledgement, and a fix or a mitigation plan before any public
write-up.

## What the design promises

- **No credentials are stored.** Authentication is entirely `gcloud`'s. gcrun
  never reads or copies `~/.config/gcloud`.
- **Nothing listens.** The open-source binary opens no socket; the Chrome
  side-panel bridge is a separate product.
- **Writes are explicit.** Traffic changes require a confirmation dialog that
  shows the exact `gcloud` command. Nothing changes traffic on its own.
- **No telemetry.** The binary makes no outbound call except the `gcloud`
  commands you asked for and the webhooks you configured.

## In scope

- A path that changes traffic without the confirmation step
- Command injection through service names, regions or revision names passed to `gcloud`
- Leaking local file contents or credentials into logs, errors or the UI
- Secrets written to the config directory or to a report

## Out of scope

- The security of a Google Cloud project itself, IAM mistakes, or `gcloud`'s own behaviour
- The closed-source Chrome extension (report those to the maintainer directly)
- Reports that require a modified binary or a rooted device
