# Setup help

Use the installer from an extracted release package. `install.sh` and `install.ps1`
launch the separate `igi-setup` program bundled alongside the engine. That program
is used only for setup; it is not installed as part of the runtime engine.
The graph executable never installs skills or changes agent instructions.
The skill is named **igotit**. It uses the **igi** command to manage project memory.

## Options

With no arguments, the installer asks what you want to do. Noninteractive example:

```sh
./install.sh install --agents codex,gemini-cli --instructions user --yes
./install.sh instructions-add --agents all --instructions project --project /path/to/repo --yes
./install.sh instructions-remove --agents all --instructions project --project /path/to/repo --yes
./install.sh status
```

On Windows, pass the same arguments after `-File .\install.ps1` in the README's
PowerShell command. Quote comma-separated agent lists, for example
`--agents 'codex,gemini-cli'`, and use quoted absolute Windows paths for `--project`.

- `--agents`: comma-separated names or `all`: `codex`, `claude-code`, `cursor`,
  `opencode`, `gemini-cli`, `antigravity`.
- `--scope user|project`: where the skill is installed. Defaults to `user`.
- `--instructions none|user|project|both`: optional instruction scope.
  Noninteractive setup defaults to `none`; explicit instruction actions require a scope.
- `--project PATH`: required for project skill or instruction setup/removal.
- `--home PATH`: use an isolated profile, useful for portable installs and testing.
  It does not change the account's real PATH or inherit custom agent roots.
- `--package PATH`: use a different extracted release package.
- `--confirm-manual`: acknowledge a manual instruction action you have actually completed.

The final confirmation lists files that will change. Shared instruction files can
affect multiple agents. The installer keeps an ownership receipt so repeated setup,
updates, and removal can preserve unrelated content. It stops if an installed file
or managed block was edited; reconcile that change before replacing/removing it.

## What goes where

| Agent | User skill directory | Project skill directory |
| --- | --- | --- |
| Codex | `~/.agents/skills/igotit` | `.agents/skills/igotit` |
| Claude Code | `~/.claude/skills/igotit` | `.claude/skills/igotit` |
| Cursor | `~/.cursor/skills/igotit` | `.cursor/skills/igotit` |
| OpenCode | `~/.config/opencode/skills/igotit` | `.opencode/skills/igotit` |
| Gemini CLI | `~/.gemini/skills/igotit` | `.gemini/skills/igotit` |
| Antigravity | `~/.gemini/config/skills/igotit` | `.agents/skills/igotit` |

The same canonical `skills/igotit/` package is used for each target. The installer
honors `CODEX_HOME` (for Codex instructions), `CLAUDE_CONFIG_DIR`, and
`XDG_CONFIG_HOME`. Custom settings that disable an agent's instruction system
still need to be addressed in that agent.

Windows engine: `%LOCALAPPDATA%\Programs\igi\bin\igi.exe`.
Windows receipt: `%LOCALAPPDATA%\igi\install.json`.
macOS/Linux engine: `~/.local/bin/igi`.
macOS/Linux receipt: `~/.local/share/igi/install.json`.

## Persistent instructions

Setup adds a marked `<!-- igi:start -->` / `<!-- igi:end -->` block or a dedicated
native rule file. Removal affects only that owned content. User and project scopes
are independent: removing a project block does not disable user-wide instructions.

- Codex uses the effective `AGENTS.md` or `AGENTS.override.md`.
- Claude Code uses `CLAUDE.md`.
- OpenCode uses `AGENTS.md` or an already-active `CLAUDE.md` fallback, preserving it.
- Gemini CLI uses its configured context filename (normally `GEMINI.md`).
- Antigravity uses a global always-on rule or project `AGENTS.md` / `GEMINI.md`.
- Cursor project instructions use an always-applied native rule. User rules are a
  manual operation in the application's settings. The installer prints the text;
  to remove it, remove only that marked block. Confirm after completing the action.

Setup avoids creating a new shared `AGENTS.md` that would shadow an existing
OpenCode `CLAUDE.md` fallback. It previews native targets rather than assuming that
every agent reads the same file. Symlinked targets require manual management.

Uninstall removes selected skills. It retains the shared engine while other managed
skills or instructions still use it. Use `status` to inspect what remains, and
remove each scope explicitly. `.igi` project memory is never removed by setup.

## If something is missing

- **`igi` is not found:** restart the terminal and agent. Unix PATH is added through
  shell profiles; Windows uses the user environment. Installed skills also contain
  `assets/engine-path.txt` so an agent can use the exact executable path when a GUI
  process still has an old PATH. For manual skill-only installs, install the engine separately.
- **The skill is missing:** check the selected agent and scope with `status`, then
  restart the agent. A workspace skill may override a user skill.
- **Instructions are not applying:** check native rule settings, custom roots,
  overrides, and any pending manual steps. Persistent instructions guide the agent;
  they do not install a hook or guarantee compliance by the host.
- **Checksum failure:** re-extract a complete release archive. Setup checks
  `checksums.txt` before installing files. Release `SHA256SUMS` additionally checks
  the downloaded archive; compare it before extracting.

## Build from source

Contributors need Go 1.27+. From the repository root:

```sh
go test -race ./...
go run ./cmd/igi-release -tag v1.0.0
```

The second command prepares native packages for that release tag under `.build/releases`.
For a local test, add `-target windows/amd64`, `-target darwin/arm64`, or the matching
`OS/architecture`. Engine builds use CGO disabled; the race detector may need a C compiler.
The engine and storage contracts are documented in [the specification](specification.md).
