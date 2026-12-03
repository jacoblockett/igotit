# Commands used by the igotit skill

Run from the project or a subdirectory. Graph paths always refer to the project root.

| Command | Use |
| --- | --- |
| `igi --version` | Check engine availability and version. |
| `igi init` | Create an empty project memory store; safe to repeat. |
| `igi brief` | Read pinned context, active tasks, ready work, and file alerts. |
| `igi ctx src/main.go` | Read decisions, warnings, tasks, and neighboring file context. |
| `igi find "query"` | Search titles, bodies, aliases, exports, and tags. |
| `igi show k:term t:fix` | Read full records and their edges and attempts. |
| `igi apply --file changes.jsonl` | Apply a batch atomically; stdin also works. |
| `igi apply --dry-run --file changes.jsonl` | Validate without changing state. |
| `igi check --git` | Audit drift, dependencies, and unmapped changed files. |

Reads support `--json`. `brief`, `ctx`, `find`, and `show` support `--budget`;
context also accepts `--depth`. Raise the budget if output reports omissions.

## Write examples

One JSON object per line; create edge endpoints before linking them. Omitted
upsert fields preserve existing values. Existing file nodes receive disk hashes.

```json
{"op":"upsert","id":"f:src/main.go","title":"Application entry point"}
{"op":"upsert","id":"t:fix","title":"Fix startup failure","status":"in_progress","priority":1}
{"op":"edge","src":"t:fix","rel":"touches","dst":"f:src/main.go"}
{"op":"attempt","task":"t:fix","tried":"Retry initialization","outcome":"Repeated the same failure","file":"src/main.go"}
{"op":"upsert","id":"k:term","title":"Local cache","meta":{"is":"Disposable index","not":"Canonical memory","aliases":["database"]}}
{"op":"edge","src":"k:term","rel":"governs","dst":"f:src/main.go"}
```

Use `t:auto` to generate a task ID; use the returned ID in later batches.
Task states: `open`, `in_progress`, `blocked`, `done`, `wontfix`; priority `0`–`3`.
File/directory IDs start with `f:` (directories end in `/`), knowledge with `k:`,
decisions with `d:`, contracts with `c:<kind>:<name>`.

```json
{"op":"upsert","id":"d:old","title":"Original choice"}
{"op":"supersede","id":"d:new","replaces":"d:old","title":"Replacement choice","reason":"New evidence"}
{"op":"verify","ids":["f:src/main.go"]}
{"op":"upsert","id":"t:fix","status":"done"}
```

Relations: `governs`, `warns`, `touches`, `blocks`, `calls`, `handles`, `reads`,
`writes`, `uses`, `relates`, `supersedes`. `blocks` points from blocker to blocked
task. `archive` accepts `ids` (tasks become `wontfix`); `delete` cascades edges and attempts.
Verifying a file also refreshes evidence for attempts tied to it. Use separate
warning knowledge nodes for independent file versions.

Exit codes: `0` success, `1` runtime error, `2` invalid input with no mutation,
`3` audit findings (`check --warn` reports findings with exit `0`).
