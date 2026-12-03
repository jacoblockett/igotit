package setup

import (
	"bytes"
	"encoding/json"
	"fmt"
	"igotit/internal/buildinfo"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

func put(t *testing.T, name, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestRollbackPreservesConcurrentEdits(t *testing.T) {
	file := filepath.Join(t.TempDir(), "instructions.md")
	put(t, file, "user edit after setup")
	ch := change{path: file, before: []byte("old"), after: []byte("setup"), existed: true, mode: 0644}
	if err := rollback(ch); err == nil {
		t.Fatal("rollback overwrote a concurrent edit")
	}
	if get(t, file) != "user edit after setup" {
		t.Fatal("lost concurrent text")
	}
	put(t, file, "setup")
	if err := rollback(ch); err != nil {
		t.Fatal(err)
	}
	if get(t, file) != "old" {
		t.Fatal("rollback did not restore its own write")
	}
}

func TestLegacySkillIdentityMigration(t *testing.T) {
	for _, edited := range []bool{false, true} {
		t.Run(fmt.Sprint(edited), func(t *testing.T) {
			c, _ := fixture(t)
			c.Agents = []string{"codex", "cursor"}
			c.Instructions = "both"
			operate(t, c, "install")
			stateFile := filepath.Join(c.Data, "install.json")
			s, err := loadState(stateFile)
			if err != nil {
				t.Fatal(err)
			}
			next := map[string]Entry{}
			var legacySkill string
			for path, e := range s.Entries {
				if e.Kind == "skill" {
					old := strings.Replace(path, string(filepath.Separator)+"skills"+string(filepath.Separator)+"igotit"+string(filepath.Separator), string(filepath.Separator)+"skills"+string(filepath.Separator)+"igi"+string(filepath.Separator), 1)
					b := get(t, path)
					if filepath.Base(path) == "SKILL.md" {
						b = strings.ReplaceAll(b, "name: igotit", "name: igi")
						legacySkill = old
					}
					put(t, old, b)
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
					path = old
					e.Hash = digest([]byte(b))
				}
				if e.Kind == "instructions" {
					b := strings.ReplaceAll(get(t, path), "`igotit` skill", "`igi` skill")
					put(t, path, b)
					a, z, err := blockRange([]byte(b))
					if err != nil {
						t.Fatal(err)
					}
					e.Hash = digest([]byte(b)[a:z])
				}
				next[path] = e
			}
			s.Entries = next
			b, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			put(t, stateFile, string(b))
			if edited {
				put(t, legacySkill, "edited legacy skill")
			}
			c.Instructions = "none"
			if edited {
				var out, stderr bytes.Buffer
				code := Run([]string{"update", "--home", c.Home, "--package", c.Package, "--agents", "codex,cursor", "--yes"}, strings.NewReader(""), &out, &stderr)
				if code == 0 || !strings.Contains(stderr.String(), "edited legacy skill") {
					t.Fatal(code, stderr.String())
				}
				if get(t, legacySkill) != "edited legacy skill" {
					t.Fatal("legacy edit lost")
				}
				return
			}
			operate(t, c, "update")
			for _, agent := range c.Agents {
				if !strings.Contains(get(t, filepath.Join(c.skillDir(agent), "SKILL.md")), "name: igotit") {
					t.Fatal("skill identity not corrected")
				}
				old := filepath.Join(filepath.Dir(c.skillDir(agent)), "igi", "SKILL.md")
				if exists(old) {
					t.Fatal("old skill still discoverable")
				}
				for _, scope := range []string{"user", "project"} {
					name, _, manual := c.instructionTarget(agent, scope)
					if manual != "" {
						continue
					}
					text := get(t, name)
					if strings.Contains(text, "`igi` skill") || !strings.Contains(text, "`igotit` skill") {
						t.Fatal("old skill name in instructions", name)
					}
				}
			}
		})
	}
}

func TestInstallerPromptUsesPublicSkillName(t *testing.T) {
	c, _ := fixture(t)
	c.Agents = []string{"codex"}
	out := operate(t, c, "install")
	if !strings.Contains(out, "Use the igotit skill") || strings.Contains(out, "Try: Use igi") {
		t.Fatal(out)
	}
}

func TestProjectHomeCaseAliasIsRejected(t *testing.T) {
	c, _ := fixture(t)
	c.OS = "windows"
	c.Project = c.Home
	c.Home = strings.ToUpper(c.Home)
	if err := validProject(c); err == nil {
		t.Fatal("home directory accepted as project through a case alias")
	}
}
func get(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
func fixture(t *testing.T) (Config, map[string][]byte) {
	t.Helper()
	root := t.TempDir()
	pkg := filepath.Join(root, "package")
	home := filepath.Join(root, "home")
	project := filepath.Join(root, "project")
	if err := os.MkdirAll(home, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(project, 0755); err != nil {
		t.Fatal(err)
	}
	c, err := Defaults(home, pkg)
	if err != nil {
		t.Fatal(err)
	}
	c.Project = project
	c.Agents = append([]string{}, Agents...)
	files := map[string][]byte{"igi": []byte("test engine"), "igi.exe": []byte("test engine")}
	for _, rel := range []string{"SKILL.md", "references/cli.md", "assets/instructions.md"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "skills", "igotit", filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		files["skills/igotit/"+rel] = b
	}
	keys := []string{}
	for name := range files {
		keys = append(keys, name)
	}
	sort.Strings(keys)
	var sums strings.Builder
	for _, name := range keys {
		put(t, filepath.Join(pkg, filepath.FromSlash(name)), string(files[name]))
		fmt.Fprintf(&sums, "%s  %s\n", digest(files[name]), name)
	}
	put(t, filepath.Join(pkg, "checksums.txt"), sums.String())
	return c, files
}
func operate(t *testing.T, c Config, action string) string {
	t.Helper()
	args := []string{action, "--home", c.Home, "--package", c.Package, "--agents", strings.Join(c.Agents, ","), "--scope", c.Scope, "--instructions", c.Instructions, "--yes"}
	if c.Project != "" {
		args = append(args, "--project", c.Project)
	}
	if c.ConfirmManual {
		args = append(args, "--confirm-manual")
	}
	var out, stderr bytes.Buffer
	if code := Run(args, strings.NewReader(""), &out, &stderr); code != 0 {
		t.Fatalf("setup %s failed (%d): %s\n%s", action, code, stderr.String(), out.String())
	}
	return out.String()
}

func TestInstallerLifecycleAllAgentsAndScopes(t *testing.T) {
	for _, osName := range []string{"windows", "darwin", "linux"} {
		t.Run(osName, func(t *testing.T) {
			c, files := fixture(t)
			c.OS = osName
			c.Instructions = "both"
			state := State{Version: buildinfo.Tag, Entries: map[string]Entry{}}
			put(t, filepath.Join(c.Project, ".igi", "ledger.jsonl"), "keep memory\n")
			for range 2 {
				tx, next, err := Plan(c, "install", state, files, &bytes.Buffer{})
				if err != nil {
					t.Fatal(err)
				}
				if err := tx.apply(); err != nil {
					t.Fatal(err)
				}
				state = next
			}
			for _, agent := range Agents {
				if !strings.Contains(get(t, filepath.Join(c.skillDir(agent), "SKILL.md")), "name: igotit") {
					t.Fatal(agent)
				}
				if !strings.Contains(get(t, filepath.Join(c.skillDir(agent), "assets", "engine-path.txt")), c.Bin) {
					t.Fatal("missing GUI engine fallback", agent)
				}
			}
			for _, scope := range []string{"user", "project"} {
				for _, agent := range Agents {
					name, _, manual := c.instructionTarget(agent, scope)
					if manual != "" {
						continue
					}
					if strings.Count(get(t, name), start) != 1 {
						t.Fatal("duplicate instructions", name)
					}
				}
			}
			c.Scope = "project"
			tx, next, err := Plan(c, "install", state, files, &bytes.Buffer{})
			if err != nil {
				t.Fatal(err)
			}
			if err := tx.apply(); err != nil {
				t.Fatal(err)
			}
			state = next
			for _, agent := range Agents {
				get(t, filepath.Join(c.skillDir(agent), "SKILL.md"))
			}
			c.ConfirmManual = true
			for _, scope := range []string{"project", "user"} {
				c.Scope = scope
				tx, next, err := Plan(c, "uninstall", state, files, &bytes.Buffer{})
				if err != nil {
					t.Fatal(err)
				}
				if err := tx.apply(); err != nil {
					t.Fatal(err)
				}
				state = next
			}
			if len(state.Entries) != 0 {
				t.Fatalf("uninstall left state: %+v", state.Entries)
			}
			binary := "igi"
			if osName == "windows" {
				binary += ".exe"
			}
			if exists(filepath.Join(c.Bin, binary)) {
				t.Fatal("engine retained after full removal")
			}
			if get(t, filepath.Join(c.Project, ".igi", "ledger.jsonl")) != "keep memory\n" {
				t.Fatal("memory changed")
			}
		})
	}
}

func TestReceiptAndIndependentInstructionRemoval(t *testing.T) {
	c, _ := fixture(t)
	c.Agents = []string{"codex"}
	c.Instructions = "both"
	global := filepath.Join(c.codexRoot(), "AGENTS.md")
	project := filepath.Join(c.Project, "AGENTS.md")
	put(t, global, "Existing personal text\r\n")
	put(t, project, "Existing project text without newline")
	operate(t, c, "install")
	operate(t, c, "update")
	if strings.Count(get(t, global), start) != 1 {
		t.Fatal("duplicate block")
	}
	// Preserve edits outside the managed block.
	put(t, global, get(t, global)+"New user text\n")
	c.Instructions = "project"
	operate(t, c, "instructions-remove")
	if get(t, project) != "Existing project text without newline" {
		t.Fatal("project text not restored")
	}
	if !strings.Contains(get(t, global), start) {
		t.Fatal("removed wrong scope")
	}
	if !exists(filepath.Join(c.skillDir("codex"), "SKILL.md")) {
		t.Fatal("instruction removal removed skill")
	}
	c.Instructions = "user"
	operate(t, c, "instructions-remove")
	operate(t, c, "instructions-remove")
	if get(t, global) != "Existing personal text\r\nNew user text\n" {
		t.Fatalf("personal text changed: %q", get(t, global))
	}
	operate(t, c, "uninstall")
}

func TestModifiedContentAndMalformedMarkersArePreserved(t *testing.T) {
	for _, body := range []string{"User text\n" + start + "\nunfinished", end + " before " + start, start + end + start + end} {
		t.Run(body, func(t *testing.T) {
			c, files := fixture(t)
			c.Agents = []string{"codex"}
			c.Instructions = "project"
			name := filepath.Join(c.Project, "AGENTS.md")
			put(t, name, body)
			_, _, err := Plan(c, "install", State{Entries: map[string]Entry{}}, files, &bytes.Buffer{})
			if err == nil {
				t.Fatal("accepted malformed markers")
			}
			if get(t, name) != body {
				t.Fatal("modified invalid file")
			}
			if exists(filepath.Join(c.Bin, "igi.exe")) {
				t.Fatal("partially installed")
			}
		})
	}
	c, _ := fixture(t)
	c.Agents = []string{"codex"}
	c.Instructions = "user"
	operate(t, c, "install")
	name := filepath.Join(c.codexRoot(), "AGENTS.md")
	edited := strings.Replace(get(t, name), "Use the installed", "User edited", 1)
	put(t, name, edited)
	var out, stderr bytes.Buffer
	code := Run([]string{"instructions-remove", "--home", c.Home, "--agents", "codex", "--instructions", "user", "--yes"}, strings.NewReader(""), &out, &stderr)
	if code == 0 || get(t, name) != edited {
		t.Fatal("overwrote edited instructions", stderr.String())
	}
	put(t, filepath.Join(c.skillDir("codex"), "SKILL.md"), "custom skill")
	code = Run([]string{"update", "--package", c.Package, "--home", c.Home, "--agents", "codex", "--yes"}, strings.NewReader(""), &out, &stderr)
	if code == 0 || get(t, filepath.Join(c.skillDir("codex"), "SKILL.md")) != "custom skill" {
		t.Fatal("overwrote modified skill")
	}
}

func TestInstructionPrecedenceAndSharedOwnership(t *testing.T) {
	c, _ := fixture(t)
	c.Agents = []string{"codex", "opencode", "claude-code"}
	c.Instructions = "both"
	put(t, filepath.Join(c.Project, "CLAUDE.md"), "Original project instructions\n")
	put(t, filepath.Join(c.claudeRoot(), "CLAUDE.md"), "Original personal instructions\n")
	operate(t, c, "install")
	if exists(filepath.Join(c.Project, "AGENTS.md")) {
		t.Fatal("new AGENTS.md suppressed OpenCode fallback")
	}
	if !exists(filepath.Join(c.Project, "AGENTS.override.md")) {
		t.Fatal("Codex instructions not in effective target")
	}
	if exists(filepath.Join(c.configRoot(), "opencode", "AGENTS.md")) {
		t.Fatal("new global file suppressed OpenCode fallback")
	}
	if strings.Count(get(t, filepath.Join(c.claudeRoot(), "CLAUDE.md")), start) != 1 {
		t.Fatal("shared instructions duplicated")
	}
	c.Agents = []string{"claude-code"}
	operate(t, c, "instructions-remove")
	if !strings.Contains(get(t, filepath.Join(c.claudeRoot(), "CLAUDE.md")), start) {
		t.Fatal("removed instructions still used by OpenCode")
	}
	c.Agents = []string{"opencode"}
	operate(t, c, "instructions-remove")
	if get(t, filepath.Join(c.claudeRoot(), "CLAUDE.md")) != "Original personal instructions\n" {
		t.Fatal("shared original not restored")
	}
}

func TestManualFallbackIsNotReportedAsComplete(t *testing.T) {
	c, _ := fixture(t)
	c.Agents = []string{"cursor"}
	c.Instructions = "user"
	out := operate(t, c, "install")
	if !strings.Contains(out, "MANUAL PENDING add") {
		t.Fatal(out)
	}
	state, err := loadState(filepath.Join(c.Data, "install.json"))
	if err != nil {
		t.Fatal(err)
	}
	if state.Entries["manual:cursor:user"].Manual != "PENDING add" {
		t.Fatal(state)
	}
	if exists(filepath.Join(c.Home, "AGENTS.md")) {
		t.Fatal("invented a global Cursor file")
	}
	out = operate(t, c, "instructions-remove")
	if !strings.Contains(out, "PENDING remove") {
		t.Fatal(out)
	}
	c.ConfirmManual = true
	operate(t, c, "instructions-remove")
	state, err = loadState(filepath.Join(c.Data, "install.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := state.Entries["manual:cursor:user"]; ok {
		t.Fatal("confirmation ignored")
	}
}

func TestPackageVerificationAndCancellation(t *testing.T) {
	c, _ := fixture(t)
	if _, err := validatePackage(c.Package); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(c.Package, "skills", "igotit", "SKILL.md"), "tampered")
	if _, err := validatePackage(c.Package); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatal("tampered package accepted", err)
	}
	c, _ = fixture(t)
	var out, stderr bytes.Buffer
	code := Run([]string{"install", "--home", c.Home, "--package", c.Package}, strings.NewReader("codex\nuser\nnone\nn\n"), &out, &stderr)
	if code != 0 || !strings.Contains(out.String(), "Cancelled") {
		t.Fatal(code, out.String(), stderr.String())
	}
	if exists(filepath.Join(c.skillDir("codex"), "SKILL.md")) {
		t.Fatal("cancelled setup installed files")
	}
	// No implicit affirmative answer on piped/closed input.
	if code := Run(nil, strings.NewReader(""), &out, &stderr); code == 0 {
		t.Fatal("EOF accepted as approval")
	}
}

func TestInstallerAdvisoryLock(t *testing.T) {
	name := filepath.Join(t.TempDir(), ".lock")
	first, err := acquire(name)
	if err != nil {
		t.Fatal(err)
	}
	second, err := acquire(name)
	if err == nil {
		release(second)
		release(first)
		t.Fatal("concurrent installer accepted")
	}
	release(first)
	third, err := acquire(name)
	if err != nil {
		t.Fatal("lock not released", err)
	}
	release(third)
}

func TestTargetsAndCustomRoots(t *testing.T) {
	c, _ := fixture(t)
	c.IgnoreEnvironment = false
	t.Setenv("CODEX_HOME", filepath.Join(c.Home, "custom-codex"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(c.Home, "custom-claude"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(c.Home, "custom-config"))
	name, _, _ := c.instructionTarget("codex", "user")
	if name != filepath.Join(c.Home, "custom-codex", "AGENTS.md") {
		t.Fatal(name)
	}
	put(t, filepath.Join(c.Home, "custom-codex", "AGENTS.override.md"), "Override")
	name, _, _ = c.instructionTarget("codex", "user")
	if !strings.HasSuffix(name, "AGENTS.override.md") {
		t.Fatal(name)
	}
	if !strings.Contains(c.skillDir("claude-code"), "custom-claude") || !strings.Contains(c.skillDir("opencode"), "custom-config") {
		t.Fatal("custom roots ignored")
	}
	if c.skillDir("gemini-cli") == c.skillDir("antigravity") {
		t.Fatal("Google integrations conflated")
	}
	put(t, filepath.Join(c.Home, ".gemini", "settings.json"), `{"context":{"fileName":["MY_RULES.md","GEMINI.md"]}}`)
	name, _, manual := c.instructionTarget("gemini-cli", "user")
	if manual != "" || !strings.HasSuffix(name, "MY_RULES.md") {
		t.Fatal(name, manual)
	}
	put(t, filepath.Join(c.Home, ".gemini", "settings.json"), `{"context":{"fileName":"../escape"}}`)
	_, _, manual = c.instructionTarget("gemini-cli", "user")
	if manual == "" {
		t.Fatal("unsafe custom filename accepted")
	}
}

func TestTransactionsRollBackAndRejectSymlinks(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "a")
	b := filepath.Join(root, "b")
	put(t, a, "original")
	put(t, b, "old")
	tx := &transaction{}
	if err := tx.add(a, []byte("new"), false, 0644); err != nil {
		t.Fatal(err)
	}
	if err := tx.add(b, []byte("next"), false, 0644); err != nil {
		t.Fatal(err)
	}
	put(t, b, "changed concurrently")
	if err := tx.apply(); err == nil {
		t.Fatal("concurrent edit not detected")
	}
	if get(t, a) != "original" || get(t, b) != "changed concurrently" {
		t.Fatal("rollback lost user content")
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(a, link); err != nil {
		if runtime.GOOS == "windows" {
			return
		}
		t.Fatal(err)
	}
	if err := safePath(link); err == nil {
		t.Fatal("symlink accepted")
	}
}

func TestUnixProfileRoundTrip(t *testing.T) {
	t.Setenv("SHELL", "/bin/zsh")
	c, files := fixture(t)
	c.OS = "linux"
	c.Agents = []string{"codex"}
	put(t, filepath.Join(c.Home, ".profile"), "original profile")
	s := State{Entries: map[string]Entry{}}
	for range 2 {
		tx, next, err := Plan(c, "install", s, files, &bytes.Buffer{})
		if err != nil {
			t.Fatal(err)
		}
		if err := tx.apply(); err != nil {
			t.Fatal(err)
		}
		s = next
	}
	if strings.Count(get(t, filepath.Join(c.Home, ".profile")), "# >>> igotit PATH >>>") != 1 {
		t.Fatal("duplicate PATH")
	}
	if strings.Count(get(t, filepath.Join(c.Home, ".zshrc")), "# >>> igotit PATH >>>") != 1 {
		t.Fatal("interactive zsh PATH missing")
	}
	tx, _, err := Plan(c, "uninstall", s, files, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.apply(); err != nil {
		t.Fatal(err)
	}
	if get(t, filepath.Join(c.Home, ".profile")) != "original profile" {
		t.Fatal("profile changed")
	}
	if exists(filepath.Join(c.Home, ".zshrc")) {
		t.Fatal("empty zsh profile created by setup was not removed")
	}
}

func TestMultiAgentProjectInstallSharesAgentsMD(t *testing.T) {
	c, _ := fixture(t)
	c.Agents = []string{"codex", "antigravity"}
	c.Instructions = "project"
	operate(t, c, "install")
	if !exists(filepath.Join(c.Project, "AGENTS.md")) {
		t.Fatal("missing AGENTS.md")
	}
	if exists(filepath.Join(c.Project, "GEMINI.md")) {
		t.Fatal("antigravity created duplicate GEMINI.md when AGENTS.md was staged in the same transaction")
	}
	operate(t, c, "update")
	if exists(filepath.Join(c.Project, "GEMINI.md")) {
		t.Fatal("update created duplicate GEMINI.md")
	}
}

func TestSubcommandHelpExitsZero(t *testing.T) {
	var out, stderr bytes.Buffer
	code := Run([]string{"install", "--help"}, strings.NewReader(""), &out, &stderr)
	if code != 0 || !strings.Contains(out.String(), "igi setup") {
		t.Fatalf("install --help: exit %d, out=%q, err=%q", code, out.String(), stderr.String())
	}
}

func TestEmbeddedSkillsAndAgentDetection(t *testing.T) {
	files, err := EmbeddedSkillFiles()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"skills/igotit/SKILL.md", "skills/igotit/assets/instructions.md", "skills/igotit/references/cli.md"} {
		if len(files[want]) == 0 {
			t.Fatalf("missing embedded file %s", want)
		}
	}
	c, _ := fixture(t)
	put(t, filepath.Join(c.Home, ".cursor", "settings.json"), "{}")
	put(t, filepath.Join(c.Home, ".gemini", "config", "rules", "x.md"), "")
	detected := DetectAgents(c)
	if !member(detected, "cursor") || !member(detected, "antigravity") || member(detected, "opencode") {
		t.Fatalf("unexpected detected agents: %v", detected)
	}
}

func TestProjectScopeDefaultsToCurrentDirectory(t *testing.T) {
	c, _ := fixture(t)
	orig, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(c.Project); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })
	var out, stderr bytes.Buffer
	// No --project flag and no --package flag: uses cwd and embedded skills.
	code := Run([]string{"install", "--home", c.Home, "--agents", "codex", "--scope", "project", "--instructions", "project", "--yes"}, strings.NewReader(""), &out, &stderr)
	if code != 0 {
		t.Fatalf("cwd project install failed (%d): %s\n%s", code, stderr.String(), out.String())
	}
	if !exists(filepath.Join(c.Project, ".agents", "skills", "igotit", "SKILL.md")) {
		t.Fatal("missing project skill in cwd")
	}
	if !strings.Contains(get(t, filepath.Join(c.Project, "AGENTS.md")), start) {
		t.Fatal("missing AGENTS.md instructions in cwd")
	}
}

func TestRunInitInteractiveOnboarding(t *testing.T) {
	c, _ := fixture(t)
	// First project: no user-level skill yet -> choose (1) local skill + (y) AGENTS.md.
	var out, stderr bytes.Buffer
	code := RunInitWithHome(c.Home, c.Project, strings.NewReader("codex\n1\ny\n"), &out, &stderr)
	if code != 0 {
		t.Fatalf("RunInitWithHome failed (%d): %s\n%s", code, stderr.String(), out.String())
	}
	if !exists(filepath.Join(c.Project, ".agents", "skills", "igotit", "SKILL.md")) {
		t.Fatal("missing project-local skill")
	}
	if !strings.Contains(get(t, filepath.Join(c.Project, "AGENTS.md")), start) {
		t.Fatal("missing project AGENTS.md block")
	}

	// Install user-level skill, then init a second project: should note user-level skill is optional.
	c.Agents = []string{"codex"}
	c.Scope = "user"
	c.Instructions = "none"
	operate(t, c, "install")

	project2 := filepath.Join(t.TempDir(), "project2")
	if err := os.MkdirAll(project2, 0755); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	stderr.Reset()
	// Accept defaults: codex, skip local skill (n), inject AGENTS.md (y).
	code = RunInitWithHome(c.Home, project2, strings.NewReader("codex\n\n\n"), &out, &stderr)
	if code != 0 {
		t.Fatalf("second RunInitWithHome failed (%d): %s\n%s", code, stderr.String(), out.String())
	}
	if !strings.Contains(out.String(), "already installed at user level") {
		t.Fatalf("expected user-level skill hint in output:\n%s", out.String())
	}
	if exists(filepath.Join(project2, ".agents", "skills", "igotit", "SKILL.md")) {
		t.Fatal("should not have installed local skill when user accepted default N")
	}
	if !strings.Contains(get(t, filepath.Join(project2, "AGENTS.md")), start) {
		t.Fatal("missing AGENTS.md block in second project")
	}
}

func TestRegisterEngine(t *testing.T) {
	c, _ := fixture(t)
	binary := "igi"
	if c.OS == "windows" {
		binary += ".exe"
	}
	put(t, filepath.Join(c.Bin, binary), "fake-igi-binary")
	var out, stderr bytes.Buffer
	code := RegisterEngine(c.Home, &out, &stderr)
	if code != 0 {
		t.Fatalf("RegisterEngine failed (%d): %s", code, stderr.String())
	}
	if !strings.Contains(out.String(), "igi init") {
		t.Fatalf("expected igi init next-step message, got: %s", out.String())
	}
	s, err := loadState(filepath.Join(c.Data, "install.json"))
	if err != nil {
		t.Fatal(err)
	}
	if s.Entries[filepath.Join(c.Bin, binary)].Kind != "engine" {
		t.Fatalf("engine not recorded in receipt: %+v", s.Entries)
	}
}

func TestScopePrerequisitesAndPartialUninstall(t *testing.T) {
	c, files := fixture(t)
	c.Scope = "project"
	c.Agents = []string{"codex"}
	c.Instructions = "user"
	if _, _, err := Plan(c, "install", State{Entries: map[string]Entry{}}, files, &bytes.Buffer{}); err == nil {
		t.Fatal("global guidance accepted without a global skill")
	}
	c.Scope = "user"
	c.Instructions = "none"
	c.Agents = []string{"codex", "gemini-cli"}
	operate(t, c, "install")
	c.Agents = []string{"codex"}
	operate(t, c, "uninstall")
	name := "igi"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if !exists(filepath.Join(c.Bin, name)) {
		t.Fatal("removed engine still used by another agent")
	}
	if !exists(filepath.Join(c.skillDir("gemini-cli"), "SKILL.md")) {
		t.Fatal("removed unselected agent")
	}
	c.Agents = []string{"gemini-cli"}
	operate(t, c, "uninstall")
	if exists(filepath.Join(c.Bin, name)) {
		t.Fatal("retained unused engine")
	}
}
