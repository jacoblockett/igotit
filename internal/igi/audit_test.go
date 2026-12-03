package igi

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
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
