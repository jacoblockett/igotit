# Igotit CLI reference

```text
igotit [--path PATH] <command>
```

Use `igotit --help`, `igotit <command> --help`, or `igotit -v` / `igotit --version` for exact syntax.

## Global options

| Option | Purpose |
| --- | --- |
| `--path PATH` | Project root or `.igotit` directory. Defaults to the current folder or a parent folder containing `.igotit`. |

## Commands

| Command | Purpose |
| --- | --- |
| `init [--no-skill-file] [--no-agents-file] [--no-hooks] [--user] [--update] [--agents LIST]` | Initialize `.igotit/`, skill file, agent instructions, and JIT hooks. |
| `add-agents [--agents LIST] [--user] [--no-hooks]` | Inject `igotit` instructions and hooks into agent configs. |
| `remove-agents [--agents LIST] [--user] [--no-hooks]` | Remove `igotit` instructions and hooks while preserving user config. |
| `create decision <TITLE> [--scope PATH]... [--enforce warn\|block] [--deny-pattern REGEX] ...` | Create a decision node. |
| `create knowledge <TITLE> [--scope PATH]... [--warn] [--enforce warn\|block] [--deny-pattern REGEX] ...` | Create a knowledge, trap, or clarification node. |
| `create task <TITLE> [--scope PATH]... [--priority 0..3] [--status STATUS] ...` | Create a task node. |
| `create contract <KIND:NAME> <TITLE> [--scope PATH]... ...` | Create a contract node. |
| `create file <PATH> <TITLE> ...` | Legacy command to track a file or directory node. |
| `set <ID> <PROPERTY> <VALUE>` | Set a property including `scopes`, `warn`, `enforce`, and `deny_pattern`. |
| `tag <ID> <+TAG\|-TAG>...` | Add or remove tags on a node. |
| `relate <SOURCE> <TARGET>... [--rel REL]` | Add inferred or explicit relationships. |
| `unrelate <SOURCE> <TARGET>... [--rel REL]` | Remove relationships. |
| `replace <OLD> <NEW> --reason <TEXT> ...` | Supersede a decision, preserving history. |
| `attempt <TASK> --tried <TEXT> --outcome <TEXT> [--file PATH]` | Record a failed debugging attempt. |
| `verify <ID-OR-PATH>...` | Refresh disk hashes on scoped warnings, warning edges, or legacy files. |
| `archive <ID-OR-PATH>...` | Archive nodes. |
| `delete <ID-OR-PATH>...` | Delete nodes and cascade edges and attempts. |
| `batch [--file PATH] [--dry-run]` | Apply atomic NDJSON operations from stdin or file. |
| `brief [--budget N] [--json]` | Show pinned items, tasks, active decisions index, and alerts. |
| `get <KIND> [--status STATUS] [--tag TAG] [--ready] [--unscoped] [--all]` | List matching node IDs. |
| `show <ID-OR-PATH>... [--budget N] [--json]` | Show full node data, edges, and attempts. |
| `context <ID-OR-PATH> [--depth N] [--budget N] [--json]` | Show scoped and edge-linked rules, warnings, tasks, and context. |
| `search <QUERY> [--kind KIND] [--tag TAG] [--all] [--strict]` | Ranked BM25 search with relaxed partial matching unless `--strict`. |
| `status [--json]` | Show graph counts, drift summary, and active tags. |
| `check [--git] [--require-mapped] [--warn] [--json]` | Validate invariants, stale hashes, and cycles. Use `--require-mapped` to enforce file nodes for git changes. |
| `hook [pre-tool\|prompt\|session-start\|pre-invocation] [--agent AGENT] [--budget N]` | Deterministic topic recall on prompts, JIT file context injection, and hard write guard handler. |
| `digest [--since REF] [--json]` | Post-session consolidation report over git changes. |
| `migrate [--dry-run] [--rollback [BACKUP]] [--keep-files] [--prune-archived-files] [--graph-only] [--agents LIST] [--user] [--json]` | Lossless reversible migration from v1 graphs to scoped JIT memory. |

## Hook exit behavior

- Missing `.igotit/` or unparseable stdin fails open with `{}` and exit code `0`.
- Advisory context injection is deduplicated per session in `.igotit/.hook-state.json`.
- Hard blocks (`--enforce block`) are never deduplicated. Claude Code, Gemini CLI, Cursor, and Antigravity return structured JSON deny responses with exit code `0`; Codex prints the reason to `stderr` and exits `2`.