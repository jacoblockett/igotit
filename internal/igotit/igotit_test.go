package igotit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"igotit/internal/buildinfo"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func run(t *testing.T, root, input string, want int, args ...string) string {
	t.Helper()
	var out, stderr bytes.Buffer
	code := Run(root, args, strings.NewReader(input), &out, &stderr)
	if code != want {
		t.Fatalf("igotit %v: exit %d, want %d\nstdout: %s\nstderr: %s", args, code, want, out.String(), stderr.String())
	}
	if code == 2 {
		return stderr.String()
	}
	return out.String()
}
func fresh(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	run(t, root, "", 0, "init")
	return root
}
func apply(t *testing.T, root, batch string) { t.Helper(); run(t, root, batch, 0, "batch") }
func put(t *testing.T, root, name, body string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}
func read(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func has(t *testing.T, s string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(s, p) {
			t.Fatalf("missing %q in:\n%s", p, s)
		}
	}
}
func lacks(t *testing.T, s string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if strings.Contains(s, p) {
			t.Fatalf("unexpected %q in:\n%s", p, s)
		}
	}
}

func TestMatrix1Bootstrap(t *testing.T) {
	root := t.TempDir()
	put(t, root, "AGENTS.md", "# Existing instructions\n")
	for range 2 {
		run(t, root, "", 0, "init")
	}
	for _, p := range []string{".igotit/ledger.jsonl", ".igotit/cache.db", ".igotit/.gitignore"} {
		read(t, filepath.Join(root, filepath.FromSlash(p)))
	}
	if got := string(read(t, filepath.Join(root, "AGENTS.md"))); got != "# Existing instructions\n" {
		t.Fatal("engine modified instructions", got)
	}
	if _, err := os.Stat(filepath.Join(root, ".agents")); !os.IsNotExist(err) {
		t.Fatal("engine installed a skill")
	}
	run(t, root, "", 2, "init", "--skill")
	run(t, root, "", 2, "init", "--agents-md")
	has(t, run(t, root, "", 0, "--version"), "igotit "+buildinfo.Tag)
	has(t, run(t, root, "", 0, "-v"), "igotit "+buildinfo.Tag)
	has(t, run(t, root, "", 0, "version"), "igotit "+buildinfo.Tag)
	ignore := string(read(t, filepath.Join(root, ".igotit", ".gitignore")))
	has(t, ignore, "cache.db\n", "cache.db-wal\n", "cache.db-shm\n", ".lock\n", ".igotit-tmp-*\n")
}

func TestMatrix2CacheRebuild(t *testing.T) {
	root := fresh(t)
	apply(t, root, `{"op":"upsert","id":"k:rule","title":"A pinned rule","pinned":true,"tags":["rules"]}`)
	before := run(t, root, "", 0, "brief", "--json")
	if err := os.Remove(filepath.Join(root, ".igotit", "cache.db")); err != nil {
		t.Fatal(err)
	}
	if after := run(t, root, "", 0, "brief", "--json"); before != after {
		t.Fatalf("rebuild changed output:\n%s\n%s", before, after)
	}
	s, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.ensureCache(); err != nil {
		t.Fatal(err)
	}
	var sum, mode string
	var foreign, timeout int
	if err := s.DB.QueryRow("SELECT value FROM meta WHERE key='ledger_sha256'").Scan(&sum); err != nil {
		t.Fatal(err)
	}
	if sum != hash(s.Ledger) {
		t.Fatal("incorrect cache hash")
	}
	if err := s.DB.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" {
		t.Fatal(mode)
	}
	if err := s.DB.QueryRow("PRAGMA foreign_keys").Scan(&foreign); err != nil || foreign != 1 {
		t.Fatal(foreign, err)
	}
	if err := s.DB.QueryRow("PRAGMA busy_timeout").Scan(&timeout); err != nil || timeout != 5000 {
		t.Fatal(timeout, err)
	}
}

func TestMatrix3InvalidBatchIsAtomic(t *testing.T) {
	root := fresh(t)
	apply(t, root, `{"op":"upsert","id":"t:existing","title":"Existing task"}`)
	ledger := read(t, filepath.Join(root, ".igotit", "ledger.jsonl"))
	cache := read(t, filepath.Join(root, ".igotit", "cache.db"))
	batch := "{\"op\":\"upsert\",\"id\":\"t:ok\",\"title\":\"Valid\"}\n\n{\"op\":\"upsert\",\"id\":\"t:bad\",\"status\":\"bogus\"}\n"
	has(t, run(t, root, batch, 2, "batch"), "line 3:")
	if !bytes.Equal(ledger, read(t, filepath.Join(root, ".igotit", "ledger.jsonl"))) || !bytes.Equal(cache, read(t, filepath.Join(root, ".igotit", "cache.db"))) {
		t.Fatal("invalid batch mutated state")
	}
	// A stale cache must also remain byte-for-byte unchanged on invalid input.
	put(t, root, ".igotit/ledger.jsonl", string(ledger)+"\n")
	has(t, run(t, root, batch, 2, "batch"), "line 3:")
	if !bytes.Equal(cache, read(t, filepath.Join(root, ".igotit", "cache.db"))) {
		t.Fatal("invalid batch repaired cache")
	}
	if err := os.Remove(filepath.Join(root, ".igotit", "cache.db")); err != nil {
		t.Fatal(err)
	}
	run(t, root, batch, 2, "batch")
	if _, err := os.Stat(filepath.Join(root, ".igotit", "cache.db")); !os.IsNotExist(err) {
		t.Fatal("invalid batch created cache")
	}
}

func TestMatrix4Paths(t *testing.T) {
	root := fresh(t)
	put(t, root, "apps/web/a.ts", "export const a = 1;")
	apply(t, root, `{"op":"upsert","id":"f:apps\\web\\a.ts","title":"Web entry"}`)
	for _, p := range []string{`apps\web\a.ts`, "./apps/web/a.ts", "f:apps/web/a.ts"} {
		has(t, run(t, root, "", 0, "context", p), "f:apps/web/a.ts")
	}
	for _, p := range []string{"../escape.go", "a/../escape.go", `C:\escape.go`, "/tmp/escape", `\\server\share\a`} {
		run(t, root, "", 2, "context", p)
		b, _ := json.Marshal(map[string]any{"op": "upsert", "id": "f:" + p, "title": "Escape"})
		run(t, root, string(b), 2, "batch")
	}
	sub := filepath.Join(root, "apps", "web")
	has(t, run(t, sub, "", 0, "context", "apps/web/a.ts"), "Web entry")
}

func TestMatrix5DirectoryBoundary(t *testing.T) {
	root := fresh(t)
	apply(t, root, `{"op":"upsert","id":"f:apps/web/","title":"Web app","meta":{"is_dir":true}}
{"op":"upsert","id":"d:web-rule","title":"Web governing rule"}
{"op":"edge","src":"d:web-rule","rel":"governs","dst":"f:apps/web/"}`)
	for _, p := range []string{"apps/web/a.ts", "apps/web/sub/b.ts"} {
		has(t, run(t, root, "", 0, "context", p), "d:web-rule")
	}
	lacks(t, run(t, root, "", 0, "context", "apps/webhook/a.ts"), "d:web-rule")
}

func TestMatrix6Supersede(t *testing.T) {
	root := fresh(t)
	apply(t, root, `{"op":"upsert","id":"d:old","title":"Old approach","pinned":true}
{"op":"upsert","id":"f:a.go","title":"Entry"}
{"op":"supersede","id":"d:new","replaces":"d:old","title":"New approach","reason":"Avoid races","pinned":true}
{"op":"edge","src":"d:new","rel":"governs","dst":"f:a.go"}
{"op":"edge","src":"d:old","rel":"governs","dst":"f:a.go"}`)
	for _, args := range [][]string{{"brief"}, {"context", "a.go"}} {
		out := run(t, root, "", 0, args...)
		has(t, out, "d:new [active]", "supersedes d:old: Avoid races")
		lacks(t, out, "d:old [superseded]", "Old approach")
	}
	apply(t, root, `{"op":"upsert","id":"d:new","pinned":false}`)
	has(t, run(t, root, "", 0, "brief"), "supersedes d:old")
	run(t, root, `{"op":"supersede","id":"d:fail","replaces":"d:old","title":"Fail"}`, 2, "batch")
}

func TestMatrix7FTSSanitization(t *testing.T) {
	root := fresh(t)
	apply(t, root, `{"op":"upsert","id":"k:term","title":"Legacy Vote Offset","meta":{"is":"Pre-migration integer offset","not":"Archived votes table","aliases":["wrong_term"]},"tags":["votes"]}
{"op":"upsert","id":"c:route:POST/api/votes","title":"POST /api/votes","meta":{"exports":["ToggleVote"]}}`)
	for _, q := range []string{"wrong_term", "Archived votes table"} {
		has(t, run(t, root, "", 0, "search", q), "k:term")
	}
	for _, q := range []string{"POST /api/votes", "c:route:foo", "foo-bar", `"unbalanced`, "* OR NOT (", ":", "ðŸ¤–"} {
		run(t, root, "", 0, "search", q)
	}
	has(t, run(t, root, "", 0, "search", "POST /api/votes"), "c:route:POST/api/votes")
	has(t, run(t, root, "", 0, "get", "knowledge", "--tag", "votes"), "k:term")
	lacks(t, run(t, root, "", 0, "search", "wrong_term", "--kind", "file"), "k:term")
}

func TestMatrix8AttemptsAndVerify(t *testing.T) {
	root := fresh(t)
	put(t, root, "a.go", "old content")
	apply(t, root, `{"op":"upsert","id":"f:a.go","title":"Entry point"}
{"op":"upsert","id":"t:fix","title":"Fix race","status":"in_progress"}
{"op":"attempt","task":"t:fix","tried":"Advisory lock","outcome":"Deadlocked","file":"a.go"}`)
	run(t, root, "", 0, "check")
	put(t, root, "a.go", "new content")
	has(t, run(t, root, "", 0, "context", "t:fix"), "RULED OUT", "[PRIOR_CODE]", "Deadlocked")
	has(t, run(t, root, "", 3, "check"), "[STALE]", "[PRIOR_CODE]")
	run(t, root, "", 0, "check", "--warn")
	apply(t, root, `{"op":"verify","ids":["f:a.go"]}`)
	run(t, root, "", 0, "check")
	lacks(t, run(t, root, "", 0, "context", "t:fix"), "[PRIOR_CODE]")
	has(t, run(t, root, "", 0, "show", "f:a.go", "t:fix"), "Entry point", "RULED OUT", "Deadlocked", "mtime_ns", "sha256")
}

func TestMatrix9ReadyAndCycles(t *testing.T) {
	root := fresh(t)
	apply(t, root, `{"op":"upsert","id":"t:a","title":"First","priority":0}
{"op":"upsert","id":"t:b","title":"Second"}
{"op":"upsert","id":"t:c","title":"Cycle C"}
{"op":"upsert","id":"t:d","title":"Cycle D"}
{"op":"edge","src":"t:a","rel":"blocks","dst":"t:b"}
{"op":"edge","src":"t:c","rel":"blocks","dst":"t:d"}
{"op":"edge","src":"t:d","rel":"blocks","dst":"t:c"}`)
	out := run(t, root, "", 0, "brief")
	has(t, out, "t:a")
	lacks(t, out, "t:b", "t:c", "t:d")
	has(t, run(t, root, "", 3, "check"), "[CYCLE] t:c <-> t:d")
	apply(t, root, `{"op":"upsert","id":"t:a","status":"done"}`)
	has(t, run(t, root, "", 0, "brief"), "t:b")
	apply(t, root, `{"op":"archive","ids":["t:a"]}`)
	has(t, run(t, root, "", 0, "brief"), "t:b")
	apply(t, root, `{"op":"unedge","src":"t:d","rel":"blocks","dst":"t:c"}`)
	run(t, root, "", 0, "check")
}

func TestMatrix10Budget(t *testing.T) {
	root := fresh(t)
	var batch strings.Builder
	batch.WriteString(`{"op":"upsert","id":"k:pinned","title":"Keep this intact","pinned":true}` + "\n")
	for i := range 19 {
		fmt.Fprintf(&batch, "{\"op\":\"upsert\",\"id\":\"t:%02d\",\"title\":\"A task title occupying some output space\"}\n", i)
	}
	apply(t, root, batch.String())
	out := run(t, root, "", 0, "brief", "--budget", "120")
	if len(out) > 120*4 {
		t.Fatalf("budget exceeded: %d bytes", len(out))
	}
	has(t, out, "k:pinned [active]: Keep this intact", "[omitted:")
	shown := strings.Count(out, "t:")
	has(t, out, fmt.Sprintf("%d ready", 19-shown))
	if out != run(t, root, "", 0, "brief", "--budget", "120") {
		t.Fatal("nondeterministic budget output")
	}
	out = run(t, root, "", 0, "brief", "--budget", "120", "--json")
	var report Report
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if len(out) > 480 {
		t.Fatal("JSON budget exceeded")
	}
	if len(report.Items) == 0 || report.Items[0].ID != "k:pinned" {
		t.Fatal("pinned node evicted")
	}
	count := 0
	for _, o := range report.Omitted {
		count += o.Count
	}
	if len(report.Items)+count != 20 {
		t.Fatalf("inexact omitted counts: %s", out)
	}
}

func TestCanonicalLedgerAndPreservation(t *testing.T) {
	root := fresh(t)
	apply(t, root, `{"op":"upsert","id":"k:z","title":"Original","body":"Full body","tags":["z","a","a"],"meta":{"aliases":["alias"]}}
{"op":"upsert","id":"t:auto","title":"Generated"}
{"op":"upsert","id":"k:a","title":"First"}
{"op":"upsert","id":"k:z","pinned":true}`)
	ledger := read(t, filepath.Join(root, ".igotit", "ledger.jsonl"))
	keys := []string{}
	for _, line := range strings.Split(strings.TrimSpace(string(ledger)), "\n") {
		var r Record
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatal(err)
		}
		keys = append(keys, r.Type+"\x00"+r.ID)
		if strings.HasPrefix(r.ID, "t:") && (len(r.ID) != 8 || r.ID == "t:auto") {
			t.Fatal("bad auto ID", r.ID)
		}
	}
	if !sort.StringsAreSorted(keys) {
		t.Fatal("unsorted canonical records")
	}
	out := run(t, root, "", 0, "show", "k:z", "--json")
	has(t, out, "Full body", "alias", `"tags":["a","z"]`)
	before := read(t, filepath.Join(root, ".igotit", "cache.db"))
	run(t, root, `{"op":"upsert","id":"t:dry","title":"Not written"}`, 0, "batch", "--dry-run", "--json")
	if !bytes.Equal(ledger, read(t, filepath.Join(root, ".igotit", "ledger.jsonl"))) || !bytes.Equal(before, read(t, filepath.Join(root, ".igotit", "cache.db"))) {
		t.Fatal("dry-run mutated state")
	}
}
