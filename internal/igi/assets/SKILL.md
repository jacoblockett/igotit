---
name: igi
description: Use igi (.igi/) for cross-session project memory, tasks, decisions, clarifications, and file/contract context.
---

# `igi` Workflow

1. **Session Start:** Run `igi brief` first. Do not scan raw docs or directory trees before checking `igi brief`.
2. **Pre-Edit:** Run `igi ctx <file-or-contract>` before editing code. Use `igi find <query>` and `igi show <id...>` for targeted lookups.
3. **Mid-Debug:** If a non-trivial fix fails twice (or before ending/handing off a session), immediately record the dead end via `igi apply` (`{"op":"attempt",...}`).
4. **Clarifications & Reversals:**
   - When the user corrects a misunderstanding, record a `k:` node with `meta.is`, `meta.not`, and `meta.aliases`, linked via `governs` to the relevant file/dir/contract.
   - When changing a decision, use `{"op":"supersede",...}` with a concise `reason`.
   - When a solved bug reveals a durable trap, explicitly record a `k:` node linked via `warns`.
5. **Pre-Handoff:** Before concluding a task or session, run `igi check --git` and reconcile all changes in a single `igi apply` call (use `{"op":"verify",...}` for minor edits that didn't change a file's role) until `igi check` exits `0`.
