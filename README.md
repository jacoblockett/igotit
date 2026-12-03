# igotit

igotit (pronounced the funny way if you want) is a local knowledge, task, and codebase graph for AI coding agents. It lets agents canonicalize, tag, relate, and query decisions, tasks, files, contracts, and debugging history across sessions instead of repeatedly grepping the codebase, re-reading full files, or relying on stale markdown documents.

## Installation

### Prebuilt binary

**macOS / Linux**

```sh
curl -fsSL https://raw.githubusercontent.com/jacoblockett/igotit/main/scripts/install.sh | sh
```

**Windows (PowerShell)**

```powershell
irm https://raw.githubusercontent.com/jacoblockett/igotit/main/scripts/install.ps1 | iex
```

Restart your terminal after installing so `igotit` is on your `PATH`.

### Build from source

Requires Go 1.27+.

```sh
git clone https://github.com/jacoblockett/igotit.git
cd igotit
CGO_ENABLED=0 go build -o igotit ./cmd/igotit
```

Move the resulting `igotit` binary onto your `PATH`.

### Initialize a project

Navigate to the project you want to track and run:

```sh
cd your-project
igotit init
```

`igotit init` initializes `.igotit/`, installs the `igotit` skill locally in the project, and injects the `igotit` instruction block into the project's `AGENTS.md` or agent-specific rule file.

Optional flags:
- `--no-skill-file` skips installing the skill file.
- `--no-agents-file` skips injecting the agent instruction block.
- `--user` installs the skill file and agent instruction block at user scope.
- `--update` updates existing skill or agent files that differ from the current version without prompting.
- `--agents LIST` specifies comma-separated agents or `all` (defaults to detected agents).

Re-running `igotit init` in an already-initialized project prompts before updating any differing skill or agent files, or exits with an error if nothing would change.

Supported agents: Codex, Claude Code, Cursor, OpenCode, Gemini CLI, and Antigravity.

## Updating and Uninstall

To update `igotit`, re-run the installation command above. Then run `igotit init --update` (or `igotit init --user --update` for user scope) to refresh existing skill and agent files.

To remove the injected instruction block from a project's agent files without touching project memory:

```sh
igotit remove-agents
```

To remove `igotit` completely, delete the binary:

- macOS / Linux: `~/.local/bin/igotit`
- Windows: `%LOCALAPPDATA%\Programs\igotit\bin\igotit.exe`

---

[CLI Reference](skills/igotit/references/cli.md) · [MIT License](LICENSE)
