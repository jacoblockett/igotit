# igotit

Give your coding agent a memory that survives the next session: project decisions,
unfinished tasks, file context, contracts, and approaches that already failed.
The skill is named **igotit**; its local command is **igi**.

## Quick Start

### 1. Install `igi` (once)

**macOS / Linux**
```sh
curl -fsSL https://raw.githubusercontent.com/jacoblockett/igotit/main/scripts/install.sh | sh
```

**Windows (PowerShell)**
```powershell
irm https://raw.githubusercontent.com/jacoblockett/igotit/main/scripts/install.ps1 | iex
```

This installs `igi` onto your `PATH`, detects your coding agents (Codex, Claude Code,
Cursor, OpenCode, Gemini CLI, Antigravity), and sets up the **igotit** skill across
all your projects (with optional automatic instructions). Restart your agent afterward.

### 2. Per-project setup (optional)

Global install already works across every project. If you also want project-scoped
skills or `AGENTS.md` instructions checked into a specific repo, run `igi setup` from
inside that project:

```sh
cd your-project
igi setup
```

`igi setup` targets your current directory automatically and also handles `update`,
`instructions-add`, `instructions-remove`, `uninstall`, and `status`.

### 3. Use it

Ask your agent: **“Use the igotit skill while you work on this project.”**

It initializes `.igi/` automatically on first use and resumes it next time. With
automatic instructions enabled, you can work normally without naming the skill.
Commit `.igi/ledger.jsonl` to share project memory with your team.

[Setup help](docs/setup.md) · [Command reference](skills/igotit/references/cli.md) · [MIT license](LICENSE)
