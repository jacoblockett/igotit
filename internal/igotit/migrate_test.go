package igotit

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrateLosslessIdempotentAndRollback(t *testing.T) {
	root := fresh(t)
	put(t, root, "internal/auth.go", "package auth // v1")
	put(t, root, "internal/plain.go", "package plain")
	put(t, root, "internal/legacy_prose.go", "package legacy")

	// Seed a realistic v1 ledger with file nodes, prose body, contract, clarification, warning, decision, superseded history, tasks, blockers, and attempt.
	apply(t, root, `{"op":"upsert","id":"f:internal/auth.go","title":"Auth module","meta":{"exports":["Validate"]}}
{"op":"upsert","id":"f:internal/plain.go","title":"Plain file"}
{"op":"upsert","id":"f:internal/legacy_prose.go","title":"Legacy notes","body":"Never call Reset() from inside a lock.","tags":["core"]}
{"op":"upsert","id":"c:route:POST/login","title":"Login route"}
{"op":"edge","src":"f:internal/auth.go","rel":"handles","dst":"c:route:POST/login"}
{"op":"upsert","id":"k:term","title":"Session token","meta":{"is":"Signed JWT","not":"Opaque DB ID"}}
{"op":"edge","src":"k:term","rel":"governs","dst":"f:internal/auth.go"}
{"op":"upsert","id":"k:warn-auth","title":"Clock skew trap"}
{"op":"edge","src":"k:warn-auth","rel":"warns","dst":"f:internal/auth.go"}
{"op":"upsert","id":"d:old","title":"Old HMAC choice"}
{"op":"supersede","id":"d:new","replaces":"d:old","title":"Use Ed25519","reason":"Avoid shared secret"}
{"op":"edge","src":"d:new","rel":"governs","dst":"f:internal/auth.go"}
{"op":"upsert","id":"t:prep","title":"Prep keys"}
{"op":"upsert","id":"t:fix","title":"Fix token refresh","status":"in_progress"}
{"op":"edge","src":"t:prep","rel":"blocks","dst":"t:fix"}
{"op":"edge","src":"t:fix","rel":"touches","dst":"f:internal/auth.go"}
{"op":"attempt","task":"t:fix","tried":"Retry without backoff","outcome":"Throttled","file":"internal/auth.go"}`)

	ledgerPath := filepath.Join(root, ".igotit", "ledger.jsonl")
	cachePath := filepath.Join(root, ".igotit", "cache.db")
	origLedger := read(t, ledgerPath)
	origCache := read(t, cachePath)

	// 1. Dry run mutates nothing and creates no backup.
	dryOut := run(t, root, "", 0, "migrate", "--dry-run")
	has(t, dryOut, "Migration dry run", "scopes lifted", "warnings marked", "prose promoted", "files archived")
	if !bytes.Equal(origLedger, read(t, ledgerPath)) || !bytes.Equal(origCache, read(t, cachePath)) {
		t.Fatal("dry-run mutated ledger or cache")
	}
	if _, err := os.Stat(backupDir(root)); !os.IsNotExist(err) {
		t.Fatal("dry-run created backup directory")
	}

	// 2. Forward migrate succeeds, creates exact backup, preserves everything, archives f: nodes.
	migOut := run(t, root, "", 0, "migrate")
	has(t, migOut, "Migrated:", "backup:          ledger-")

	entries, err := os.ReadDir(backupDir(root))
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected 1 backup, got %v (err=%v)", entries, err)
	}
	backupBytes := read(t, filepath.Join(backupDir(root), entries[0].Name()))
	if !bytes.Equal(origLedger, backupBytes) {
		t.Fatal("backup does not match original ledger byte-for-byte")
	}

	// Everything is still surfaced by context and hook pre-tool.
	ctxAuth := run(t, root, "", 0, "context", "internal/auth.go")
	has(t, ctxAuth, "k:term", "k:warn-auth", "[WARNING]", "d:new", "supersedes d:old: Avoid shared secret", "t:fix", "c:route:POST/login")
	ctxProse := run(t, root, "", 0, "context", "internal/legacy_prose.go")
	has(t, ctxProse, "Never call Reset() from inside a lock.", "tags: core")

	hookOut, _ := runHookCmd(t, root, `{"session_id":"m1","tool_name":"Read","tool_input":{"file_path":"internal/auth.go"}}`, 0, "pre-tool", "--agent", "claude-code")
	has(t, hookOut, "d:new", "k:warn-auth", "k:term", "t:fix", "Throttled")

	// Warning hash was preserved and detects subsequent disk edits!
	put(t, root, "internal/auth.go", "package auth // v2")
	has(t, run(t, root, "", 3, "check"), "[PRIOR_CODE] [STALE] warning k:warn-auth on f:internal/auth.go")

	// File nodes are archived (not deleted).
	lacks(t, run(t, root, "", 0, "get", "files"), "f:internal/auth.go", "f:internal/plain.go")
	has(t, run(t, root, "", 0, "get", "files", "--all"), "f:internal/auth.go", "f:internal/plain.go")

	// 3. Second migrate run is an idempotent no-op.
	second := run(t, root, "", 0, "migrate")
	if !strings.Contains(second, "Already migrated.") {
		t.Fatalf("expected idempotent no-op, got:\n%s", second)
	}
	entries, _ = os.ReadDir(backupDir(root))
	if len(entries) != 1 {
		t.Fatalf("idempotent migrate created extra backup: %v", entries)
	}

	// 4. Rollback restores exact byte-for-byte original ledger and rebuilds cache.
	rbOut := run(t, root, "", 0, "migrate", "--rollback")
	has(t, rbOut, "Rolled back to "+entries[0].Name())
	if !bytes.Equal(origLedger, read(t, ledgerPath)) {
		t.Fatal("rollback did not restore original ledger byte-for-byte")
	}
	has(t, run(t, root, "", 0, "get", "files"), "f:internal/auth.go", "f:internal/plain.go")
}

func TestMigrateKeepFilesAndPruneArchivedFiles(t *testing.T) {
	root := fresh(t)
	put(t, root, "a.go", "package main")
	apply(t, root, `{"op":"upsert","id":"f:a.go","title":"A"}
{"op":"upsert","id":"d:r","title":"Rule"}
{"op":"edge","src":"d:r","rel":"governs","dst":"f:a.go"}`)

	// --keep-files lifts scopes while keeping f:a.go active.
	run(t, root, "", 0, "migrate", "--keep-files")
	has(t, run(t, root, "", 0, "get", "files"), "f:a.go")
	has(t, run(t, root, "", 0, "show", "d:r", "--json"), `"scopes":["a.go"]`)

	// Now migrate normally (archives f:a.go) then explicitly prune archived file nodes.
	run(t, root, "", 0, "migrate")
	jout := run(t, root, "", 0, "migrate", "--prune-archived-files", "--json")
	var rep migrateReport
	if err := json.Unmarshal([]byte(jout), &rep); err != nil {
		t.Fatalf("bad migrate json: %v\n%s", err, jout)
	}
	if rep.FilesPruned != 1 || rep.EdgesPruned != 1 {
		t.Fatalf("expected 1 file and 1 edge pruned, got %+v", rep)
	}
	lacks(t, run(t, root, "", 0, "get", "files", "--all"), "f:a.go")
	// Rule scope remains intact and check passes cleanly with zero orphans.
	has(t, run(t, root, "", 0, "context", "a.go"), "d:r")
	run(t, root, "", 0, "check")
}
