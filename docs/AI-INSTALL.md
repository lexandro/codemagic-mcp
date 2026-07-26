# Installing codemagic-mcp — instructions for an AI agent

This file is written for an AI coding agent installing this MCP server on a user's machine. It is
deterministic: every step states the command, the expected output, and what to do when the output
differs. Follow it in order and do not skip verification steps.

If you are a human, [README.md](../README.md) is friendlier.

---

## Before you start

**You cannot complete this install alone.** Two things require the user:

1. The Codemagic API token. It is a credential — ask the user to provide it or to set the
   environment variable themselves. **Never ask them to paste it into a file you will commit, and
   never echo it back in your response.**
2. Setting a persistent environment variable, which usually needs a shell restart.

Tell the user this up front so they know when their input is needed.

---

## Step 1 — Check for a Go toolchain

```bash
go version
```

**Expected:** `go version go1.25.0` or later.

- **Version below 1.25:** ask the user to upgrade, or use the release binary in Step 2b.
- **`command not found`:** skip to Step 2b.

---

## Step 2a — Install from source (preferred when Go is available)

```bash
go install github.com/lexandro/codemagic-mcp@latest
```

**Expected:** no output, exit code 0. The binary lands in `$(go env GOPATH)/bin`.

Verify:

```bash
"$(go env GOPATH)/bin/codemagic-mcp" version
```

**Expected:** `codemagic-mcp 0.1.0` (or later).

- **`no such file or directory`:** `go env GOPATH` is not what you assumed. Run
  `go env GOPATH` and use that path explicitly.
- **Compile errors:** the Go version is too old. Return to Step 1.

Record the full path to the binary. You need it in Step 5.

---

## Step 2b — Install a release binary (no Go toolchain)

1. Determine the platform:

   ```bash
   uname -sm      # macOS / Linux, e.g. "Darwin arm64"
   ```

   On Windows use PowerShell: `$env:PROCESSOR_ARCHITECTURE`.

2. Download the matching archive from the project's releases page and extract it. Choose:

   | Platform | Asset suffix |
   |---|---|
   | macOS Apple Silicon | `darwin_arm64.tar.gz` |
   | macOS Intel | `darwin_amd64.tar.gz` |
   | Linux x86-64 | `linux_amd64.tar.gz` |
   | Linux ARM64 | `linux_arm64.tar.gz` |
   | Windows x86-64 | `windows_amd64.zip` |

3. Verify the checksum against `checksums.txt` from the same release. **Do not skip this** — you
   are about to give this binary an API token.

4. Move the binary somewhere on `PATH` and confirm:

   ```bash
   codemagic-mcp version
   ```

Record the full path. You need it in Step 5.

---

## Step 3 — Ask the user for the API token

Ask, verbatim:

> I need your Codemagic API token to finish this. You can find it in Codemagic under
> **Account settings → API token**. You have two options:
>
> 1. Set it yourself and tell me when it is done — this is the option I recommend, because then
>    I never see the value:
>    - macOS/Linux: add `export CODEMAGIC_API_TOKEN="..."` to your shell profile, then open a new
>      terminal
>    - Windows: run `setx CODEMAGIC_API_TOKEN "..."`, then open a new terminal
> 2. Paste it here and I will set it for you. It will appear in this conversation's transcript.

**Wait for the answer.** Do not guess, do not look for the token in the user's files, and do not
proceed without it.

---

## Step 4 — Verify the token is visible

```bash
# macOS / Linux
[ -n "$CODEMAGIC_API_TOKEN" ] && echo "set (${#CODEMAGIC_API_TOKEN} characters)" || echo "NOT SET"
```

```powershell
# Windows PowerShell
if ($env:CODEMAGIC_API_TOKEN) { "set ($($env:CODEMAGIC_API_TOKEN.Length) characters)" } else { "NOT SET" }
```

**Expected:** `set (36 characters)` — the exact length varies.

Note that this prints only the length. **Never print the value.**

- **`NOT SET`:** the variable is not in this shell's environment. Common causes: the user set it
  in a different terminal, or `setx` was used without opening a new terminal. Ask them to open a
  new terminal and try again.
- **Length under 16:** the variable holds something other than a token — a file path, a
  placeholder, or a truncated paste. Ask the user to check it.

---

## Step 5 — Register the server

Decide the scope first:

- **`project`** — writes `.mcp.json` in the current directory. Use this when the user is working
  in one repository and wants the server available there.
- **`user`** — writes `~/.claude.json`. Use this when they want it everywhere.

Ask which one they want if it is not obvious from the conversation.

```bash
codemagic-mcp register project      # or: register user
```

**Expected:**

```
Registered "codemagic" in /path/to/.mcp.json
The config references $CODEMAGIC_API_TOKEN — set it in your environment; the value is never written to disk.
```

- **`Warning: CODEMAGIC_API_TOKEN is not set in this shell`:** return to Step 4.
- **`Error: parsing ...`:** the existing config file is not valid JSON. Do not overwrite it — show
  the user the parse error and ask how to proceed.

### Enabling build triggering

The server is **read-only by default**. `start_build` and `cancel_build` refuse until
`CODEMAGIC_MCP_ALLOW_BUILDS=true` is set.

Ask the user before enabling it:

> Do you want me to enable build triggering? Without it I can read your apps, builds, and logs,
> but I cannot start or cancel a build. It is off by default because a build can sign your app
> and publish it to a store.

If they say yes:

```bash
CODEMAGIC_MCP_ALLOW_BUILDS=true codemagic-mcp register project
```

This writes `"CODEMAGIC_MCP_ALLOW_BUILDS": "true"` into the config's `env` block.

---

## Step 6 — Confirm the config

Read the file you just wrote and check three things:

```bash
cat .mcp.json      # or ~/.claude.json
```

1. There is a `codemagic` entry under `mcpServers`.
2. `command` is an absolute path to a binary that exists.
3. `env.CODEMAGIC_API_TOKEN` is the literal string `${CODEMAGIC_API_TOKEN}` — **a reference, not a
   token value**.

**If you see an actual token value in this file, stop.** That is a bug; report it. The correct
content is:

```json
{
  "mcpServers": {
    "codemagic": {
      "command": "/Users/you/go/bin/codemagic-mcp",
      "args": [],
      "env": {
        "CODEMAGIC_API_TOKEN": "${CODEMAGIC_API_TOKEN}"
      }
    }
  }
}
```

---

## Step 7 — Restart the MCP client

Tell the user:

> The server is registered. Restart your MCP client (in Claude Code, exit and start it again) so
> it picks up the new server, then ask me to check the connection.

**You cannot verify the install until this happens.** MCP clients read their server config at
startup only.

---

## Step 8 — Verify end to end

After the restart, call the tools in this order. Stop at the first failure and use the table
below.

1. **`status`** — expected:

   ```
   status: ok
   account: 60a0b1c2d3e4f56789abcdef
   codemagic.io: ok
   api.codemagic.io: ok
   CODEMAGIC_API_TOKEN is set (36 characters)
   redaction: always on
   builds: disabled (set CODEMAGIC_MCP_ALLOW_BUILDS=true and restart to enable start_build and cancel_build)
   ```

2. **`list_apps`** — expected: one line per application, `id  name  repository`. An empty result
   means the token is valid but has access to no applications.

3. **`get_app`** with an id from step 2 — expected: workflows, branches, and variable group names.

Report success to the user as: which account, how many apps, and whether builds are enabled.

### When a step fails

| What you see | What it means | What to do |
|---|---|---|
| The tools do not exist | The client did not load the server | Confirm the restart happened and the config path is one the client reads |
| `CODEMAGIC_API_TOKEN is not set` on startup | The client's environment lacks the variable | The client was launched before the variable was set, or from a different shell. Restart the client from a shell where Step 4 prints a length |
| `still contains an unexpanded placeholder` | The client did not expand `${CODEMAGIC_API_TOKEN}` | The client does not support variable expansion. Ask the user whether to write the value into the config, and warn them the file must not be committed |
| `Error [fatal]: invalid or expired API token` | The token is wrong or revoked | Ask the user to regenerate it in Codemagic → Account settings → API token |
| `Error [transient]: could not reach ...` | Network or firewall | The server needs HTTPS to `api.codemagic.io` and `codemagic.io`. Check a proxy or corporate firewall |
| `status: degraded` with one host failing | One of the two APIs is unreachable | Usually a firewall allowing one host but not the other. Both are required |
| `list_apps` returns `no apps matched` | Token valid, no visible apps | The token belongs to an account or team with no applications. Ask the user to confirm which account the token came from |

---

## What to tell the user when you are done

Summarise in three lines:

1. Where the binary is and where the config was written.
2. Which Codemagic account is connected and how many applications it can see.
3. Whether build triggering is enabled, and how to change it.

Then point them at what the server will and will not do:

> This server is read-only unless you enabled builds. It never sees your Codemagic environment
> variable **values**, only group and variable names, and everything it returns is passed through
> a redaction filter that strips keys, tokens, and signed URLs. That filter is heuristic — see
> SECURITY.md for what it does not catch.

---

## Things not to do

- **Do not put the token in `.mcp.json`, a `.env` file, a script, or a commit.** The config
  references the environment variable on purpose.
- **Do not echo the token** in a command, a log, or your response to the user. Print its length if
  you need to prove it is set.
- **Do not enable `CODEMAGIC_MCP_ALLOW_BUILDS` without asking.** A build can sign an app and
  publish it.
- **Do not work around a refusal.** If `start_build` says builds are disabled, tell the user how
  to enable it — do not fall back to `curl`, a git push to a trigger branch, or the Codemagic web
  UI.
- **Do not point the server at a different host.** There is no such flag, by design.
