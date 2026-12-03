Use the installed `igotit` skill for project memory throughout coding work, including when the user does not name it.
Identify the active project root. Reuse an existing ancestor `.igotit/`; otherwise run `igotit init --no-skill-file --no-agents-file` there. Never initialize a home directory, drive root, or unrelated parent.
Run `igotit brief` at session start, query `igotit search` / `igotit context` before broad codebase searches or edits, and record decisions, clarifications, contracts, file roles, tags, tasks, and failed attempts via `igotit`.
Before handoff, run `igotit check --git` and reconcile relevant changes. Preserve existing project memory.
If `igotit` is unavailable on PATH, check the skill's `assets/engine-path.txt` fallback; otherwise ask the user to install `igotit` or restart their agent.
