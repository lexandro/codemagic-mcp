# codemagic-mcp

[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)
[![MCP Compatible](https://img.shields.io/badge/MCP-compatible-blue)](https://modelcontextprotocol.io)

An MCP (Model Context Protocol) server that lets an AI agent drive
[Codemagic](https://codemagic.io) CI/CD — start builds, poll status, and diagnose failures from
build logs — designed around two hard constraints: **token economy** and **secret privacy**.

> **Privacy in one paragraph.** The Codemagic API token is read **only** from the
> `CODEMAGIC_API_TOKEN` environment variable — it is never a tool parameter, never written to
> disk, and never echoed in output or errors. The **values** of your Codemagic environment
> variables are never exposed; only group and variable **names** are. **Every string the server
> returns passes through a redaction pass** that strips PEM blocks, long base64 blobs, JWTs,
> `key=value` secrets, credentials in URLs, and signed download URLs. Builds **cannot be
> triggered** unless you explicitly set `CODEMAGIC_MCP_ALLOW_BUILDS=true`. There is no telemetry,
> no cache, and no filesystem write.

## Status

Under active development — see [PLAN.md](PLAN.md). Not yet released.

## Why this exists

Mobile release engineering is a slow feedback loop: trigger a build, wait, read a long log, fix,
repeat. An AI agent can drive that loop — but only if it can start builds, poll status, and read
failures without burning its context window on megabytes of log, and without piping your signing
keys into a chat transcript.

## Tools

| Tool | Purpose |
|---|---|
| `status` | Server and API health: token present, API reachable, whether builds are enabled |
| `list_apps` | Enumerate accessible applications |
| `get_app` | One app's workflows, branches, and environment variable group **names** |
| `list_builds` | Recent builds, filterable by app, workflow, branch, status |
| `get_build` | One build's status — the polling tool, deliberately tiny |
| `get_build_log` | Diagnose a failure; error-focused by default, never the whole log |
| `start_build` | Trigger a build (requires `CODEMAGIC_MCP_ALLOW_BUILDS=true`) |
| `cancel_build` | Stop a build (same gate) |
| `list_artifacts` | What a build produced — names, sizes, types. Never fetches artifact content |

## Documentation

- [SECURITY.md](SECURITY.md) — threat model, guarantees and their honest limits
- [docs/TOKEN-BUDGET.md](docs/TOKEN-BUDGET.md) — measured response size per tool
- [docs/AI-INSTALL.md](docs/AI-INSTALL.md) — machine-readable install recipe: point your AI agent
  at this file instead of installing by hand

## License

MIT — see [LICENSE](LICENSE).
