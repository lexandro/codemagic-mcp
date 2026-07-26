# codemagic-mcp — Implementation Plan

> **This file is the single source of truth for progress.** Checkboxes below are ticked as each
> step lands. Every phase ends with the same gate: review → refactor/dedupe/simplify → `go vet` +
> `go test ./...` green → commit → push. Releasing happens only on explicit request.

---

## Context

`C:\projects\mcp\codemagic-mcp\PROMPT.md` was written by another project's Claude Code instance,
which is blocked on this deliverable: it needs to build and ship an **iOS app on Codemagic's
macOS runners** because there is no local Apple hardware. The agent must be able to trigger a
build, poll it, and diagnose a failure from the log — without burning context on megabyte logs
and without leaking signing secrets into a chat transcript.

Two constraints outrank everything else and are inherited verbatim from `PROMPT.md`:

1. **Token economy** — never return a raw upstream response; smallest useful answer by default.
2. **Secret privacy** — the token can start builds and read logs from pipelines that sign and
   publish apps. Redaction is mandatory and unbypassable.

Secondary goal: if it works, publish it so it is useful to more than one person.

### Decisions locked with the user

| Question | Decision |
|---|---|
| Language / distribution | **Go** — matches `codeindex-mcp` / `rest-api-mcp` / `win-taskman-mcp`, single static binary, zero runtime deps, GoReleaser. Deviates from `PROMPT.md` (which asked for TypeScript + `npx`). |
| Repo | **Private GitLab now** (`gitlab.com/lexandro2000/codemagic-mcp`), public GitHub mirror + release **later, on explicit request only**. CI written so it runs on both. |
| Codemagic API | **Hybrid v1 + v3** — two allowed hosts, documented honestly. |
| Tool surface | **8 tools from `PROMPT.md` + `status`** (required by `mcp-requirements.md` §11 for servers with external connections). |

### Deviations from PROMPT.md — must be reported back to the requesting project

1. **Go, not TypeScript.** No `npx codemagic-mcp`; distribution is `go install` + GoReleaser
   binaries. An npm wrapper package remains possible later without touching the core.
2. **Two hosts, not one.** `PROMPT.md` says "egress restricted to `api.codemagic.io`, no other
   host, ever". The v3 API is served from `codemagic.io` (verified: `codemagic.io/api/v3/...` →
   401, `api.codemagic.io/api/v3/...` → 404). The allowlist is therefore exactly
   `{api.codemagic.io, codemagic.io}` and nothing else — enforced in code, not by convention.
3. **A 9th tool, `status`.** Small, read-only, saves a blind failing call.
4. **Text output, not JSON.** `mcp-requirements.md` §2 mandates compact `key: value` lines. Same
   information, fewer tokens than JSON. "Omit empty values" becomes "omit the line".

---

## Verified API map

Everything below was checked against the live API on 2026-07-26 — the `PROMPT.md` summary is
partly wrong and must not be trusted. Auth header for **both** APIs: `x-auth-token`.

### v1 — `https://api.codemagic.io` (partly undocumented, but the only source for logs & mutation)

| Endpoint | Used by | Notes |
|---|---|---|
| `GET /apps` | `list_apps` fallback | `{applications: [...]}` |
| `GET /apps/:id` | `get_app` | `{application: {_id, appName, branches[], workflowIds[], workflows{id:{name}}}}` |
| `GET /builds?appId=&branch=&tag=` | `list_builds` | **Undocumented**; returns `{builds: [...]}`, items keyed `_id`, `appId`, `status`, `createdAt`, `workflowId`… |
| `GET /builds/:id` | fallback for `get_build` | `{application, build:{…, buildActions:[{_id,name,status}]}}` |
| `POST /builds` | `start_build` | body `{appId, workflowId, branch|tag, environment, labels, instanceType}` → `{buildId}` |
| `POST /builds/:id/cancel` | `cancel_build` | HTTP 208 when the build already finished |
| **`GET /builds/:buildId/step/:stepId`** | **`get_build_log`** | **Returns raw `text/plain` step log. Undocumented, but it is the only log endpoint that exists.** |

### v3 — `https://codemagic.io/api/v3` (OpenAPI 3.1 at `/api/v3/schema/openapi.json`, typed & paginated)

| Endpoint | Used by | Notes |
|---|---|---|
| `GET /api/v3/user/apps?name=&page=&page_size=` | `list_apps` | Server-side name filter + pagination. Item: `{id, name, icon_url, last_build_id, archived}` |
| `GET /api/v3/user/teams` | `status` | `{id, name}` |
| `GET /api/v3/builds/:id` | `get_build`, `list_artifacts` | `{id, app_id, workflow{id,name,source}, status, index, artifacts[], created_at/started_at/finished_at, commit{hash,author_name,message,url}, branch, tag, pull_request, config{xcode_version,flutter_version,platforms[]}, app_store_connect_status}` |
| `GET /api/v3/builds/:id/actions?page_size=` | `get_build`(detail), `get_build_log` | `{id, name, type, status, started_at, finished_at, script}` |
| `GET /api/v3/apps/:app_id/variable-groups` | `get_app` | **`{id, name}` only — no values. This is exactly the "group names only" guarantee.** |

**Never call** `GET /api/v3/variable-groups/:id/variables` or v1 `GET /apps/:id/variables` —
`EnvironmentVariableSchema` carries a `value` field. Not calling them is the guarantee.

### Enums (from the v3 schema — use these, don't invent)

- `BuildStatus`: `initializing, queued, preparing, fetching, testing, building, publishing, finishing, finished, failed, canceled, timeout, skipped`
- `BuildStatusFilter` (query param): `queued, building, finished, failed, canceled, timeout, skipped`
- `BuildActionStatus`: `success, failed, skipped, canceled`
- `BuildActionType`: `script, preparing, fetching, restoring_cache, installing_sdks, post_clone, setup_code_signing, installing, pre_test, testing, post_test, pre_build, building_android, building_ios, building_web, building_macos, building_linux, building_windows, post_build, pre_publish, publishing, post_publish, finishing`

### Gotchas to document in the README

- For **`codemagic.yaml`-based apps, `GET /apps/:id` returns no workflows until a build has run.**
  For those apps `workflowId` in `start_build` is the workflow **key from `codemagic.yaml`**
  (e.g. `ios-workflow`). This is the single most likely first-run stumbling block.
- v3 artifacts carry `short_lived_download_url` — a **signed URL**. The query string must be
  stripped before output (redaction rule, already required by `PROMPT.md`).
- `GET /builds` and `GET /builds/:id/step/:stepId` are undocumented. Treat schema drift as a
  supported failure mode: shape defensively, never panic on a missing field.

---

## Architecture

Go 1.26 (module targets 1.25), `github.com/modelcontextprotocol/go-sdk v1.6.1`, stdio transport.
Module path `github.com/lexandro/codemagic-mcp` (matches the sibling servers and the eventual
public home; the git remote stays private GitLab until release).

Follows `mcp-requirements.md` §5 and the sibling `CLAUDE.md`: explicit over implicit, flat over
deep (`handler → client method`, one level), co-located types, files under 300 lines, tests
mirroring sources 1:1.

```
main.go                  flags, env read, subcommand dispatch, wiring          (~120 L)
register/register.go     register subcommand — copied from rest-api-mcp,
                         extended with an `env` block                          (~230 L)
server/server.go         MCP server New/Run + redaction middleware install     (~60 L)
redact/redact.go         the redaction pipeline (single exported entry point)  (~150 L)
redact/patterns.go       compiled regexes + fixture-driven rules               (~90 L)
codemagic/client.go      host allowlist, auth, timeouts, retry, body cap       (~200 L)
codemagic/errors.go      HTTP status → transient/degraded/fatal classification (~110 L)
codemagic/apps.go        v3 user/apps, v3 variable-groups, v1 /apps/:id        (~140 L)
codemagic/builds.go      v3 build + actions, v1 list/start/cancel              (~200 L)
codemagic/logs.go        v1 /builds/:id/step/:stepId raw log fetch             (~80 L)
tools/status.go          status                                               (~90 L)
tools/apps.go            list_apps, get_app                                   (~150 L)
tools/builds.go          list_builds, get_build                               (~180 L)
tools/artifacts.go       list_artifacts                                       (~90 L)
tools/log.go             get_build_log handler                                (~150 L)
tools/logfilter.go       step selection, error heuristics, tail, grep, budget  (~200 L)
tools/mutate.go          start_build, cancel_build + CODEMAGIC_MCP_ALLOW_BUILDS(~150 L)
tools/format.go          shared compact formatters (kv lines, sizes, durations)(~120 L)
test/scenario_test.go    BDD-style end-to-end over in-memory MCP transport
testdata/                log + API fixtures, incl. realistic secret material
```

### The two mechanisms that carry the whole trust story

**1. Redaction as unbypassable middleware.** `Server.AddReceivingMiddleware` (verified present in
SDK v1.6.1: `type Middleware func(MethodHandler) MethodHandler`, handler returns `Result`) wraps
every `tools/call`. The middleware type-switches on `*mcp.CallToolResult` and rewrites **every**
`*mcp.TextContent` through `redact.Apply`. No tool handler can opt out, and a future tool author
cannot forget it. There is deliberately no disable flag.

Redaction rules (in order): PEM blocks → base64 runs ≥120 chars → JWT-shaped triplets →
`key=value` / `"key": "value"` where the key matches
`(token|password|passwd|secret|api[-_]?key|private[-_]?key|credential|auth)` → literal
`CODEMAGIC_API_TOKEN` value anywhere → `https://user:pass@host` credentials → signed URL query
strings.

**2. Host allowlist in the transport, not in call sites.** A `http.RoundTripper` wrapper rejects
any request whose host is not `api.codemagic.io` or `codemagic.io`, and refuses to follow a
redirect that leaves the allowlist. Unit-tested by attempting a disallowed host.

### Output contract (every tool)

- Compact `key: value` lines; a field with nothing to say produces **no line**.
- `limit` param, default 10, hard max 100; on clipping append `truncated: N/M`.
- `verbosity: summary|detail`, default `summary`.
- Timestamps ISO-8601 UTC; durations as `3m12s`; sizes as `42.1MB`.
- Errors follow `mcp-requirements.md` §11 exactly, with `IsError: true`:
  ```
  Error [fatal]: invalid or expired API token
  Action: Regenerate the token in Codemagic > Account settings > API token, set CODEMAGIC_API_TOKEN, restart the server
  Details: HTTP 401 from api.codemagic.io
  ```
  Classification: 401/403/404/400 → `fatal`; 429 → `degraded` (with `Retry-After`);
  5xx / dial / DNS / EOF → `transient`. Idempotent GETs retry 3× with 1s→2s→4s ±20% jitter.
  **`start_build` is never auto-retried.** The server never `os.Exit`s on a connection failure.

---

## Phases

Every phase ends with the same gate: **code review → refactor / dedupe / simplify → tests green
(`go vet ./...`, `go test ./...`) → commit → push**. Release only on separate explicit request.

### Phase 0 — Bootstrap

- [x] 0.1 Copy this plan to `C:\projects\mcp\codemagic-mcp\PLAN.md`; track progress there from now on
- [x] 0.2 `go mod init github.com/lexandro/codemagic-mcp`; add SDK v1.6.1
- [x] 0.3 `.gitignore`, `LICENSE` (MIT), `CHANGELOG.md` (Keep a Changelog, `0.1.0` unreleased)
- [x] 0.4 `CLAUDE.md` — tech stack, build/test commands, architecture, AI-optimized principles (adapt `rest-api-mcp/CLAUDE.md`)
- [x] 0.5 `README.md` skeleton with the privacy statement near the top
- [x] 0.6 `git init`; create **private** GitLab repo via `glab`; initial commit + push

### Phase 1 — Security core (client, redaction, status, register)

The riskiest part first: if redaction or the host allowlist is wrong, nothing else matters.

- [x] 1.1 `redact/patterns.go` + `redact/redact.go` — the seven rules, single `Apply(string) string`
- [x] 1.2 `redact/redact_test.go` + `testdata/` fixtures: realistic-shaped `.p8` key, Google Play
      service-account JSON, base64 keystore, JWT, `https://user:pass@…`, signed artifact URL,
      and a Codemagic iOS build log excerpt. Includes the mandated test:
      **the raw `CODEMAGIC_API_TOKEN` value never survives any output path.**
- [x] 1.3 `codemagic/client.go` — allowlist RoundTripper, `x-auth-token`, 30s timeout, 5 MB body cap, retry with jitter
- [x] 1.4 `codemagic/errors.go` — status → class → `Error/Action/Details` three-line format
- [x] 1.5 `server/server.go` — server construction + **redaction middleware install**
- [x] 1.6 `main.go` — read `CODEMAGIC_API_TOKEN` (env only), validate presence/shape without echoing it, flags (`--timeout`, `--log-enabled`, `--log-file`), subcommand dispatch
- [x] 1.7 `register/` — copied from `rest-api-mcp`, extended to emit
      `"env": {"CODEMAGIC_API_TOKEN": "${CODEMAGIC_API_TOKEN}"}` — a **reference**, so the secret
      is never written to disk; atomic write preserved
- [x] 1.8 `tools/status.go` — token present (length only, never characters), API reachable,
      authenticated user/teams, `builds: enabled|disabled`, per-host reachability
- [x] 1.9 Tests: allowlist rejection, redirect-off-allowlist rejection, retry/backoff, error
      classification, `register` output shape, middleware cannot be bypassed
- [x] 1.10 **Gate:** review, simplify, `go vet`, `go test ./...`, commit, push

### Phase 2 — Read-only app & build tools

- [x] 2.1 `codemagic/apps.go` — v3 `user/apps` (+`name` filter), v3 `apps/:id/variable-groups`, v1 `apps/:id`
- [x] 2.2 `codemagic/builds.go` — v3 `builds/:id` + `builds/:id/actions`, v1 `GET /builds`
- [x] 2.3 `tools/format.go` — kv-line writer that skips empty values, size/duration/timestamp formatters
- [x] 2.4 `tools/apps.go` — `list_apps` (id, name, repository), `get_app` (workflow id+name, branches, **variable group names only**)
- [x] 2.5 `tools/builds.go` — `list_builds` (filters: appId, workflowId, branch, status; v1 server-side where supported, client-side otherwise, `truncated` marker), `get_build` (**target: under 200 tokens in `summary`** — status, current/failed step, times, duration, commit sha + subject)
- [x] 2.6 `tools/artifacts.go` — `list_artifacts` from the v3 build response: name, size, type, **URL with query string stripped**; never fetches artifact content
- [x] 2.7 Tests: `httptest` fake Codemagic for each tool, table-driven shaping tests, `limit`/`truncated`, `verbosity`, empty-value omission
- [x] 2.8 **Gate:** review, simplify, vet, test, commit, push

### Phase 3 — `get_build_log` (the hot path)

- [x] 3.1 `codemagic/logs.go` — fetch one step's raw log, streaming with a byte cap
- [x] 3.2 `tools/logfilter.go`:
      - default: resolve the **failing step** via `builds/:id/actions` (first `status=failed`;
        if none and the build failed, the last non-skipped step)
      - return that step's last `tailLines` (default 120) **plus** heuristic error lines
      - heuristics incl. the iOS/Apple set this project actually needs: `error:`, `fatal`,
        `FAILURE`, `xcodebuild: error`, `** BUILD FAILED **`, `Exception`, `code signing`,
        `No profiles for`, `No signing certificate`, `Provisioning profile ... doesn't`,
        `Command PhaseScriptExecution failed`, `exit code [1-9]`, `Process completed with exit code`
      - explicit modes: `step`, `grep`, `tailLines`, `full: true`
      - `full: true` still capped by a byte budget with a `[clipped: X/Y bytes]` marker
      - dedupe adjacent identical lines; strip ANSI escapes and progress-bar spam
- [x] 3.3 `tools/log.go` — handler; `summary` output leads with step name + status, then lines
- [x] 3.4 Tests against a realistic ~2 MB fixture log containing a code-signing failure **and**
      embedded secrets; asserts compact output, correct step selection, and zero secret leakage
- [x] 3.5 **Gate:** review, simplify, vet, test, commit, push

### Phase 4 — Mutating tools behind the gate

- [x] 4.1 `tools/mutate.go` — `start_build` (appId, workflowId, branch|tag, optional
      environment **group names**, labels, instanceType) → `buildId`; `cancel_build`
- [x] 4.2 Gate on `CODEMAGIC_MCP_ALLOW_BUILDS=true`. When disabled the tools are still
      **registered** but refuse with a clear, actionable explanation (an unregistered tool makes
      the agent guess; a refusing tool teaches it). Never auto-retried.
- [x] 4.3 Tests: gate off → refusal + `IsError`, gate on → correct request body, HTTP 208 on
      cancel of a finished build handled as a friendly message, no retry on `POST /builds`
- [x] 4.4 **Gate:** review, simplify, vet, test, commit, push

### Phase 5 — Docs, CI, measured token budget, BDD scenarios

- [x] 5.1 `test/scenario_test.go` — BDD-style scenarios over `mcp.NewInMemoryTransports` against
      a fake Codemagic, exercising the real middleware:
      *Given a failed iOS build, When the agent calls `get_build_log`, Then it gets the failing
      step's error lines, under N tokens, with no secret material.*
      Plus: token-missing startup, gate-disabled `start_build`, rate-limited list, 401 handling.
- [x] 5.2 `docs/TOKEN-BUDGET.md` — **measured**, not guessed: a `go test` that renders each tool
      against fixtures and prints bytes + token estimate; numbers pasted into the doc, with the
      measurement command included so a reader can reproduce them
- [x] 5.3 `SECURITY.md` — threat model, what the server can/cannot see, what a malicious prompt
      could and could not make it do, redaction guarantees **and their honest limits**
      (heuristic defence-in-depth, not a proof), disclosure process
- [x] 5.4 `README.md` — what/why, install, `register`, copy-paste MCP config, tool table, the
      privacy statement near the top, dependency rationale, the documented/undocumented endpoint
      split, the two-host explanation, the `codemagic.yaml` workflow-id gotcha
- [x] 5.5 `docs/AI-INSTALL.md` — an install recipe written **for an agent**: numbered,
      deterministic steps (detect OS/arch → `go install` or download release binary → set
      `CODEMAGIC_API_TOKEN` → `codemagic-mcp register project` → verify with `status`), with the
      exact expected output of each step and what to do when it differs. Linked from the README
      as "point your AI at this file".
- [x] 5.6 `.github/workflows/ci.yml` (build/vet/test on ubuntu+windows+macos), `release.yml`
      (GoReleaser on `v*` tag), `.goreleaser.yml`, `.gitlab-ci.yml` mirroring build/vet/test
- [x] 5.7 `CHANGELOG.md` 0.1.0 entry
- [x] 5.8 **Gate:** review, simplify, vet, test, commit, push

### Phase 6 — Live validation against the real account

Requires a real `CODEMAGIC_API_TOKEN`. Read-only steps first.

- [x] 6.1 Build the binary, register it, restart the MCP client
- [x] 6.2 `status` → `list_apps` → `get_app` on the target iOS app; confirm workflow ids resolve
      (this is where the `codemagic.yaml` gotcha shows up)
- [x] 6.3 `list_builds` → `get_build` → `get_build_log` on an already-failed build; verify the
      diagnosis is actionable and compact
- [x] 6.4 Enable `CODEMAGIC_MCP_ALLOW_BUILDS`, `start_build`, poll `get_build`, `list_artifacts`
      **(done: build #4 triggered live, polled through 13 status calls to a terminal state, and
      diagnosed — it failed on a duplicate iOS bundle version, which is an app-side issue, not a
      server one)**
- [x] 6.5 Fix any schema drift found; update README/TOKEN-BUDGET with real numbers
- [x] 6.6 **Gate:** review, tests, commit, push. **Release only on explicit request.**

---

## Verification

**Per phase (automated):**
```
go vet ./...
go test ./...
go build -o codemagic-mcp.exe .
```

**Definition of done (from `PROMPT.md` §7, adapted to Go):**
1. `codemagic-mcp` starts over stdio and registers all nine tools.
2. With a valid token: `list_apps → get_app → start_build → poll get_build → get_build_log`
   on a failure yields a compact, actionable diagnosis.
3. A test proves `CODEMAGIC_API_TOKEN` never appears in any tool output.
4. Without `CODEMAGIC_MCP_ALLOW_BUILDS`, mutating tools refuse with a clear explanation.
5. `docs/TOKEN-BUDGET.md` contains measured numbers with a reproducible command.
6. CI green on Linux/Windows/macOS; README and SECURITY.md complete and honest.

**Manual end-to-end (Phase 6):** drive the tools from Claude Code against the real Codemagic
account and confirm an iOS build can be triggered, polled, and diagnosed end to end.

## Released

- **v1.0.0** — 2026-07-26. Public GitHub: https://github.com/lexandro/codemagic-mcp
  Binaries for linux/darwin/windows on amd64 and arm64, with SHA-256 checksums.
  GitLab (`origin`) stays the development remote; GitHub (`github`) is the public mirror.

## Out of scope

No raw API passthrough tool. No caching or persistence of tokens, logs, or artifacts. No
telemetry. No filesystem writes (the log file is opt-in and off by default). No HTTP transport.
No app/webhook/cache/variable **mutation** tools. No reading of environment variable **values**.
