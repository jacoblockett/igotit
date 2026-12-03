---
name: igotit
description: Keep persistent project memory, decisions, clarifications, tasks, and file context across coding sessions using the igi command. Use when resuming work, planning edits, debugging, or handing off a project that uses igotit.
license: MIT
compatibility: Requires the igi executable and an agent able to run shell commands.
---

# igotit

The skill is named `igotit`; its command is `igi`. Keep useful project context between sessions. The engine is installed separately;
this skill contains instructions and references. If `igi --version` fails, read
`assets/engine-path.txt` if present (written by the installer) and try that exact
executable path, quoted for the shell. Use that path for subsequent commands when
needed. Otherwise ask the user to run the installer or restart their terminal and agent.
Do not claim that installing this skill alone installed the engine or persistent instructions.

## Start or resume

1. Identify the active project root from the agent's workspace or repository. Reuse an existing ancestor `.igi/` store. Never initialize the home directory, drive root, or an unrelated parent merely because the agent started there. Ask for the project location if it is ambiguous.
2. If the project has no `.igi/`, run `igi init` in its root automatically. This creates empty memory; it does not scan or summarize the project.
3. Run `igi brief` (and `igi stats` to see mapped coverage and active tags) before exploring the project. Query `igi find` (by text, `--kind`, `--tag`, `--status`, or `--active`) and `igi ctx` / `igi show` **before** broad codebase greps or full-file reads. An empty memory store is normal on first use: record useful context as the work progresses.

## While working

- Before editing a file, contract, or task, run `igi ctx <relative-path-or-id>`.
- Use `igi apply` to record tasks, file roles (with `meta.exports` and concise `body` summaries), contracts (`c:<kind>:<name>`), decisions, and knowledge explicitly so future sessions can answer questions from the graph instead of re-reading source files. Paths are relative to the project root, including when the shell is in a subdirectory.
- Connect related items across the graph: use `touches`/`blocks` for tasks, `calls`/`handles`/`reads`/`writes`/`uses` for file/contract dependencies, `governs` for rules over files/contracts/tasks, and `relates` to link any two nodes (e.g., tasks to knowledge or decisions).
- Use `add_tags` / `remove_tags` on `upsert` to tag nodes for follow-up or tracking (e.g. `needs-update`, `tech-debt`) without overwriting existing tags. Use `t:auto:<ref>` to create and link a task in one batch.
- Record a failed debugging approach with an `attempt` operation when a nontrivial fix fails twice, and before a handoff. Keep its reason and outcome useful to the next session.
- When corrected, record a knowledge node with `meta.is`, `meta.not`, and aliases, linked with `governs` to the relevant files, directories, contracts, or tasks.
- Reverse decisions with `supersede` and a reason. Promote a durable debugging trap into a knowledge node with `warns` explicitly.
- Treat `[PRIOR_CODE]` as evidence from a different file version. Keep the failed hypothesis; reassess it rather than silently treating it as current.

## Finish

Run `igi check --git`, reconcile relevant changes through one `igi apply` batch,
and repeat the audit until clean. Use `verify` to acknowledge current file evidence
when the role has not changed. Preserve `.igi/ledger.jsonl`; its SQLite cache is disposable.

See [commands and examples](references/cli.md). Persistent agent instructions are
optional and are added or removed by the separate installer, never by the engine.
