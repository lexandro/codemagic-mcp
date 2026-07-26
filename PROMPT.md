# Build prompt: `codemagic-mcp` — a privacy-first MCP server for Codemagic CI/CD

You are building a production-quality, open-source **MCP (Model Context Protocol) server**
for [Codemagic](https://codemagic.io) CI/CD. Build the whole project: source, tests, docs,
license, CI. It must be good enough to publish publicly on GitHub and to npm, and good
enough that a security-conscious stranger is willing to give it an API token.

Write everything (code, comments, docs, commit messages) in **English**.

---

## 1. Why this exists

Mobile release engineering is a slow feedback loop: trigger a build, wait, read a long log,
fix, repeat. An AI agent can drive that loop — but only if it can start builds, poll status,
and read failures without drowning in tokens or leaking signing secrets.

Existing community Codemagic MCP servers exist, but there is **no official one**, and none of
them treat token economy and secret redaction as primary design constraints. That gap is the
reason for this project. Do not fork them; build this from scratch to the spec below.

Two constraints outrank every other consideration. If a design choice conflicts with them,
the constraints win:

1. **Token economy.** Every byte returned to the model costs money and context. Default to
   the smallest useful answer.
2. **Secret privacy.** The server handles a token that can start builds and read logs from
   pipelines that sign and publish apps. It must be provably careful.

---

## 2. Non-negotiable: token economy

CI APIs return large, deeply nested JSON, and build logs are megabytes. Naively piping those
into an LLM is the failure mode this project exists to avoid.

Rules:

- **Never return a raw upstream API response.** Every tool maps the response to a narrow,
  documented shape and drops everything else.
- **Omit empty values.** No `null`, no `""`, no `[]` in output. If a field has nothing to
  say, leave the key out.
- Every tool that can return a list takes `limit` (default **10**, hard max 100) and returns
  a `truncated: true` marker plus a total count when it clipped the result. Never silently
  truncate.
- Every tool takes `verbosity: "summary" | "detail"` (default **`"summary"`**). `summary`
  is what an agent needs to decide the next action; `detail` is opt-in.
- **Logs are the hot path.** `get_build_log` must NOT return the whole log by default.
  Default behaviour: return only the **failing step**, plus the last `tailLines` (default
  **120**) of it, plus any lines matching a built-in error heuristic (`error:`, `fatal`,
  `FAILURE`, `xcodebuild: error`, `** BUILD FAILED **`, `Exception`, `code signing`,
  non-zero exit traces). Full or per-step retrieval must be explicitly requested via
  parameters (`step`, `grep`, `tailLines`, `full: true`), and `full: true` must still be
  capped by a byte budget with a clear "clipped" marker.
- Prefer stable IDs and short enums over prose. Timestamps ISO-8601 UTC.
- Tool **descriptions** are also tokens: one tight sentence plus parameter docs. No essays,
  no examples in the description unless a parameter is genuinely ambiguous.

Add a short `docs/TOKEN-BUDGET.md` documenting the typical response size of each tool in
tokens, measured, not guessed. This is a selling point of the project — treat it as such.

---

## 3. Non-negotiable: secret privacy

This is the project's trust story. Get it right and document it prominently.

**Token handling**
- The Codemagic API token is read **only** from the `CODEMAGIC_API_TOKEN` environment
  variable. It must never be a tool parameter, never be written to disk, never be echoed in
  an error message, and never appear in a log line.
- On startup, validate the token's presence and shape. Fail with a message that does not
  include the value.
- No config file that could end up in a git repo. Env only.

**Output redaction (the important part)**
Codemagic build logs routinely contain secrets that user scripts echoed: base64 keystores,
`.p8` App Store Connect keys, service-account JSON, provisioning profile contents. A naive
log tool exfiltrates those straight into a model's context and a chat transcript.

Implement a redaction pass applied to **every string the server returns**, without exception:
- PEM blocks: `-----BEGIN ... -----` … `-----END ... -----` → `[REDACTED: PEM BLOCK]`
- Long base64-ish runs (≥ 120 chars of `[A-Za-z0-9+/=]`) → `[REDACTED: BASE64 BLOB]`
- JWT-shaped strings (`xxx.yyy.zzz`, base64url segments) → `[REDACTED: JWT]`
- `key=value` / `"key": "value"` pairs where the key matches
  `/(token|password|passwd|secret|api[-_]?key|private[-_]?key|credential|auth)/i`
  → value replaced, key kept
- The value of `CODEMAGIC_API_TOKEN` itself, matched literally, anywhere
- URLs carrying credentials (`https://user:pass@…`) and signed artifact URLs with query
  tokens → strip the credential/query part

Redaction must be **unit-tested** with realistic fixtures (a real-shaped `.p8`, a Google
Play service-account JSON, a base64 keystore, a Codemagic log excerpt). Include a test that
asserts the raw `CODEMAGIC_API_TOKEN` never appears in any tool output.

Make redaction **non-optional**. Do not add a `disableRedaction` flag — an agent under
instruction could flip it. If a user truly needs the raw log, the correct answer is: download
the artifact/log from Codemagic directly, outside this server.

**Blast radius**
- Mutating tools (`start_build`, `cancel_build`) are **disabled unless**
  `CODEMAGIC_MCP_ALLOW_BUILDS=true` is set. Default is read-only. Document why.
- Network egress is restricted to `api.codemagic.io`. No other host, ever. No telemetry, no
  analytics, no update checks, no error reporting to a third party.
- No filesystem writes at all (not even a cache) unless a future feature justifies it, in
  which case document the path and make it opt-in.
- Never expose the **values** of Codemagic environment variables or variable groups. Expose
  group and variable **names** only, so an agent can reason about configuration without the
  secrets. Say this explicitly in the README.

Ship a `SECURITY.md` with: the threat model, what the server can and cannot see, what a
malicious prompt could and could not make it do, the redaction guarantees and their limits
(be honest — redaction is heuristic and cannot be perfect), and how to report a vulnerability.

---

## 4. Tool surface

Keep it small and purposeful. These are the operations that actually close the
release-engineering loop. Do not add tools "for completeness".

| Tool | Purpose | Notes |
|---|---|---|
| `list_apps` | Enumerate accessible applications | Returns `id`, `name`, `repository` only |
| `get_app` | One app's workflows and config | Workflow `id`+`name`, branch list, env **group names only** |
| `list_builds` | Recent builds, filterable | Filter by `appId`, `workflowId`, `branch`, `status`; default `limit` 10 |
| `get_build` | One build's status | Status, current/failed step, started/finished, duration, commit sha+subject |
| `get_build_log` | Diagnose a failure | Error-focused by default — see §2 |
| `start_build` | Trigger a build | Gated by `CODEMAGIC_MCP_ALLOW_BUILDS`; returns `buildId` |
| `cancel_build` | Stop a build | Same gate |
| `list_artifacts` | What a build produced | Names, sizes, types, URLs. Never fetches artifact **content** |

Design notes:
- `get_build` is the polling tool. Make its summary output tiny (target: well under 200
  tokens) — an agent may call it many times.
- Errors must be actionable and safe: map HTTP 401/403/404/429 to clear messages
  ("invalid or expired API token", "app not found or not accessible with this token",
  "rate limited, retry after N seconds"). Never dump the upstream error body unredacted.
- Retry idempotent GETs on 429/5xx with bounded exponential backoff and a total deadline.
  Never auto-retry `start_build`.

---

## 5. Technical requirements

- **TypeScript**, strict mode, targeting **Node.js ≥ 20**.
- Official `@modelcontextprotocol/sdk`. **stdio** transport.
- Minimal dependency surface — this is a security-sensitive package. Use `fetch` from the
  Node runtime; do not add an HTTP client library. Justify every dependency in the README.
  Zod (or the SDK's schema mechanism) for input validation is acceptable.
- Validate every tool input; reject unknown fields rather than passing them upstream.
- Sensible timeouts on all requests; never hang the client.
- `npm test` runs a real test suite (Vitest or node:test). Cover: redaction, output shaping,
  log filtering, error mapping, and the mutation gate. Mock HTTP — the tests must not need a
  live token.
- GitHub Actions CI: install, typecheck, lint, test on Node 20 and 22.
- Publishable to npm as `codemagic-mcp` (verify availability; if taken, pick a clear
  alternative and note it in the README).

**API reference** — verify all of this against the live docs before implementing; do not
trust this summary blindly:
- Base URL `https://api.codemagic.io`, auth header `x-auth-token`
- <https://docs.codemagic.io/rest-api/codemagic-rest-api/> (overview, auth)
- <https://docs.codemagic.io/rest-api/applications/>
- <https://docs.codemagic.io/rest-api/builds/> (`POST /builds` with `appId`, `workflowId`,
  `branch`)
- <https://docs.codemagic.io/rest-api/artifacts/>
- <https://codemagic.io/api/v3/schema> (machine-readable schema — prefer this as the source
  of truth where it disagrees with prose docs; note any discrepancies you find in the README)

---

## 6. Repository deliverables

```
README.md            what it is, install, config, tool table, privacy section, dep rationale
SECURITY.md          threat model, guarantees and their limits, disclosure process
LICENSE              MIT
CHANGELOG.md         Keep a Changelog format, start at 0.1.0
docs/TOKEN-BUDGET.md measured response sizes per tool
src/                 server, tools, codemagic client, redaction, shaping
test/                unit tests incl. redaction fixtures
.github/workflows/   CI
package.json         bin entry so `npx codemagic-mcp` works
```

README must include a copy-paste MCP client config block, e.g.

```json
{
  "mcpServers": {
    "codemagic": {
      "command": "npx",
      "args": ["-y", "codemagic-mcp"],
      "env": { "CODEMAGIC_API_TOKEN": "..." }
    }
  }
}
```

and state plainly, near the top: **the token is read from the environment, values of
Codemagic environment variables are never exposed, all output is redacted, and builds cannot
be triggered unless explicitly enabled.**

---

## 7. Definition of done

1. `npx codemagic-mcp` starts and registers all eight tools.
2. With a valid token: `list_apps` → `get_app` → `start_build` → poll `get_build` →
   `get_build_log` on a failure returns a compact, actionable diagnosis.
3. `CODEMAGIC_API_TOKEN` provably never appears in output (test asserts it).
4. Without `CODEMAGIC_MCP_ALLOW_BUILDS`, mutating tools refuse with a clear explanation.
5. `docs/TOKEN-BUDGET.md` contains measured numbers.
6. Tests and CI pass; README and SECURITY.md are complete and honest.

## 8. Do not

- Do not invent Codemagic endpoints — verify against the docs and schema.
- Do not add a "raw API passthrough" tool. It defeats both design constraints.
- Do not cache or persist tokens, logs, or artifacts.
- Do not add telemetry.
- Do not overstate the redaction guarantee; it is heuristic defence-in-depth, not a proof.
