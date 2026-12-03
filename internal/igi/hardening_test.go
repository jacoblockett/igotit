package igi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestWarningsClarificationsAndTraversal(t *testing.T) {
	root := fresh(t)
	for _, p := range []string{"web/a.go", "b.go", "c.go", "d.go"} {
		put(t, root, p, "original")
	}
	apply(t, root, `{"op":"upsert","id":"f:web/","title":"Web directory"}
{"op":"upsert","id":"f:web/a.go","title":"A"}
{"op":"upsert","id":"f:b.go","title":"B"}
{"op":"upsert","id":"f:c.go","title":"C"}
{"op":"upsert","id":"f:d.go","title":"D"}
{"op":"upsert","id":"k:term","title":"Clarification","meta":{"is":"A stable contract","not":"An implementation detail"}}
{"op":"upsert","id":"k:pitfall","title":"Do not retry blindly"}
{"op":"upsert","id":"d:rule","title":"Preserve idempotency"}
{"op":"upsert","id":"t:edit","title":"Editing A","status":"in_progress"}
{"op":"edge","src":"k:term","rel":"governs","dst":"f:web/"}
{"op":"edge","src":"k:pitfall","rel":"warns","dst":"f:web/a.go"}
{"op":"edge","src":"d:rule","rel":"governs","dst":"f:web/"}
{"op":"edge","src":"t:edit","rel":"touches","dst":"f:web/a.go"}
{"op":"edge","src":"f:web/a.go","rel":"calls","dst":"f:b.go"}
{"op":"edge","src":"f:b.go","rel":"reads","dst":"f:c.go"}
{"op":"edge","src":"f:c.go","rel":"uses","dst":"f:d.go"}`)
	out := run(t, root, "", 0, "ctx", "web/a.go")
	previous := -1
	for _, part := range []string{"[CLARIFY]", "[WARNING]", "d:rule", "t:edit", "f:web/a.go [active]", "f:b.go [active]", "f:c.go [active]"} {
		index := strings.Index(out, part)
		if index <= previous {
			t.Fatalf("context order wrong: %s", out)
		}
		previous = index
	}
	lacks(t, out, "f:d.go")
	lacks(t, run(t, root, "", 0, "ctx", "web/a.go", "--depth", "0"), "f:b.go")
	apply(t, root, `{"op":"upsert","id":"k:term","pinned":true}
{"op":"upsert","id":"k:pitfall","pinned":true}`)
	has(t, run(t, root, "", 0, "brief"), "[CLARIFY]", "IS: A stable contract", "NOT: An implementation detail", "[WARNING]")
	put(t, root, "web/a.go", "changed")
	has(t, run(t, root, "", 0, "ctx", "web/a.go"), "[PRIOR_CODE]", "[STALE]")
	has(t, run(t, root, "", 3, "check"), "warning k:pitfall")
	apply(t, root, `{"op":"verify","ids":["f:web/a.go","k:pitfall"]}`)
	run(t, root, "", 0, "check")
	if err := os.Remove(filepath.Join(root, "c.go")); err != nil {
		t.Fatal(err)
	}
	has(t, run(t, root, "", 0, "ctx", "web/a.go"), "[MISSING] f:c.go")
	apply(t, root, `{"op":"archive","ids":["k:term","k:pitfall","d:rule","t:edit"]}`)
	lacks(t, run(t, root, "", 0, "ctx", "web/a.go"), "[CLARIFY]", "[WARNING]", "d:rule", "t:edit")
}

func TestInvalidOperationsPreserveState(t *testing.T) {
	root := fresh(t)
	apply(t, root, `{"op":"upsert","id":"t:a","title":"A"}
{"op":"upsert","id":"k:a","title":"Knowledge"}`)
	invalid := []string{
		`{"op":"wat"}`, `null`, `[]`, `{"op":"upsert","id":"t:b"}`,
		`{"op":"upsert","id":"t:a","title":null}`, `{"op":"upsert","id":"t:a","extra":true}`,
		`{"op":"upsert","id":"t:a","priority":4}`, `{"op":"upsert","id":"t:a","priority":1.5}`,
		`{"op":"upsert","id":"t:a","meta":{"aliases":[1]}}`, `{"op":"upsert","id":"t:a","meta":{"is_dir":"yes"}}`,
		`{"op":"upsert","id":"f:dir/","title":"Dir","meta":{"is_dir":false}}`,
		`{"op":"upsert","id":"t:a","meta":{"mtime_ns":1.2}}`, `{"op":"upsert","id":"t:a","meta":{"priority":-1}}`,
		`{"op":"supersede","id":"d:new","title":"New","replaces":"d:missing","reason":"Because"}`,
		`{"op":"attempt","task":"k:a","tried":"X","outcome":"Y"}`, `{"op":"attempt","task":"t:a","tried":"X"}`,
		`{"op":"edge","src":"t:a","dst":"t:missing","rel":"blocks"}`, `{"op":"edge","src":"k:a","dst":"t:a","rel":"blocks"}`,
		`{"op":"edge","src":"t:a","dst":"t:a","rel":"unknown"}`, `{"op":"verify","ids":[]}`,
		`{"op":"archive","ids":["t:missing"]}`, `{"op":"delete","ids":["t:missing"]}`,
		`{"op":"upsert","id":"t:a","title":"x"} {"op":"delete","ids":["t:a"]}`,
	}
	ledger := read(t, filepath.Join(root, ".igi", "ledger.jsonl"))
	cache := read(t, filepath.Join(root, ".igi", "cache.db"))
	for _, batch := range invalid {
		has(t, run(t, root, batch, 2, "apply"), "line 1:")
		if !bytes.Equal(ledger, read(t, filepath.Join(root, ".igi", "ledger.jsonl"))) || !bytes.Equal(cache, read(t, filepath.Join(root, ".igi", "cache.db"))) {
			t.Fatalf("mutated state on %s", batch)
		}
	}
}

func TestDeleteCascadeAndOrphanAudit(t *testing.T) {
	root := fresh(t)
	apply(t, root, `{"op":"upsert","id":"t:a","title":"A","tags":["remove-me"]}
{"op":"upsert","id":"t:b","title":"B"}
{"op":"edge","src":"t:a","dst":"t:b","rel":"blocks"}
{"op":"attempt","task":"t:a","tried":"X","outcome":"Failed"}
{"op":"delete","ids":["t:a"]}`)
	lacks(t, run(t, root, "", 0, "show", "t:b"), "t:a")
	lacks(t, string(read(t, filepath.Join(root, ".igi", "ledger.jsonl"))), "remove-me", "attempt", "t:a")
	orphan := &Edge{"t:missing", "t:b", "blocks", now()}
	b, _ := json.Marshal(Record{Type: "edge", ID: edgeID(orphan.Src, orphan.Dst, orphan.Rel), Edge: orphan})
	ledger := read(t, filepath.Join(root, ".igi", "ledger.jsonl"))
	put(t, root, ".igi/ledger.jsonl", string(ledger)+string(b)+"\n")
	has(t, run(t, root, "", 3, "check", "--json"), "[ORPHAN]")
	apply(t, root, `{"op":"unedge","src":"t:missing","dst":"t:b","rel":"blocks"}`)
	run(t, root, "", 0, "check")
}

func TestConcurrentWriters(t *testing.T) {
	root := fresh(t)
	const count = 12
	results := make(chan string, count)
	var wg sync.WaitGroup
	for i := range count {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var out, stderr bytes.Buffer
			batch := fmt.Sprintf(`{"op":"upsert","id":"t:%d","title":"Task %d"}`, i, i)
			if code := Run(root, []string{"apply"}, strings.NewReader(batch), &out, &stderr); code != 0 {
				results <- fmt.Sprintf("exit %d: %s", code, stderr.String())
			}
		}()
	}
	wg.Wait()
	close(results)
	for result := range results {
		t.Error(result)
	}
	s, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if len(s.Graph.Nodes) != count {
		t.Fatalf("lost concurrent updates: %d", len(s.Graph.Nodes))
	}
}

func TestProcessLockHelper(t *testing.T) {
	if os.Getenv("IGI_LOCK_TEST") != "1" {
		return
	}
	s, err := openStore(os.Getenv("IGI_TEST_ROOT"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	_ = s // Deliberately terminate without Close, as if the process crashed.
	os.Exit(0)
}
func TestLockReleasedOnProcessExit(t *testing.T) {
	root := fresh(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestProcessLockHelper$")
	cmd.Env = append(os.Environ(), "IGI_LOCK_TEST=1", "IGI_TEST_ROOT="+root)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("lock subprocess: %v: %s", err, out)
	}
	apply(t, root, `{"op":"upsert","id":"t:after-crash","title":"Still writable"}`)
}

func TestCacheTracksExternalLedgerChangeAndCorruption(t *testing.T) {
	root := fresh(t)
	apply(t, root, `{"op":"upsert","id":"k:a","title":"Before","pinned":true}`)
	ledger := read(t, filepath.Join(root, ".igi", "ledger.jsonl"))
	put(t, root, ".igi/ledger.jsonl", strings.ReplaceAll(string(ledger), "Before", "After"))
	has(t, run(t, root, "", 0, "find", "After"), "k:a")
	lacks(t, run(t, root, "", 0, "find", "Before"), "k:a")
	put(t, root, ".igi/cache.db", "this is not sqlite")
	has(t, run(t, root, "", 0, "brief"), "After")
	ledger = read(t, filepath.Join(root, ".igi", "ledger.jsonl"))
	put(t, root, ".igi/ledger.jsonl", string(ledger)+"{bad\n")
	var out, stderr bytes.Buffer
	if code := Run(root, []string{"brief"}, strings.NewReader(""), &out, &stderr); code != 1 {
		t.Fatal(code)
	}
	has(t, stderr.String(), "ledger line 2")
	if !bytes.Equal(read(t, filepath.Join(root, ".igi", "ledger.jsonl")), append(ledger, []byte("{bad\n")...)) {
		t.Fatal("damaged ledger was overwritten")
	}
}

func TestGitAudit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	root := fresh(t)
	cmd := exec.Command("git", "init", root)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	put(t, root, "mapped.go", "tracked role")
	put(t, root, "a file with spaces.go", "unmapped")
	apply(t, root, `{"op":"upsert","id":"f:mapped.go","title":"Mapped"}`)
	out := run(t, root, "", 3, "check", "--git")
	has(t, out, "[UNMAPPED] a file with spaces.go")
	lacks(t, out, "[UNMAPPED] mapped.go", "cache.db", "ledger.jsonl")
	// Without --git unmapped files are irrelevant to the graph audit.
	run(t, root, "", 0, "check")
}

func TestSymlinkEscape(t *testing.T) {
	root := fresh(t)
	outside := t.TempDir()
	put(t, outside, "secret.txt", "outside")
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("Windows symlink privilege unavailable")
		}
		t.Fatal(err)
	}
	run(t, root, `{"op":"upsert","id":"f:escape/secret.txt","title":"Escape"}`, 2, "apply")
}

func TestEmbeddedAssetsMatchSpecification(t *testing.T) {
	spec := string(read(t, filepath.Join("..", "..", "docs", "specification.md")))
	for _, name := range []string{"SKILL.md", "AGENTS_SNIPPET.md"} {
		marker := "### `EMBEDDED ASSET (VERBATIM): assets/" + name + "`\n```markdown\n"
		_, after, ok := strings.Cut(strings.ReplaceAll(spec, "\r\n", "\n"), marker)
		if !ok {
			t.Fatal("missing asset in spec", name)
		}
		want, _, ok := strings.Cut(after, "```\n")
		if !ok {
			t.Fatal("unterminated asset", name)
		}
		got, _ := assets.ReadFile("assets/" + name)
		if strings.ReplaceAll(string(got), "\r\n", "\n") != want {
			t.Fatal("asset differs from spec", name)
		}
	}
}

func TestCLIFlagsAndFileInput(t *testing.T) {
	root := fresh(t)
	for _, args := range [][]string{{"unknown"}, {"brief", "extra"}, {"brief", "--wat"}, {"ctx"}, {"show"}, {"ctx", "a.go", "--depth", "-1"}, {"brief", "--budget", "0"}, {"find", "query", "--kind", "wat"}, {"apply", "--file"}} {
		run(t, root, "", 2, args...)
	}
	run(t, root, "", 0, "--help")
	run(t, root, "", 0, "ctx", "--help")
	put(t, root, "ops.jsonl", `{"op":"upsert","id":"t:from-file","title":"From file"}`)
	run(t, root, "ignored input", 0, "apply", "--file", "ops.jsonl", "--json")
	var report Report
	if err := json.Unmarshal([]byte(run(t, root, "", 0, "show", "t:from-file", "--json")), &report); err != nil || len(report.Items) != 1 || report.Items[0].Detail.Node.Title != "From file" {
		t.Fatalf("bad show JSON: %v %+v", err, report)
	}
	// An individual item larger than the budget is omitted intact.
	apply(t, root, fmt.Sprintf(`{"op":"upsert","id":"k:huge","title":"%s","pinned":true}`, strings.Repeat("x", 1000)))
	has(t, run(t, root, "", 0, "brief", "--budget", "120"), "1 pinned")
}

func TestBriefTierOrderAndPinnedOverflow(t *testing.T) {
	root := fresh(t)
	apply(t, root, `{"op":"upsert","id":"k:pinned","title":"Always first","pinned":true}
{"op":"upsert","id":"t:progress","title":"In progress","status":"in_progress","priority":3}
{"op":"upsert","id":"t:ready-z","title":"Highest priority","priority":0}
{"op":"upsert","id":"t:ready-b","title":"Second alphabetically","priority":2}
{"op":"upsert","id":"t:ready-a","title":"First alphabetically","priority":2}
{"op":"upsert","id":"f:missing.go","title":"Missing"}`)
	out := run(t, root, "", 0, "brief")
	previous := -1
	for _, part := range []string{"k:pinned", "t:progress", "t:ready-z", "t:ready-a", "t:ready-b", "[MISSING]"} {
		index := strings.Index(out, part)
		if index <= previous {
			t.Fatalf("brief priority wrong: %s", out)
		}
		previous = index
	}
	apply(t, root, fmt.Sprintf(`{"op":"upsert","id":"k:second","title":"%s","pinned":true}`, strings.Repeat("x", 200)))
	run(t, root, "", 1, "brief", "--budget", "65")
}

func TestMetadataPriorityAndPreciseTimestamp(t *testing.T) {
	root := fresh(t)
	put(t, root, "a.go", "content")
	apply(t, root, `{"op":"upsert","id":"t:a","title":"Priority","meta":{"priority":3}}
{"op":"upsert","id":"t:a","priority":0}
{"op":"upsert","id":"f:a.go","title":"Entry"}`)
	s, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	n := s.Graph.Nodes["t:a"]
	p, ok := integer(n.Meta["priority"])
	if n.Priority != 0 || !ok || p != 0 {
		t.Fatal("inconsistent priority", n)
	}
	info, err := os.Stat(filepath.Join(root, "a.go"))
	if err != nil {
		t.Fatal(err)
	}
	stamp, ok := integer(s.Graph.Nodes["f:a.go"].Meta["mtime_ns"])
	if !ok || stamp != info.ModTime().UnixNano() {
		t.Fatal("nanosecond timestamp lost precision", stamp)
	}
}
