## igotit

`igotit` is this workspace's persistent memory, decision, trap, and task engine. Installed agent hooks automatically recall relevant decisions when topics come up in conversation, inject path-scoped context on file access, and enforce hard write guards.

- `igotit brief`: Load active tasks, failed attempts, pinned rules, and active decisions at session start.
- Record only durable artifacts that do not exist in code: tasks, failed debugging attempts, settled decisions with `--scope`, and non-obvious traps with `--warn --scope`.
- `igotit digest`: Review affected decisions, stale warnings, and uncovered changes before handoff.

Do not mirror the codebase with `file` nodes or hand-edit `.igotit/`. Use `igotit` skill commands for structured updates and `igotit replace` to reverse decisions without losing history.