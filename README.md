# igotit

Give your coding agent a memory that survives the next session: project decisions,
unfinished tasks, file context, and approaches that already failed.
The skill is named **igotit**; its local command is **igi**.

## Install

Download the archive for your OS and processor from
[Releases](https://github.com/jacoblockett/igotit/releases), then extract it.
Run the installer inside the extracted folder:

**macOS / Linux**
```sh
./install.sh
```

**Windows (PowerShell)**
```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\install.ps1
```

The installer adds the command and skill, then asks which agents you use.
Installation defaults to all your projects; you can choose just one instead.
Optional instructions enable automatic use across projects, in a specific project, or both.
No Go or Node.js installation is needed.

Supports Codex, Claude Code, Cursor, OpenCode, Gemini CLI, and Antigravity.
Some instruction settings, including Cursor user rules, need a guided manual step;
the installer tells you when one is pending. Restart your agent after installation.

## Use it

Ask your agent: **“Use the igotit skill while you work on this project.”**

It creates project memory automatically on first use and resumes it next time.
With persistent instructions enabled, you can work normally without naming the skill.
Your project memory lives in `.igi/`; commit its ledger to share it with your team.

## Update or remove

Run the installer again and choose `update`, `instructions-remove`, or `uninstall`.
You can stop automatic use without uninstalling `igi` or its skill. Project memory
and unrelated instructions are preserved. Keep the extracted installer or download it again.

[Setup help](docs/setup.md) · [Command reference](skills/igotit/references/cli.md) · [MIT license](LICENSE)
