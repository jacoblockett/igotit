# igotit

`igotit` is a local persistent memory, decision, trap, and task engine for AI coding agents. It keeps only high-signal context that does not exist in source code, recalls relevant decisions automatically when topics come up in prompts, and pushes file-scoped rules directly into agent tool loops through deterministic lifecycle hooks.

## What it manages

- **Decisions** with path, directory, or glob scopes and immutable reversal history (`replace`)
- **Traps and clarifications** with file-hash staleness detection (`--warn`, `[PRIOR_CODE]`)
- **Hard write guards** enforced deterministically before edits (`--enforce block`, `--deny-pattern`)
- **Tasks, blockers, and failed debugging attempts** that survive session resets
- **Post-session consolidation** via `igotit digest` over git changes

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

```sh
cd your-project
igotit init
```

`igotit init` creates `.igotit/`, installs the `igotit` skill, injects a minimal instruction block into your agent rule file, and merges deterministic `igotit hook` entries into supported agent hook configs without overwriting existing settings or hooks.

Pass `--no-hooks` to skip hook installation.

Supported agents: Codex, Claude Code, Cursor, OpenCode, Gemini CLI, and Antigravity.

## Upgrading from v1 workspaces

Run a preview first, then apply the lossless reversible migration:

```sh
igotit migrate --dry-run
igotit migrate
```

`migrate` lifts `governs`, `warns`, `touches`, and contract file edges into `meta.scopes`, preserves warning file hashes, promotes handwritten file-node prose to scoped knowledge nodes, archives code-map file nodes without deleting history, backs up the exact original ledger to `.igotit/backups/`, and refreshes skill, instruction, and hook files.

To restore the exact pre-migration ledger at any time:

```sh
igotit migrate --rollback
```

---

[CLI Reference](docs/CLI_REFERENCE.md) &middot; [MIT License](LICENSE)