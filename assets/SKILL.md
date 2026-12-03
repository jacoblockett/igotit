---
name: igotit
description: >-
  Manage persistent workspace memory, tasks, decisions, contracts, knowledge,
  and file context using the igotit CLI. Use throughout any task in an igotit
  workspace (even when not explicitly named): when starting or resuming work,
  orienting before searches or edits, tracking tasks and blockers, recording
  decisions or user corrections, logging failed debugging attempts, or
  reconciling changes before handoff.
---

# igotit

`igotit` is a local knowledge, task, and environment graph stored in `.igotit/` at the workspace root. `.igotit/ledger.jsonl` is the canonical store; `.igotit/cache.db` is a disposable read index rebuilt automatically when needed.

If `igotit` is not on `PATH`, ask the user to install `igotit` or restart their terminal and agent. For full command flags and syntax, run `igotit --help` or `igotit <command> --help`.

## 1. Canonical model

| Kind | ID format | Statuses | Use for |
| --- | --- | --- | --- |
| **file** | `f:<rel/path>` | `active`, `archived` | Tracked files or directories (`--exports`, `--lines`, role summary). |
| **contract** | `c:<kind>:<name>` | `active`, `archived` | Durable interfaces and boundaries (routes, tables, env vars, events, symbols). |
| **knowledge** | `k:<slug>` | `active`, `archived` | Facts, invariants, traps, and user clarifications (`--is`, `--not`, `--alias`). |
| **decision** | `d:<slug>` | `active`, `superseded`, `archived` | Choices with rationale; reversed with `replace`, never overwritten. |
| **task** | `t:<slug>` | `open`, `in_progress`, `blocked`, `done`, `wontfix` | Actionable work items with priority `0..3` (default `2`). |

- **Raw paths:** Commands that accept `<ID-OR-PATH>` normalize a relative path like `src/auth.go` to `f:src/auth.go`.
- **Ready work:** `igotit get tasks --ready` returns `open` tasks that have no open `blocks` edges pointing to them.
- **Attempts & `[PRIOR_CODE]`:** `igotit attempt` logs a failed debugging approach against a task and hashes the optional `--file`. When that file later changes on disk, `igotit` flags the attempt as `[PRIOR_CODE]` so you reassess it instead of assuming it still applies.

## 2. Relations

Use `igotit relate <SRC> <DST>... [--rel REL]` to link nodes. Omit `--rel` to use the inferred default.

| Relation | Direction (`src -> dst`) | Meaning |
| --- | --- | --- |
| `blocks` | `task -> task` (default) | `src` must finish before `dst` is ready. |
| `touches` | `task -> file \| contract` (default) | Task modifies or depends on the target. |
| `governs` | `knowledge \| decision -> file \| contract \| task` (default) | Rule or decision constrains the target. |
| `warns` | `knowledge -> file \| contract \| task` | Durable trap or footgun to surface in `context`. |
| `calls`, `handles`, `reads`, `writes`, `uses` | `file \| contract -> file \| contract` | Structural dependency between files and contracts. |
| `relates` | any `->` any (fallback default) | General association. |

## 3. Workflow

### Start or resume

```sh
igotit brief
igotit status
igotit context src/auth.go
igotit search "token refresh"
```

1. Reuse an existing ancestor `.igotit/` store. If the workspace has none, run `igotit init --no-skill-file --no-agents-file` in the workspace root.
2. Run `igotit brief` first (and `igotit status` for coverage and active tags).
3. Query `igotit context <path-or-id>`, `igotit search <query>`, `igotit get <kind>`, or `igotit show <id>` before broad searches or full-file reads.

### While working

- Always run `igotit context <path-or-id>` before changing a tracked file, contract, or task.
- Record durable facts as you learn them:

```sh
igotit create file internal/auth.go "Token validation and session lookup" --exports Validate,Refresh --lines 1-140
igotit create contract route:/api/login "Password login endpoint" --relate internal/auth.go
igotit create knowledge "Session cache is disposable" --is "Rebuildable from ledger" --not "Source of truth" --relate internal/store.go
igotit create decision "Use SQLite read cache" --body "Keeps queries fast without duplicating canonical state." --pin
igotit create task "Fix refresh race" --priority 1 --relate internal/auth.go
```

- Link and organize with `relate` and `tag`:

```sh
igotit relate k:trap-lock internal/store.go --rel warns
igotit tag t:fix-race +urgent -backlog
```

- Reverse decisions without losing history:

```sh
igotit replace d:old-cache d:new-cache --reason "WAL contention under concurrent readers" --title "Read-only SQLite cache"
```

- Log failed debugging approaches when a nontrivial fix fails twice or before handoff:

```sh
igotit attempt t:fix-race --tried "Added WAL mode on read connections" --outcome "Triggered SQLITE_BUSY under concurrent readers" --file internal/store.go
```

- Apply multiple updates atomically with `igotit batch` (NDJSON on stdin; supports `upsert`, `supersede`, `attempt`, `edge`, `unedge`, `verify`, `archive`, `delete`, and `t:auto:<ref>` placeholders; verify first with `--dry-run`).

### Finish

```sh
igotit check --git
```

Reconcile any reported drift or unmapped changes (using `igotit create`, `set`, `batch`, or `igotit verify <path>` when a file changed on disk without changing its role), then re-run `igotit check --git` until it prints `OK`.

## 4. Guardrails

- **Do not** orient yourself with broad searches or full-file reads before checking `igotit`.
- **Do not** hand-edit `.igotit/ledger.jsonl` or `.igotit/cache.db`.
- **Do not** paste full files or long essays into node bodies; record concise roles, invariants, and decisions.
- **Do not** delete or overwrite reversed decisions; supersede them with `igotit replace`.
- **Do not** ignore `[PRIOR_CODE]` markers or hand off with `igotit check --git` failing.
- **Do not** initialize a home directory, drive root, or unrelated parent directory.
