package igotit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"igotit/internal/buildinfo"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/spf13/pflag"
)

const topHelp = `igotit - local knowledge, task, and codebase graph

Usage: igotit [--path PATH] <command> [arguments] [flags]

Global options:
  --path PATH     project root or .igotit directory
  -v, --version   print version
  -h, --help      show help

Project & agent integration:
  init          initialize .igotit/, skill file, and agent instructions
  add-agents    inject igotit instructions into project agent files
  remove-agents remove injected igotit instructions from project agent files

Create & mutate:
  create        create a file, contract, knowledge, decision, or task node
  set           set a property on a node
  tag           add (+tag) or remove (-tag) tags on a node
  relate        link nodes (inferred or explicit --rel)
  unrelate      remove links between nodes
  replace       supersede a decision with a replacement
  attempt       record a failed debugging attempt on a task
  verify        refresh disk hashes on files or warnings
  archive       archive nodes (marks tasks wontfix)
  delete        permanently delete nodes and cascade edges/attempts
  batch         apply atomic NDJSON operations from stdin or --file

Query & audit:
  brief         session boot: pinned items, active/ready/blocked tasks, alerts
  get           list matching node IDs by kind, status, tag, or --ready
  show          show full details, metadata, tags, edges, and attempts
  context       show governing rules, warnings, tasks, and linked neighbors
  search        BM25 full-text search across the graph
  status        summarize graph counts, drift, and active tags
  check         validate invariants, drift, cycles, and optional unmapped git files
  hook          deterministic JIT context injection and hard guard hook handler
  digest        post-session consolidation report over git changes
  migrate       lossless reversible migration from v1 graphs to scoped JIT memory

Use "igotit help <command>" or "igotit <command> --help" for command options.
Exit codes: 0 success, 1 runtime/I/O, 2 invalid input, 3 audit issues.
`

// Run is the CLI boundary; the graph/storage layer has no process-global state.
func Run(cwd string, args []string, in io.Reader, out, stderr io.Writer) int {
	runtimeError := func(err error) int { fmt.Fprintf(stderr, "igotit: %v\n", err); return 1 }
	inputError := func(err error) int { fmt.Fprintf(stderr, "igotit: %v\n", err); return 2 }

	// Extract global --path before command name.
	pathOverride := ""
	idx := 0
	for idx < len(args) {
		a := args[idx]
		if a == "--path" {
			if idx+1 >= len(args) {
				return inputError(fmt.Errorf("--path requires a value"))
			}
			pathOverride = args[idx+1]
			idx += 2
			continue
		}
		if strings.HasPrefix(a, "--path=") {
			pathOverride = strings.TrimPrefix(a, "--path=")
			idx++
			continue
		}
		break
	}
	args = args[idx:]

	if len(args) == 0 {
		fmt.Fprint(out, topHelp)
		return 0
	}
	if args[0] == "--version" || args[0] == "-v" || args[0] == "version" {
		fmt.Fprintln(out, "igotit "+buildinfo.Tag)
		return 0
	}
	if args[0] == "--help" || args[0] == "-h" {
		fmt.Fprint(out, topHelp)
		return 0
	}
	if args[0] == "help" {
		if len(args) == 1 {
			fmt.Fprint(out, topHelp)
			return 0
		}
		return Run(cwd, []string{args[1], "--help"}, in, out, stderr)
	}

	command := args[0]
	cmdArgs := args[1:]

	// Resolve working directory from global --path (accepts root or .igotit dir).
	resolveBase := func() (string, error) {
		if pathOverride == "" {
			return cwd, nil
		}
		p := pathOverride
		if !filepath.IsAbs(p) {
			p = filepath.Join(cwd, p)
		}
		p, err := filepath.Abs(p)
		if err != nil {
			return "", err
		}
		if filepath.Base(p) == ".igotit" {
			p = filepath.Dir(p)
		}
		return p, nil
	}

	newFlags := func(name, usage string) *pflag.FlagSet {
		fs := pflag.NewFlagSet(name, pflag.ContinueOnError)
		fs.SetOutput(io.Discard)
		fs.Usage = func() {
			fmt.Fprintf(out, "Usage: %s\n\nFlags:\n%s", usage, fs.FlagUsages())
		}
		return fs
	}

	parse := func(fs *pflag.FlagSet, a []string) (bool, error) {
		err := fs.Parse(a)
		if errors.Is(err, pflag.ErrHelp) {
			fs.Usage()
			return true, nil
		}
		return false, err
	}

	switch command {
	case "init":
		fs := newFlags("init", "igotit init")
		if helped, err := parse(fs, cmdArgs); helped {
			return 0
		} else if err != nil {
			return inputError(err)
		}
		if fs.NArg() != 0 {
			return inputError(fmt.Errorf("init takes no positional arguments"))
		}
		base, err := resolveBase()
		if err != nil {
			return runtimeError(err)
		}
		if err := validateInitDir(base); err != nil {
			return inputError(err)
		}
		if err := initialize(base); err != nil {
			return runtimeError(err)
		}
		fmt.Fprintln(out, "Done.")
		return 0

	case "create":
		return runCreate(cmdArgs, resolveBase, out, stderr)

	case "set":
		fs := newFlags("set", "igotit set <ID-OR-PATH> <PROPERTY> <VALUE> [--json]")
		var asJSON bool
		fs.BoolVar(&asJSON, "json", false, "structured JSON output")
		if helped, err := parse(fs, cmdArgs); helped {
			return 0
		} else if err != nil {
			return inputError(err)
		}
		if fs.NArg() != 3 {
			return inputError(fmt.Errorf("usage: igotit set <ID-OR-PATH> <PROPERTY> <VALUE>"))
		}
		return runSet(resolveBase, fs.Arg(0), fs.Arg(1), fs.Arg(2), asJSON, out, runtimeError, inputError)

	case "tag":
		fs := newFlags("tag", "igotit tag [--json] <ID-OR-PATH> <+TAG|-TAG>...")
		fs.SetInterspersed(false)
		var asJSON bool
		fs.BoolVar(&asJSON, "json", false, "structured JSON output")
		if helped, err := parse(fs, cmdArgs); helped {
			return 0
		} else if err != nil {
			return inputError(err)
		}
		if fs.NArg() < 2 {
			return inputError(fmt.Errorf("usage: igotit tag <ID-OR-PATH> <+TAG|-TAG>..."))
		}
		return runTag(resolveBase, fs.Arg(0), fs.Args()[1:], asJSON, out, runtimeError, inputError)

	case "relate", "unrelate":
		usage := fmt.Sprintf("igotit %s <SRC> <DST>... [--rel REL] [--json]", command)
		fs := newFlags(command, usage)
		var rel string
		var asJSON bool
		fs.StringVar(&rel, "rel", "", "explicit relation (relates, governs, warns, touches, blocks, calls, handles, reads, writes, uses)")
		fs.BoolVar(&asJSON, "json", false, "structured JSON output")
		if helped, err := parse(fs, cmdArgs); helped {
			return 0
		} else if err != nil {
			return inputError(err)
		}
		if fs.NArg() < 2 {
			return inputError(fmt.Errorf("usage: %s", usage))
		}
		return runRelate(resolveBase, command == "unrelate", fs.Arg(0), fs.Args()[1:], rel, asJSON, out, runtimeError, inputError)

	case "replace":
		fs := newFlags("replace", "igotit replace <OLD> <NEW> --reason <TEXT> [--title TEXT] [--body TEXT] [--pin] [--json]")
		var reason, title, body string
		var pin, asJSON bool
		fs.StringVar(&reason, "reason", "", "single-line reason for replacing the decision")
		fs.StringVar(&title, "title", "", "title if creating the replacement decision inline")
		fs.StringVar(&body, "body", "", "body if creating the replacement decision inline")
		fs.BoolVar(&pin, "pin", false, "pin the replacement decision")
		fs.BoolVar(&asJSON, "json", false, "structured JSON output")
		if helped, err := parse(fs, cmdArgs); helped {
			return 0
		} else if err != nil {
			return inputError(err)
		}
		if fs.NArg() != 2 {
			return inputError(fmt.Errorf("usage: igotit replace <OLD> <NEW> --reason <TEXT>"))
		}
		return runReplace(resolveBase, fs.Arg(0), fs.Arg(1), reason, title, body, pin, fs.Changed("pin"), asJSON, out, runtimeError, inputError)

	case "attempt":
		fs := newFlags("attempt", "igotit attempt <TASK> --tried <TEXT> --outcome <TEXT> [--file PATH] [--json]")
		var tried, outcome, file string
		var asJSON bool
		fs.StringVar(&tried, "tried", "", "approach that was tried")
		fs.StringVar(&outcome, "outcome", "", "why it failed or what happened")
		fs.StringVar(&file, "file", "", "related relative file path")
		fs.BoolVar(&asJSON, "json", false, "structured JSON output")
		if helped, err := parse(fs, cmdArgs); helped {
			return 0
		} else if err != nil {
			return inputError(err)
		}
		if fs.NArg() != 1 {
			return inputError(fmt.Errorf("usage: igotit attempt <TASK> --tried <TEXT> --outcome <TEXT> [--file PATH]"))
		}
		return runAttempt(resolveBase, fs.Arg(0), tried, outcome, file, asJSON, out, runtimeError, inputError)

	case "verify", "archive", "delete":
		usage := fmt.Sprintf("igotit %s <ID-OR-PATH>... [--json]", command)
		fs := newFlags(command, usage)
		var asJSON bool
		fs.BoolVar(&asJSON, "json", false, "structured JSON output")
		if helped, err := parse(fs, cmdArgs); helped {
			return 0
		} else if err != nil {
			return inputError(err)
		}
		if fs.NArg() == 0 {
			return inputError(fmt.Errorf("usage: %s", usage))
		}
		return runBulkOp(resolveBase, command, fs.Args(), asJSON, out, runtimeError, inputError)

	case "batch":
		fs := newFlags("batch", "igotit batch [--file PATH] [--dry-run] [--json]")
		var file string
		var dryRun, asJSON bool
		fs.StringVar(&file, "file", "", "NDJSON file (defaults to stdin)")
		fs.BoolVar(&dryRun, "dry-run", false, "validate without changing state")
		fs.BoolVar(&asJSON, "json", false, "structured JSON output")
		if helped, err := parse(fs, cmdArgs); helped {
			return 0
		} else if err != nil {
			return inputError(err)
		}
		if fs.NArg() != 0 {
			return inputError(fmt.Errorf("batch takes no positional arguments"))
		}
		base, err := resolveBase()
		if err != nil {
			return runtimeError(err)
		}
		root, err := findRoot(base)
		if err != nil {
			return runtimeError(err)
		}
		s, err := openStore(root)
		if err != nil {
			return runtimeError(err)
		}
		defer s.Close()
		var b []byte
		if file != "" {
			if !filepath.IsAbs(file) {
				file = filepath.Join(cwd, file)
			}
			f, openErr := os.Open(file)
			if openErr != nil {
				return runtimeError(openErr)
			}
			b, err = io.ReadAll(io.LimitReader(f, maxBatchBytes+1))
			f.Close()
		} else {
			b, err = io.ReadAll(io.LimitReader(in, maxBatchBytes+1))
		}
		if err != nil {
			return runtimeError(err)
		}
		return executeBatch(s, b, dryRun, asJSON, out, runtimeError, inputError)

	case "brief":
		fs := newFlags("brief", "igotit brief [--budget 1000] [--json]")
		var budget int
		var asJSON bool
		fs.IntVar(&budget, "budget", 1000, "maximum output tokens")
		fs.BoolVar(&asJSON, "json", false, "structured JSON output")
		if helped, err := parse(fs, cmdArgs); helped {
			return 0
		} else if err != nil {
			return inputError(err)
		}
		if fs.NArg() != 0 {
			return inputError(fmt.Errorf("brief takes no positional arguments"))
		}
		if err := validBudget(budget, 0); err != nil {
			return inputError(err)
		}
		return runRead(resolveBase, budget, asJSON, false, out, runtimeError, func(s *Store) ([]Item, error) {
			return s.briefForBudget(budget)
		})

	case "context":
		fs := newFlags("context", "igotit context <ID-OR-PATH> [--depth 2] [--budget 1500] [--json]")
		var depth, budget int
		var asJSON bool
		fs.IntVar(&depth, "depth", 2, "neighbor hops")
		fs.IntVar(&budget, "budget", 1500, "maximum output tokens")
		fs.BoolVar(&asJSON, "json", false, "structured JSON output")
		if helped, err := parse(fs, cmdArgs); helped {
			return 0
		} else if err != nil {
			return inputError(err)
		}
		if fs.NArg() != 1 {
			return inputError(fmt.Errorf("usage: igotit context <ID-OR-PATH> [--depth 2] [--budget 1500] [--json]"))
		}
		if err := validBudget(budget, depth); err != nil {
			return inputError(err)
		}
		target, err := normalizeID(fs.Arg(0), true)
		if err != nil {
			return inputError(err)
		}
		return runRead(resolveBase, budget, asJSON, false, out, runtimeError, func(s *Store) ([]Item, error) {
			return s.context(target, depth)
		})

	case "show":
		fs := newFlags("show", "igotit show <ID-OR-PATH>... [--budget 1500] [--json]")
		var budget int
		var asJSON bool
		fs.IntVar(&budget, "budget", 1500, "maximum output tokens")
		fs.BoolVar(&asJSON, "json", false, "structured JSON output")
		if helped, err := parse(fs, cmdArgs); helped {
			return 0
		} else if err != nil {
			return inputError(err)
		}
		if fs.NArg() == 0 {
			return inputError(fmt.Errorf("usage: igotit show <ID-OR-PATH>... [--budget 1500] [--json]"))
		}
		if err := validBudget(budget, 0); err != nil {
			return inputError(err)
		}
		ids := make([]string, fs.NArg())
		for i, a := range fs.Args() {
			id, err := normalizeID(a, true)
			if err != nil {
				return inputError(err)
			}
			ids[i] = id
		}
		base, err := resolveBase()
		if err != nil {
			return runtimeError(err)
		}
		root, err := findRoot(base)
		if err != nil {
			return runtimeError(err)
		}
		s, err := openStoreRead(root)
		if err != nil {
			return runtimeError(err)
		}
		defer s.Close()
		for _, id := range ids {
			if s.Graph.Nodes[id] == nil {
				return inputError(fmt.Errorf("node not found: %s", id))
			}
		}
		if err := s.ensureCache(); err != nil {
			return runtimeError(err)
		}
		items, err := s.show(ids)
		if err != nil {
			return runtimeError(err)
		}
		b, err := render(items, budget, asJSON)
		if err != nil {
			return runtimeError(err)
		}
		if _, err := out.Write(b); err != nil {
			return runtimeError(err)
		}
		return 0

	case "get":
		fs := newFlags("get", "igotit get <KIND> [--status STATUS] [--tag TAG] [--ready] [--unscoped] [--all] [--budget 800] [--json]")
		var status, tag string
		var ready, unscoped, includeAll, asJSON bool
		var budget int
		fs.StringVar(&status, "status", "", "filter by exact status")
		fs.StringVar(&tag, "tag", "", "filter by tag(s), comma-separated")
		fs.BoolVar(&ready, "ready", false, "only open unblocked tasks")
		fs.BoolVar(&unscoped, "unscoped", false, "only nodes with no file scope or file-governing edge")
		fs.BoolVar(&includeAll, "all", false, "include archived, superseded, done, and wontfix nodes")
		fs.IntVar(&budget, "budget", 800, "maximum output tokens")
		fs.BoolVar(&asJSON, "json", false, "structured JSON output")
		if helped, err := parse(fs, cmdArgs); helped {
			return 0
		} else if err != nil {
			return inputError(err)
		}
		if fs.NArg() != 1 {
			return inputError(fmt.Errorf("usage: igotit get <files|contracts|knowledge|decisions|tasks|all> [flags]"))
		}
		if err := validBudget(budget, 0); err != nil {
			return inputError(err)
		}
		kind, err := parseKindArg(fs.Arg(0), true)
		if err != nil {
			return inputError(err)
		}
		if status != "" && !validStatus(status) {
			return inputError(fmt.Errorf("unknown status %q", status))
		}
		return runRead(resolveBase, budget, asJSON, false, out, runtimeError, func(s *Store) ([]Item, error) {
			return s.listNodes(kind, tag, status, ready, unscoped, includeAll)
		})

	case "search":
		fs := newFlags("search", "igotit search <QUERY> [--kind KIND] [--tag TAG] [--status STATUS] [--all] [--strict] [--budget 800] [--json]")
		var kind, tag, status string
		var includeAll, strict, asJSON bool
		var budget int
		fs.StringVar(&kind, "kind", "", "node kind (file, contract, knowledge, decision, task)")
		fs.StringVar(&tag, "tag", "", "filter by tag(s), comma-separated")
		fs.StringVar(&status, "status", "", "filter by exact status")
		fs.BoolVar(&includeAll, "all", false, "include archived, superseded, done, and wontfix nodes")
		fs.BoolVar(&strict, "strict", false, "require all query terms to match (disable relaxed OR fallback)")
		fs.IntVar(&budget, "budget", 800, "maximum output tokens")
		fs.BoolVar(&asJSON, "json", false, "structured JSON output")
		if helped, err := parse(fs, cmdArgs); helped {
			return 0
		} else if err != nil {
			return inputError(err)
		}
		if fs.NArg() != 1 {
			return inputError(fmt.Errorf("usage: igotit search <QUERY> [flags]"))
		}
		if err := validBudget(budget, 0); err != nil {
			return inputError(err)
		}
		if kind != "" {
			var err error
			if kind, err = parseKindArg(kind, false); err != nil {
				return inputError(err)
			}
		}
		if status != "" && !validStatus(status) {
			return inputError(fmt.Errorf("unknown status %q", status))
		}
		activeOnly := !includeAll && status == ""
		query := fs.Arg(0)
		return runRead(resolveBase, budget, asJSON, false, out, runtimeError, func(s *Store) ([]Item, error) {
			return s.find(query, kind, tag, status, activeOnly, strict)
		})

	case "status":
		fs := newFlags("status", "igotit status [--json]")
		var asJSON bool
		fs.BoolVar(&asJSON, "json", false, "structured JSON output")
		if helped, err := parse(fs, cmdArgs); helped {
			return 0
		} else if err != nil {
			return inputError(err)
		}
		if fs.NArg() != 0 {
			return inputError(fmt.Errorf("status takes no positional arguments"))
		}
		return runRead(resolveBase, 0, asJSON, true, out, runtimeError, func(s *Store) ([]Item, error) {
			return s.stats()
		})

	case "check":
		fs := newFlags("check", "igotit check [--git] [--require-mapped] [--warn] [--json]")
		var withGit, requireMapped, warn, asJSON bool
		fs.BoolVar(&withGit, "git", false, "check git workspace changes for stale drift")
		fs.BoolVar(&requireMapped, "require-mapped", false, "require every modified or untracked git file to have a file node")
		fs.BoolVar(&warn, "warn", false, "exit zero even if issues are found")
		fs.BoolVar(&asJSON, "json", false, "structured JSON output")
		if helped, err := parse(fs, cmdArgs); helped {
			return 0
		} else if err != nil {
			return inputError(err)
		}
		if fs.NArg() != 0 {
			return inputError(fmt.Errorf("check takes no positional arguments"))
		}
		base, err := resolveBase()
		if err != nil {
			return runtimeError(err)
		}
		root, err := findRoot(base)
		if err != nil {
			return runtimeError(err)
		}
		s, err := openStoreRead(root)
		if err != nil {
			return runtimeError(err)
		}
		defer s.Close()
		if err := s.ensureCache(); err != nil {
			return runtimeError(err)
		}
		items, err := s.check(withGit, requireMapped)
		if err != nil {
			return runtimeError(err)
		}
		b := encodeReport(items, []Omission{}, asJSON)
		if len(items) == 0 && !asJSON {
			b = []byte("OK\n")
		}
		if _, err := out.Write(b); err != nil {
			return runtimeError(err)
		}
		if len(items) > 0 && !warn {
			return 3
		}
		return 0

	case "hook":
		fs := newFlags("hook", "igotit hook [pre-tool|prompt|session-start|pre-invocation] [--agent AGENT] [--budget 600]")
		var agent string
		var budget int
		fs.StringVar(&agent, "agent", "claude-code", "agent wire format (claude-code, gemini-cli, cursor, codex, antigravity)")
		fs.IntVar(&budget, "budget", defaultHookBudg, "maximum advisory output tokens")
		if helped, err := parse(fs, cmdArgs); helped {
			return 0
		} else if err != nil {
			return writeHookNoop(out)
		}
		eventArg := ""
		if fs.NArg() > 0 {
			eventArg = fs.Arg(0)
		}
		if budget <= 0 {
			budget = defaultHookBudg
		}
		if !fs.Changed("budget") && normalizeHookEvent(eventArg) == "session-start" {
			budget = 1000
		}
		base, err := resolveBase()
		if err != nil {
			return writeHookNoop(out)
		}
		return runHook(base, eventArg, agent, budget, in, out, stderr)

	case "digest":
		fs := newFlags("digest", "igotit digest [--since REF] [--json]")
		var since string
		var asJSON bool
		fs.StringVar(&since, "since", "", "git ref to compare HEAD against")
		fs.BoolVar(&asJSON, "json", false, "structured JSON output")
		if helped, err := parse(fs, cmdArgs); helped {
			return 0
		} else if err != nil {
			return inputError(err)
		}
		if fs.NArg() != 0 {
			return inputError(fmt.Errorf("digest takes no positional arguments"))
		}
		base, err := resolveBase()
		if err != nil {
			return runtimeError(err)
		}
		root, err := findRoot(base)
		if err != nil {
			return runtimeError(err)
		}
		s, err := openStoreRead(root)
		if err != nil {
			return runtimeError(err)
		}
		defer s.Close()
		rep, err := s.digest(since)
		if err != nil {
			return runtimeError(err)
		}
		var b []byte
		if asJSON {
			b, err = encodeDigestJSON(rep)
			if err != nil {
				return runtimeError(err)
			}
		} else {
			b = []byte(rep.formatText())
		}
		if _, err := out.Write(b); err != nil {
			return runtimeError(err)
		}
		return 0

	case "migrate":
		fs := newFlags("migrate", "igotit migrate [--dry-run] [--rollback [BACKUP]] [--keep-files] [--prune-archived-files] [--graph-only] [--agents LIST] [--user] [--json]")
		var opts migrateOptions
		var asJSON bool
		var graphOnly, userScope bool
		var agentList string
		fs.BoolVar(&opts.dryRun, "dry-run", false, "preview migration changes without modifying state")
		fs.StringVar(&opts.rollback, "rollback", "", "restore ledger from backup filename or latest")
		fs.Lookup("rollback").NoOptDefVal = "latest"
		fs.BoolVar(&opts.keepFiles, "keep-files", false, "keep active file nodes active instead of archiving")
		fs.BoolVar(&opts.pruneArchivedFiles, "prune-archived-files", false, "permanently delete archived file nodes and their edges after verifying lifted scopes")
		fs.BoolVar(&graphOnly, "graph-only", false, "skip refreshing skill, instruction, and hook files")
		fs.BoolVar(&userScope, "user", false, "sync agent files at user scope")
		fs.StringVar(&agentList, "agents", "", "comma-separated agents or 'all' (defaults to detected)")
		fs.BoolVar(&asJSON, "json", false, "structured JSON output")
		_ = graphOnly
		_ = userScope
		_ = agentList
		if helped, err := parse(fs, cmdArgs); helped {
			return 0
		} else if err != nil {
			return inputError(err)
		}
		if fs.Changed("rollback") && opts.rollback == "latest" && fs.NArg() == 1 {
			opts.rollback = fs.Arg(0)
		} else if fs.NArg() != 0 {
			return inputError(fmt.Errorf("migrate takes no positional arguments"))
		}
		if opts.rollback != "" && (opts.dryRun || opts.keepFiles || opts.pruneArchivedFiles) {
			return inputError(fmt.Errorf("--rollback cannot be combined with --dry-run, --keep-files, or --prune-archived-files"))
		}
		base, err := resolveBase()
		if err != nil {
			return runtimeError(err)
		}
		root, err := findRoot(base)
		if err != nil {
			return runtimeError(err)
		}
		s, err := openStore(root)
		if err != nil {
			return runtimeError(err)
		}
		defer s.Close()
		rep, err := s.migrate(opts)
		if err != nil {
			return runtimeError(err)
		}
		if asJSON {
			b, err := json.Marshal(rep)
			if err != nil {
				return runtimeError(err)
			}
			if _, err := out.Write(append(b, '\n')); err != nil {
				return runtimeError(err)
			}
		} else {
			if _, err := out.Write([]byte(rep.formatText())); err != nil {
				return runtimeError(err)
			}
		}
		return 0

	default:
		return inputError(fmt.Errorf("unknown command %q; run igotit --help", command))
	}
}

func validBudget(budget, depth int) error {
	if budget <= 0 || budget > int(^uint(0)>>1)/4 || depth < 0 {
		return fmt.Errorf("budget must be positive and depth nonnegative")
	}
	return nil
}

func validStatus(s string) bool {
	return contains(strings.Fields("active archived superseded open in_progress blocked done wontfix"), s)
}

func parseKindArg(raw string, allowAll bool) (string, error) {
	switch strings.ToLower(raw) {
	case "file", "files":
		return "file", nil
	case "contract", "contracts":
		return "contract", nil
	case "knowledge":
		return "knowledge", nil
	case "decision", "decisions":
		return "decision", nil
	case "task", "tasks":
		return "task", nil
	case "all":
		if allowAll {
			return "", nil
		}
	}
	return "", fmt.Errorf("unknown kind %q", raw)
}

func runRead(resolveBase func() (string, error), budget int, asJSON, unbudgeted bool, out io.Writer, runtimeError func(error) int, fn func(*Store) ([]Item, error)) int {
	base, err := resolveBase()
	if err != nil {
		return runtimeError(err)
	}
	root, err := findRoot(base)
	if err != nil {
		return runtimeError(err)
	}
	s, err := openStoreRead(root)
	if err != nil {
		return runtimeError(err)
	}
	defer s.Close()
	if err := s.ensureCache(); err != nil {
		return runtimeError(err)
	}
	items, err := fn(s)
	if err != nil {
		return runtimeError(err)
	}
	var b []byte
	if unbudgeted {
		b = encodeReport(items, []Omission{}, asJSON)
	} else {
		b, err = render(items, budget, asJSON)
		if err != nil {
			return runtimeError(err)
		}
	}
	if _, err := out.Write(b); err != nil {
		return runtimeError(err)
	}
	return 0
}

func executeBatch(s *Store, b []byte, dryRun, asJSON bool, out io.Writer, runtimeError, inputError func(error) int) int {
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

func inferRelation(a, b *Node) string {
	if a.Kind == "task" && b.Kind == "task" {
		return "blocks"
	}
	if a.Kind == "task" && (b.Kind == "file" || b.Kind == "contract") {
		return "touches"
	}
	if (a.Kind == "knowledge" || a.Kind == "decision") && (b.Kind == "file" || b.Kind == "contract" || b.Kind == "task") {
		return "governs"
	}
	return "relates"
}

func splitCSV(list []string) []string {
	out := []string{}
	for _, entry := range list {
		for _, part := range strings.Split(entry, ",") {
			if p := strings.TrimSpace(part); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

func runCreate(args []string, resolveBase func() (string, error), out, stderr io.Writer) int {
	runtimeError := func(err error) int { fmt.Fprintf(stderr, "igotit: %v\n", err); return 1 }
	inputError := func(err error) int { fmt.Fprintf(stderr, "igotit: %v\n", err); return 2 }

	const createHelp = `Usage: igotit create <kind> [arguments] [flags]

Kinds:
  file <PATH> <TITLE>         track a file or directory
  contract <KIND:NAME> <TITLE> create a contract (route, table, env, event, symbol)
  knowledge <TITLE>           create a knowledge or clarification node
  decision <TITLE>            create a decision node
  task <TITLE>                create a task node

Use "igotit create <kind> --help" for kind-specific flags.
`
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprint(out, createHelp)
		return 0
	}
	kind, err := parseKindArg(args[0], false)
	if err != nil {
		return inputError(err)
	}
	fs := pflag.NewFlagSet("create "+kind, pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var idArg, body, status, lines, isText, notText, enforce, denyPattern string
	var priority int
	var pin, warnFlag, asJSON bool
	var tags, aliases, exports, relates, scopes []string

	fs.StringVar(&body, "body", "", "detailed description")
	fs.StringSliceVar(&tags, "tag", nil, "tag(s) to attach (repeatable or comma-separated)")
	fs.StringSliceVar(&relates, "relate", nil, "node ID(s) or path(s) to link immediately")
	fs.BoolVar(&pin, "pin", false, "pin node in brief")
	fs.BoolVar(&asJSON, "json", false, "structured JSON output")

	switch kind {
	case "file":
		fs.StringSliceVar(&exports, "exports", nil, "exported symbols (comma-separated)")
		fs.StringVar(&lines, "lines", "", "line range anchor (e.g. 42-88)")
	case "contract":
		fs.StringVar(&lines, "lines", "", "line range anchor (e.g. 42-88)")
		fs.StringSliceVar(&scopes, "scope", nil, "file path, directory prefix, or glob scope(s)")
	case "knowledge":
		fs.StringVar(&idArg, "id", "", "custom slug or k:<slug>")
		fs.StringVar(&isText, "is", "", "clarification: what this IS")
		fs.StringVar(&notText, "not", "", "clarification: what this is NOT")
		fs.StringSliceVar(&aliases, "alias", nil, "misnomer or alias terms")
		fs.StringSliceVar(&scopes, "scope", nil, "file path, directory prefix, or glob scope(s)")
		fs.BoolVar(&warnFlag, "warn", false, "mark as a durable trap/warning")
		fs.StringVar(&enforce, "enforce", "", "enforcement mode: warn or block")
		fs.StringVar(&denyPattern, "deny-pattern", "", "regex blocking matching write/edit content when --enforce block")
		fs.StringVar(&lines, "lines", "", "line range anchor")
	case "decision":
		fs.StringVar(&idArg, "id", "", "custom slug or d:<slug>")
		fs.StringSliceVar(&scopes, "scope", nil, "file path, directory prefix, or glob scope(s)")
		fs.StringVar(&enforce, "enforce", "", "enforcement mode: warn or block")
		fs.StringVar(&denyPattern, "deny-pattern", "", "regex blocking matching write/edit content when --enforce block")
		fs.StringVar(&lines, "lines", "", "line range anchor")
	case "task":
		fs.StringVar(&idArg, "id", "", "custom slug or t:<slug>")
		fs.StringVar(&status, "status", "open", "task status (open, in_progress, blocked, done, wontfix)")
		fs.IntVar(&priority, "priority", 2, "task priority (0..3)")
		fs.StringSliceVar(&scopes, "scope", nil, "file path, directory prefix, or glob scope(s)")
		fs.StringVar(&lines, "lines", "", "line range anchor")
	}

	usage := fmt.Sprintf("igotit create %s <TITLE> [flags]", kind)
	if kind == "file" {
		usage = "igotit create file <PATH> <TITLE> [flags]"
	} else if kind == "contract" {
		usage = "igotit create contract <KIND:NAME> <TITLE> [flags]"
	}
	fs.Usage = func() {
		fmt.Fprintf(out, "Usage: %s\n\nFlags:\n%s", usage, fs.FlagUsages())
	}
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, pflag.ErrHelp) {
			fs.Usage()
			return 0
		}
		return inputError(err)
	}

	var targetID, title string
	switch kind {
	case "file":
		if fs.NArg() != 2 {
			return inputError(fmt.Errorf("usage: %s", usage))
		}
		targetID, err = normalizeID(fs.Arg(0), true)
		if err != nil {
			return inputError(err)
		}
		title = fs.Arg(1)
	case "contract":
		if fs.NArg() != 2 {
			return inputError(fmt.Errorf("usage: %s", usage))
		}
		raw := fs.Arg(0)
		if !strings.HasPrefix(raw, "c:") {
			raw = "c:" + raw
		}
		targetID, err = normalizeID(raw, false)
		if err != nil {
			return inputError(err)
		}
		title = fs.Arg(1)
	default:
		if fs.NArg() != 1 {
			return inputError(fmt.Errorf("usage: %s", usage))
		}
		title = fs.Arg(0)
	}

	base, err := resolveBase()
	if err != nil {
		return runtimeError(err)
	}
	root, err := findRoot(base)
	if err != nil {
		return runtimeError(err)
	}
	s, err := openStore(root)
	if err != nil {
		return runtimeError(err)
	}
	defer s.Close()

	if targetID == "" {
		prefix := kind[:1]
		if idArg != "" {
			if !strings.HasPrefix(idArg, prefix+":") {
				idArg = prefix + ":" + idArg
			}
			targetID, err = normalizeID(idArg, false)
			if err != nil {
				return inputError(err)
			}
		} else {
			targetID, err = autoKindID(s.Graph, prefix)
			if err != nil {
				return runtimeError(err)
			}
		}
	}

	op := Operation{Op: "upsert", ID: targetID, Title: &title, Meta: map[string]any{}}
	if fs.Changed("body") {
		op.Body = &body
	}
	if fs.Changed("pin") {
		op.Pinned = &pin
	}
	if kind == "task" {
		if fs.Changed("status") {
			op.Status = &status
		}
		if fs.Changed("priority") {
			op.Priority = &priority
		}
	}
	if cleanTags := splitCSV(tags); len(cleanTags) > 0 {
		op.Tags = &cleanTags
	}
	if lines != "" {
		op.Meta["lines"] = lines
	}
	if isText != "" {
		op.Meta["is"] = isText
	}
	if notText != "" {
		op.Meta["not"] = notText
	}
	if cleanAliases := splitCSV(aliases); len(cleanAliases) > 0 {
		arr := make([]any, len(cleanAliases))
		for i, v := range cleanAliases {
			arr[i] = v
		}
		op.Meta["aliases"] = arr
	}
	if cleanExports := splitCSV(exports); len(cleanExports) > 0 {
		arr := make([]any, len(cleanExports))
		for i, v := range cleanExports {
			arr[i] = v
		}
		op.Meta["exports"] = arr
	}
	if cleanScopes := splitCSV(scopes); len(cleanScopes) > 0 {
		arr := make([]any, len(cleanScopes))
		for i, v := range cleanScopes {
			sc, err := normalizeScope(v)
			if err != nil {
				return inputError(err)
			}
			arr[i] = sc
		}
		op.Meta["scopes"] = arr
	}
	if fs.Changed("warn") {
		op.Meta["warn"] = warnFlag
	}
	if enforce != "" {
		op.Meta["enforce"] = enforce
	}
	if denyPattern != "" {
		op.Meta["deny_pattern"] = denyPattern
	}

	node, err := s.upsert(op)
	if err != nil {
		return inputError(err)
	}
	for _, rawDst := range splitCSV(relates) {
		dst, err := normalizeID(rawDst, true)
		if err != nil {
			return inputError(err)
		}
		dstNode := s.Graph.Nodes[dst]
		if dstNode == nil {
			return inputError(fmt.Errorf("related node does not exist: %s", dst))
		}
		rel := inferRelation(node, dstNode)
		if err := s.applyOne(Operation{Op: "edge", Src: node.ID, Dst: dst, Rel: rel}); err != nil {
			return inputError(err)
		}
	}
	if err := s.commit(); err != nil {
		return runtimeError(err)
	}
	if asJSON {
		if err := json.NewEncoder(out).Encode(node); err != nil {
			return runtimeError(err)
		}
	} else {
		fmt.Fprintln(out, node.ID)
	}
	return 0
}

func runSet(resolveBase func() (string, error), rawID, prop, val string, asJSON bool, out io.Writer, runtimeError, inputError func(error) int) int {
	id, err := normalizeID(rawID, true)
	if err != nil {
		return inputError(err)
	}
	base, err := resolveBase()
	if err != nil {
		return runtimeError(err)
	}
	root, err := findRoot(base)
	if err != nil {
		return runtimeError(err)
	}
	s, err := openStore(root)
	if err != nil {
		return runtimeError(err)
	}
	defer s.Close()
	if s.Graph.Nodes[id] == nil {
		return inputError(fmt.Errorf("node not found: %s", id))
	}
	op := Operation{Op: "upsert", ID: id, Meta: map[string]any{}}
	switch strings.ToLower(prop) {
	case "title":
		op.Title = &val
	case "body":
		op.Body = &val
	case "status":
		op.Status = &val
	case "priority":
		p, err := strconv.Atoi(val)
		if err != nil {
			return inputError(fmt.Errorf("priority must be an integer 0..3"))
		}
		op.Priority = &p
	case "pinned", "pin":
		b, err := strconv.ParseBool(val)
		if err != nil {
			return inputError(fmt.Errorf("pinned must be true or false"))
		}
		op.Pinned = &b
	case "lines", "is", "not", "enforce", "deny_pattern":
		op.Meta[strings.ToLower(prop)] = val
	case "warn":
		b, err := strconv.ParseBool(val)
		if err != nil {
			return inputError(fmt.Errorf("warn must be true or false"))
		}
		op.Meta["warn"] = b
	case "scopes":
		items := splitCSV([]string{val})
		arr := make([]any, len(items))
		for i, v := range items {
			sc, err := normalizeScope(v)
			if err != nil {
				return inputError(err)
			}
			arr[i] = sc
		}
		op.Meta["scopes"] = arr
	case "exports", "aliases":
		items := splitCSV([]string{val})
		arr := make([]any, len(items))
		for i, v := range items {
			arr[i] = v
		}
		op.Meta[strings.ToLower(prop)] = arr
	case "tags":
		items := splitCSV([]string{val})
		op.Tags = &items
	default:
		return inputError(fmt.Errorf("unknown property %q", prop))
	}
	node, err := s.upsert(op)
	if err != nil {
		return inputError(err)
	}
	if err := s.commit(); err != nil {
		return runtimeError(err)
	}
	if asJSON {
		if err := json.NewEncoder(out).Encode(node); err != nil {
			return runtimeError(err)
		}
	} else {
		fmt.Fprintln(out, summary(node))
	}
	return 0
}

func runTag(resolveBase func() (string, error), rawID string, specs []string, asJSON bool, out io.Writer, runtimeError, inputError func(error) int) int {
	id, err := normalizeID(rawID, true)
	if err != nil {
		return inputError(err)
	}
	var addTags, remTags []string
	for _, spec := range specs {
		if strings.HasPrefix(spec, "-") {
			remTags = append(remTags, strings.TrimPrefix(spec, "-"))
		} else {
			addTags = append(addTags, strings.TrimPrefix(spec, "+"))
		}
	}
	base, err := resolveBase()
	if err != nil {
		return runtimeError(err)
	}
	root, err := findRoot(base)
	if err != nil {
		return runtimeError(err)
	}
	s, err := openStore(root)
	if err != nil {
		return runtimeError(err)
	}
	defer s.Close()
	if s.Graph.Nodes[id] == nil {
		return inputError(fmt.Errorf("node not found: %s", id))
	}
	node, err := s.upsert(Operation{Op: "upsert", ID: id, AddTags: addTags, RemoveTags: remTags})
	if err != nil {
		return inputError(err)
	}
	if err := s.commit(); err != nil {
		return runtimeError(err)
	}
	if asJSON {
		if err := json.NewEncoder(out).Encode(node); err != nil {
			return runtimeError(err)
		}
	} else {
		fmt.Fprintf(out, "%s tags: %s\n", node.ID, strings.Join(node.Tags, ", "))
	}
	return 0
}

func runRelate(resolveBase func() (string, error), unrelate bool, rawSrc string, rawDsts []string, rel string, asJSON bool, out io.Writer, runtimeError, inputError func(error) int) int {
	src, err := normalizeID(rawSrc, true)
	if err != nil {
		return inputError(err)
	}
	dsts := make([]string, len(rawDsts))
	for i, d := range rawDsts {
		dsts[i], err = normalizeID(d, true)
		if err != nil {
			return inputError(err)
		}
	}
	base, err := resolveBase()
	if err != nil {
		return runtimeError(err)
	}
	root, err := findRoot(base)
	if err != nil {
		return runtimeError(err)
	}
	s, err := openStore(root)
	if err != nil {
		return runtimeError(err)
	}
	defer s.Close()

	edges := []Edge{}
	for _, dst := range dsts {
		if unrelate {
			if rel != "" {
				if err := s.applyOne(Operation{Op: "unedge", Src: src, Dst: dst, Rel: rel}); err != nil {
					return inputError(err)
				}
				edges = append(edges, Edge{Src: src, Dst: dst, Rel: rel})
			} else {
				for _, e := range s.Graph.sortedEdges() {
					if e.Src == src && e.Dst == dst {
						if err := s.applyOne(Operation{Op: "unedge", Src: src, Dst: dst, Rel: e.Rel}); err != nil {
							return inputError(err)
						}
						edges = append(edges, *e)
					}
				}
			}
		} else {
			a, b := s.Graph.Nodes[src], s.Graph.Nodes[dst]
			if a == nil || b == nil {
				return inputError(fmt.Errorf("edge endpoints must exist"))
			}
			useRel := rel
			if useRel == "" {
				useRel = inferRelation(a, b)
			}
			if err := s.applyOne(Operation{Op: "edge", Src: src, Dst: dst, Rel: useRel}); err != nil {
				return inputError(err)
			}
			edges = append(edges, Edge{Src: src, Dst: dst, Rel: useRel})
		}
	}
	if err := s.commit(); err != nil {
		return runtimeError(err)
	}
	if asJSON {
		if err := json.NewEncoder(out).Encode(edges); err != nil {
			return runtimeError(err)
		}
	} else {
		verb := "linked"
		if unrelate {
			verb = "unlinked"
		}
		for _, e := range edges {
			fmt.Fprintf(out, "%s %s -%s-> %s\n", verb, e.Src, e.Rel, e.Dst)
		}
	}
	return 0
}

func runReplace(resolveBase func() (string, error), rawOld, rawNew, reason, title, body string, pin, pinChanged, asJSON bool, out io.Writer, runtimeError, inputError func(error) int) int {
	if !strings.HasPrefix(rawOld, "d:") {
		rawOld = "d:" + rawOld
	}
	if !strings.HasPrefix(rawNew, "d:") {
		rawNew = "d:" + rawNew
	}
	oldID, err := normalizeID(rawOld, false)
	if err != nil {
		return inputError(err)
	}
	newID, err := normalizeID(rawNew, false)
	if err != nil {
		return inputError(err)
	}
	base, err := resolveBase()
	if err != nil {
		return runtimeError(err)
	}
	root, err := findRoot(base)
	if err != nil {
		return runtimeError(err)
	}
	s, err := openStore(root)
	if err != nil {
		return runtimeError(err)
	}
	defer s.Close()

	op := Operation{Op: "supersede", ID: newID, Replaces: oldID, Reason: reason}
	if title != "" {
		op.Title = &title
	}
	if body != "" {
		op.Body = &body
	}
	if pinChanged {
		op.Pinned = &pin
	}
	if err := s.applyOne(op); err != nil {
		return inputError(err)
	}
	if err := s.commit(); err != nil {
		return runtimeError(err)
	}
	if asJSON {
		if err := json.NewEncoder(out).Encode(s.Graph.Nodes[newID]); err != nil {
			return runtimeError(err)
		}
	} else {
		fmt.Fprintf(out, "%s supersedes %s: %s\n", newID, oldID, reason)
	}
	return 0
}

func runAttempt(resolveBase func() (string, error), rawTask, tried, outcome, file string, asJSON bool, out io.Writer, runtimeError, inputError func(error) int) int {
	if !strings.HasPrefix(rawTask, "t:") {
		rawTask = "t:" + rawTask
	}
	taskID, err := normalizeID(rawTask, false)
	if err != nil {
		return inputError(err)
	}
	base, err := resolveBase()
	if err != nil {
		return runtimeError(err)
	}
	root, err := findRoot(base)
	if err != nil {
		return runtimeError(err)
	}
	s, err := openStore(root)
	if err != nil {
		return runtimeError(err)
	}
	defer s.Close()
	if err := s.applyOne(Operation{Op: "attempt", Task: taskID, Tried: tried, Outcome: outcome, File: file}); err != nil {
		return inputError(err)
	}
	if err := s.commit(); err != nil {
		return runtimeError(err)
	}
	if asJSON {
		var latest *Attempt
		for _, a := range s.Graph.sortedAttempts() {
			if a.Task == taskID {
				latest = a
			}
		}
		if err := json.NewEncoder(out).Encode(latest); err != nil {
			return runtimeError(err)
		}
	} else {
		fmt.Fprintf(out, "Logged attempt on %s\n", taskID)
	}
	return 0
}

func runBulkOp(resolveBase func() (string, error), opName string, rawIDs []string, asJSON bool, out io.Writer, runtimeError, inputError func(error) int) int {
	ids := make([]string, len(rawIDs))
	for i, r := range rawIDs {
		id, err := normalizeID(r, true)
		if err != nil {
			return inputError(err)
		}
		ids[i] = id
	}
	base, err := resolveBase()
	if err != nil {
		return runtimeError(err)
	}
	root, err := findRoot(base)
	if err != nil {
		return runtimeError(err)
	}
	s, err := openStore(root)
	if err != nil {
		return runtimeError(err)
	}
	defer s.Close()
	if err := s.applyOne(Operation{Op: opName, IDs: ids}); err != nil {
		var pathErr *os.PathError
		if errors.As(err, &pathErr) {
			return runtimeError(err)
		}
		return inputError(err)
	}
	if err := s.commit(); err != nil {
		return runtimeError(err)
	}
	if asJSON {
		var buf bytes.Buffer
		_ = json.NewEncoder(&buf).Encode(struct {
			Op  string   `json:"op"`
			IDs []string `json:"ids"`
		}{opName, ids})
		_, _ = out.Write(buf.Bytes())
	} else {
		fmt.Fprintf(out, "%s: %s\n", opName, strings.Join(ids, ", "))
	}
	return 0
}

func samePath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func validateInitDir(cwd string) error {
	root, err := filepath.Abs(cwd)
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	if filepath.Dir(root) == root {
		return fmt.Errorf("refusing to initialize .igotit in filesystem root %s", root)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if resolvedHome, err := filepath.EvalSymlinks(home); err == nil {
			home = resolvedHome
		}
		if samePath(root, home) {
			return fmt.Errorf("refusing to initialize .igotit in home directory %s", root)
		}
	}
	if info, err := os.Stat(filepath.Join(root, ".igotit")); err == nil && info.IsDir() {
		return nil
	}
	for parent := filepath.Dir(root); ; parent = filepath.Dir(parent) {
		if info, err := os.Stat(filepath.Join(parent, ".igotit")); err == nil && info.IsDir() {
			return fmt.Errorf("ancestor directory already has .igotit: %s", parent)
		}
		next := filepath.Dir(parent)
		if next == parent {
			break
		}
	}
	return nil
}

func initialize(cwd string) error {
	root, err := filepath.Abs(cwd)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(root, ".igotit"), 0755); err != nil {
		return err
	}
	s, err := openStoreMode(root, true, true)
	if err != nil {
		return err
	}
	defer s.Close()
	ignore := []byte("cache.db\ncache.db-wal\ncache.db-shm\n.lock\n.igotit-tmp-*\n.hook-state.json\nbackups/\n")
	if err := atomicWrite(filepath.Join(root, ".igotit", ".gitignore"), ignore, 0644); err != nil {
		return err
	}
	return s.ensureCache()
}
