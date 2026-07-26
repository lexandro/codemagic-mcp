# codemagic-mcp

MCP server that lets an AI agent drive [Codemagic](https://codemagic.io) CI/CD: start builds, poll
status, and diagnose failures from build logs — without drowning in tokens or leaking signing
secrets.

## Tech Stack

- Language: Go 1.25+
- MCP SDK: `github.com/modelcontextprotocol/go-sdk` v1.6.1 (stdio transport)
- HTTP: `net/http` standard library — no external HTTP client dependency
- No other runtime dependencies. Every dependency added must be justified in the README.

## Build & Test

```bash
go build -o codemagic-mcp.exe .   # build
go vet ./...                      # vet
go test ./...                     # all tests
go test ./redact/...              # one package
./codemagic-mcp.exe               # run (reads CODEMAGIC_API_TOKEN from the environment)
```

## Architecture

- `main.go` — CLI flags, env read, subcommand dispatch, component wiring
- `codemagic/` — Codemagic API client: host allowlist, auth header, retry, error classification,
  and the typed calls (apps, builds, logs, mutations)
- `redact/` — the redaction pipeline; a single `Apply` entry point
- `server/` — MCP server construction and the redaction middleware install
- `tools/` — one file per tool group; handlers plus token-efficient output formatting
- `register/` — `register` subcommand that writes the Claude Code MCP config
- `test/` — end-to-end scenarios and the token budget measurement, driven through a real MCP
  session against a fake Codemagic
- `testdata/` — fixtures shared across packages, notably a realistic failed iOS build log

### Which API serves which tool

Codemagic runs two APIs and this server needs both. The split is deliberate, not incidental:

| Call | API | Why |
|---|---|---|
| `list_apps`, `get_app` | v1 `/apps` | The v3 app schema carries no repository URL |
| `get_app` variable groups | v3 `/api/v3/apps/:id/variable-groups` | Returns names only — no values exist in this schema |
| `list_builds` | v1 `/builds` | Undocumented, but the only endpoint that lists builds |
| `get_build`, `list_artifacts` | v3 `/api/v3/builds/:id` | Typed and documented where v1 is not |
| `get_build_log` steps | v3 `/api/v3/builds/:id/actions` | Typed step list with status and timing |
| `get_build_log` content | v1 `/builds/:id/step/:stepId` | Undocumented, and the only log endpoint that exists |
| `start_build`, `cancel_build` | v1 `/builds` | v3 has no mutation endpoints |

Endpoints that return environment variable **values** are never called. That omission is the
guarantee — see SECURITY.md.

## The two rules that outrank everything else

Both come from `PROMPT.md` (the original brief). If a design choice conflicts with them, they win.

### 1. Token economy

The AI agent pays per token. Every byte returned is literal cost.

- **Never return a raw upstream API response.** Map it to a narrow, documented shape.
- **Omit empty values** — a field with nothing to say produces no output line at all.
- Any list-returning tool takes `limit` (default 10, hard max 100) and reports clipping as
  `truncated: N/M`. Never truncate silently.
- Any tool takes `verbosity` (`summary` | `detail`, default `summary`).
- `get_build_log` is the hot path: error-focused by default, never the whole log.
- Tool descriptions are tokens too — one tight sentence plus parameter docs.

### 2. Secret privacy

The token can start builds and read logs from pipelines that sign and publish apps.

- The API token is read **only** from `CODEMAGIC_API_TOKEN`. Never a tool parameter, never
  written to disk, never echoed in an error, never logged.
- **Redaction runs as MCP middleware** (`server/server.go`), so every string the server returns
  passes through `redact.Apply`. A tool handler cannot opt out and cannot forget it. There is
  deliberately no disable flag — an agent under instruction could flip it.
- Network egress is restricted **in the transport** to `api.codemagic.io` and `codemagic.io`.
  Enforced by a `RoundTripper`, not by convention at call sites.
- Never expose the **values** of Codemagic environment variables — group and variable **names**
  only. The endpoints that return values are simply never called.
- No filesystem writes, no cache, no telemetry.

## AI-Optimized Coding Principles

These override traditional SOLID/Clean Code/DRY when they conflict.
Goal: any AI agent can read, understand, and correctly modify any file in isolation.

### 1. Explicit over implicit (overrides DRY)

- NO `init()` functions — all initialization in explicit calls from `main.go`
- NO interface-based dependency injection unless 2+ real implementations exist
- NO reflection; struct tags only for JSON/schema serialization
- Duplicate 3-5 lines rather than create a shared helper that obscures the logic flow
- Every function signature tells its full story — no hidden state, no mutated package vars

### 2. Flat over deep (overrides SOLID's abstraction layers)

- Maximum 1 level of call depth for business logic: `tool handler → codemagic client method`
- No "manager calls service calls repository" chains
- Prefer switch statements over polymorphism for <5 cases

### 3. Co-located over separated

- Types used only in one file are defined in that file — no separate `types.go`
- Test files mirror source files 1:1 (`redact.go` → `redact_test.go`)
- Each file is self-contained: reading one file gives the full picture of one feature

### 4. Predictable patterns (the most important principle)

Every MCP tool handler follows the exact same structure:

1. Parse input struct
2. Validate parameters
3. Call one `codemagic` client method
4. Format output (compact `key: value` lines, empty values omitted)
5. Return MCP result

Deviation needs a documented justification.

### 5. Small files

- Target: each `.go` file under 300 lines
- Split by FUNCTIONALITY, not by type: `log.go` / `logfilter.go`, never `types.go` / `impl.go`

### 6. Self-documenting names

- Functions: verb + noun — `FetchStepLog()`, `FormatBuildSummary()`, `ClassifyHTTPError()`
- Variables: full words — `responseBody` not `rb`
- Package names: single word, lowercase, obvious — `codemagic`, `redact`, `tools`

### 7. Error handling

- Always return errors; never log-and-continue silently
- Wrap with context: `fmt.Errorf("fetching build %s: %w", buildID, err)`
- **Error text must never contain the API token or an unredacted upstream body**
- Tool errors use the three-line format and set `IsError: true`:

  ```
  Error [fatal]: invalid or expired API token
  Action: Regenerate the token in Codemagic > Account settings > API token, set CODEMAGIC_API_TOKEN, restart the server
  Details: HTTP 401 from api.codemagic.io
  ```

  Classes: `transient` (retry helps), `degraded` (partial, e.g. rate limited), `fatal` (human must
  act). When in doubt, classify as `transient`.

- **Pause, not crash**: never `os.Exit` on a connection failure. The server stays alive so the
  next tool call succeeds once the external system recovers.

### 8. Testing

- Test the public API of each package, not internal functions
- Table-driven tests for input/output variations
- `httptest.NewServer` for client tests — no mocks, no live token needed
- Fixtures in `testdata/`
- Test names: `Test_FunctionName_Scenario`

## Language

All code, comments, documentation, and commit messages are written in **English**.
