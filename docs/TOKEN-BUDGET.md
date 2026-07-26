# Token budget

Every byte this server returns costs money and context. These numbers are **measured, not
estimated** — they come from running each tool against a fixture set and counting the bytes it
actually returns.

Reproduce them yourself:

```bash
go test ./test -run Test_TokenBudget -v
```

The same test also **fails the build** when a tool outgrows its ceiling, so these numbers are a
contract rather than a snapshot.

## Method

- Measured against `testdata/ios_codesign_failure.log` (63,805 bytes, 625 lines) — a realistic
  Flutter iOS build that failed on a missing provisioning profile — plus one app, one build, and
  one artifact.
- Token counts are **bytes ÷ 4**, the usual rule of thumb for English and ASCII log text. This is
  an approximation, not a tokenizer: treat it as a stable yardstick, not an invoice.
- Ceilings are set above the measured value with headroom, so a genuine regression fails CI while
  ordinary wording changes do not.

## Measured

| Tool call | Bytes | ~Tokens | Ceiling | What it contains |
|---|---:|---:|---:|---|
| `status` | 162 | 40 | 120 | Health probe: token, both hosts, build gate |
| `list_apps` | 69 | 17 | 60 | One app; grows by ~25 tokens per additional app |
| `get_app` | 221 | 55 | 120 | Workflows, branches, variable group names |
| `list_builds` | 98 | 24 | 60 | One build; grows by ~30 tokens per additional build |
| `get_build` (summary) | 209 | 52 | 100 | The polling call — kept deliberately tiny |
| `get_build` (detail) | 459 | 114 | 220 | Adds config, commit author, and every step |
| `list_artifacts` | 21 | 5 | 60 | One artifact; grows by ~20 tokens each |
| `get_build_log` (default) | 12,039 | 3,009 | 3,200 | Error lines plus the last 120 lines of the failed step |
| `get_build_log` (`tailLines: 40`) | 2,912 | 728 | 900 | The cheap diagnosis — usually enough |
| `get_build_log` (`grep`) | 396 | 99 | 400 | Only the matching lines |
| `get_build_log` (`full: true`) | 63,492 | 15,873 | 16,500 | The whole step log, still capped at 64 KB |
| Error result | 152 | 38 | 80 | The three-line `Error` / `Action` / `Details` format |

Tool descriptions cost **~353 tokens** across all nine tools. That is a fixed tax on every
request in a conversation that has this server loaded, which is why descriptions are one tight
sentence plus the one caveat that matters.

## The number that matters

```
build log:                63,805 bytes  (~15,951 tokens)
get_build_log default:    12,039 bytes  (~3,009 tokens)    5.3x smaller
get_build_log tailLines 40: 2,912 bytes  (~728 tokens)    21.9x smaller
```

A `get_build_log` answer always begins with a `firstError:` header carrying the actionable error
line, so the diagnosis is readable **before** any build noise. In the fixture that line is:

```
firstError: Error (Xcode): No profiles for 'com.example.myapp' were found: Xcode couldn't find any iOS App Store provisioning profiles matching 'com.example.myapp'. …
```

That single line is usually the whole answer. The rest is context for when it is not.

## How the savings are made

- **No raw upstream responses.** Every tool maps the API payload to a narrow documented shape and
  drops the rest. A Codemagic build object has dozens of fields; `get_build` returns nine.
- **Empty values produce no output at all.** Not `null`, not `""`, not an empty line — the key is
  simply absent. Across a build listing this is the single largest saving.
- **Lists default to 10 items** (hard maximum 100) and report clipping as `truncated: 10/42`.
  Truncation is never silent.
- **`verbosity: "summary"` is the default** everywhere; `detail` is opt-in.
- **Log lines are capped at 300 characters** — 700 for a line that matched the failure
  heuristics. Xcode compiler invocations run several hundred characters wide and their tails
  carry nothing; Apple's validation errors put the fix at the end of a long sentence.
- **Codemagic's HTML markup is stripped.** Real logs arrive wrapped in
  `<span style="color:#268BD2">…</span>` with the content HTML-escaped. On a coloured line that
  markup is roughly half the bytes.
- **Artifact download URLs are not returned at all.** Codemagic pre-signs them with the signature
  in the URL *path*, so there is nothing to strip — and the link would grant download access to
  anyone who read the transcript. Dropping it also took `list_artifacts` from 17 tokens to 5.
- **ANSI escapes, carriage-return progress bars, and repeated identical lines are collapsed**
  before anything is selected.
- **Skipped regions are marked** (`… 505 lines omitted …`) so an agent can see a gap rather than
  assume continuity.

## Choosing a call

| You want | Call | Cost |
|---|---|---|
| Is the build done yet? | `get_build` | ~52 tokens |
| Why did it fail? | `get_build_log` with `tailLines: 40` | ~730 tokens |
| More context around the failure | `get_build_log` (default) | ~3,000 tokens |
| One specific thing in the log | `get_build_log` with `grep` | ~100 tokens |
| Everything | `get_build_log` with `full: true` | up to ~16,000 tokens |

Polling with `get_build` every 30 seconds through an eight-minute build costs roughly 830 tokens
in total — less than one default log call.
