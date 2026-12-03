# Commands used by the igotit skill

Run from the project or a subdirectory. Graph paths always refer to the project root.

| Command | Use |
| --- | --- |
| `igi --version` | Check engine availability and version. |
| `igi init` | Create an empty project memory store; safe to repeat. |
| `igi brief` | Read pinned context, active/ready/blocked tasks, and file alerts. |
| `igi ctx src/main.go` | Read decisions, warnings, tasks, exports, lines, tags, and linked neighbors (works on any node kind). |
| `igi find [query]` | Search (BM25-ranked) or list nodes by `--kind`, `--tag a,b`, `--status`, `--active`. |
| `igi show k:term src/main.go` | Read full records and their edges and attempts (accepts IDs or relative paths). |
| `igi stats` | Summarize graph counts by kind/status, stale/missing files, and active tags. |
| `igi apply --file changes.jsonl` | Apply a batch atomically; stdin also works. |
| `igi apply --dry-run --file changes.jsonl` | Validate without changing state. |
| `igi check --git` | Audit drift, dependencies, and unmapped changed files. |

Reads support `--json`. `brief`, `ctx`, `find`, and `show` support `--budget`;
`ctx` also accepts `--depth`. `find` accepts `--kind`, `--tag` (comma-separated
for AND intersection), `--status`, and `--active` (a query is optional when
filtering). Raise `--budget` if output reports omissions.

## Write examples

One JSON object per line; create edge endpoints before linking them. Omitted
upsert fields preserve existing values. Existing file nodes receive disk hashes.

```json
{"op":"upsert","id":"f:src/main.go","title":"Application entry point","body":"Loads config and starts HTTP server","meta":{"exports":["main","Run"]},"tags":["core"]}
{"op":"upsert","id":"c:route:POST/api/votes","title":"Toggle upvote endpoint","meta":{"lines":"42-88"},"tags":["api"]}
{"op":"upsert","id":"t:auto:fix","title":"Fix startup failure","status":"in_progress","priority":1,"pinned":false}
{"op":"edge","src":"t:auto:fix","rel":"touches","dst":"f:src/main.go"}
{"op":"attempt","task":"t:auto:fix","tried":"Retry initialization","outcome":"Repeated the same failure","file":"src/main.go"}
{"op":"upsert","id":"k:term","title":"Local cache","meta":{"is":"Disposable index","not":"Canonical memory","aliases":["database"]},"pinned":true}
{"op":"edge","src":"k:term","rel":"governs","dst":"f:src/main.go"}
{"op":"edge","src":"t:auto:fix","rel":"relates","dst":"k:term"}
{"op":"upsert","id":"f:src/main.go","add_tags":["needs-update"]}
{"op":"upsert","id":"f:src/main.go","remove_tags":["needs-update"]}
```

Use `t:auto` to generate a task ID, or `t:auto:<ref>` to generate an ID and
reference it later in the same batch.
Task states: `open`, `in_progress`, `blocked`, `done`, `wontfix`; priority `0`–`3`.
File/directory IDs start with `f:` (directories end in `/`), knowledge with `k:`,
decisions with `d:`, contracts with `c:<kind>:<name>`.

```json
{"op":"upsert","id":"d:old","title":"Original choice"}
{"op":"supersede","id":"d:new","replaces":"d:old","title":"Replacement choice","reason":"New evidence"}
{"op":"verify","ids":["f:src/main.go"]}
{"op":"unedge","src":"t:fix","rel":"touches","dst":"f:src/main.go"}
{"op":"upsert","id":"t:fix","status":"done"}
```

Relations:
- `relates`: any two distinct nodes (cross-links tasks, knowledge, decisions, files, contracts).
- `governs`: `k:`/`d:` → `f:`/`c:`/`t:` (inherits down directory prefixes).
- `warns`: `k:` → `f:`/`c:` (tracks per-file `code_hashes`; flags `[PRIOR_CODE]` on drift).
- `touches`: `t:` → `f:`/`c:`.
- `blocks`: `t:blocker` → `t:blocked`.
- `supersedes`: `d:new` → `d:old` (use `supersede` op with `reason`).
- `calls`, `handles`, `reads`, `writes`, `uses`: `f:`/`c:` → `f:`/`c:`.

`unedge` removes an edge. `archive` accepts `ids` (tasks become `wontfix`);
`delete` cascades edges and attempts. Verifying a file also refreshes evidence
for attempts tied to it. Keep records concise: titles <= 1 KiB, bodies <= 8 KiB,
reasons/clarifications/tried <= 512 B, outcomes <= 1 KiB, max 20 tags/node
(no commas), max 2,000 ops / 4 MiB per batch.

Exit codes: `0` success, `1` runtime error, `2` invalid input with no mutation,
`3` audit findings (`check --warn` reports findings with exit `0`).
