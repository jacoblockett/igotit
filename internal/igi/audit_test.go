package igi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestApplyPreservesRuntimeErrorClassification(t *testing.T) {
	root := fresh(t)
	apply(t, root, `{"op":"upsert","id":"f:missing.go","title":"Missing file"}`)
	before := read(t, filepath.Join(root, ".igi", "ledger.jsonl"))
	var out, stderr bytes.Buffer
	code := Run(root, []string{"apply"}, strings.NewReader(`{"op":"verify","ids":["f:missing.go"]}`), &out, &stderr)
	if code != 1 {
		t.Fatalf("missing disk evidence is an I/O error, got %d: %s", code, stderr.String())
	}
	has(t, stderr.String(), "line 1:")
	if !bytes.Equal(before, read(t, filepath.Join(root, ".igi", "ledger.jsonl"))) {
		t.Fatal("failed verify changed ledger")
	}
}

func TestImportedNodesMayOmitMetadata(t *testing.T) {
	root := fresh(t)
	put(t, root, "a.go", "content")
	apply(t, root, `{"op":"upsert","id":"f:a.go","title":"Entry"}
{"op":"upsert","id":"k:trap","title":"Warning"}`)
	g, err := decodeLedger(read(t, filepath.Join(root, ".igi", "ledger.jsonl")))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range g.Nodes {
		n.Meta = nil
	}
	ledger, err := g.encode()
	if err != nil {
		t.Fatal(err)
	}
	put(t, root, ".igi/ledger.jsonl", string(ledger))
	apply(t, root, `{"op":"verify","ids":["f:a.go"]}
{"op":"edge","src":"k:trap","rel":"warns","dst":"f:a.go"}`)
	run(t, root, "", 0, "check")
}

func TestGitAuditIsRelativeToTheMemoryRoot(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	root := t.TempDir()
	if b, err := exec.Command("git", "init", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, b)
	}
	put(t, root, "outside.go", "outside")
	put(t, root, "project/inside.go", "inside")
	project := filepath.Join(root, "project")
	run(t, project, "", 0, "init")
	out := run(t, project, "", 3, "check", "--git")
	has(t, out, "[UNMAPPED] inside.go")
	lacks(t, out, "outside.go", "project/inside.go", "ledger.jsonl")
	apply(t, project, `{"op":"upsert","id":"f:inside.go","title":"Entry"}`)
	run(t, project, "", 0, "check", "--git")
}

func TestLedgerMetadataRoundTrip(t *testing.T) {
	n := &Node{ID: "k:term", Kind: "knowledge", Title: "Term", Status: "active"}
	b, err := json.Marshal(Record{Type: "node", ID: n.ID, Node: n})
	if err != nil {
		t.Fatal(err)
	}
	g, err := decodeLedger(append(b, '\n'))
	if err != nil {
		t.Fatal(err)
	}
	if g.Nodes[n.ID].Meta == nil {
		t.Fatal("missing metadata must become an empty map")
	}
}

func TestCrossNodeRelationsAndTaskContext(t *testing.T) {
	root := fresh(t)
	put(t, root, "api/votes.go", "package api")
	apply(t, root, `{"op":"upsert","id":"f:api/votes.go","title":"Vote handler","meta":{"exports":["ToggleVote"]},"tags":["api"]}
{"op":"upsert","id":"k:rule","title":"Idempotency rule"}
{"op":"upsert","id":"d:pk","title":"Use composite PK"}
{"op":"upsert","id":"t:blocker","title":"Create table"}
{"op":"upsert","id":"t:fix","title":"Fix vote toggle","status":"in_progress","tags":["urgent"]}
{"op":"upsert","id":"f:api/dead.go","title":"Archived neighbor","status":"archived"}
{"op":"edge","src":"k:rule","rel":"governs","dst":"t:fix"}
{"op":"edge","src":"t:fix","rel":"relates","dst":"d:pk"}
{"op":"edge","src":"k:rule","rel":"relates","dst":"d:pk"}
{"op":"edge","src":"t:fix","rel":"touches","dst":"f:api/votes.go"}
{"op":"edge","src":"t:blocker","rel":"blocks","dst":"t:fix"}
{"op":"edge","src":"f:api/votes.go","rel":"calls","dst":"f:api/dead.go"}`)
	out := run(t, root, "", 0, "ctx", "t:fix")
	has(t, out, "k:rule", "d:pk", "f:api/votes.go", "t:blocker", "exports: ToggleVote", "tags: urgent", "via: t:fix -touches-> f:api/votes.go", "via: t:fix -relates-> d:pk")
	lacks(t, out, "f:api/dead.go")
}

func TestFindRankingFiltersAndNodeIDSearch(t *testing.T) {
	root := fresh(t)
	apply(t, root, `{"op":"upsert","id":"f:apps/api/votes.go","title":"HTTP handler"}
{"op":"upsert","id":"t:done","title":"Old task","status":"done"}
{"op":"upsert","id":"t:blocked","title":"Waiting task","status":"blocked"}
{"op":"upsert","id":"t:open","title":"Active task","status":"open"}
{"op":"attempt","task":"t:open","tried":"Advisory lock","outcome":"Deadlocked on contention"}
{"op":"upsert","id":"d:old","title":"Old choice"}
{"op":"supersede","id":"d:new","replaces":"d:old","title":"New choice","reason":"Eliminate race condition"}`)
	// Search by file path (node_id), attempt text, and decision reason.
	has(t, run(t, root, "", 0, "find", "votes.go"), "f:apps/api/votes.go")
	has(t, run(t, root, "", 0, "find", "Deadlocked"), "t:open")
	has(t, run(t, root, "", 0, "find", "Eliminate race"), "d:new")
	// List without query using --kind, --status, and --active.
	out := run(t, root, "", 0, "find", "--kind", "task", "--active")
	has(t, out, "t:open", "t:blocked")
	lacks(t, out, "t:done")
	out = run(t, root, "", 0, "find", "--status", "blocked")
	has(t, out, "t:blocked")
	lacks(t, out, "t:open", "t:done")
	// Blocked tasks appear in brief.
	has(t, run(t, root, "", 0, "brief"), "t:blocked [blocked]: Waiting task")
}

func TestIncrementalTagsAndBatchAutoRefs(t *testing.T) {
	root := fresh(t)
	put(t, root, "main.go", "package main")
	out := run(t, root, `{"op":"upsert","id":"f:main.go","title":"Entry","tags":["core"]}
{"op":"upsert","id":"f:main.go","add_tags":["needs-update","core"]}
{"op":"upsert","id":"t:auto:fix","title":"Fix main","status":"in_progress"}
{"op":"edge","src":"t:auto:fix","rel":"touches","dst":"f:main.go"}
{"op":"attempt","task":"t:auto:fix","tried":"Retry","outcome":"Still failed","file":"main.go"}`, 0, "apply", "--json")
	var res struct {
		Generated []string `json:"generated_ids"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil || len(res.Generated) != 1 {
		t.Fatalf("expected 1 generated id, got %s (%v)", out, err)
	}
	has(t, run(t, root, "", 0, "show", "f:main.go"), "tags: core, needs-update")
	has(t, run(t, root, "", 0, "ctx", res.Generated[0]), "f:main.go", "Still failed")
	apply(t, root, `{"op":"upsert","id":"f:main.go","remove_tags":["needs-update"]}`)
	lacks(t, run(t, root, "", 0, "show", "f:main.go"), "needs-update")
	has(t, run(t, root, "", 0, "show", "f:main.go"), "tags: core")
	// Conflicting tags + add_tags fails with exit 2.
	run(t, root, `{"op":"upsert","id":"f:main.go","tags":["a"],"add_tags":["b"]}`, 2, "apply")
	// Unbound batch ref fails with exit 2.
	run(t, root, `{"op":"edge","src":"t:auto:missing","rel":"touches","dst":"f:main.go"}`, 2, "apply")
}

func TestMultiFileWarningsAndDoneTaskAttempts(t *testing.T) {
	root := fresh(t)
	put(t, root, "a.go", "a-v1")
	put(t, root, "b.go", "b-v1")
	apply(t, root, `{"op":"upsert","id":"f:a.go","title":"A"}
{"op":"upsert","id":"f:b.go","title":"B"}
{"op":"upsert","id":"k:trap","title":"Shared trap"}
{"op":"edge","src":"k:trap","rel":"warns","dst":"f:a.go"}
{"op":"edge","src":"k:trap","rel":"warns","dst":"f:b.go"}
{"op":"upsert","id":"t:finished","title":"Done task","status":"done"}
{"op":"attempt","task":"t:finished","tried":"Old try","outcome":"Failed","file":"a.go"}`)
	run(t, root, "", 0, "check")
	put(t, root, "a.go", "a-v2")
	out := run(t, root, "", 3, "check")
	has(t, out, "warning k:trap on f:a.go")
	lacks(t, out, "warning k:trap on f:b.go", "t:finished")
	apply(t, root, `{"op":"verify","ids":["f:a.go","k:trap"]}`)
	run(t, root, "", 0, "check")
}

func TestOrphanAttemptDoesNotCrashRebuild(t *testing.T) {
	root := fresh(t)
	orphan := &Attempt{ID: 1, Task: "t:missing", Tried: "X", Outcome: "Y", CreatedAt: now()}
	b, _ := json.Marshal(Record{Type: "attempt", ID: "00000000000000000001", Attempt: orphan})
	put(t, root, ".igi/ledger.jsonl", string(b)+"\n")
	has(t, run(t, root, "", 3, "check"), "[ORPHAN] attempt 1 on missing task t:missing")
}

func TestInitGuardrails(t *testing.T) {
	root := fresh(t)
	sub := filepath.Join(root, "sub", "dir")
	put(t, root, "sub/dir/a.go", "package dir")
	// Nested init inside an ancestor .igi is rejected with exit 2.
	has(t, run(t, sub, "", 2, "init"), "ancestor directory already has .igi")
	// Re-running init in the existing root remains idempotent.
	run(t, root, "", 0, "init")
}

func TestGitAuditIgnoresDeletedFiles(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	root := fresh(t)
	t.Cleanup(func() {
		_ = filepath.WalkDir(filepath.Join(root, ".git"), func(p string, d fs.DirEntry, err error) error {
			if err == nil {
				_ = os.Chmod(p, 0700)
			}
			return nil
		})
	})
	if out, err := exec.Command("git", "init", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	put(t, root, "temp.go", "package main")
	if out, err := exec.Command("git", "-C", root, "add", "temp.go").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v %s", err, out)
	}
	if out, err := exec.Command("git", "-C", root, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-m", "init").CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v %s", err, out)
	}
	if out, err := exec.Command("git", "-C", root, "rm", "temp.go").CombinedOutput(); err != nil {
		t.Fatalf("git rm: %v %s", err, out)
	}
	run(t, root, "", 0, "check", "--git")
}

func TestStatsMultiTagLinesAndDecisionContext(t *testing.T) {
	root := fresh(t)
	put(t, root, "api/votes.go", "package api")
	apply(t, root, `{"op":"upsert","id":"f:api/votes.go","title":"Vote handler","tags":["api","needs-update"]}
{"op":"upsert","id":"c:route:POST/api/votes","title":"Toggle vote","meta":{"lines":"42-88"},"tags":["api"]}
{"op":"upsert","id":"d:pk","title":"Composite PK","tags":["db"]}
{"op":"upsert","id":"k:trap","title":"Lock trap"}
{"op":"edge","src":"d:pk","rel":"governs","dst":"f:api/votes.go"}
{"op":"edge","src":"k:trap","rel":"warns","dst":"f:api/votes.go"}`)
	// Decision/knowledge ctx traverses outgoing governs/warns.
	has(t, run(t, root, "", 0, "ctx", "d:pk"), "f:api/votes.go", "via: d:pk -governs-> f:api/votes.go")
	has(t, run(t, root, "", 0, "ctx", "k:trap"), "f:api/votes.go", "via: k:trap -warns-> f:api/votes.go")
	// Raw relative path works in show, and meta.lines renders in ctx/show.
	has(t, run(t, root, "", 0, "show", "api/votes.go"), "f:api/votes.go")
	has(t, run(t, root, "", 0, "ctx", "c:route:POST/api/votes"), "lines: 42-88")
	// Multi-tag AND intersection in find.
	out := run(t, root, "", 0, "find", "--tag", "api,needs-update")
	has(t, out, "f:api/votes.go")
	lacks(t, out, "c:route:POST/api/votes")
	// Stats reports kind counts and active tags.
	stats := run(t, root, "", 0, "stats")
	has(t, stats, "graph: 4 nodes, 2 edges, 0 attempts", "file: 1 active", "tags: api(2), db(1), needs-update(1)")
	// Unedge cleans up per-file warn code_hashes.
	apply(t, root, `{"op":"unedge","src":"k:trap","rel":"warns","dst":"f:api/votes.go"}`)
	lacks(t, run(t, root, "", 0, "show", "k:trap"), "code_hashes")
}

func TestConcurrentReadersAndWriters(t *testing.T) {
	root := fresh(t)
	apply(t, root, `{"op":"upsert","id":"k:seed","title":"Seed knowledge","pinned":true,"tags":["core"]}`)
	// Delete cache.db so concurrent readers also exercise safe shared->exclusive rebuild upgrade.
	if err := os.Remove(filepath.Join(root, ".igi", "cache.db")); err != nil {
		t.Fatal(err)
	}
	const writers = 12
	const readers = 20
	errs := make(chan string, writers+readers)
	var wg sync.WaitGroup
	for i := range writers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var out, stderr bytes.Buffer
			batch := fmt.Sprintf("{\"op\":\"upsert\",\"id\":\"t:w%d\",\"title\":\"Task %d\",\"tags\":[\"batch\"]}\n{\"op\":\"edge\",\"src\":\"t:w%d\",\"rel\":\"relates\",\"dst\":\"k:seed\"}\n", i, i, i)
			if code := Run(root, []string{"apply"}, strings.NewReader(batch), &out, &stderr); code != 0 {
				errs <- fmt.Sprintf("writer %d exit %d: %s", i, code, stderr.String())
			}
		}(i)
	}
	readCmds := [][]string{
		{"brief"}, {"ctx", "k:seed"}, {"find", "Seed"}, {"show", "k:seed"}, {"stats"}, {"check"},
	}
	for i := range readers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var out, stderr bytes.Buffer
			args := readCmds[i%len(readCmds)]
			if code := Run(root, args, strings.NewReader(""), &out, &stderr); code != 0 {
				errs <- fmt.Sprintf("reader %d (%v) exit %d: %s", i, args, code, stderr.String())
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for msg := range errs {
		t.Error(msg)
	}
	s, err := openStoreRead(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if len(s.Graph.Nodes) != writers+1 || len(s.Graph.Edges) != writers {
		t.Fatalf("expected %d nodes and %d edges, got %d nodes and %d edges", writers+1, writers, len(s.Graph.Nodes), len(s.Graph.Edges))
	}
}

func TestAgentBloatGuardrails(t *testing.T) {
	root := fresh(t)
	apply(t, root, `{"op":"upsert","id":"d:old","title":"Old"}
{"op":"upsert","id":"t:a","title":"Task"}`)
	before := read(t, filepath.Join(root, ".igi", "ledger.jsonl"))
	tooManyTags := make([]string, maxTagCount+1)
	for i := range tooManyTags {
		tooManyTags[i] = fmt.Sprintf("tag%d", i)
	}
	tagsJSON, _ := json.Marshal(tooManyTags)
	invalid := []string{
		fmt.Sprintf(`{"op":"upsert","id":"k:big-title","title":"%s"}`, strings.Repeat("a", maxTitleBytes+1)),
		fmt.Sprintf(`{"op":"upsert","id":"k:big-body","title":"Ok","body":"%s"}`, strings.Repeat("b", maxBodyBytes+1)),
		fmt.Sprintf(`{"op":"upsert","id":"k:big-is","title":"Ok","meta":{"is":"%s"}}`, strings.Repeat("c", maxClarifyBytes+1)),
		fmt.Sprintf(`{"op":"supersede","id":"d:new","replaces":"d:old","title":"New","reason":"%s"}`, strings.Repeat("r", maxReasonBytes+1)),
		fmt.Sprintf(`{"op":"attempt","task":"t:a","tried":"%s","outcome":"Failed"}`, strings.Repeat("x", maxAttemptTriedBytes+1)),
		fmt.Sprintf(`{"op":"attempt","task":"t:a","tried":"X","outcome":"%s"}`, strings.Repeat("y", maxAttemptOutBytes+1)),
		fmt.Sprintf(`{"op":"upsert","id":"k:many-tags","title":"Ok","tags":%s}`, string(tagsJSON)),
		`{"op":"upsert","id":"k:comma-tag","title":"Ok","tags":["a,b"]}`,
		fmt.Sprintf(`{"op":"upsert","id":"k:big-lines","title":"Ok","meta":{"lines":"%s"}}`, strings.Repeat("1", maxLinesBytes+1)),
	}
	for _, batch := range invalid {
		run(t, root, batch, 2, "apply")
		if !bytes.Equal(before, read(t, filepath.Join(root, ".igi", "ledger.jsonl"))) {
			t.Fatalf("guardrail failure mutated ledger on %s", batch[:min(len(batch), 80)])
		}
	}
}

func BenchmarkScale2000Nodes(b *testing.B) {
	root := b.TempDir()
	var out, stderr bytes.Buffer
	if code := Run(root, []string{"init"}, strings.NewReader(""), &out, &stderr); code != 0 {
		b.Fatalf("init: %s", stderr.String())
	}
	var batch strings.Builder
	for i := range 2000 {
		fmt.Fprintf(&batch, "{\"op\":\"upsert\",\"id\":\"f:pkg/mod%02d/file%04d.go\",\"title\":\"Module %d file %d\",\"meta\":{\"exports\":[\"Fn%d\"]},\"tags\":[\"mod%02d\"]}\n", i%20, i, i%20, i, i, i%20)
	}
	if code := Run(root, []string{"apply"}, strings.NewReader(batch.String()), &out, &stderr); code != 0 {
		b.Fatalf("seed nodes: %s", stderr.String())
	}
	for chunk := range 2 {
		batch.Reset()
		for i := range 2000 {
			src := i
			dst := (i + 1 + chunk*7) % 2000
			fmt.Fprintf(&batch, "{\"op\":\"edge\",\"src\":\"f:pkg/mod%02d/file%04d.go\",\"rel\":\"calls\",\"dst\":\"f:pkg/mod%02d/file%04d.go\"}\n", src%20, src, dst%20, dst)
		}
		if code := Run(root, []string{"apply"}, strings.NewReader(batch.String()), &out, &stderr); code != 0 {
			b.Fatalf("seed edges: %s", stderr.String())
		}
	}
	b.Run("ctx", func(b *testing.B) {
		for range b.N {
			out.Reset()
			stderr.Reset()
			if code := Run(root, []string{"ctx", "pkg/mod00/file0000.go", "--depth", "2"}, strings.NewReader(""), &out, &stderr); code != 0 {
				b.Fatalf("ctx: %s", stderr.String())
			}
		}
	})
	b.Run("find", func(b *testing.B) {
		for range b.N {
			out.Reset()
			stderr.Reset()
			if code := Run(root, []string{"find", "Fn0100"}, strings.NewReader(""), &out, &stderr); code != 0 {
				b.Fatalf("find: %s", stderr.String())
			}
		}
	})
	b.Run("stats", func(b *testing.B) {
		for range b.N {
			out.Reset()
			stderr.Reset()
			if code := Run(root, []string{"stats"}, strings.NewReader(""), &out, &stderr); code != 0 {
				b.Fatalf("stats: %s", stderr.String())
			}
		}
	})
	b.Run("apply_single", func(b *testing.B) {
		for i := range b.N {
			out.Reset()
			stderr.Reset()
			op := fmt.Sprintf("{\"op\":\"upsert\",\"id\":\"t:bench\",\"title\":\"Bench %d\"}\n", i)
			if code := Run(root, []string{"apply"}, strings.NewReader(op), &out, &stderr); code != 0 {
				b.Fatalf("apply: %s", stderr.String())
			}
		}
	})
}
