---
name: igotit
description: Keep persistent project memory, decisions, clarifications, tasks, contracts, and file context across coding sessions using the igi command. Use when resuming work, planning edits, debugging, or handing off a project that uses igotit.
license: MIT
compatibility: Requires the igi executable and an agent able to run shell commands.
---

# igotit

The skill is named `igotit`; its command is `igi`. If `igi --version` fails, read
`assets/engine-path.txt` if present and run that exact quoted executable path.
Otherwise ask the user to install `igi` or restart their terminal and agent.

## Start or resume

1. Identify the active project root. Reuse an existing ancestor `.igi/` store. Never initialize the home directory, drive root, or an unrelated parent. Ask if the project root is ambiguous.
2. If the project has no `.igi/`, run `igi init --quiet` in its root.
3. Run `igi brief` (and `igi status` to see mapped coverage and active tags) before exploring. Query `igi search`, `igi get`, `igi context`, and `igi show` before broad codebase greps or full-file reads.

## While working

- Before editing a file, contract, or task, run `igi context <path-or-id>`.
- Record files (`--exports`, `--lines`, `--body`), contracts, decisions, knowledge, and tasks with `igi create`, `igi set`, `igi tag`, and `igi relate` — or use `igi batch` (NDJSON stdin) when applying multiple updates atomically in one call.
- Connect related items across all node kinds with `igi relate` (`touches`, `blocks`, `governs`, `warns`, `calls`, `handles`, `reads`, `writes`, `uses`, `relates`). Use `igi tag <id> +tag -tag` to track items for follow-up.
- Record a failed debugging approach with `igi attempt` when a nontrivial fix fails twice or before handoff.
- When corrected, record a knowledge node with `--is`, `--not`, and `--alias`, linked with `governs`.
- Reverse decisions with `igi replace <old> <new> --reason "..."`. Promote durable traps with `igi relate <k-id> <file> --rel warns`.
- Treat `[PRIOR_CODE]` as evidence from an older file version; reassess it rather than ignoring it.

## Finish

Run `igi check --git`, reconcile changes (using `igi batch` or direct commands),
and repeat until clean. Use `igi verify` when a file's role has not changed.
Preserve `.igi/ledger.jsonl`; `.igi/cache.db` is disposable.

See [CLI reference](references/cli.md) or run `igi <command> --help`.
