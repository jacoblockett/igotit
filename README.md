# igotit

Give your coding agent a memory that survives the next session: project decisions,
unfinished tasks, file context, contracts, and approaches that already failed.
The skill is named **igotit**; its local command is **igi**.

## Install

Run one command — no Go, Node.js, or manual archive extraction needed:

**macOS / Linux**
```sh
curl -fsSL https://raw.githubusercontent.com/jacoblockett/igotit/main/scripts/install.sh | sh
```

**Windows (PowerShell)**
```powershell
irm https://raw.githubusercontent.com/jacoblockett/igotit/main/scripts/install.ps1 | iex
```

The installer detects your OS and CPU, verifies the release checksum, installs `igi`
onto your `PATH`, detects your installed coding agents, and sets up the **igotit**
skill across all your projects (with optional automatic instructions). Restart your
agent after installation.

Supports Codex, Claude Code, Cursor, OpenCode, Gemini CLI, and Antigravity.
Some instruction settings, including Cursor user rules, need a guided manual step;
setup tells you when one is pending.

## Use it

Ask your agent: **“Use the igotit skill while you work on this project.”**

It creates project memory automatically on first use and resumes it next time.
With automatic instructions enabled, you can work normally without naming the skill.
Your project memory lives in `.igi/`; commit its ledger to share it with your team.

## Per-project setup, updates, or removal

Run `igi setup` directly from any terminal — no downloaded archive needed.
To add project-scoped skills or `AGENTS.md` instructions to a specific repo, run
`igi setup` **from inside that project's folder**; it targets your current directory
automatically.

Choose `update`, `instructions-add`, `instructions-remove`, `uninstall`, or `status`.
You can stop automatic use without uninstalling `igi` or its skill. Project memory
and unrelated instructions are preserved.

[Setup help](docs/setup.md) · [Command reference](skills/igotit/references/cli.md) · [MIT license](LICENSE)
