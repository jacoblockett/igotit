Use the installed `igotit` skill for project memory throughout coding work, including when the user does not name it. The skill's command is `igi`.
Identify the active project root. Reuse an existing ancestor `.igi/`; otherwise run `igi init` there automatically. Do not initialize a home directory, drive root, or unrelated parent. Ask if the project root is ambiguous.
Run `igi brief` at session start, query `igi find` / `igi ctx` before broad codebase searches or edits, and record decisions, clarifications, contracts, file roles, tags, tasks, and failed debugging approaches through `igi apply`.
Before handoff, run `igi check --git` and reconcile relevant changes. Preserve existing project memory.
If `igi` is unavailable on PATH, check the skill's `assets/engine-path.txt` fallback; otherwise ask the user to run the separate installer or restart the agent. Installing the skill alone does not install its engine or these instructions.
