# Setup help

1. Install `igi` onto your `PATH` with the one-line installer in the [README](../README.md)
   (or download an archive from [Releases](https://github.com/jacoblockett/igotit/releases)
   and run its `install.sh` / `install.ps1`).
2. `cd` into your project and run **`igi init`**. It creates `.igi/` and offers to:
   - Install the `igotit` skill locally in the project (or globally at user level; marked
     optional if already installed at user level).
   - Inject the `igotit` block into the project's `AGENTS.md` / native agent rules so
     agents use `igotit` automatically.
3. Start working with your agent.

When run non-interactively or with `igi init --quiet`, `igi init` only creates `.igi/`
without prompting. Use **`igi setup`** anytime for maintenance (`status`, `update`,
`instructions-add`, `instructions-remove`, `uninstall`).

## `igi setup` options

```sh
igi setup status
igi setup instructions-remove --agents all --instructions project --yes
igi setup uninstall --agents all --scope user --yes
```

On Windows PowerShell, quote comma-separated agent lists, for example `--agents 'codex,gemini-cli'`.

- `--agents`: comma-separated names or `all`: `codex`, `claude-code`, `cursor`,
  `opencode`, `gemini-cli`, `antigravity` (defaults to detected agents).
- `--scope user|project`: where the skill is installed. Defaults to `user`.
- `--instructions none|user|project|both`: optional automatic instruction scope.
- `--project PATH`: optional override for scripting/CI (defaults to the current directory).
- `--home PATH`: isolated profile for portable installs and testing.
- `--confirm-manual`: acknowledge a manual instruction action you have completed.

Before changing files, `igi setup` lists what will change and tracks ownership in a
receipt so updates and removal preserve unrelated content. It stops if a managed file
or block was hand-edited.

## What goes where

| Agent | User skill directory | Project skill directory |
| --- | --- | --- |
| Codex | `~/.agents/skills/igotit` | `.agents/skills/igotit` |
| Claude Code | `~/.claude/skills/igotit` | `.claude/skills/igotit` |
| Cursor | `~/.cursor/skills/igotit` | `.cursor/skills/igotit` |
| OpenCode | `~/.config/opencode/skills/igotit` | `.opencode/skills/igotit` |
| Gemini CLI | `~/.gemini/skills/igotit` | `.gemini/skills/igotit` |
| Antigravity | `~/.gemini/config/skills/igotit` | `.agents/skills/igotit` |

Setup honors `CODEX_HOME` (for Codex instructions), `CLAUDE_CONFIG_DIR`, and `XDG_CONFIG_HOME`.

- Windows engine: `%LOCALAPPDATA%\Programs\igotit\bin\igi.exe`
- Windows receipt: `%LOCALAPPDATA%\igotit\install.json`
- macOS/Linux engine: `~/.local/bin/igi`
- macOS/Linux receipt: `~/.local/share/igotit/install.json`

## Automatic instructions

Setup adds a marked `<!-- igotit:start -->` / `<!-- igotit:end -->` block or a dedicated
native rule file. Removal affects only that owned content.

- Codex uses `AGENTS.md` or `AGENTS.override.md`.
- Claude Code uses `CLAUDE.md`.
- OpenCode uses `AGENTS.md` or an already-active `CLAUDE.md` fallback.
- Gemini CLI uses its configured context filename (normally `GEMINI.md`).
- Antigravity uses a global always-on rule or project `AGENTS.md` / `GEMINI.md`.
- Cursor project instructions use an always-applied native rule; Cursor user rules
  require a manual step in Cursor settings.

`.igi/` project memory is never removed by `igi setup uninstall`.

## Troubleshooting

- **`igi` not found:** restart your terminal and agent. Installed skills also include
  `assets/engine-path.txt` as a fallback when a GUI agent has a stale PATH.
- **Skill or instructions missing:** run `igi setup status` to inspect installed scopes,
  then restart your agent.

## Build from source

Contributors need Go 1.27+. From the repository root:

```sh
go test -race ./...
go run ./cmd/igi-release -tag v1.0.0
```
