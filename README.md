# igotit

Give your coding agent a memory that survives the next session: project decisions,
unfinished tasks, file context, contracts, and approaches that already failed.
The skill is named **igotit**; its local command is **igi**.

## Quick Start

### 1. Install `igi`

**macOS / Linux**
```sh
curl -fsSL https://raw.githubusercontent.com/jacoblockett/igotit/main/scripts/install.sh | sh
```

**Windows (PowerShell)**
```powershell
irm https://raw.githubusercontent.com/jacoblockett/igotit/main/scripts/install.ps1 | iex
```

Downloads, verifies, and adds `igi` to your `PATH`. No Go or Node.js required.
Restart your terminal afterward.

### 2. Initialize your project

```sh
cd your-project
igi init
```

`igi init` creates `.igi/` and walks you through two quick options for your coding
agents (Codex, Claude Code, Cursor, OpenCode, Gemini CLI, Antigravity):
- Installing the **igotit** skill locally in the project (or globally at user level;
  automatically noted as optional if you already have it at user level).
- Injecting the **igotit** block into the project's `AGENTS.md` / agent rules so
  agents use it automatically without being reminded.

### 3. Start working

Just start talking to your agent in that project — it reads `AGENTS.md` and uses
**igotit** automatically. Commit `.igi/ledger.jsonl` to share project memory with
your team.

Run `igi setup` anytime to inspect status, update, remove instructions, or uninstall.

[Setup help](docs/setup.md) · [Command reference](skills/igotit/references/cli.md) · [MIT license](LICENSE)
