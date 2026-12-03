package setup

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"igotit/internal/buildinfo"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const help = `igotit setup — installation and agent integration

Run install.sh or install.ps1 with no arguments for guided setup.

Actions: install, update, instructions-add, instructions-remove, uninstall, status
Options (after the action):
  --agents codex,claude-code,cursor,opencode,gemini-cli,antigravity  (or all)
  --scope user|project              skill scope (default user)
  --instructions none|user|project|both   optional instruction scope
  --project PATH                   project directory
  --yes                            noninteractive; injection defaults to none
  --confirm-manual                 acknowledge completion of manual rule steps
  --home PATH                      isolated/portable user profile
  --package PATH                   extracted release package

No engine, skill or project memory is removed by instructions-remove.
Uninstall preserves project memory and retains the engine while other managed
skills or instructions still need it. Cursor user rules require a manual step.
`

func Run(args []string, in io.Reader, out, stderr io.Writer) int {
	fail := func(err error) int { fmt.Fprintln(stderr, err); return 1 }
	if len(args) == 1 && args[0] == "--version" {
		fmt.Fprintln(out, "igotit setup "+buildinfo.Tag)
		return 0
	}
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprint(out, help)
		return 0
	}
	exe, err := os.Executable()
	if err != nil {
		return fail(err)
	}
	guided := len(args) == 0
	action := "install"
	if !guided {
		action = args[0]
	}
	flags := flag.NewFlagSet("igi-setup", flag.ContinueOnError)
	flags.SetOutput(stderr)
	home, pkg, project, scope, instructions, agentList := "", filepath.Dir(exe), "", "user", "none", ""
	yes, confirmManual := false, false
	flags.StringVar(&home, "home", "", "portable profile")
	flags.StringVar(&pkg, "package", pkg, "release directory")
	flags.StringVar(&project, "project", "", "project directory")
	flags.StringVar(&scope, "scope", "user", "skill scope")
	flags.StringVar(&instructions, "instructions", "none", "instruction scope")
	flags.StringVar(&agentList, "agents", "", "selected agents")
	flags.BoolVar(&yes, "yes", false, "noninteractive")
	flags.BoolVar(&confirmManual, "confirm-manual", false, "acknowledge manual steps")
	if !guided {
		if err := flags.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				fmt.Fprint(out, help)
				return 0
			}
			return 2
		}
		if flags.NArg() != 0 {
			return fail(fmt.Errorf("unexpected arguments"))
		}
	}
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
				return "", fmt.Errorf("input ended; use explicit options and --yes for noninteractive setup")
			}
			s = fallback
		}
		return s, nil
	}
	if guided {
		fmt.Fprintln(out, "igotit setup")
		action, err = ask("Action: install, update, instructions-add, instructions-remove, uninstall, status", "install")
		if err != nil {
			return fail(err)
		}
	}
	c, err := Defaults(home, pkg)
	if err != nil {
		return fail(err)
	}
	if action == "status" {
		s, err := loadState(filepath.Join(c.Data, "install.json"))
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(out, "igotit setup (%s)\nEngine directory: %s\nReceipt: %s\n", buildinfo.Tag, c.Bin, filepath.Join(c.Data, "install.json"))
		keys := []string{}
		for name := range s.Entries {
			keys = append(keys, name)
		}
		sort.Strings(keys)
		for _, name := range keys {
			e := s.Entries[name]
			fmt.Fprintf(out, "%s [%s] %s %s\n", e.Kind, e.Scope, name, e.Manual)
		}
		return 0
	}
	if !member([]string{"install", "update", "uninstall", "instructions-add", "instructions-remove"}, action) {
		return fail(fmt.Errorf("unknown action %q; use --help", action))
	}
	if !yes {
		if agentList == "" {
			agentList, err = ask("Agents (comma-separated): "+strings.Join(Agents, ", "), "all")
			if err != nil {
				return fail(err)
			}
		}
		if action == "install" || action == "update" || action == "uninstall" {
			scope, err = ask("Skill scope: user or project", scope)
			if err != nil {
				return fail(err)
			}
		}
		defaultInstructions := instructions
		if defaultInstructions == "none" && (action == "instructions-add" || action == "instructions-remove") {
			defaultInstructions = "user"
		} else if defaultInstructions == "none" && action == "uninstall" {
			defaultInstructions = scope
		}
		instructions, err = ask("Optional persistent instructions: none, user, project, both", defaultInstructions)
		if err != nil {
			return fail(err)
		}
	}
	if agentList == "" {
		return fail(fmt.Errorf("choose --agents (or all)"))
	}
	if agentList == "all" {
		c.Agents = append([]string{}, Agents...)
	} else {
		for _, a := range strings.Split(agentList, ",") {
			a = strings.TrimSpace(a)
			if !member(Agents, a) {
				return fail(fmt.Errorf("unknown agent %q", a))
			}
			c.Agents = union(c.Agents, []string{a})
		}
	}
	if scope == "project" || instructions == "project" || instructions == "both" {
		if project == "" && !yes {
			project, err = ask("Project directory", ".")
			if err != nil {
				return fail(err)
			}
		}
		if project == "" {
			return fail(fmt.Errorf("--project is required for project scope"))
		}
	}
	if project != "" {
		project, err = filepath.Abs(project)
		if err != nil {
			return fail(err)
		}
	}
	c.Scope, c.Project, c.Instructions, c.ConfirmManual = scope, project, instructions, confirmManual
	if (action == "instructions-add" || action == "instructions-remove") && instructions == "none" {
		return fail(fmt.Errorf("choose --instructions user, project, or both"))
	}
	// Package verification is needed for installation and new instruction text,
	// but removal must keep working even after an archive is no longer available.
	files := map[string][]byte{}
	if action == "install" || action == "update" || action == "instructions-add" {
		files, err = validatePackage(c.Package)
		if err != nil {
			return fail(err)
		}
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
	t, s, err := Plan(c, action, s, files, out)
	if err != nil {
		return fail(err)
	}
	fmt.Fprintf(out, "\n%s for %s\n", action, strings.Join(c.Agents, ", "))
	for _, ch := range t.changes {
		verb := "write"
		if ch.remove {
			verb = "remove"
		}
		fmt.Fprintf(out, "  %s %s\n", verb, ch.path)
	}
	fmt.Fprintln(out, "Shared instruction files can apply to more than one agent. Project memory is preserved.")
	if !yes {
		answer, err := ask("Apply these changes? y/n", "n")
		if err != nil {
			return fail(err)
		}
		if answer != "y" && answer != "yes" {
			fmt.Fprintln(out, "Cancelled; no installation files changed.")
			return 0
		}
	}
	needEngine := false
	for _, e := range s.Entries {
		if e.Kind == "engine" {
			needEngine = true
		}
	}
	undo := func() error { return nil }
	if action == "install" || action == "update" || action == "uninstall" {
		undo, err = userPath(c, &s, needEngine)
		if err != nil {
			return fail(err)
		}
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
		undoErr := undo()
		if undoErr != nil {
			err = fmt.Errorf("%w; PATH rollback: %v", err, undoErr)
		}
		return fail(err)
	}
	fmt.Fprintf(out, "\nSetup saved. Receipt: %s\n", stateFile)
	if action == "install" || action == "update" {
		fmt.Fprintf(out, "Engine: %s\nRestart your terminal and agent to pick up PATH and skill changes.\nCheck: igi --version\nTry: Use the igotit skill while you work on this project.\n", c.Bin)
	}
	if action == "uninstall" {
		fmt.Fprintln(out, "Unselected agents, other scopes, and their instructions are retained. Use status to see remaining setup.")
	}
	for _, e := range s.Entries {
		if strings.HasPrefix(e.Manual, "PENDING") {
			fmt.Fprintln(out, "Manual instruction setup/removal is still PENDING. After completing it, repeat the action with --confirm-manual.")
		}
	}
	return 0
}
