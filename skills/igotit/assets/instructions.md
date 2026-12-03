Use the installed `igotit` skill for project memory throughout coding work, including when the user does not name it. The CLI command is `igi`.
Identify the active project root. Reuse an existing ancestor `.igi/`; otherwise run `igi init --quiet` there. Never initialize a home directory, drive root, or unrelated parent.
Run `igi brief` at session start, query `igi search` / `igi context` before broad codebase searches or edits, and record decisions, clarifications, contracts, file roles, tags, tasks, and failed attempts via `igi`.
Before handoff, run `igi check --git` and reconcile relevant changes. Preserve existing project memory.
If `igi` is unavailable on PATH, check the skill's `assets/engine-path.txt` fallback; otherwise ask the user to install `igi` or restart their agent.
