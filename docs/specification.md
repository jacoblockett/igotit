# `igotit` (`igi`) — Hardened Goal-Mode Build Specification (v1.0)

> **Builder:** OpenAI Codex (Goal Mode)
> **Consumers:** Harness-agnostic (any AI coding agent or human via CLI)
> **Revision:** Installation and integration requirements were replaced by the user-approved public skill plan. Setup is separate from the engine. The original graph and storage contracts below remain applicable.
> **License:** MIT. Corrected by the project owner; the original proprietary / `UNLICENSED` requirement was included by mistake.

---

## 1. Objective & Non-Goals

Build `igi`, a single static Go binary providing a local, language-agnostic **File, Contract, Knowledge, and Task Dependency Graph** stored in `.igi/`.

### Non-Goals (Strictly Out of Scope for v1)
- **No AST / Tree-sitter / regex code parsing** (agents maintain file summaries and contracts explicitly).
- **No `peek` or code-reading commands** (the host harness reads source files).
- **No MCP server in v1** (CLI-only; keep internal service layer clean for future wrapping).
- **No background daemons, file watchers, Docker, Redis, or external services.**
- **No runtime LLM calls, embeddings, or auto-summarization/auto-promotion heuristics.**
- **No git mutations** (`igi` never runs `git commit`, `git push`, or modifies branches).

---

## 2. Tech Stack & Runtime Invariants

- **Language:** Go `1.27+` (CGO disabled, `CGO_ENABLED=0`).
- **Cache Engine:** Pure-Go SQLite via `modernc.org/sqlite` (WAL mode, `PRAGMA busy_timeout = 5000`, `PRAGMA foreign_keys = ON`, FTS5 enabled).
- **Dependencies:** Minimal (stdlib `encoding/json`, `flag` or `cobra`, `modernc.org/sqlite`).
- **Exit Codes:**
  - `0`: Success (or `igi check` clean / `igi check --warn`).
  - `1`: Runtime / I/O / internal error.
  - `2`: Input, CLI flag, or NDJSON batch validation error (zero state mutated).
  - `3`: `igi check` detected drift, missing files, orphaned edges, or dependency cycles.

---

## 3. Storage Contract (`.igi/`)

`.igi/ledger.jsonl` is the **single canonical source of truth**. `.igi/cache.db` is a **pure disposable derived cache**.

| File | Git Status | Contract |
| :--- | :--- | :--- |
| `.igi/ledger.jsonl` | Tracked | Canonical authored state. Deterministic, sorted by `(record_type, id)` so git diffs stay minimal. Written atomically via advisory lockfile (`.igi/.lock`) + temp file + rename. |
| `.igi/cache.db` | Gitignored | Disposable SQLite + FTS5 index derived from `ledger.jsonl`. Stores `meta.ledger_sha256`. On **every** read or write, if `cache.db` is missing or `sha256(ledger.jsonl) != meta.ledger_sha256`, `igi` rebuilds `cache.db` from `ledger.jsonl` before executing. |
| `.igi/.gitignore` | Tracked | Created by `igi init`: ignores `cache.db`, `cache.db-wal`, `cache.db-shm`, `.lock`. |

---

## 4. Unified Data Model

### 4.1 Node Kinds & Logical IDs

All paths normalize to POSIX forward slashes relative to repo root (`apps\api\main.go` and `./apps/api/main.go` → `f:apps/api/main.go`). Reject any path containing `..` or absolute paths with exit `2`. Directory nodes end with `/`.

| Prefix | Kind | Valid Statuses | Required Fields | Optional `meta` Keys |
| :--- | :--- | :--- | :--- | :--- |
| `k:<slug>` | `knowledge` | `active`, `archived` | `id`, `title` | `is`, `not`, `aliases` (`[]string`), `code_hash`, `code_hashes` (`map[string]string`), `lines` |
| `d:<slug>` | `decision` | `active`, `superseded`, `archived` | `id`, `title` | `reason` (required on `supersede`), `lines` |
| `t:<id>` | `task` | `open`, `in_progress`, `blocked`, `done`, `wontfix` | `id`, `title` | `priority` (`0`..`3`, default `2`), `lines` |
| `f:<path>` | `file` | `active`, `archived` | `id`, `title` (1-line role) | `is_dir` (`bool`), `exports` (`[]string`), `sha256`, `mtime_ns`, `lines` |
| `c:<kind>:<name>` | `contract` | `active`, `archived` | `id`, `title` | `contract_kind` (`route`, `table`, `env`, `event`, etc.), `lines` |

- **Auto Task IDs:** Passing `"id": "t:auto"` in `upsert` generates a collision-free 6-char lowercase base36 ID (`t:k8m2p9`) safe across git branches. Passing `"id": "t:auto:<ref>"` also binds that reference for subsequent operations in the same `igi apply` batch.
- **No Knowledge Subtypes:** A `k:` node with `is`/`not` renders as a `[CLARIFY]` block; a `k:` node with a `warns` edge renders as a warning/pitfall.

### 4.2 Unified Edge Contract

| `rel` | Typical `src -> dst` | Inherits Down Dir Prefix? | Behavior |
| :--- | :--- | :--- | :--- |
| `governs` | `d:` / `k:` → `f:` / `c:` / `t:` | **Yes** | Surfaces in `ctx` for target and all descendant files. |
| `warns` | `k:` → `f:` / `c:` | **Yes** | Surfaces as warning in `ctx`; flags `[PRIOR_CODE]` if per-file `code_hashes[dst]` (or `code_hash`) != `disk_sha256`. |
| `supersedes` | `d:new` → `d:old` | No | Marks `d:old` `superseded`; appends 1-line tombstone under `d:new`. |
| `blocks` | `t:blocker` → `t:blocked` | No | Excludes `t:blocked` from `ready` tasks until `t:blocker` is `done`/`wontfix`. |
| `touches` | `t:` → `f:` / `c:` | No | Surfaces active tasks in `ctx <file/contract>` and touched files in `ctx <task>`. |
| `relates` | any → any (distinct) | No | Cross-links any two nodes; traversed in `ctx` up to `--depth` with `via:` labels. |
| `calls`, `handles`, `reads`, `writes`, `uses` | `f:` / `c:` → `f:` / `c:` | No | Traversed in `ctx` up to `--depth` with `via:` labels. |

- **Directory-Prefix Boundary Rule:** `f:apps/web/` matches `f:apps/web/a.ts` and `f:apps/web/sub/b.ts`, and MUST NOT match `f:apps/webhook/a.ts`.

### 4.3 Derived SQLite Schema (`cache.db`)

```sql
PRAGMA journal_mode = WAL;
PRAGMA foreign_keys = ON;
PRAGMA busy_timeout = 5000;

CREATE TABLE meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE nodes (
    id         TEXT PRIMARY KEY,
    kind       TEXT NOT NULL CHECK (kind IN ('knowledge', 'decision', 'task', 'file', 'contract')),
    title      TEXT NOT NULL,
    body       TEXT NOT NULL DEFAULT '',
    status     TEXT NOT NULL DEFAULT 'active',
    priority   INTEGER NOT NULL DEFAULT 2,
    pinned     INTEGER NOT NULL DEFAULT 0,
    meta_json  TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE edges (
    src_id     TEXT NOT NULL,
    dst_id     TEXT NOT NULL,
    rel        TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (src_id, dst_id, rel)
);
CREATE INDEX idx_edges_dst ON edges (dst_id, rel);

CREATE TABLE tags (
    node_id TEXT NOT NULL,
    tag     TEXT NOT NULL,
    PRIMARY KEY (node_id, tag)
);
CREATE INDEX idx_tags_tag ON tags (tag);

CREATE TABLE attempts (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id    TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    tried      TEXT NOT NULL,
    outcome    TEXT NOT NULL,
    file_path  TEXT NOT NULL DEFAULT '',
    code_hash  TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
CREATE INDEX idx_attempts_task ON attempts (task_id);

CREATE VIRTUAL TABLE search_fts USING fts5(
    node_id UNINDEXED,
    kind    UNINDEXED,
    title,
    body,
    extra, -- exports, aliases, is, not, tags
    tokenize = 'porter unicode61'
);
```

- **FTS5 Query Sanitization:** Every user/agent query passed to `search_fts` MUST be safely tokenized/quoted so punctuation (`POST /api/votes`, `c:route:foo`, `zero-ai`, `"unbalanced`) never triggers a SQLite FTS5 syntax error.

---

## 5. CLI Command Contracts

All read commands default to terse plain text and support `--json`. Token estimation uses `ceil(len(bytes) / 4)`. Whenever output is truncated by `--budget`, append a deterministic footer:
`[omitted: <N> <category>, ... — raise --budget or use igi find]`

| Command | Flags | Contract |
| :--- | :--- | :--- |
| `igi init` | None | Creates project memory only: `.igi/ledger.jsonl`, `.igi/.gitignore`, and `.igi/cache.db`. Refuses filesystem roots, `$HOME`, and nested `.igi/` inside an ancestor store (idempotent on an existing root). |
| `igi brief` | `--budget 1000`, `--json` | **Session Boot.** Strict priority eviction order: (1) Pinned `active` nodes (never evicted unless single item exceeds budget), (2) `in_progress` tasks + their `RULED OUT` attempts, (3) `ready` tasks (`open` with zero unfinished `blocks` edges) sorted by `(priority ASC, id ASC)`, (4) explicitly `blocked` tasks, (5) unpinned reversals, (6) `[STALE]` / `[MISSING]` file alerts. |
| `igi ctx <target>` | `--depth 2`, `--budget 1500`, `--json` | **Pre-Edit Context.** Accepts any node ID or raw relative path (auto-normalized to `f:<path>`). Strict priority order: (1) Clarifications (`k:` with `is`/`not` governing target or ancestor dirs), (2) Warnings (`warns` edges + `[PRIOR_CODE]` badge if target hash drifted), (3) Governing active `d:` nodes + tombstones, (4) Active `t:` nodes touching target (or `RULED OUT` attempts if target is a `t:`), (5) Target summary (with `exports`, `lines`, `tags`) + live 1..N hop neighbors with `via:` edge labels and `[STALE]`/`[MISSING]` badges. |
| `igi find [query]` | `--kind`, `--tag`, `--status`, `--active`, `--budget 800`, `--json` | Sanitized FTS5 (BM25-ranked, indexing `node_id`, `title`, `body`, `tags`, `exports`, `aliases`, `is`, `not`, `reason`, and task `attempts`) + filter search. Query is optional when filtering; `--tag` supports comma-separated AND intersection. |
| `igi show <id...>` | `--budget 1500`, `--json` | Returns full bodies, `meta`, tags, edges, and `attempts` for one or more node IDs or relative paths. |
| `igi stats` | `--json` | Summarizes node counts by kind/status, ready tasks, stale/missing files, edge/attempt totals, and active tag counts. |
| `igi apply` | `--file <path>`, `--dry-run`, `--json` | **Single Canonical Write Path.** Reads NDJSON operations from stdin (or `--file`). Validates **all** lines in memory before mutating anything; on any error, prints `line <N>: <reason>` to stderr and exits `2`. Supports `add_tags`/`remove_tags` and `t:auto:<ref>` batch references. |
| `igi check` | `--git`, `--warn`, `--json` | **Unified Integrity & Drift Audit.** Checks: (1) tracked `f:` nodes on disk (`[STALE]` / `[MISSING]`), (2) active `warns` / live-task `attempt` `[PRIOR_CODE]` drift, (3) orphaned edges and orphaned attempts, (4) circular `blocks` dependencies. With `--git`, also runs best-effort `git status --porcelain` (ignoring deleted files and old rename paths) to list unmapped modified files. Exits `3` if any issue found (`0` if `--warn`). |

---

## 6. `igi apply` NDJSON Operation Schema

One JSON object per line. Blank lines ignored.

```json
{"op":"upsert","id":"f:apps/api/votes.go","title":"Idempotent guest & JWT upvote toggles","meta":{"exports":["ToggleVote"]},"tags":["votes"]}
{"op":"upsert","id":"c:route:POST/api/votes","title":"Toggle upvote; Turnstile protected"}
{"op":"upsert","id":"k:term-legacy-votes","title":"Legacy Vote Offset","meta":{"is":"Pre-migration integer offset on posts","not":"Archived votes table","aliases":["old_votes","historical_votes"]}}
{"op":"upsert","id":"t:auto","title":"Fix vote race condition","status":"in_progress","priority":1}
{"op":"supersede","id":"d:vote-toggle-pk","replaces":"d:vote-counter-inc","reason":"Prevent race double-votes","title":"Enforce PK(post_id,end_user_id) toggle","pinned":true}
{"op":"attempt","task":"t:k8m2p9","tried":"Advisory lock per post","outcome":"Deadlocked under concurrent load","file":"apps/api/votes.go"}
{"op":"edge","src":"d:vote-toggle-pk","rel":"governs","dst":"f:apps/api/votes.go"}
{"op":"unedge","src":"t:k8m2p9","rel":"touches","dst":"f:apps/api/old.go"}
{"op":"verify","ids":["f:apps/api/votes.go","k:caddy-race"]}
{"op":"archive","ids":["t:k8m2p9"]}
{"op":"delete","ids":["f:apps/api/deleted.go"]}
```

### Operation Rules
- **`upsert`**: Creates or updates node. Omitted optional fields preserve existing values on update. For `f:` nodes (`is_dir: false`), automatically computes and stores `sha256` + `mtime_ns` from disk if the file exists.
- **`supersede`**: Creates/updates `id` (`d:`), sets `replaces` (`d:`) to `status = 'superseded'`, records `reason`, and adds `(id, replaces, 'supersedes')`. Fails with exit `2` if `replaces` does not exist or `reason` is empty.
- **`attempt`**: Appends a failed hypothesis to `task`. Auto-computes `code_hash` if `file` exists on disk. Promotion of a dead end into a `k:` warning is always an explicit `upsert` + `edge(warns)` by the agent.
- **`verify`**: Re-stamps current disk `sha256`/`mtime_ns` on listed `f:` nodes and refreshes `code_hash` on listed `k:` nodes (from their `warns` target files) without modifying titles/bodies.
- **`delete`**: Removes node and cascades its `edges`, `tags`, and `attempts`.

---

## 7. Public skill and setup

The canonical skill is `skills/igotit/SKILL.md`, with references and an instruction template beside it. These assets are distributed by the separate installer, not embedded into the graph engine. Setup supports user-wide skills by default, optional project skills, and opt-in instruction addition/removal at both scopes. The skill initializes memory automatically on first use in an identified project.

---

## 8. Verification Matrix & Completion Gate

The engine gate is `go test -race ./...` plus a CGO-disabled build under `.build/`.
The separate setup and release gates are documented in [manual releases](releasing.md);
`go run ./cmd/igi-release -tag <release-tag>` builds both executables for the supported release targets.
No build output belongs at the repository root. Automated engine tests verify every case below:

| # | Given | When | Then |
| :--- | :--- | :--- | :--- |
| 1 | Fresh temp dir | `igi init` (run twice) | Creates `.igi/ledger.jsonl`, `.igi/cache.db`, `.igi/.gitignore`; leaves skills and agent instructions untouched. Separate setup tests cover skill installation and idempotent instruction add/remove. |
| 2 | Populated graph | Delete `.igi/cache.db`, run `igi brief` | `cache.db` rebuilds automatically from `ledger.jsonl`; output matches pre-delete state identically. |
| 3 | NDJSON batch with 1 invalid line (line 3) | `igi apply` | Exits `2`, stderr names line `3`, neither `ledger.jsonl` nor `cache.db` is mutated. |
| 4 | Windows/relative paths (`apps\web\a.ts`, `./apps/web/a.ts`, `../escape.go`) | `igi apply` / `igi ctx` | Valid paths normalize to `f:apps/web/a.ts`; `../escape.go` fails with exit `2`. |
| 5 | `d:web-rule` governs `f:apps/web/` | `igi ctx f:apps/web/a.ts` vs `igi ctx f:apps/webhook/a.ts` | `d:web-rule` appears for `apps/web/a.ts` and does **not** appear for `apps/webhook/a.ts`. |
| 6 | `d:new` supersedes `d:old` with `reason` | `igi brief` and `igi ctx` | `d:old` is excluded as standalone; 1-line tombstone appears under `d:new`. |
| 7 | `k:term` with `is`, `not`, `aliases: ["wrong_term"]` | `igi find "wrong_term"` & `igi find "POST /api/votes"` | `k:term` is returned for misnomer search; punctuation query returns `0` without FTS5 syntax error. |
| 8 | Active `t:` with logged `attempt` on `a.go`, then `a.go` modified on disk | `igi ctx t:<id>` & `igi check` | Attempt renders under `RULED OUT` with `[PRIOR_CODE]`; `igi check` exits `3` flagging `[STALE]`; `verify` op clears drift and `igi check` exits `0`. |
| 9 | `t:a` blocks `t:b` (and cycle `t:c <-> t:d`) | `igi brief` & `igi check` | `t:b` excluded from `ready` tasks until `t:a` is `done`; `igi check` exits `3` reporting cycle `t:c <-> t:d`. |
| 10 | 20 nodes exceeding `--budget 120` | `igi brief --budget 120` | Output length stays within budget, pinned items remain intact, and `[omitted: ...]` footer reports exact omitted counts. |
