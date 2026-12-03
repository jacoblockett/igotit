# igotit

igotit (pronounced the funny way if you want) is a local knowledge, task, and environment graph for AI agents. It lets agents canonicalize, tag, relate, and query decisions, tasks, files, contracts, and debugging history across sessions instead of repeatedly grepping the environment, re-reading full files, or relying on stale markdown documents.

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

## Initialize a project

Navigate to the project you want to track and run:

```sh
cd your-project
igotit init
```

`igotit init` initializes `.igotit/`, installs the `igotit` skill locally in the project, and injects the `igotit` instruction block into the project's `AGENTS.md` or agent-specific rule file.

Supported agents: Codex, Claude Code, Cursor, OpenCode, Gemini CLI, and Antigravity.

## Updating

To update `igotit`, re-run the installation command above. Then run `igotit init --update` to refresh existing skill and agent files.

---

[CLI Reference](docs/CLI_REFERENCE.md) &middot; [MIT License](LICENSE)
