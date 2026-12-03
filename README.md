# igotit (`igi`)

A local file, contract, knowledge, decision, and task graph for coding agents
and humans. One Go binary, one tracked ledger, no service or runtime AI.

Proprietary. Copyright © 2026 Jacob Lockett. All Rights Reserved. See [LICENSE](LICENSE).

## Build and verify

Requires Go 1.27 or newer. The race test additionally needs a working C compiler
on platforms where Go's race detector requires one; the shipped binary uses no CGO.

```sh
go test -race ./...
CGO_ENABLED=0 go build -o igi ./cmd/igi
```

PowerShell:

```powershell
go test -race ./...
$env:CGO_ENABLED = '0'
go build -o igi.exe ./cmd/igi
```

The only direct dependencies are `modernc.org/sqlite` and `golang.org/x/sys`
(OS advisory locks). The [build specification](docs/specification.md) and
the ten named `TestMatrix*` acceptance tests describe the v1 contract.

## Start

Run from the project you want to index:

```sh
igi init --skill --agents-md
igi brief
igi ctx apps/api/votes.go
igi find 'POST /api/votes'
igi show k:legacy-votes d:vote-toggle
igi check --git
```

`init` creates `.igi/ledger.jsonl`, `.igi/.gitignore`, and `.igi/cache.db`.
Its optional flags install the embedded workflow skill and an idempotently
marked `AGENTS.md` snippet. Repeating initialization preserves authored state.
Commands discover `.igi/` by walking up from the current directory. All graph
paths remain relative to that project root, even when invoked in a subdirectory.

## Author state

`apply` is the sole graph mutation command. Pass newline-delimited JSON through
stdin or `igi apply --file changes.jsonl`. Use `--dry-run` to validate without
touching the ledger or cache. Blank lines are ignored; diagnostics retain the
original line numbers. A batch executes in line order against an in-memory
graph: create endpoints before adding their edge. Any invalid line rejects the
entire batch before either state file changes.

Example `changes.jsonl`:

```json
{"op":"upsert","id":"f:apps/api/votes.go","title":"Idempotent upvote toggle","meta":{"exports":["ToggleVote"]},"tags":["votes"]}
{"op":"upsert","id":"c:route:POST/api/votes","title":"Toggle upvote"}
{"op":"upsert","id":"k:legacy-votes","title":"Legacy Vote Offset","meta":{"is":"Pre-migration integer offset","not":"Archived votes table","aliases":["old_votes"]}}
{"op":"upsert","id":"d:vote-toggle","title":"Use a unique vote key","pinned":true}
{"op":"upsert","id":"t:vote-race","title":"Fix concurrent votes","status":"in_progress","priority":1}
{"op":"edge","src":"k:legacy-votes","rel":"governs","dst":"f:apps/api/votes.go"}
{"op":"edge","src":"d:vote-toggle","rel":"governs","dst":"c:route:POST/api/votes"}
{"op":"edge","src":"t:vote-race","rel":"touches","dst":"f:apps/api/votes.go"}
{"op":"attempt","task":"t:vote-race","tried":"Advisory lock per post","outcome":"Deadlocked under load","file":"apps/api/votes.go"}
```

| Operation | Behavior |
| --- | --- |
| `upsert` | Creates or partially updates a node. Omitted fields survive; supplied `meta` keys merge; supplied tags replace the tag set. Existing files receive fresh SHA-256 and nanosecond timestamps. |
| `supersede` | Requires `id`, existing `replaces`, and a single-line `reason`; both IDs must be decisions. Creates/updates the replacement and marks the previous decision superseded. |
| `attempt` | Requires an existing `task`, `tried`, and `outcome`; optional root-relative `file` captures current code evidence. No automatic knowledge promotion. |
| `edge` / `unedge` | Adds/removes `(src, dst, rel)`. Relations: `governs`, `warns`, `supersedes`, `blocks`, `touches`, `calls`, `handles`, `reads`, `writes`, `uses`, `relates`. |
| `verify` | Refreshes file or warning evidence without changing title/body. Verifying a file also acknowledges current hashes for attempts tied to that file, retaining their failed hypotheses. Missing files cannot be verified. |
| `archive` | Archives knowledge, decisions, files, and contracts; tasks become `wontfix`, their terminal archival status. |
| `delete` | Removes nodes and their incident edges, tags, and attempts. |

Use `"id":"t:auto"` to receive a random six-character lowercase base36 task
ID in the command result (`generated_ids` with `--json`). Use that returned ID
in subsequent operations. Task priority is `0`–`3` (default `2`); lower comes first.

File IDs use `f:relative/path`; directory IDs end in `/`. Backslashes and `./`
normalize to forward slashes. Absolute paths, parent traversal components,
and symlink escapes are rejected. Directory governance respects path boundaries:
`f:apps/web/` governs `apps/web/a.ts`, never `apps/webhook/a.ts`.

## Read commands

| Command | Purpose and flags |
| --- | --- |
| `brief` | Session boot: pinned live nodes, in-progress tasks with failed attempts, ready tasks ordered by priority/ID, reversal tombstones, file alerts. Default `--budget 1000`. |
| `ctx <target>` | Clarifications, warnings, governing decisions, touching tasks, then target and file/contract neighbors. Accepts an ID or raw path. Default `--depth 2 --budget 1500`; `--depth 0` includes only the target summary after governing context. |
| `find <query>` | Literal-token FTS5 search across titles, bodies, aliases, exports, clarifications, and tags. Optional `--kind` and exact `--tag`; empty query with `--tag` lists matching tags. Default `--budget 800`. |
| `show <id...>` | Full bodies, metadata, tags, incident edges, and attempts. Default `--budget 1500`. |
| `check` | Drift, missing files, prior code evidence, orphaned edges, dependency cycles. `--git` additionally lists unmapped changed files using best-effort read-only git status; `.igi/` internals are excluded. `--warn` makes findings exit successfully. |

All read commands accept `--json`. JSON has `items` and `omitted` arrays; each
item carries `category`, optional `id`, and `text`. `show` additionally provides
a structured `detail` with `node`, `edges`, and `attempts`.

Budgets count UTF-8 bytes at four bytes per estimated token and include all
output framing. Items remain intact; lower-priority items are evicted first.
Oversized individual items are omitted. Text includes a deterministic
`[omitted: ... — raise --budget or use igi find]` footer with exact category
counts; JSON reports those counts in `omitted`. If the budget cannot fit the
required footer or combined pinned items, increase it; the command reports an
error instead of silently dropping pinned context.

`[CLARIFY]` shows explicit `is` / `not` knowledge. `[PRIOR_CODE]` means a warning
or ruled-out hypothesis was recorded against different disk content.
Warnings store one `meta.code_hash` per knowledge node: use separate warning
nodes for independent file versions. `verify` explicitly acknowledges current
evidence; it does not erase the explanation of what failed.

`blocks` is directed from blocker to blocked task. Only `open` tasks with no
unfinished blockers are ready; `done` and `wontfix` blockers are finished.
Dependency cycles are retained for audit rather than silently repaired.

## Persistence and recovery

Commit `.igi/ledger.jsonl` and `.igi/.gitignore`. The ledger is canonical NDJSON,
sorted by `(record_type, id)`, with `node`, `edge`, and `attempt` envelopes.
Node envelopes include metadata and tags; edges use a JSON-encoded triple as
their deterministic record ID; attempt record IDs are padded decimal numbers.

Every command reads the ledger under an OS advisory lock. The lock file is
persistent, but its lock is released automatically on process exit, including
crashes. Commands wait up to five seconds for another process to finish.
Writes sync a temporary ledger in the same directory, then rename it over the
canonical file. SQLite uses WAL, foreign keys, FTS5, and a 5000 ms busy timeout.

The cache is disposable. Before a valid command executes, a missing cache or
ledger SHA mismatch triggers a rebuild. The ledger rename is the commit point;
interrupted cache publication recovers by comparing `meta.ledger_sha256` on
the next command. Invalid input and dry runs do not repair or mutate the cache.
A malformed ledger is an error and is never silently replaced.

Readers and writers share one project lock, and each successful batch rebuilds
the full index. This keeps recovery simple for local project graphs. There is
no source parser, code-reading command, daemon, watcher, MCP server, external
service, runtime LLM call, or git mutation.

Exit codes: `0` success/clean audit/`--warn`; `1` runtime or I/O error;
`2` invalid CLI or batch input; `3` audit findings.
