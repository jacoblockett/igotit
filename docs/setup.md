# Setup help

Install once with the one-line installer from the [README](../README.md) (or extract a
release archive from [Releases](https://github.com/jacoblockett/igotit/releases) and run
its `install.sh` / `install.ps1`). After installation, manage skills and optional
instructions anytime with **`igi setup`** — no downloaded archive is needed.

The skill is named **igotit**. Its CLI command is **igi**, and project memory lives in `.igi/`.
`igi init` only creates `.igi/`; skills and agent instructions are managed exclusively by `igi setup`.

## Per-project vs. all-projects setup

- **All projects (`--scope user`, default):** Installs the `igotit` skill once in each
  selected agent's global directory so it works everywhere.
- **One project (`--scope project` or `--instructions project`):** Open a terminal
  **inside that project** and run `igi setup`. Project-scoped actions automatically
  target your current working directory — you never need to type a project path.

## Options

With no arguments, `igi setup` runs guided setup and auto-detects installed agents.
Noninteractive examples:

```sh
igi setup install --agents codex,gemini-cli --instructions user --yes
igi setup instructions-add --agents all --instructions project --yes
igi setup instructions-remove --agents all --instructions project --yes
igi setup status
```

On Windows PowerShell, quote comma-separated agent lists, for example `--agents 'codex,gemini-cli'`.

- `--agents`: comma-separated names or `all`: `codex`, `claude-code`, `cursor`,
  `opencode`, `gemini-cli`, `antigravity` (defaults to detected agents).
- `--scope user|project`: where the skill is installed. Defaults to `user`.
- `--instructions none|user|project|both`: optional automatic instruction scope.
  Noninteractive setup defaults to `none`; explicit instruction actions require a scope.
- `--project PATH`: optional override for scripting/CI (defaults to the current working directory).
- `--home PATH`: use an isolated profile, useful for portable installs and testing.
  It does not change the account's real PATH or inherit custom agent roots.
- `--package PATH`: optional extracted release package (otherwise uses the skill files embedded in `igi`).
- `--confirm-manual`: acknowledge a manual instruction action you have actually completed.

Before changing anything, setup lists every file it will write or remove. Shared
instruction files can affect multiple agents. Setup keeps an ownership receipt so
repeated runs, updates, and removal preserve unrelated content. It stops if an
installed file or managed block was edited; reconcile that change before replacing/removing it.

## What goes where

| Agent | User skill directory | Project skill directory |
| --- | --- | --- |
| Codex | `~/.agents/skills/igotit` | `.agents/skills/igotit` |
| Claude Code | `~/.claude/skills/igotit` | `.claude/skills/igotit` |
| Cursor | `~/.cursor/skills/igotit` | `.cursor/skills/igotit` |
| OpenCode | `~/.config/opencode/skills/igotit` | `.opencode/skills/igotit` |
| Gemini CLI | `~/.gemini/skills/igotit` | `.gemini/skills/igotit` |
| Antigravity | `~/.gemini/config/skills/igotit` | `.agents/skills/igotit` |

The same canonical `skills/igotit/` package is used for each target. Setup honors
`CODEX_HOME` (for Codex instructions), `CLAUDE_CONFIG_DIR`, and `XDG_CONFIG_HOME`.
Custom settings that disable an agent's instruction system still need to be addressed in that agent.

- Windows engine: `%LOCALAPPDATA%\Programs\igotit\bin\igi.exe`
- Windows receipt: `%LOCALAPPDATA%\igotit\install.json`
- macOS/Linux engine: `~/.local/bin/igi`
- macOS/Linux receipt: `~/.local/share/igotit/install.json`

## Automatic instructions

Setup adds a marked `<!-- igotit:start -->` / `<!-- igotit:end -->` block or a dedicated
native rule file. Removal affects only that owned content. User and project scopes
are independent: removing a project block does not disable user-wide instructions.

- Codex uses the effective `AGENTS.md` or `AGENTS.override.md`.
- Claude Code uses `CLAUDE.md`.
- OpenCode uses `AGENTS.md` or an already-active `CLAUDE.md` fallback, preserving it.
- Gemini CLI uses its configured context filename (normally `GEMINI.md`).
- Antigravity uses a global always-on rule or project `AGENTS.md` / `GEMINI.md`.
- Cursor project instructions use an always-applied native rule. User rules are a
  manual operation in the application's settings. Setup prints the text; to remove it,
  remove only that marked block. Confirm after completing the action.

Setup avoids creating a new shared `AGENTS.md` that would shadow an existing OpenCode
`CLAUDE.md` fallback. Symlinked targets require manual management.

Uninstall removes selected skills and retains the `igi` binary while other managed
skills or instructions still use it. Use `igi setup status` to inspect what remains.
`.igi/` project memory is never removed by setup.

## If something is missing

- **`igi` is not found:** restart your terminal and agent. Unix PATH is added through
  shell profiles; Windows uses the user environment. Installed skills also contain
  `assets/engine-path.txt` so an agent can use the exact executable path when a GUI
  process still has an old PATH.
- **The skill is missing:** check the selected agent and scope with `igi setup status`,
  then restart the agent. A workspace skill may override a user skill.
- **Instructions are not applying:** check native rule settings, custom roots,
  overrides, and any pending manual steps. Instructions guide the agent; they do not
  install a hook or guarantee compliance by the host.
- **Checksum failure:** re-run the installer or re-download a complete release archive.

## Build from source

Contributors need Go 1.27+. From the repository root:

```sh
go test -race ./...
go run ./cmd/igi-release -tag v1.0.0
```

The second command prepares native packages for that release tag under `.build/releases`.
For a local test, add `-target windows/amd64`, `-target darwin/arm64`, or the matching
`OS/architecture`. Engine builds use CGO disabled; the race detector may need a C compiler.
