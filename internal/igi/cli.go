package igi

import (
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

//go:embed assets/SKILL.md assets/AGENTS_SNIPPET.md
var assets embed.FS

const help = `igi — local file, contract, knowledge and task graph

Usage: igi <command> [arguments] [flags]
  init   [--skill] [--agents-md]
  brief  [--budget 1000] [--json]
  ctx    <ID-or-relative-path> [--depth 2] [--budget 1500] [--json]
  find   <query> [--kind KIND] [--tag TAG] [--budget 800] [--json]
  show   <id...> [--budget 1500] [--json]
  apply  [--file PATH] [--dry-run] [--json]   (otherwise reads NDJSON stdin)
  check  [--git] [--warn] [--json]

Exit codes: 0 success, 1 runtime/I/O, 2 invalid input, 3 audit issues.
Paths and attempt evidence are relative to the .igi project root.
`

// Run is the CLI boundary; the graph/storage layer has no process-global state.
func Run(cwd string, args []string, in io.Reader, out, stderr io.Writer) int {
	runtimeError := func(err error) int { fmt.Fprintln(stderr, err); return 1 }
	inputError := func(err error) int { fmt.Fprintln(stderr, err); return 2 }
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprint(out, help)
		return 0
	}
	command := args[0]
	if !contains(strings.Fields("init brief ctx find show apply check"), command) {
		return inputError(fmt.Errorf("unknown command %q", command))
	}
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	asJSON, skill, agents, dryRun, withGit, warn := false, false, false, false, false, false
	budget, depth := 1500, 2
	file, kind, tag := "", "", ""
	if command != "init" {
		fs.BoolVar(&asJSON, "json", false, "structured JSON output")
	}
	switch command {
	case "init":
		fs.BoolVar(&skill, "skill", false, "install igi skill")
		fs.BoolVar(&agents, "agents-md", false, "install AGENTS.md snippet")
	case "brief":
		fs.IntVar(&budget, "budget", 1000, "maximum output tokens")
	case "ctx":
		fs.IntVar(&budget, "budget", 1500, "maximum output tokens")
		fs.IntVar(&depth, "depth", 2, "neighbor hops")
	case "find":
		fs.IntVar(&budget, "budget", 800, "maximum output tokens")
		fs.StringVar(&kind, "kind", "", "node kind")
		fs.StringVar(&tag, "tag", "", "exact tag")
	case "show":
		fs.IntVar(&budget, "budget", 1500, "maximum output tokens")
	case "apply":
		fs.StringVar(&file, "file", "", "NDJSON file")
		fs.BoolVar(&dryRun, "dry-run", false, "validate without changing state")
	case "check":
		fs.BoolVar(&withGit, "git", false, "audit unmapped git changes")
		fs.BoolVar(&warn, "warn", false, "exit zero for audit issues")
	}
	positionals, err := parseFlags(fs, args[1:])
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(out, help)
		return 0
	}
	if err != nil {
		return inputError(err)
	}
	if budget <= 0 || budget > int(^uint(0)>>1)/4 || depth < 0 {
		return inputError(fmt.Errorf("budget must be positive and depth nonnegative"))
	}
	if (command == "ctx" || command == "find") && len(positionals) != 1 || command == "show" && len(positionals) == 0 || contains([]string{"init", "brief", "apply", "check"}, command) && len(positionals) != 0 {
		return inputError(fmt.Errorf("invalid arguments for %s; use igi --help", command))
	}
	if kind != "" && !contains(strings.Fields("knowledge decision task file contract"), kind) {
		return inputError(fmt.Errorf("unknown kind %q", kind))
	}
	if command == "ctx" || command == "show" {
		for i, p := range positionals {
			positionals[i], err = normalizeID(p, command == "ctx")
			if err != nil {
				return inputError(err)
			}
		}
	}
	if command == "init" {
		if err := initialize(cwd, skill, agents); err != nil {
			return runtimeError(err)
		}
		fmt.Fprintln(out, "Initialized .igi/")
		return 0
	}
	root, err := findRoot(cwd)
	if err != nil {
		return runtimeError(err)
	}
	s, err := openStore(root)
	if err != nil {
		return runtimeError(err)
	}
	defer s.Close()
	if command == "apply" {
		var b []byte
		if file != "" {
			if !filepath.IsAbs(file) {
				file = filepath.Join(cwd, file)
			}
			b, err = os.ReadFile(file)
		} else {
			b, err = io.ReadAll(in)
		}
		if err != nil {
			return runtimeError(err)
		}
		generated, err := s.apply(b)
		if err != nil {
			var pathErr *os.PathError
			if errors.As(err, &pathErr) {
				return runtimeError(err)
			}
			var batch *batchError
			if errors.As(err, &batch) {
				return inputError(err)
			}
			return runtimeError(err)
		}
		if !dryRun {
			if err := s.commit(); err != nil {
				return runtimeError(err)
			}
		}
		if asJSON {
			if err := json.NewEncoder(out).Encode(struct {
				DryRun    bool     `json:"dry_run"`
				Generated []string `json:"generated_ids"`
			}{dryRun, generated}); err != nil {
				return runtimeError(err)
			}
		} else {
			if dryRun {
				fmt.Fprintln(out, "Valid (dry run)")
			} else {
				fmt.Fprintln(out, "Applied")
			}
			for _, id := range generated {
				fmt.Fprintln(out, id)
			}
		}
		return 0
	}
	// Input errors above, including missing show IDs, must not repair a cache.
	if command == "show" {
		for _, id := range positionals {
			if s.Graph.Nodes[id] == nil {
				return inputError(fmt.Errorf("node not found: %s", id))
			}
		}
	}
	if err := s.ensureCache(); err != nil {
		return runtimeError(err)
	}
	var items []Item
	switch command {
	case "brief":
		items, err = s.brief()
	case "ctx":
		items, err = s.context(positionals[0], depth)
	case "find":
		items, err = s.find(positionals[0], kind, tag)
	case "show":
		items, err = s.show(positionals)
	case "check":
		items, err = s.check(withGit)
	}
	if err != nil {
		return runtimeError(err)
	}
	var b []byte
	if command == "check" {
		b = encodeReport(items, []Omission{}, asJSON)
		if len(items) == 0 && !asJSON {
			b = []byte("OK\n")
		}
	} else {
		b, err = render(items, budget, asJSON)
		if err != nil {
			return runtimeError(err)
		}
	}
	if _, err := out.Write(b); err != nil {
		return runtimeError(err)
	}
	if command == "check" && len(items) > 0 && !warn {
		return 3
	}
	return 0
}

// flag.FlagSet supplies validation; reorder only to allow flags after targets.
func parseFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	options, pos := []string{}, []string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			pos = append(pos, a)
			continue
		}
		name := strings.TrimLeft(strings.SplitN(a, "=", 2)[0], "-")
		if name == "help" || name == "h" {
			return nil, flag.ErrHelp
		}
		f := fs.Lookup(name)
		if f == nil {
			return nil, fmt.Errorf("unknown flag %s", a)
		}
		options = append(options, a)
		boolFlag, ok := f.Value.(interface{ IsBoolFlag() bool })
		if !strings.Contains(a, "=") && !(ok && boolFlag.IsBoolFlag()) {
			if i+1 == len(args) {
				return nil, fmt.Errorf("flag %s requires a value", a)
			}
			i++
			options = append(options, args[i])
		}
	}
	if err := fs.Parse(options); err != nil {
		return nil, err
	}
	return pos, nil
}

func initialize(cwd string, skill, agents bool) error {
	root, err := filepath.Abs(cwd)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(root, ".igi"), 0755); err != nil {
		return err
	}
	s, err := openStoreMode(root, true)
	if err != nil {
		return err
	}
	defer s.Close()
	ignore := []byte("cache.db\ncache.db-wal\ncache.db-shm\n.lock\n.igi-tmp-*\n")
	if err := atomicWrite(filepath.Join(root, ".igi", ".gitignore"), ignore, 0644); err != nil {
		return err
	}
	if err := s.ensureCache(); err != nil {
		return err
	}
	if skill {
		dir := filepath.Join(root, ".agents", "skills", "igi")
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
		b, _ := assets.ReadFile("assets/SKILL.md")
		if err := atomicWrite(filepath.Join(dir, "SKILL.md"), b, 0644); err != nil {
			return err
		}
	}
	if agents {
		name := filepath.Join(root, "AGENTS.md")
		b, err := os.ReadFile(name)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		snippet, _ := assets.ReadFile("assets/AGENTS_SNIPPET.md")
		text := string(b)
		start, end := strings.Index(text, "<!-- igi:start -->"), strings.Index(text, "<!-- igi:end -->")
		if start >= 0 {
			if end < start {
				return fmt.Errorf("AGENTS.md has unmatched igi markers")
			}
			text = text[:start] + string(snippet) + strings.TrimPrefix(text[end+len("<!-- igi:end -->"):], "\n")
		} else {
			if end >= 0 {
				return fmt.Errorf("AGENTS.md has unmatched igi markers")
			}
			if len(text) > 0 && !strings.HasSuffix(text, "\n") {
				text += "\n"
			}
			if len(text) > 0 {
				text += "\n"
			}
			text += string(snippet)
		}
		if text != string(b) {
			if err := atomicWrite(name, []byte(text), 0644); err != nil {
				return err
			}
		}
	}
	return nil
}
