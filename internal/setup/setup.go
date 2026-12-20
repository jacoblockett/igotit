// Package setup owns agent skill placement and optional AGENTS.md block
// injection/removal. The graph engine (internal/igotit) never imports this package.
package setup

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"igotit/assets"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/spf13/pflag"
)

const (
	start = "<!-- igotit:start -->"
	end   = "<!-- igotit:end -->"
)

var Agents = []string{"codex", "claude-code", "cursor", "opencode", "gemini-cli", "antigravity"}

type Config struct {
	Home              string
	Project           string
	IgnoreEnvironment bool
}

func Defaults(home, project string) (Config, error) {
	custom := home != ""
	var err error
	if home == "" {
		home, err = os.UserHomeDir()
		if err != nil {
			return Config{}, err
		}
	}
	home, err = filepath.Abs(home)
	if err != nil {
		return Config{}, err
	}
	if project != "" {
		project, err = filepath.Abs(project)
		if err != nil {
			return Config{}, err
		}
	}
	return Config{Home: home, Project: project, IgnoreEnvironment: custom}, nil
}

func (c Config) envPath(key, fallback string) string {
	if !c.IgnoreEnvironment {
		if v := os.Getenv(key); v != "" {
			return v
		}
	}
	return fallback
}
func (c Config) configRoot() string { return c.envPath("XDG_CONFIG_HOME", filepath.Join(c.Home, ".config")) }
func (c Config) claudeRoot() string { return c.envPath("CLAUDE_CONFIG_DIR", filepath.Join(c.Home, ".claude")) }
func (c Config) codexRoot() string  { return c.envPath("CODEX_HOME", filepath.Join(c.Home, ".codex")) }

func (c Config) SkillDir(agent, scope string) string {
	if scope == "project" {
		dir := map[string]string{
			"codex": ".agents", "claude-code": ".claude", "cursor": ".cursor",
			"opencode": ".opencode", "gemini-cli": ".gemini", "antigravity": ".agents",
		}[agent]
		return filepath.Join(c.Project, dir, "skills", "igotit")
	}
	base := map[string]string{
		"codex":       filepath.Join(c.Home, ".agents"),
		"claude-code": c.claudeRoot(),
		"cursor":      filepath.Join(c.Home, ".cursor"),
		"opencode":    filepath.Join(c.configRoot(), "opencode"),
		"gemini-cli":  filepath.Join(c.Home, ".gemini"),
		"antigravity": filepath.Join(c.Home, ".gemini", "config"),
	}[agent]
	return filepath.Join(base, "skills", "igotit")
}

// EmbeddedSkillFiles returns the skill files compiled into igotit, keyed by
// their relative paths inside the installed skill directory.
func EmbeddedSkillFiles() (map[string][]byte, error) {
	return map[string][]byte{
		"SKILL.md": assets.SkillMD,
	}, nil
}

// DetectAgents returns supported agents detected on this machine.
func DetectAgents(c Config) []string {
	hasCmd := func(name string) bool {
		if c.IgnoreEnvironment {
			return false
		}
		_, err := exec.LookPath(name)
		return err == nil
	}
	checks := map[string]bool{
		"codex":       exists(c.codexRoot()) || exists(filepath.Join(c.Home, ".agents")) || hasCmd("codex"),
		"claude-code": exists(c.claudeRoot()) || hasCmd("claude"),
		"cursor":      exists(filepath.Join(c.Home, ".cursor")) || hasCmd("cursor"),
		"opencode":    exists(filepath.Join(c.configRoot(), "opencode")) || hasCmd("opencode"),
		"gemini-cli":  exists(filepath.Join(c.Home, ".gemini", "settings.json")) || hasCmd("gemini"),
		"antigravity": exists(filepath.Join(c.Home, ".gemini", "config")) || exists(filepath.Join(c.Home, ".gemini", "antigravity")),
	}
	out := []string{}
	for _, a := range Agents {
		if checks[a] {
			out = append(out, a)
		}
	}
	return out
}

func exists(name string) bool { _, err := os.Stat(name); return err == nil }
func nonempty(name string) bool {
	b, err := os.ReadFile(name)
	return err == nil && len(bytes.TrimSpace(b)) > 0
}
func member(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
func union(a, b []string) []string {
	for _, v := range b {
		if !member(a, v) {
			a = append(a, v)
		}
	}
	sort.Strings(a)
	return a
}

func safePath(name string) error {
	abs, err := filepath.Abs(name)
	if err != nil {
		return err
	}
	for p := abs; ; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to change symlink: %s", p)
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	return nil
}

func writeAtomic(name string, b []byte, mode fs.FileMode) error {
	if err := safePath(name); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(name), ".igotit-tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(mode); err == nil {
		_, err = f.Write(b)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), name)
}

func (c Config) geminiName(scope string) (string, error) {
	name := "GEMINI.md"
	configs := []string{filepath.Join(c.Home, ".gemini", "settings.json")}
	if scope == "project" && c.Project != "" {
		configs = append(configs, filepath.Join(c.Project, ".gemini", "settings.json"))
	}
	for _, file := range configs {
		b, err := os.ReadFile(file)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		var settings struct {
			Context struct {
				FileName any `json:"fileName"`
			} `json:"context"`
		}
		if err := json.Unmarshal(b, &settings); err != nil {
			return "", fmt.Errorf("custom Gemini settings need manual review: %s", file)
		}
		switch v := settings.Context.FileName.(type) {
		case nil:
		case string:
			name = v
		case []any:
			if len(v) == 0 {
				return "", fmt.Errorf("Gemini context filenames are empty")
			}
			var ok bool
			name, ok = v[0].(string)
			if !ok {
				return "", fmt.Errorf("unsupported Gemini context filename")
			}
		default:
			return "", fmt.Errorf("unsupported Gemini context filename")
		}
	}
	if name == "" || name == "." || name == ".." || filepath.Base(name) != name || strings.ContainsAny(name, "/\\:\x00\r\n") {
		return "", fmt.Errorf("Gemini context filename requires manual setup: %q", name)
	}
	return name, nil
}

func (c Config) instructionTarget(agent, scope string, fileExists func(string) bool) (file, prefix, manual string) {
	if scope == "project" {
		agents := filepath.Join(c.Project, "AGENTS.md")
		claude := filepath.Join(c.Project, "CLAUDE.md")
		switch agent {
		case "codex":
			override := filepath.Join(c.Project, "AGENTS.override.md")
			if nonempty(override) || !fileExists(agents) && fileExists(claude) {
				return override, "", ""
			}
			return agents, "", ""
		case "claude-code":
			return claude, "", ""
		case "cursor":
			return filepath.Join(c.Project, ".cursor", "rules", "igotit.mdc"), "---\nalwaysApply: true\n---\n", ""
		case "opencode":
			if !fileExists(agents) && fileExists(claude) {
				return claude, "", ""
			}
			return agents, "", ""
		case "gemini-cli":
			name, err := c.geminiName(scope)
			if err != nil {
				return "", "", err.Error()
			}
			return filepath.Join(c.Project, name), "", ""
		case "antigravity":
			if fileExists(agents) {
				return agents, "", ""
			}
			return filepath.Join(c.Project, "GEMINI.md"), "", ""
		}
	}
	switch agent {
	case "codex":
		base := c.codexRoot()
		if nonempty(filepath.Join(base, "AGENTS.override.md")) {
			return filepath.Join(base, "AGENTS.override.md"), "", ""
		}
		return filepath.Join(base, "AGENTS.md"), "", ""
	case "claude-code":
		return filepath.Join(c.claudeRoot(), "CLAUDE.md"), "", ""
	case "cursor":
		return "", "", "Cursor: add or remove the marked igotit block in Settings > Rules > User Rules."
	case "opencode":
		native := filepath.Join(c.configRoot(), "opencode", "AGENTS.md")
		fallback := filepath.Join(c.claudeRoot(), "CLAUDE.md")
		if !fileExists(native) && fileExists(fallback) {
			return fallback, "", ""
		}
		return native, "", ""
	case "gemini-cli":
		name, err := c.geminiName(scope)
		if err != nil {
			return "", "", err.Error()
		}
		return filepath.Join(c.Home, ".gemini", name), "", ""
	case "antigravity":
		return filepath.Join(c.Home, ".gemini", "config", "rules", "igotit.md"), "---\ntrigger: always_on\n---\n", ""
	}
	return "", "", "unsupported agent"
}

func blockRange(b []byte) (int, int, error) {
	s := string(b)
	a, z := strings.Index(s, start), strings.Index(s, end)
	if a < 0 && z < 0 {
		return -1, -1, nil
	}
	if a < 0 || z < a || strings.Count(s, start) != 1 || strings.Count(s, end) != 1 {
		return 0, 0, fmt.Errorf("malformed or duplicate igotit instruction markers")
	}
	return a, z + len(end), nil
}

func injectBlock(before []byte, prefix, body string) ([]byte, error) {
	a, z, err := blockRange(before)
	if err != nil {
		return nil, err
	}
	block := []byte(start + "\n" + strings.TrimSpace(body) + "\n" + end)
	if a >= 0 {
		after := append([]byte{}, before[:a]...)
		after = append(after, block...)
		after = append(after, before[z:]...)
		return after, nil
	}
	if len(before) == 0 {
		before = []byte(prefix)
	}
	sep := ""
	if len(before) > 0 {
		sep = "\n"
		if before[len(before)-1] != '\n' {
			sep = "\n\n"
		}
	}
	after := append([]byte{}, before...)
	after = append(after, []byte(sep)...)
	after = append(after, block...)
	after = append(after, '\n')
	return after, nil
}

func stripBlock(before []byte) ([]byte, bool, error) {
	a, z, err := blockRange(before)
	if err != nil {
		return nil, false, err
	}
	if a < 0 {
		return before, false, nil
	}
	if a >= 1 && before[a-1] == '\n' {
		a--
	}
	if z < len(before) && before[z] == '\r' {
		z++
	}
	if z < len(before) && before[z] == '\n' {
		z++
	}
	after := append([]byte{}, before[:a]...)
	after = append(after, before[z:]...)
	trimmed := string(bytes.TrimSpace(after))
	if trimmed == "" || trimmed == "---\nalwaysApply: true\n---" || trimmed == "---\ntrigger: always_on\n---" {
		return nil, true, nil
	}
	return after, false, nil
}

func addAgentBlocks(c Config, agents []string, scope string, out io.Writer) error {
	body := string(assets.InstructionsMD)
	if body == "" {
		return fmt.Errorf("embedded INSTRUCTIONS.md is missing")
	}
	staged := map[string]bool{}
	fileExists := func(p string) bool { return staged[p] || exists(p) }
	touched := map[string]bool{}
	for _, agent := range orderedAgents(agents) {
		target, prefix, manual := c.instructionTarget(agent, scope, fileExists)
		if manual != "" {
			fmt.Fprintf(out, "MANUAL (%s): %s\n%s\n%s\n%s\n", agent, manual, start, strings.TrimSpace(body), end)
			continue
		}
		if touched[target] {
			continue
		}
		before, err := os.ReadFile(target)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		after, err := injectBlock(before, prefix, body)
		if err != nil {
			return fmt.Errorf("%s: %w", target, err)
		}
		if err := writeAtomic(target, after, 0644); err != nil {
			return err
		}
		staged[target] = true
		touched[target] = true
	}
	return nil
}

func removeAgentBlocks(c Config, agents []string, scope string, out io.Writer) error {
	checked := map[string]bool{}
	for _, agent := range orderedAgents(agents) {
		target, _, manual := c.instructionTarget(agent, scope, exists)
		if manual != "" {
			fmt.Fprintf(out, "MANUAL (%s): %s\n", agent, manual)
			continue
		}
		if checked[target] {
			continue
		}
		checked[target] = true
		before, err := os.ReadFile(target)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		after, removeFile, err := stripBlock(before)
		if err != nil {
			return fmt.Errorf("%s: %w", target, err)
		}
		if !removeFile && bytes.Equal(before, after) {
			continue
		}
		if err := safePath(target); err != nil {
			return err
		}
		if removeFile {
			if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		} else {
			if err := writeAtomic(target, after, 0644); err != nil {
				return err
			}
		}
	}
	return nil
}

func orderedAgents(list []string) []string {
	out := make([]string, 0, len(list))
	for _, a := range Agents {
		if member(list, a) {
			out = append(out, a)
		}
	}
	return out
}

func parseAgents(raw string, c Config) ([]string, error) {
	if raw == "" {
		detected := DetectAgents(c)
		if len(detected) > 0 {
			return detected, nil
		}
		return []string{"codex"}, nil
	}
	if strings.EqualFold(raw, "all") {
		return append([]string{}, Agents...), nil
	}
	var out []string
	for _, a := range strings.Split(raw, ",") {
		a = strings.TrimSpace(a)
		if !member(Agents, a) {
			return nil, fmt.Errorf("unknown agent %q", a)
		}
		out = union(out, []string{a})
	}
	return out, nil
}

func validProject(c Config) error {
	p, err := filepath.Abs(c.Project)
	if err != nil {
		return err
	}
	info, err := os.Stat(p)
	if err != nil {
		return err
	}
	if !info.IsDir() || p == c.Home || runtime.GOOS == "windows" && strings.EqualFold(p, c.Home) || filepath.Dir(p) == p {
		return fmt.Errorf("choose a project directory, not a home directory or drive root")
	}
	return nil
}

// RunAddAgents implements `igotit add-agents`.
func RunAddAgents(cwd string, args []string, out, stderr io.Writer) int {
	return runAgentCmd(cwd, "", true, args, out, stderr)
}

// RunRemoveAgents implements `igotit remove-agents`.
func RunRemoveAgents(cwd string, args []string, out, stderr io.Writer) int {
	return runAgentCmd(cwd, "", false, args, out, stderr)
}

func runAgentCmd(cwd, home string, add bool, args []string, out, stderr io.Writer) int {
	fail := func(err error) int { fmt.Fprintf(stderr, "igotit: %v\n", err); return 1 }
	inputFail := func(err error) int { fmt.Fprintf(stderr, "igotit: %v\n", err); return 2 }

	name := "add-agents"
	usage := "igotit add-agents [--agents LIST] [--user] [--no-hooks]"
	if !add {
		name = "remove-agents"
		usage = "igotit remove-agents [--agents LIST] [--user] [--no-hooks]"
	}
	fs := pflag.NewFlagSet(name, pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var agentList string
	var userScope, noHooks bool
	fs.StringVar(&agentList, "agents", "", "comma-separated agents or 'all' (defaults to detected)")
	fs.BoolVar(&userScope, "user", false, "target user scope instead of current project")
	fs.BoolVar(&noHooks, "no-hooks", false, "skip installing or removing agent hook configurations")
	fs.Usage = func() {
		fmt.Fprintf(out, "Usage: %s\n\nFlags:\n%s", usage, fs.FlagUsages())
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, pflag.ErrHelp) {
			fs.Usage()
			return 0
		}
		return inputFail(err)
	}
	if fs.NArg() != 0 {
		return inputFail(fmt.Errorf("%s takes no positional arguments", name))
	}
	scope := "project"
	if userScope {
		scope = "user"
	}
	c, err := Defaults(home, cwd)
	if err != nil {
		return fail(err)
	}
	if scope == "project" {
		if err := validProject(c); err != nil {
			return inputFail(err)
		}
	}
	agents, err := parseAgents(agentList, c)
	if err != nil {
		return inputFail(err)
	}
	if add {
		if err := addAgentBlocks(c, agents, scope, out); err != nil {
			return fail(err)
		}
		if !noHooks {
			if err := addAgentHooks(c, agents, scope, out); err != nil {
				return fail(err)
			}
		}
	} else {
		if err := removeAgentBlocks(c, agents, scope, out); err != nil {
			return fail(err)
		}
		if !noHooks {
			if err := removeAgentHooks(c, agents, scope, out); err != nil {
				return fail(err)
			}
		}
	}
	fmt.Fprintln(out, "Done.")
	return 0
}

type plannedWrite struct {
	path   string
	data   []byte
	isDiff bool
}

func planInitFiles(c Config, agents []string, scope string, noSkill, noAgents, noHooks bool) ([]plannedWrite, []string, []string, error) {
	files, err := EmbeddedSkillFiles()
	if err != nil {
		return nil, nil, nil, err
	}
	writes := []plannedWrite{}
	diffs := []string{}
	manuals := []string{}

	if !noSkill {
		keys := make([]string, 0, len(files))
		for rel := range files {
			keys = append(keys, rel)
		}
		sort.Strings(keys)
		seenDir := map[string]bool{}
		for _, agent := range orderedAgents(agents) {
			dir := c.SkillDir(agent, scope)
			if seenDir[dir] {
				continue
			}
			seenDir[dir] = true
			for _, rel := range keys {
				dest := filepath.Join(dir, filepath.FromSlash(rel))
				want := files[rel]
				before, err := os.ReadFile(dest)
				if errors.Is(err, os.ErrNotExist) {
					writes = append(writes, plannedWrite{path: dest, data: want, isDiff: false})
				} else if err != nil {
					return nil, nil, nil, err
				} else if !bytes.Equal(before, want) {
					writes = append(writes, plannedWrite{path: dest, data: want, isDiff: true})
					diffs = append(diffs, dest)
				}
			}
		}
	}

	if !noAgents {
		body := string(assets.InstructionsMD)
		if body == "" {
			return nil, nil, nil, fmt.Errorf("embedded INSTRUCTIONS.md is missing")
		}
		staged := map[string]bool{}
		fileExists := func(p string) bool { return staged[p] || exists(p) }
		touched := map[string]bool{}
		for _, agent := range orderedAgents(agents) {
			target, prefix, manual := c.instructionTarget(agent, scope, fileExists)
			if manual != "" {
				manuals = append(manuals, fmt.Sprintf("MANUAL (%s): %s\n%s\n%s\n%s\n", agent, manual, start, strings.TrimSpace(body), end))
				continue
			}
			if touched[target] {
				continue
			}
			before, err := os.ReadFile(target)
			existed := err == nil
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, nil, nil, err
			}
			a, _, brErr := blockRange(before)
			if brErr != nil {
				return nil, nil, nil, fmt.Errorf("%s: %w", target, brErr)
			}
			after, err := injectBlock(before, prefix, body)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("%s: %w", target, err)
			}
			staged[target] = true
			touched[target] = true
			if existed && bytes.Equal(before, after) {
				continue
			}
			isDiff := existed && a >= 0
			writes = append(writes, plannedWrite{path: target, data: after, isDiff: isDiff})
			if isDiff {
				diffs = append(diffs, target)
			}
		}
	}

	if !noHooks {
		touched := map[string]bool{}
		for _, agent := range orderedAgents(agents) {
			target, manual := c.hookTarget(agent, scope)
			if manual != "" {
				manuals = append(manuals, fmt.Sprintf("MANUAL (%s): %s\n", agent, manual))
				continue
			}
			if touched[target] {
				continue
			}
			touched[target] = true
			before, err := os.ReadFile(target)
			existed := err == nil
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, nil, nil, err
			}
			after, err := mergeHookConfig(agent, before)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("%s: %w", target, err)
			}
			if existed && bytes.Equal(before, after) {
				continue
			}
			writes = append(writes, plannedWrite{path: target, data: after, isDiff: existed})
			if existed {
				diffs = append(diffs, target)
			}
		}
	}
	return writes, diffs, manuals, nil
}

func isTTY() bool {
	info, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func confirmUpdateHuh(scopeWord string, diffs []string) (bool, error) {
	var lines []string
	for _, p := range diffs {
		lines = append(lines, "- "+p)
	}
	confirmed := false
	err := huh.NewConfirm().
		Title(fmt.Sprintf("igotit is already initialized %s. Would you like to update the following files?", scopeWord)).
		Description(strings.Join(lines, "\n")).
		Affirmative("Yes").
		Negative("No").
		Value(&confirmed).
		Run()
	if errors.Is(err, huh.ErrUserAborted) {
		return false, nil
	}
	return confirmed, err
}

// RunInit initializes .igotit/, skill files, and agent instructions with diff
// detection and optional --update / huh confirmation when existing files differ.
func RunInit(cwd string, args []string, initStore func(string) int, out, stderr io.Writer) int {
	var confirmFn func(string, []string) (bool, error)
	if isTTY() {
		confirmFn = confirmUpdateHuh
	}
	return runInitInternal(cwd, "", args, initStore, confirmFn, out, stderr)
}

func runInitInternal(cwd, home string, args []string, initStore func(string) int, confirmFn func(string, []string) (bool, error), out, stderr io.Writer) int {
	fail := func(err error) int { fmt.Fprintf(stderr, "igotit: %v\n", err); return 1 }
	inputFail := func(err error) int { fmt.Fprintf(stderr, "igotit: %v\n", err); return 2 }

	fs := pflag.NewFlagSet("init", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var noSkill, noAgents, noHooks, userScope, update bool
	var agentList string
	fs.BoolVar(&noSkill, "no-skill-file", false, "skip installing the igotit skill file")
	fs.BoolVar(&noAgents, "no-agents-file", false, "skip injecting the igotit agent instructions block")
	fs.BoolVar(&noHooks, "no-hooks", false, "skip installing agent hook configurations")
	fs.BoolVar(&userScope, "user", false, "install skill file, agent instructions, and hooks at user scope")
	fs.BoolVar(&update, "update", false, "update existing skill, instruction, or hook files without prompting")
	fs.StringVar(&agentList, "agents", "", "comma-separated agents or 'all' (defaults to detected)")
	fs.Usage = func() {
		fmt.Fprintf(out, "Usage: igotit init [--no-skill-file] [--no-agents-file] [--no-hooks] [--user] [--update] [--agents LIST]\n\nFlags:\n%s", fs.FlagUsages())
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, pflag.ErrHelp) {
			fs.Usage()
			return 0
		}
		return inputFail(err)
	}
	if fs.NArg() != 0 {
		return inputFail(fmt.Errorf("init takes no positional arguments"))
	}
	c, err := Defaults(home, cwd)
	if err != nil {
		return fail(err)
	}
	scope := "project"
	scopeWord := "locally"
	if userScope {
		scope = "user"
		scopeWord = "globally"
	} else if err := validProject(c); err != nil {
		return inputFail(err)
	}
	agents, err := parseAgents(agentList, c)
	if err != nil {
		return inputFail(err)
	}

	storeExists := exists(filepath.Join(c.Project, ".igotit", "ledger.jsonl"))
	writes, diffs, manuals, err := planInitFiles(c, agents, scope, noSkill, noAgents, noHooks)
	if err != nil {
		return fail(err)
	}
	if storeExists && len(writes) == 0 && len(manuals) == 0 {
		return fail(fmt.Errorf("already initialized"))
	}
	if len(diffs) > 0 && !update {
		if confirmFn == nil {
			return fail(fmt.Errorf("existing files would be modified; re-run with --update"))
		}
		ok, err := confirmFn(scopeWord, diffs)
		if err != nil {
			return fail(err)
		}
		if !ok {
			return 0
		}
	}
	if initStore != nil {
		if code := initStore(c.Project); code != 0 {
			return code
		}
	}
	for _, w := range writes {
		if err := writeAtomic(w.path, w.data, 0644); err != nil {
			return fail(err)
		}
	}
	for _, m := range manuals {
		fmt.Fprint(out, m)
	}
	fmt.Fprintln(out, "Done.")
	return 0
}

// SyncForMigrate previews (when dryRun is true) or applies updated skill,
// instruction, and hook files for the selected agents and scope.
func SyncForMigrate(cwd, agentList string, userScope, dryRun bool, out, stderr io.Writer) ([]string, int) {
	return syncForMigrateInternal(cwd, "", agentList, userScope, dryRun, out, stderr)
}

var knownStandardBlockLines = map[string]bool{
	"## igotit": true,
	"`igotit` is this workspace's local knowledge, task, and environment graph. Use the `igotit` skill on every task, even when not explicitly asked.":                                                                               true,
	"- `igotit brief`: Load current context and active tasks at session start.":                                                                                                                                                     true,
	"- `igotit context <path-or-id>`: Inspect recorded context before changing a file, contract, or task.":                                                                                                                          true,
	"- `igotit check --git`: Verify and reconcile changes before handoff.":                                                                                                                                                          true,
	"Do not orient yourself with broad searches or full-file reads before checking `igotit`. Do not bypass it with ad-hoc markdown notes or manual edits to `.igotit/`. Do not hand off with unrecorded decisions or unreconciled changes.": true,
}

func customBlockLines(before []byte) []string {
	a, z, err := blockRange(before)
	if err != nil || a < 0 {
		return nil
	}
	inner := string(before[a+len(start) : z-len(end)])
	known := map[string]bool{}
	for k := range knownStandardBlockLines {
		known[k] = true
	}
	for _, line := range strings.Split(string(assets.InstructionsMD), "\n") {
		if t := strings.TrimSpace(line); t != "" {
			known[t] = true
		}
	}
	var custom []string
	for _, line := range strings.Split(inner, "\n") {
		t := strings.TrimSpace(line)
		if t == "" || known[t] {
			continue
		}
		custom = append(custom, t)
	}
	return custom
}

func syncForMigrateInternal(cwd, home, agentList string, userScope, dryRun bool, out, stderr io.Writer) ([]string, int) {
	fail := func(err error) ([]string, int) { fmt.Fprintf(stderr, "igotit: %v\n", err); return nil, 1 }
	c, err := Defaults(home, cwd)
	if err != nil {
		return fail(err)
	}
	scope := "project"
	if userScope {
		scope = "user"
	} else if err := validProject(c); err != nil {
		fmt.Fprintf(stderr, "igotit: %v\n", err)
		return nil, 2
	}
	agents, err := parseAgents(agentList, c)
	if err != nil {
		fmt.Fprintf(stderr, "igotit: %v\n", err)
		return nil, 2
	}
	writes, _, manuals, err := planInitFiles(c, agents, scope, false, false, false)
	if err != nil {
		return fail(err)
	}
	for _, w := range writes {
		if before, readErr := os.ReadFile(w.path); readErr == nil {
			if custom := customBlockLines(before); len(custom) > 0 {
				verb := "were replaced"
				if dryRun {
					verb = "will be replaced"
				}
				fmt.Fprintf(out, "NOTE: custom lines inside the old igotit block in %s %s; move project rules outside %s ... %s:\n", w.path, verb, start, end)
				for _, line := range custom {
					fmt.Fprintf(out, "  - %s\n", line)
				}
			}
		}
	}
	paths := make([]string, 0, len(writes))
	for _, w := range writes {
		paths = append(paths, w.path)
	}
	if !dryRun {
		for _, w := range writes {
			if err := writeAtomic(w.path, w.data, 0644); err != nil {
				return fail(err)
			}
		}
		for _, m := range manuals {
			fmt.Fprint(out, m)
		}
	}
	return paths, 0
}
