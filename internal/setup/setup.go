// Package setup owns installation. The graph engine never imports this package.
package setup

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"igotit/internal/buildinfo"
	"igotit/skills"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

const start = "<!-- igotit:start -->"
const end = "<!-- igotit:end -->"
const legacyStart = "<!-- igi:start -->"
const legacyEnd = "<!-- igi:end -->"

var Agents = []string{"codex", "claude-code", "cursor", "opencode", "gemini-cli", "antigravity"}

// EmbeddedSkillFiles loads the canonical skills/igotit/ files compiled into igi.
func EmbeddedSkillFiles() (map[string][]byte, error) {
	files := map[string][]byte{}
	err := fs.WalkDir(skills.FS, "igotit", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := skills.FS.ReadFile(p)
		if err != nil {
			return err
		}
		files["skills/"+p] = b
		return nil
	})
	return files, err
}

// DetectAgents returns the subset of supported agents detected on this machine.
func DetectAgents(c Config) []string {
	hasCmd := func(name string) bool {
		if c.IgnoreEnvironment {
			return false
		}
		_, err := exec.LookPath(name)
		return err == nil
	}
	detected := []string{}
	checks := map[string]bool{
		"codex":       exists(c.codexRoot()) || exists(filepath.Join(c.Home, ".agents")) || hasCmd("codex"),
		"claude-code": exists(c.claudeRoot()) || hasCmd("claude"),
		"cursor":      exists(filepath.Join(c.Home, ".cursor")) || hasCmd("cursor"),
		"opencode":    exists(filepath.Join(c.configRoot(), "opencode")) || hasCmd("opencode"),
		"gemini-cli":  exists(filepath.Join(c.Home, ".gemini", "settings.json")) || hasCmd("gemini"),
		"antigravity": exists(filepath.Join(c.Home, ".gemini", "config")) || exists(filepath.Join(c.Home, ".gemini", "antigravity")),
	}
	for _, a := range Agents {
		if checks[a] {
			detected = append(detected, a)
		}
	}
	return detected
}

type Config struct {
	Home, Data, Bin, Package, Project, Scope, Instructions, OS string
	Agents                                                     []string
	IgnoreEnvironment                                          bool // Portable profiles and tests do not inherit host agent roots.
	ConfirmManual                                              bool
}

type Entry struct {
	Kind         string   `json:"kind"`
	Scope        string   `json:"scope"`
	Project      string   `json:"project,omitempty"`
	Agents       []string `json:"agents,omitempty"`
	Hash         string   `json:"sha256,omitempty"`
	Separator    string   `json:"separator,omitempty"`
	Created      bool     `json:"created,omitempty"`
	Manual       string   `json:"manual,omitempty"`
	ManualTarget string   `json:"manual_target,omitempty"`
}
type State struct {
	Version          string           `json:"version"`
	Entries          map[string]Entry `json:"entries"`
	Path             string           `json:"path_file,omitempty"`
	PathHash         string           `json:"path_sha256,omitempty"`
	PathCreated      bool             `json:"path_created,omitempty"`
	WindowsPathAdded bool             `json:"windows_path_added,omitempty"`
}
type change struct {
	path            string
	before, after   []byte
	existed, remove bool
	mode            fs.FileMode
}
type transaction struct{ changes []change }

func digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func member(list []string, s string) bool {
	for _, v := range list {
		if s == v {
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
func (c Config) envPath(key, fallback string) string {
	if !c.IgnoreEnvironment {
		if v := os.Getenv(key); v != "" {
			return v
		}
	}
	return fallback
}
func (c Config) configRoot() string {
	return c.envPath("XDG_CONFIG_HOME", filepath.Join(c.Home, ".config"))
}
func (c Config) claudeRoot() string {
	return c.envPath("CLAUDE_CONFIG_DIR", filepath.Join(c.Home, ".claude"))
}
func (c Config) codexRoot() string { return c.envPath("CODEX_HOME", filepath.Join(c.Home, ".codex")) }

func Defaults(home, pkg string) (Config, error) {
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
	c := Config{Home: home, Package: pkg, Scope: "user", Instructions: "none", OS: runtime.GOOS, IgnoreEnvironment: custom}
	c.Data = filepath.Join(home, ".local", "share", "igotit")
	c.Bin = filepath.Join(home, ".local", "bin")
	if c.OS == "windows" {
		local := c.envPath("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
		c.Data = filepath.Join(local, "igotit")
		c.Bin = filepath.Join(local, "Programs", "igotit", "bin")
	}
	return c, nil
}

func (c Config) skillDir(agent string) string {
	if c.Scope == "project" {
		dir := map[string]string{"codex": ".agents", "claude-code": ".claude", "cursor": ".cursor", "opencode": ".opencode", "gemini-cli": ".gemini", "antigravity": ".agents"}[agent]
		return filepath.Join(c.Project, dir, "skills", "igotit")
	}
	base := map[string]string{"codex": filepath.Join(c.Home, ".agents"), "claude-code": c.claudeRoot(), "cursor": filepath.Join(c.Home, ".cursor"), "opencode": filepath.Join(c.configRoot(), "opencode"), "gemini-cli": filepath.Join(c.Home, ".gemini"), "antigravity": filepath.Join(c.Home, ".gemini", "config")}[agent]
	return filepath.Join(base, "skills", "igotit")
}

func exists(name string) bool { _, err := os.Stat(name); return err == nil }
func nonempty(name string) bool {
	b, err := os.ReadFile(name)
	return err == nil && len(bytes.TrimSpace(b)) > 0
}

// Honor custom Gemini context names. Unsupported settings are handled manually,
// rather than silently changing the user's configuration or writing an unused file.
func (c Config) geminiName(scope string) (string, error) {
	name := "GEMINI.md"
	configs := []string{filepath.Join(c.Home, ".gemini", "settings.json")}
	if scope == "project" {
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

func (c Config) instructionTarget(agent, scope string) (file, prefix, manual string) {
	return c.instructionTargetWith(agent, scope, exists)
}

func (c Config) instructionTargetWith(agent, scope string, fileExists func(string) bool) (file, prefix, manual string) {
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
			return ruleTarget(filepath.Join(c.Project, ".cursor", "rules"), "igotit.mdc", "igi.mdc"), "---\nalwaysApply: true\n---\n", ""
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
		return "", "", "Cursor: add or remove the marked igotit block in Settings > Rules > User Rules. This user-wide step must be completed manually."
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
		return ruleTarget(filepath.Join(c.Home, ".gemini", "config", "rules"), "igotit.md", "igi.md"), "---\ntrigger: always_on\n---\n", ""
	}
	return "", "", "unsupported instruction target"
}

func ruleTarget(dir, current, legacy string) string {
	path := filepath.Join(dir, current)
	old := filepath.Join(dir, legacy)
	if !exists(path) && exists(old) {
		return old
	}
	return path
}

func readFile(name string) ([]byte, bool, error) {
	b, err := os.ReadFile(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	return b, err == nil, err
}

// Refuse symlink writes, including ancestor links, so setup cannot change an
// unrelated location through an existing skill or instruction symlink.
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
			return fmt.Errorf("refusing to change symlink: %s; remove or manage it manually", p)
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	return nil
}
func (t *transaction) add(name string, b []byte, remove bool, mode fs.FileMode) error {
	if err := safePath(name); err != nil {
		return err
	}
	for i := range t.changes {
		if t.changes[i].path == name {
			t.changes[i].after = b
			t.changes[i].remove = remove
			return nil
		}
	}
	before, present, err := readFile(name)
	if err != nil {
		return err
	}
	if info, err := os.Stat(name); err == nil {
		mode = info.Mode().Perm()
	}
	t.changes = append(t.changes, change{name, before, b, present, remove, mode})
	return nil
}
func writeFile(name string, b []byte, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(name), ".igi-setup-*")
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
func (t *transaction) apply() error {
	for i, ch := range t.changes {
		// Detect changes since planning before overwriting any user content.
		err := safePath(ch.path)
		var current []byte
		var present bool
		if err == nil {
			current, present, err = readFile(ch.path)
		}
		if err == nil && (present != ch.existed || !bytes.Equal(current, ch.before)) {
			err = fmt.Errorf("file changed during setup: %s", ch.path)
		}
		if err == nil {
			if ch.remove {
				err = os.Remove(ch.path)
				if errors.Is(err, os.ErrNotExist) {
					err = nil
				}
			} else {
				err = writeFile(ch.path, ch.after, ch.mode)
			}
		}
		if err != nil {
			for j := i - 1; j >= 0; j-- {
				err = errors.Join(err, rollback(t.changes[j]))
			}
			return err
		}
	}
	return nil
}

func rollback(ch change) error {
	if err := safePath(ch.path); err != nil {
		return err
	}
	current, present, err := readFile(ch.path)
	if err != nil {
		return err
	}
	if ch.remove && present || !ch.remove && (!present || !bytes.Equal(current, ch.after)) {
		return fmt.Errorf("file changed after setup wrote it; preserving concurrent edit: %s", ch.path)
	}
	if ch.existed {
		return writeFile(ch.path, ch.before, ch.mode)
	}
	if err := os.Remove(ch.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func blockRange(b []byte) (int, int, error) {
	s := string(b)
	for _, pair := range [][2]string{{start, end}, {legacyStart, legacyEnd}} {
		a, z := strings.Index(s, pair[0]), strings.Index(s, pair[1])
		if a < 0 && z < 0 {
			continue
		}
		if a < 0 || z < a || strings.Count(s, pair[0]) != 1 || strings.Count(s, pair[1]) != 1 {
			return 0, 0, fmt.Errorf("malformed or duplicate igotit instruction markers")
		}
		return a, z + len(pair[1]), nil
	}
	return -1, -1, nil
}

func addInstructions(before []byte, prefix, body string, entry Entry, owned bool) ([]byte, Entry, error) {
	a, z, err := blockRange(before)
	if err != nil {
		return nil, entry, err
	}
	if owned && entry.Hash != "" && a >= 0 && digest(before[a:z]) != entry.Hash {
		return nil, entry, fmt.Errorf("managed instruction block was edited; remove it manually before replacing")
	}
	block := []byte(start + "\n## Project memory (igotit)\n" + strings.TrimSpace(body) + "\n" + end)
	if a >= 0 {
		after := append([]byte{}, before[:a]...)
		after = append(after, block...)
		after = append(after, before[z:]...)
		entry.Hash = digest(block)
		return after, entry, nil
	}
	entry.Created = len(before) == 0
	if len(before) == 0 {
		before = []byte(prefix)
	}
	entry.Separator = ""
	if len(before) > 0 {
		entry.Separator = "\n"
		if before[len(before)-1] != '\n' {
			entry.Separator = "\n\n"
		}
	}
	after := append([]byte{}, before...)
	after = append(after, []byte(entry.Separator)...)
	after = append(after, block...)
	after = append(after, '\n')
	entry.Hash = digest(block)
	return after, entry, nil
}
func removeInstructions(before []byte, entry Entry) ([]byte, bool, error) {
	a, z, err := blockRange(before)
	if err != nil {
		return nil, false, err
	}
	if a < 0 {
		return before, false, nil
	}
	if entry.Hash != "" && digest(before[a:z]) != entry.Hash {
		return nil, false, fmt.Errorf("managed instruction block was edited; remove it manually")
	}
	if entry.Separator != "" && strings.HasSuffix(string(before[:a]), entry.Separator) {
		a -= len(entry.Separator)
	}
	if z < len(before) && before[z] == '\r' {
		z++
	}
	if z < len(before) && before[z] == '\n' {
		z++
	}
	after := append([]byte{}, before[:a]...)
	after = append(after, before[z:]...)
	// A new dedicated rule file contains only setup's frontmatter after removal.
	if entry.Created && (len(bytes.TrimSpace(after)) == 0 || string(bytes.TrimSpace(after)) == "---\nalwaysApply: true\n---" || string(bytes.TrimSpace(after)) == "---\ntrigger: always_on\n---") {
		return nil, true, nil
	}
	return after, false, nil
}

func loadState(name string) (State, error) {
	b, present, err := readFile(name)
	if err != nil {
		return State{}, err
	}
	s := State{Version: buildinfo.Tag, Entries: map[string]Entry{}}
	if present {
		if err := json.Unmarshal(b, &s); err != nil {
			return s, fmt.Errorf("invalid installer receipt %s: %w", name, err)
		}
		if s.Entries == nil {
			return s, fmt.Errorf("invalid installer receipt entries")
		}
	}
	return s, nil
}

func validatePackage(dir string) (map[string][]byte, error) {
	b, err := os.ReadFile(filepath.Join(dir, "checksums.txt"))
	if err != nil {
		return nil, fmt.Errorf("use a complete release package: %w", err)
	}
	files := map[string][]byte{}
	scanner := bufio.NewScanner(bytes.NewReader(b))
	for scanner.Scan() {
		line := scanner.Text()
		if len(line) < 67 || line[64:66] != "  " {
			return nil, fmt.Errorf("invalid package checksum entry")
		}
		rel := line[66:]
		if rel == "" || strings.Contains(rel, "\\") || strings.ContainsAny(rel, ":\x00\r\n") || strings.HasPrefix(rel, "/") || filepath.IsAbs(rel) {
			return nil, fmt.Errorf("invalid package path")
		}
		for _, part := range strings.Split(rel, "/") {
			if part == ".." || part == "." || part == "" {
				return nil, fmt.Errorf("invalid package path")
			}
		}
		name := filepath.Join(dir, filepath.FromSlash(rel))
		if err := safePath(name); err != nil {
			return nil, err
		}
		data, err := os.ReadFile(name)
		if err != nil {
			return nil, err
		}
		if digest(data) != line[:64] {
			return nil, fmt.Errorf("checksum mismatch: %s", rel)
		}
		if _, ok := files[rel]; ok {
			return nil, fmt.Errorf("duplicate checksum entry")
		}
		files[rel] = data
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	for _, required := range []string{"skills/igotit/SKILL.md", "skills/igotit/assets/instructions.md", "skills/igotit/references/cli.md"} {
		if files[required] == nil {
			return nil, fmt.Errorf("package missing %s", required)
		}
	}
	return files, nil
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
	if !info.IsDir() || p == c.Home || c.OS == "windows" && strings.EqualFold(p, c.Home) || filepath.Dir(p) == p {
		return fmt.Errorf("choose an existing project directory, not a home or drive root")
	}
	return nil
}

func instructionScopes(s string) []string {
	switch s {
	case "user":
		return []string{"user"}
	case "project":
		return []string{"project"}
	case "both":
		return []string{"user", "project"}
	}
	return nil
}

func Plan(c Config, action string, s State, files map[string][]byte, out io.Writer) (*transaction, State, error) {
	t := &transaction{}
	if c.Scope != "user" && c.Scope != "project" {
		return nil, s, fmt.Errorf("scope must be user or project")
	}
	if !member([]string{"none", "user", "project", "both"}, c.Instructions) {
		return nil, s, fmt.Errorf("instructions must be none, user, project, or both")
	}
	if !member([]string{"install", "update", "uninstall", "instructions-add", "instructions-remove", "status"}, action) {
		return nil, s, fmt.Errorf("unknown action %q", action)
	}
	for _, a := range c.Agents {
		if !member(Agents, a) {
			return nil, s, fmt.Errorf("unknown agent %q", a)
		}
	}
	if c.Scope == "project" || member(instructionScopes(c.Instructions), "project") {
		if err := validProject(c); err != nil {
			return nil, s, err
		}
	}
	if (action == "install" || action == "update" || action == "instructions-add") && member(instructionScopes(c.Instructions), "user") {
		global := c
		global.Scope = "user"
		for _, agent := range c.Agents {
			if (action == "install" || action == "update") && c.Scope == "user" {
				continue
			}
			if !exists(filepath.Join(global.skillDir(agent), "SKILL.md")) {
				return nil, s, fmt.Errorf("user-wide instructions for %s need a user-wide skill; install with --scope user first, or choose project instructions", agent)
			}
		}
	}
	if action == "install" || action == "update" {
		if err := migrateSkillName(t, &s, c, files, out); err != nil {
			return nil, s, err
		}
		binary := "igi"
		if c.OS == "windows" {
			binary += ".exe"
		}
		name := filepath.Join(c.Bin, binary)
		data := files[binary]
		if len(data) > 0 {
			if err := planOwned(t, &s, name, data, "engine", "user", "", nil, 0755); err != nil {
				return nil, s, err
			}
		} else if existing, present, err := readFile(name); err == nil && present {
			// Engine already installed in c.Bin (e.g. by the web installer); record ownership.
			s.Entries[name] = Entry{Kind: "engine", Scope: "user", Hash: digest(existing)}
		}
		keys := []string{}
		for rel := range files {
			if strings.HasPrefix(rel, "skills/igotit/") {
				keys = append(keys, rel)
			}
		}
		sort.Strings(keys)
		for _, agent := range c.Agents {
			for _, rel := range keys {
				name := filepath.Join(c.skillDir(agent), filepath.FromSlash(strings.TrimPrefix(rel, "skills/igotit/")))
				project := ""
				if c.Scope == "project" {
					project = c.Project
				}
				if err := planOwned(t, &s, name, files[rel], "skill", c.Scope, project, []string{agent}, 0644); err != nil {
					return nil, s, err
				}
			}
			// GUI agents may inherit an old PATH. The skill can use this exact
			// installed engine path without requiring a new runtime dependency.
			pointer := filepath.Join(c.skillDir(agent), "assets", "engine-path.txt")
			project := ""
			if c.Scope == "project" {
				project = c.Project
			}
			if err := planOwned(t, &s, pointer, []byte(filepath.Join(c.Bin, binary)+"\n"), "skill", c.Scope, project, []string{agent}, 0644); err != nil {
				return nil, s, err
			}
		}
		if c.OS != "windows" {
			names := []string{".profile"}
			shell := os.Getenv("SHELL")
			if strings.HasSuffix(shell, "zsh") {
				names = append(names, ".zprofile", ".zshrc")
			} else if shell == "" || strings.HasSuffix(shell, "bash") {
				names = append(names, ".bashrc")
				if exists(filepath.Join(c.Home, ".bash_profile")) {
					names = append(names, ".bash_profile")
				}
			}
			block := "\n# >>> igotit PATH >>>\nexport PATH=" + shellQuote(c.Bin) + ":\"$PATH\"\n# <<< igotit PATH <<<\n"
			for i, name := range names {
				profile := filepath.Join(c.Home, name)
				if err := planPath(t, &s, profile, block, i == 0); err != nil {
					return nil, s, err
				}
			}
		}
	}
	if action == "install" || action == "update" || action == "instructions-add" {
		body := string(files["skills/igotit/assets/instructions.md"])
		if len(instructionScopes(c.Instructions)) > 0 && body == "" {
			return nil, s, fmt.Errorf("instruction template missing from package")
		}
		plannedExists := func(path string) bool {
			for _, ch := range t.changes {
				if ch.path == path {
					return !ch.remove
				}
			}
			return exists(path)
		}
		orderedAgents := make([]string, 0, len(c.Agents))
		for _, a := range Agents {
			if member(c.Agents, a) {
				orderedAgents = append(orderedAgents, a)
			}
		}
		for _, scope := range instructionScopes(c.Instructions) {
			for _, agent := range orderedAgents {
				name, prefix, manual := c.instructionTargetWith(agent, scope, plannedExists)
				if manual != "" {
					key := "manual:" + agent + ":" + scope
					project := ""
					if scope == "project" {
						key += ":" + c.Project
						project = c.Project
					}
					status := "PENDING add"
					if c.ConfirmManual {
						status = "user-confirmed add"
					}
					s.Entries[key] = Entry{Kind: "manual", Scope: scope, Project: project, Agents: []string{agent}, Manual: status, ManualTarget: manual}
					fmt.Fprintf(out, "MANUAL %s: %s\n%s\n## Project memory (igotit)\n%s\n%s\n", status, manual, start, strings.TrimSpace(body), end)
					continue
				}
				entry, owned := s.Entries[name]
				if owned && entry.Kind != "instructions" {
					return nil, s, fmt.Errorf("receipt conflict: %s", name)
				}
				before, _, err := readFile(name)
				if err != nil {
					return nil, s, err
				}
				// Shared targets may be planned by several agents in one operation.
				for _, ch := range t.changes {
					if ch.path == name {
						before = ch.after
					}
				}
				after, entry, err := addInstructions(before, prefix, body, entry, owned)
				if err != nil {
					return nil, s, fmt.Errorf("%s: %w", name, err)
				}
				entry.Kind, entry.Scope = "instructions", scope
				if scope == "project" {
					entry.Project = c.Project
				}
				entry.Agents = union(entry.Agents, []string{agent})
				s.Entries[name] = entry
				if err := t.add(name, after, false, 0644); err != nil {
					return nil, s, err
				}
			}
		}
	}
	if action == "instructions-remove" || action == "uninstall" {
		keys := []string{}
		for name := range s.Entries {
			keys = append(keys, name)
		}
		sort.Strings(keys)
		for _, name := range keys {
			e := s.Entries[name]
			if e.Kind == "engine" || e.Kind == "path" {
				continue
			}
			if action == "instructions-remove" {
				if e.Kind != "instructions" && e.Kind != "manual" {
					continue
				}
				if !member(instructionScopes(c.Instructions), e.Scope) {
					continue
				}
			} else {
				if e.Kind == "instructions" || e.Kind == "manual" {
					if !member(instructionScopes(c.Instructions), e.Scope) {
						continue
					}
				} else if e.Kind == "skill" && (e.Scope != c.Scope || e.Scope == "project" && e.Project != c.Project) {
					continue
				}
			}
			if e.Scope == "project" && e.Project != c.Project {
				continue
			}
			if len(e.Agents) > 0 {
				left := []string{}
				for _, agent := range e.Agents {
					if !member(c.Agents, agent) {
						left = append(left, agent)
					}
				}
				if len(left) == len(e.Agents) {
					continue
				}
				if len(left) > 0 {
					e.Agents = left
					s.Entries[name] = e
					continue
				}
			}
			if e.Kind == "manual" {
				status := "PENDING"
				if c.ConfirmManual {
					status = "user-confirmed"
				}
				fmt.Fprintf(out, "MANUAL %s remove [%s] for %s: remove only the marked igotit block. %s\n", status, e.Scope, strings.Join(e.Agents, ","), e.ManualTarget)
				if c.ConfirmManual {
					delete(s.Entries, name)
				} else {
					e.Manual = "PENDING remove"
					s.Entries[name] = e
				}
				continue
			}
			before, present, err := readFile(name)
			if err != nil {
				return nil, s, err
			}
			if !present {
				delete(s.Entries, name)
				continue
			}
			if e.Kind == "instructions" {
				after, remove, err := removeInstructions(before, e)
				if err != nil {
					return nil, s, fmt.Errorf("%s: %w", name, err)
				}
				if err := t.add(name, after, remove, 0644); err != nil {
					return nil, s, err
				}
			} else {
				if digest(before) != e.Hash {
					return nil, s, fmt.Errorf("preserving modified installed file %s; reconcile it before uninstalling", name)
				}
				if err := t.add(name, nil, true, 0644); err != nil {
					return nil, s, err
				}
			}
			delete(s.Entries, name)
		}
		if action == "uninstall" {
			// Keep the shared engine while any installed skill or guidance uses it.
			needed := false
			for _, e := range s.Entries {
				if e.Kind == "skill" || e.Kind == "instructions" || e.Kind == "manual" {
					needed = true
				}
			}
			if needed {
				fmt.Fprintln(out, "Other installed skills or instructions remain; retaining the engine until they are removed.")
			}
			if !needed {
				for _, name := range keys {
					e, ok := s.Entries[name]
					if !ok {
						continue
					}
					if e.Kind == "engine" {
						b, present, err := readFile(name)
						if err != nil {
							return nil, s, err
						}
						if present {
							if digest(b) != e.Hash {
								return nil, s, fmt.Errorf("preserving modified installed engine: %s", name)
							}
							if err := t.add(name, nil, true, 0755); err != nil {
								return nil, s, err
							}
						}
						delete(s.Entries, name)
					}
					if e.Kind == "path" {
						if err := planRemovePath(t, name, e.Hash, e.Created); err != nil {
							return nil, s, err
						}
						delete(s.Entries, name)
					}
				}
			}
			if !needed && s.Path != "" {
				if err := planRemovePath(t, s.Path, s.PathHash, s.PathCreated); err != nil {
					return nil, s, err
				}
				s.Path = ""
				s.PathHash = ""
				s.PathCreated = false
			}
		}
	}
	s.Version = buildinfo.Tag
	return t, s, nil
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
func planPath(t *transaction, s *State, name, block string, primary bool) error {
	before, present, err := readFile(name)
	if err != nil {
		return err
	}
	if strings.Contains(string(before), "# >>> igotit PATH >>>") || strings.Contains(string(before), "# <<< igotit PATH <<<") ||
		strings.Contains(string(before), "# >>> igi PATH >>>") || strings.Contains(string(before), "# <<< igi PATH <<<") {
		owned := s.Path == name && s.PathHash == digest([]byte(block)) || s.Entries[name].Kind == "path" && s.Entries[name].Hash == digest([]byte(block))
		if !owned || bytes.Count(before, []byte(block)) != 1 {
			return fmt.Errorf("preserving unowned or modified PATH block: %s", name)
		}
		return nil
	}
	if err := t.add(name, append(append([]byte{}, before...), []byte(block)...), false, 0644); err != nil {
		return err
	}
	if primary {
		s.Path = name
		s.PathHash = digest([]byte(block))
		s.PathCreated = !present
	} else {
		s.Entries[name] = Entry{Kind: "path", Hash: digest([]byte(block)), Created: !present}
	}
	return nil
}

func planRemovePath(t *transaction, name, sum string, created bool) error {
	b, present, err := readFile(name)
	if err != nil || !present {
		return err
	}
	a := bytes.Index(b, []byte("\n# >>> igotit PATH >>>\n"))
	endMarker := []byte("# <<< igotit PATH <<<\n")
	if a < 0 {
		a = bytes.Index(b, []byte("\n# >>> igi PATH >>>\n"))
		endMarker = []byte("# <<< igi PATH <<<\n")
	}
	if a < 0 {
		return nil
	}
	tail := bytes.Index(b[a:], endMarker)
	if tail < 0 {
		return fmt.Errorf("malformed igotit PATH block: %s", name)
	}
	z := a + tail + len(endMarker)
	if digest(b[a:z]) != sum {
		return fmt.Errorf("preserving modified igotit PATH block: %s", name)
	}
	after := append(append([]byte{}, b[:a]...), b[z:]...)
	if created && len(bytes.TrimSpace(after)) == 0 {
		return t.add(name, nil, true, 0644)
	}
	return t.add(name, after, false, 0644)
}
func planOwned(t *transaction, s *State, name string, b []byte, kind, scope, project string, agents []string, mode fs.FileMode) error {
	before, present, err := readFile(name)
	if err != nil {
		return err
	}
	e, owned := s.Entries[name]
	if present && !owned {
		return fmt.Errorf("preserving existing file %s; move it aside or remove the previous installation first", name)
	}
	if owned && present && digest(before) != e.Hash {
		return fmt.Errorf("preserving modified installed file %s", name)
	}
	if err := t.add(name, b, false, mode); err != nil {
		return err
	}
	s.Entries[name] = Entry{Kind: kind, Scope: scope, Project: project, Agents: union(e.Agents, agents), Hash: digest(b)}
	return nil
}

// Repair installations produced before the public skill name was corrected.
// Only receipt-owned files are migrated; user edits still require reconciliation.
func migrateSkillName(t *transaction, s *State, c Config, files map[string][]byte, out io.Writer) error {
	roots := []string{}
	for _, agent := range c.Agents {
		roots = append(roots, filepath.Join(filepath.Dir(c.skillDir(agent)), "igi")+string(filepath.Separator))
	}
	keys := []string{}
	for path := range s.Entries {
		keys = append(keys, path)
	}
	sort.Strings(keys)
	migrated := false
	for _, path := range keys {
		e := s.Entries[path]
		if e.Kind != "skill" || e.Scope != c.Scope || e.Scope == "project" && e.Project != c.Project {
			continue
		}
		old := false
		for _, root := range roots {
			if strings.HasPrefix(path, root) {
				old = true
				break
			}
		}
		if !old {
			continue
		}
		left := []string{}
		selected := false
		for _, agent := range e.Agents {
			if member(c.Agents, agent) {
				selected = true
			} else {
				left = append(left, agent)
			}
		}
		if !selected {
			continue
		}
		migrated = true
		if len(left) > 0 {
			e.Agents = left
			s.Entries[path] = e
			continue
		}
		b, present, err := readFile(path)
		if err != nil {
			return err
		}
		if present {
			if digest(b) != e.Hash {
				return fmt.Errorf("preserving edited legacy skill: %s; reconcile it before upgrading", path)
			}
			if err := t.add(path, nil, true, 0644); err != nil {
				return err
			}
		}
		delete(s.Entries, path)
	}
	if !migrated {
		return nil
	}
	body := string(files["skills/igotit/assets/instructions.md"])
	for _, path := range keys {
		e, ok := s.Entries[path]
		if !ok || (e.Kind != "instructions" && e.Kind != "manual") {
			continue
		}
		selected := false
		for _, agent := range e.Agents {
			if member(c.Agents, agent) {
				selected = true
				break
			}
		}
		if !selected {
			continue
		}
		if e.Kind == "manual" {
			e.Manual = "PENDING add"
			e.ManualTarget = "Replace any old skill-name reference with igotit in the agent's native rules."
			s.Entries[path] = e
			fmt.Fprintf(out, "MANUAL PENDING update [%s] for %s: %s\n%s\n%s\n%s\n", e.Scope, strings.Join(e.Agents, ","), e.ManualTarget, start, body, end)
			continue
		}
		before, present, err := readFile(path)
		if err != nil {
			return err
		}
		if !present {
			continue
		}
		if !strings.Contains(string(before), "`igi` skill") {
			continue
		}
		after, entry, err := addInstructions(before, "", body, e, true)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if err := t.add(path, after, false, 0644); err != nil {
			return err
		}
		s.Entries[path] = entry
	}
	return nil
}
