# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- `scripts/install.bat` and `scripts/install.sh`, which build and install to a stable location
  separate from the repository. Registering the binary you are rebuilding deadlocks development
  on Windows: a running MCP server holds an open handle on its own executable, so `go install`
  fails as soon as any editor has the server loaded. Both scripts rename the old binary aside
  instead of overwriting it, so an update succeeds while a client is still running the previous
  version.

## [1.0.0] - 2026-07-26

First release. An MCP server for Codemagic CI/CD, designed around token economy and secret
privacy.

### Added

- **Nine tools**: `status`, `list_apps`, `get_app`, `list_builds`, `get_build`, `get_build_log`,
  `list_artifacts`, `start_build`, `cancel_build`.
- **Redaction as MCP middleware**, applied to every string the server returns. Covers PEM blocks,
  JWTs, long base64 blobs, sensitive `key=value` pairs, credentials in URLs, signed download
  URLs, and the literal API token. There is deliberately no way to disable it.
- **Egress allowlist enforced in the HTTP transport**: `api.codemagic.io` and `codemagic.io`
  only, HTTPS only, redirects off the allowlist refused. Not configurable.
- **Error-focused build log diagnosis**: `get_build_log` returns the failed step's error lines
  plus its last 120 lines, with the actionable error lifted into a `firstError` header. Measured
  at 5.3x smaller than the raw log by default and 21.9x smaller with `tailLines: 40`.
- **Build triggering is opt-in**, gated on `CODEMAGIC_MCP_ALLOW_BUILDS=true`. The tools stay
  registered when the gate is closed so an agent learns the rule instead of working around it.
- **Environment variable values are never read.** `get_app` returns variable group names only,
  and the endpoints that return values are never called.
- **Error classification** in a `transient` / `degraded` / `fatal` three-line format, with bounded
  retry and jitter for bodyless GETs. `start_build` and `cancel_build` are never retried.
- **`register` subcommand** that writes an MCP config entry referencing `${CODEMAGIC_API_TOKEN}`
  rather than its value, so the generated file is safe to commit.
- [`docs/TOKEN-BUDGET.md`](docs/TOKEN-BUDGET.md) with measured, reproducible per-tool costs, and
  a test that fails the build when a tool outgrows its ceiling.
- [`docs/AI-INSTALL.md`](docs/AI-INSTALL.md), a deterministic install recipe written for an AI
  agent to follow.
- [`SECURITY.md`](SECURITY.md) with the threat model and an honest account of what redaction does
  not catch.

### Validated against the live API

Verified read-only against a real Codemagic account on 2026-07-26, which corrected three things
no fixture had shown:

- Artifact download URLs are pre-signed with the signature in the URL **path**, not the query
  string. Stripping the query did nothing. `list_artifacts` no longer returns a URL at all, and
  redaction gained a URL-safe base64 rule as a backstop.
- Build logs arrive as **HTML** — coloured lines wrapped in `<span>` with the content
  HTML-escaped. Markup is now stripped and entities decoded, which on a coloured line is roughly
  half the bytes.
- The 300 character line cap was truncating the very error it exists to surface. Lines matching
  the failure heuristics now get 700 characters, because Apple's validation errors put the fix at
  the end of a long sentence.

### Notes

- Codemagic runs two APIs on two hosts and this server needs both: only the legacy API on
  `api.codemagic.io` can read build logs or start a build, and only the v3 API on `codemagic.io`
  has typed build detail and variable groups.
- `GET /builds` and `GET /builds/:id/step/:stepId` are undocumented Codemagic endpoints. They are
  the only way to list builds and read a log, and responses are decoded defensively.
- For `codemagic.yaml` applications the Codemagic API reports no workflows until a build has run.
  `get_app` says so and names the yaml workflow key as what to pass to `start_build`.
