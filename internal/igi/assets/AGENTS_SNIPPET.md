<!-- igi:start -->
## Project Memory (`igi`)
This repository uses `igi` (`.igi/`) for cross-session memory, tasks, and codebase context.
1. Start every session by running `igi brief`.
2. Before editing a file, run `igi ctx <path>` to load governing decisions, clarifications, warnings, and contracts.
3. Record failed debugging hypotheses immediately via `igi apply` (`attempt` op).
4. Before finishing a task or ending a session, run `igi check --git` and reconcile state in one `igi apply` call.
<!-- igi:end -->
