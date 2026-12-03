---
name: igotit
description: Keep persistent project memory, decisions, clarifications, tasks, contracts, and file context across coding sessions using the igotit command. Use when resuming work, planning edits, debugging, or handing off a project that uses igotit.
license: MIT
compatibility: Requires the igotit executable and an agent able to run shell commands.
---

# igotit

If `igotit --version` fails, read `assets/engine-path.txt` if present and run that exact quoted executable path. Otherwise ask the user to install `igotit` or restart their terminal and agent.

## Start or resume

1. Identify the active project root. Reuse an existing ancestor `.igotit/` store. Never initialize the home directory, drive root, or an unrelated parent. Ask if the project root is ambiguous.
2. If the project has no `.igotit/`, run `igotit init --no-skill-file --no-agents-file` in its root.
3. Run `igotit brief` (and `igotit status` to see mapped coverage and active tags) before exploring. Query `igotit search`, `igotit get`, `igotit context`, and `igotit show` before broad codebase greps or full-file reads.

## While working

- Before editing a file, contract, or task, run `igotit context <path-or-id>`.
- Record files (`--exports`, `--lines`, `--body`), contracts, decisions, knowledge, and tasks with `igotit create`, `igotit set`, `igotit tag`, and `igotit relate`, or use `igotit batch` (NDJSON stdin) when applying multiple updates atomically in one call.
- Connect related items across all node kinds with `igotit relate` (`touches`, `blocks`, `governs`, `warns`, `calls`, `handles`, `reads`, `writes`, `uses`, `relates`). Use `igotit tag <id> +tag -tag` to track items for follow-up.
- Record a failed debugging approach with `igotit attempt` when a nontrivial fix fails twice or before handoff.
- When corrected, record a knowledge node with `--is`, `--not`, and `--alias`, linked with `governs`.
- Reverse decisions with `igotit replace <old> <new> --reason "..."`. Promote durable traps with `igotit relate <k-id> <file> --rel warns`.
- Treat `[PRIOR_CODE]` as evidence from an older file version; reassess it rather than ignoring it.

## Finish

Run `igotit check --git`, reconcile changes (using `igotit batch` or direct commands),
and repeat until clean. Use `igotit verify` when a file's role has not changed.
Preserve `.igotit/ledger.jsonl`; `.igotit/cache.db` is disposable.

See [CLI reference](references/cli.md) or run `igotit <command> --help`.
