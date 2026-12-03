package setup

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// RegisterEngine records an already-installed igi binary in the receipt and adds
// its directory to the user's PATH with zero interactive prompts.
func RegisterEngine(home string, out, stderr io.Writer) int {
	fail := func(err error) int { fmt.Fprintln(stderr, err); return 1 }
	c, err := Defaults(home, "")
	if err != nil {
		return fail(err)
	}
	binary := "igi"
	if c.OS == "windows" {
		binary += ".exe"
	}
	enginePath := filepath.Join(c.Bin, binary)
	data, present, err := readFile(enginePath)
	if err != nil {
		return fail(err)
	}
	if !present {
		return fail(fmt.Errorf("igi binary not found at %s", enginePath))
	}
	if err := safePath(c.Data); err != nil {
		return fail(err)
	}
	if err := os.MkdirAll(c.Data, 0755); err != nil {
		return fail(err)
	}
	if err := safePath(filepath.Join(c.Data, ".lock")); err != nil {
		return fail(err)
	}
	lock, err := acquire(filepath.Join(c.Data, ".lock"))
	if err != nil {
		return fail(err)
	}
	defer release(lock)
	stateFile := filepath.Join(c.Data, "install.json")
	s, err := loadState(stateFile)
	if err != nil {
		return fail(err)
	}
	t := &transaction{}
	s.Entries[enginePath] = Entry{Kind: "engine", Scope: "user", Hash: digest(data)}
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
				return fail(err)
			}
		}
	}
	undo, err := userPath(c, &s, true)
	if err != nil {
		return fail(err)
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		_ = undo()
		return fail(err)
	}
	b = append(b, '\n')
	if err := t.add(stateFile, b, false, 0600); err != nil {
		_ = undo()
		return fail(err)
	}
	if err := t.apply(); err != nil {
		_ = undo()
		return fail(err)
	}
	fmt.Fprintf(out, "Installed igi to %s\n", enginePath)
	fmt.Fprintln(out, "Restart your terminal, then run `igi init` inside your project.")
	return 0
}

// HasUserSkill reports whether every selected agent already has the igotit skill
// installed at the user level.
func HasUserSkill(c Config, agents []string) bool {
	if len(agents) == 0 {
		return false
	}
	global := c
	global.Scope = "user"
	for _, a := range agents {
		if !exists(filepath.Join(global.skillDir(a), "SKILL.md")) {
			return false
		}
	}
	return true
}

// RunInit runs the interactive project onboarding after `igi init` creates `.igi/`.
// It offers local/user skill installation (noting if the user-level skill already
// exists) and project AGENTS.md / native rule injection.
func RunInit(project string, in io.Reader, out, stderr io.Writer) int {
	return RunInitWithHome("", project, in, out, stderr)
}

func RunInitWithHome(home, project string, in io.Reader, out, stderr io.Writer) int {
	fail := func(err error) int { fmt.Fprintln(stderr, err); return 1 }
	c, err := Defaults(home, "")
	if err != nil {
		return fail(err)
	}
	project, err = filepath.Abs(project)
	if err != nil {
		return fail(err)
	}
	c.Project = project
	reader := bufio.NewReader(in)
	ask := func(label, fallback string) (string, error) {
		fmt.Fprintf(out, "%s [%s]: ", label, fallback)
		s, err := reader.ReadString('\n')
		if err != nil && err != io.EOF {
			return "", err
		}
		s = strings.TrimSpace(s)
		if s == "" {
			if err == io.EOF {
				return fallback, nil
			}
			s = fallback
		}
		return s, nil
	}
	detected := DetectAgents(c)
	defaultAgents := "all"
	if len(detected) > 0 {
		defaultAgents = strings.Join(detected, ",")
		fmt.Fprintf(out, "Detected agents: %s\n", defaultAgents)
	}
	agentInput, err := ask("Agents to configure (comma-separated, 'all', or 'none')", defaultAgents)
	if err != nil {
		return fail(err)
	}
	if strings.EqualFold(agentInput, "none") || strings.EqualFold(agentInput, "skip") {
		return 0
	}
	var selected []string
	if strings.EqualFold(agentInput, "all") {
		selected = append([]string{}, Agents...)
	} else {
		for _, a := range strings.Split(agentInput, ",") {
			a = strings.TrimSpace(a)
			if !member(Agents, a) {
				return fail(fmt.Errorf("unknown agent %q", a))
			}
			selected = union(selected, []string{a})
		}
	}
	c.Agents = selected

	skillScope := ""
	if HasUserSkill(c, selected) {
		ans, err := ask("Install igotit skill locally in this project? (optional — already installed at user level) y/N", "n")
		if err != nil {
			return fail(err)
		}
		if strings.EqualFold(ans, "y") || strings.EqualFold(ans, "yes") {
			skillScope = "project"
		}
	} else {
		fmt.Fprintln(out, "Install the igotit skill:")
		fmt.Fprintln(out, "  1) Locally in this project")
		fmt.Fprintln(out, "  2) Globally at user level (shared across projects)")
		fmt.Fprintln(out, "  3) Skip")
		ans, err := ask("Choice (1/2/3)", "1")
		if err != nil {
			return fail(err)
		}
		switch strings.ToLower(ans) {
		case "1", "project", "local":
			skillScope = "project"
		case "2", "user", "global":
			skillScope = "user"
		case "3", "skip", "none", "n", "no":
			skillScope = ""
		default:
			return fail(fmt.Errorf("invalid choice %q", ans))
		}
	}

	instrAns, err := ask("Inject igotit instructions into this project's AGENTS.md / agent rules so agents use it automatically? Y/n", "y")
	if err != nil {
		return fail(err)
	}
	wantInstructions := strings.EqualFold(instrAns, "y") || strings.EqualFold(instrAns, "yes")
	if skillScope == "" && !wantInstructions {
		return 0
	}

	files, err := EmbeddedSkillFiles()
	if err != nil {
		return fail(err)
	}
	if err := safePath(c.Data); err != nil {
		return fail(err)
	}
	if err := os.MkdirAll(c.Data, 0755); err != nil {
		return fail(err)
	}
	if err := safePath(filepath.Join(c.Data, ".lock")); err != nil {
		return fail(err)
	}
	lock, err := acquire(filepath.Join(c.Data, ".lock"))
	if err != nil {
		return fail(err)
	}
	defer release(lock)
	stateFile := filepath.Join(c.Data, "install.json")
	s, err := loadState(stateFile)
	if err != nil {
		return fail(err)
	}

	action := "instructions-add"
	c.Scope = "project"
	if skillScope != "" {
		action = "install"
		c.Scope = skillScope
	}
	if wantInstructions {
		c.Instructions = "project"
	} else {
		c.Instructions = "none"
	}

	t, s, err := Plan(c, action, s, files, out)
	if err != nil {
		return fail(err)
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fail(err)
	}
	b = append(b, '\n')
	if err := t.add(stateFile, b, false, 0600); err != nil {
		return fail(err)
	}
	if err := t.apply(); err != nil {
		return fail(err)
	}
	for _, ch := range t.changes {
		if ch.path == stateFile {
			continue
		}
		fmt.Fprintf(out, "  configured %s\n", ch.path)
	}
	fmt.Fprintln(out, "Ready! Start working with your agent in this project.")
	return 0
}
