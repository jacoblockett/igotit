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
| `init [--no-skill-file] [--no-agents-file] [--user] [--update]` | Initialize `.igotit/`, skill file, and agent instructions. |
| `add-agents [--agents LIST] [--scope project\|user] [--skill]` | Inject `igotit` instructions into agent files. |
| `remove-agents [--agents LIST] [--scope project\|user]` | Remove injected `igotit` instructions from agent files. |
| `create file <PATH> <TITLE> ...` | Track a file or directory node. |
| `create contract <KIND:NAME> <TITLE> ...` | Create a contract node. |
| `create knowledge <TITLE> ...` | Create a knowledge or clarification node. |
| `create decision <TITLE> ...` | Create a decision node. |
| `create task <TITLE> ...` | Create a task node. |
| `set <ID> <PROPERTY> <VALUE>` | Set a property on a node. |
| `tag <ID> <+TAG\|-TAG>...` | Add or remove tags on a node. |
| `relate <SOURCE> <TARGET>... [--rel REL]` | Add inferred or explicit relationships. |
| `unrelate <SOURCE> <TARGET>... [--rel REL]` | Remove relationships. |
| `replace <OLD> <NEW> --reason <TEXT> ...` | Supersede a decision, preserving history. |
| `attempt <TASK> --tried <TEXT> --outcome <TEXT> [--file PATH]` | Record a failed debugging attempt. |
| `verify <ID-OR-PATH>...` | Refresh disk hashes on files or warnings. |
| `archive <ID-OR-PATH>...` | Archive nodes. |
| `delete <ID-OR-PATH>...` | Delete nodes and cascade edges and attempts. |
| `batch [--file PATH] [--dry-run]` | Apply atomic NDJSON operations from stdin or file. |
| `brief [--budget N] [--json]` | Show pinned items, active/ready/blocked tasks, and alerts. |
| `get <KIND> [--status STATUS] [--tag TAG] [--ready] [--all]` | List matching node IDs. |
| `show <ID-OR-PATH>... [--budget N] [--json]` | Show full node data, edges, and attempts. |
| `context <ID-OR-PATH> [--depth N] [--budget N] [--json]` | Show governing rules, warnings, tasks, and graph context. |
| `search <QUERY> [--kind KIND] [--tag TAG] [--all]` | Search nodes. |
| `status [--json]` | Show graph counts, drift summary, and active tags. |
| `check [--git] [--warn] [--json]` | Validate graph invariants and disk or git drift. |
