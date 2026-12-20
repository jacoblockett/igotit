---
name: igotit
description: >-
  Manage persistent workspace decisions, traps, clarifications, tasks, and
  failed debugging attempts using the igotit CLI. Hooks push path-scoped
  context automatically on file access; use this skill when starting work,
  tracking tasks or blockers, recording settled decisions or traps with
  --scope, enforcing hard invariants with --enforce block, logging failed
  attempts, or running igotit digest before handoff.
---

# igotit

`igotit` stores durable workspace knowledge and task state in `.igotit/ledger.jsonl`. `.igotit/cache.db` is a disposable SQLite FTS5 read index rebuilt automatically. Agent hooks recall relevant decisions automatically when topics are mentioned in prompts, inject path-scoped context before you read or edit files, and enforce `--enforce block` rules deterministically.

If `igotit` is not on `PATH`, ask the user to install `igotit` or restart their terminal and agent. Run `igotit --help` or `igotit <command> --help` for exact flags.

## 1. High-ROI Model

Store only what cannot be read directly from source code:

| Kind | ID format | Statuses | Use for |
| --- | --- | --- | --- |
| **decision** | `d:<slug>` | `active`, `superseded`, `archived` | Settled choices and rejected alternatives with `--scope`. Reverse with `replace`, never overwrite. |
| **knowledge** | `k:<slug>` | `active`, `archived` | Non-obvious traps (`--warn`), invariants, and clarifications (`--is`, `--not`, `--alias`) with `--scope`. |
| **task** | `t:<slug>` | `open`, `in_progress`, `blocked`, `done`, `wontfix` | Actionable work items with priority `0..3` (default `2`) and optional `--scope`. |
| **contract** | `c:<kind>:<name>` | `active`, `archived` | Durable external boundaries (routes, tables, env vars, events) with optional `--scope`. |
| **file** (legacy) | `f:<rel/path>` | `active`, `archived` | Optional legacy node kind. Do not create file nodes for ordinary edits. |

- **Scopes (`--scope`):** Attach exact paths (`internal/auth.go`), directory prefixes (`internal/auth/`), or globs (`web/**/*.ts`). Directory scopes respect path boundaries so `internal/auth/` never matches `internal/authx/`.
- **Hard guards (`--enforce block`):** On decisions or knowledge, `--enforce block` deterministically blocks matching write or edit tool calls via the pre-tool hook. Pair with `--deny-pattern <regex>` to block only edits introducing a forbidden pattern.
- **Attempts and `[PRIOR_CODE]`:** `igotit attempt` logs a failed debugging approach against a task and hashes `--file`. When a file later changes on disk, `igotit` flags the attempt or scoped warning with `[PRIOR_CODE]` so you reassess it.

## 2. Workflow

### Start or resume

```sh
igotit brief
igotit search "token refresh"
```

1. Reuse an existing ancestor `.igotit/` store. If none exists, run `igotit init --no-skill-file --no-agents-file --no-hooks`.
2. Run `igotit brief` to view pinned rules, active and ready tasks, blocked tasks, and active decisions.
3. Let hooks inject path-scoped context automatically as you read or edit files. Run `igotit context <path-or-id>` or `igotit search <query>` when you need manual lookup. Search uses ranked BM25 with relaxed partial matching; pass `--strict` for exact all-term matching.

### Record durable state

```sh
igotit create decision "Use Ed25519 tokens" --body "Rejected HS256 to avoid shared secret rotation." --scope internal/auth/ --enforce block --deny-pattern HS256
igotit create knowledge "Clock skew trap" --warn --body "Allow 30s leeway on token expiry." --scope internal/auth/token.go
igotit create knowledge "Session cache" --is "Disposable SQLite index" --not "Source of truth" --scope internal/store.go
igotit create task "Fix refresh race" --priority 1 --scope internal/auth/token.go
```

- Reverse settled decisions without losing history:

```sh
igotit replace d:old-cache d:new-cache --reason "WAL contention under concurrent readers" --title "Read-only SQLite cache"
```

- Log failed debugging approaches when a nontrivial fix fails twice:

```sh
igotit attempt t:fix-race --tried "Added WAL mode on read connections" --outcome "Triggered SQLITE_BUSY under concurrent readers" --file internal/store.go
```

- Organize tasks and blockers with `relate` and `tag`:

```sh
igotit relate t:step-1 t:step-2
igotit tag t:fix-race +urgent -backlog
```

- Apply multiple updates atomically with `igotit batch` (NDJSON on stdin; validate first with `--dry-run`).

### Finish

```sh
igotit digest
igotit check --git
```

Review `igotit digest` for affected decisions, stale `[PRIOR_CODE]` warnings or attempts, active tasks, and uncovered changed directories. Reconcile stale warnings or attempts with `igotit verify <id>` or `igotit archive <id>`, record only durable decisions or traps, and confirm `igotit check --git` reports `OK`.

## 3. Guardrails

- **Do not** create `file` nodes, export lists, or call edges for ordinary code changes.
- **Do not** hand-edit `.igotit/ledger.jsonl`, `.igotit/cache.db`, or `.igotit/.hook-state.json`.
- **Do not** delete or overwrite reversed decisions; supersede them with `igotit replace`.
- **Do not** ignore `[PRIOR_CODE]` markers or hard-block hook denials.
- **Do not** initialize a home directory, drive root, or unrelated parent directory.