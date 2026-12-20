package igotit

import (
	"testing"
)

func TestScopesMatchingAndScopedWarnings(t *testing.T) {
	root := fresh(t)
	put(t, root, "internal/auth/token.go", "package auth // v1")
	put(t, root, "internal/auth/sub/refresh.go", "package sub")
	put(t, root, "internal/authx/other.go", "package authx")
	put(t, root, "web/api/handler.ts", "export const ok = true;")

	run(t, root, "", 0, "create", "decision", "Use Ed25519 tokens", "--id", "jwt", "--scope", "internal/auth/", "--enforce", "block", "--deny-pattern", "HS256")
	run(t, root, "", 0, "create", "knowledge", "Refresh race trap", "--id", "race", "--warn", "--scope", "internal/auth/token.go")
	run(t, root, "", 0, "create", "knowledge", "Handler contract", "--id", "handler-rule", "--scope", "web/**/*.ts")
	run(t, root, "", 0, "create", "knowledge", "Token term", "--id", "tok-clarify", "--is", "Short-lived JWT", "--not", "API key", "--scope", "internal/auth/*.go")

	// Exact file scope, directory prefix boundary, glob **, and warning order.
	out := run(t, root, "", 0, "context", "internal/auth/token.go")
	has(t, out, "[CLARIFY]", "k:tok-clarify", "[WARNING]", "k:race", "[ENFORCE:BLOCK]", "d:jwt", "deny_pattern: HS256")

	// Nested file matches dir scope, does not match single-level *.go or exact token.go.
	subOut := run(t, root, "", 0, "context", "internal/auth/sub/refresh.go")
	has(t, subOut, "d:jwt")
	lacks(t, subOut, "k:race", "k:tok-clarify")

	// Directory boundary safety: internal/auth/ must not match internal/authx/.
	lacks(t, run(t, root, "", 0, "context", "internal/authx/other.go"), "d:jwt", "k:race", "k:tok-clarify")

	// Recursive glob ** matches nested TS files.
	has(t, run(t, root, "", 0, "context", "web/api/handler.ts"), "k:handler-rule")

	// Scoped warning tracks file hash and flags [PRIOR_CODE] after modification.
	run(t, root, "", 0, "check")
	put(t, root, "internal/auth/token.go", "package auth // v2")
	has(t, run(t, root, "", 0, "context", "internal/auth/token.go"), "[PRIOR_CODE]")
	has(t, run(t, root, "", 3, "check"), "[PRIOR_CODE] [STALE] warning k:race on f:internal/auth/token.go")
	run(t, root, "", 0, "verify", "k:race")
	run(t, root, "", 0, "check")
	lacks(t, run(t, root, "", 0, "context", "internal/auth/token.go"), "[PRIOR_CODE]")

	// Reject invalid scopes, enforce values, and deny_pattern regexes.
	run(t, root, "", 2, "create", "decision", "Bad scope", "--scope", "../escape.go")
	run(t, root, "", 2, "create", "decision", "Bad enforce", "--enforce", "maybe")
	run(t, root, "", 2, "create", "decision", "Bad regex", "--deny-pattern", "[unclosed")
}

func TestRelaxedBM25SearchAndBriefActiveDecisions(t *testing.T) {
	root := fresh(t)
	run(t, root, "", 0, "create", "decision", "Use SQLite read cache", "--id", "sqlite-cache", "--scope", "internal/store.go")
	run(t, root, "", 0, "create", "decision", "Prefer plain Go errors", "--id", "go-errors")

	// Relaxed search matches partial/prefix/OR terms and still finds sqlite-cache.
	has(t, run(t, root, "", 0, "search", "database caching strategy"), "d:sqlite-cache")
	// Strict search requires all non-stopword terms to match.
	lacks(t, run(t, root, "", 0, "search", "database caching strategy", "--strict"), "d:sqlite-cache")
	// Scope path is indexed in FTS5.
	has(t, run(t, root, "", 0, "search", "internal/store.go"), "d:sqlite-cache")

	// Unpinned active decisions show in brief as a compact index.
	briefOut := run(t, root, "", 0, "brief")
	has(t, briefOut, "d:sqlite-cache [active]: Use SQLite read cache [internal/store.go]", "d:go-errors [active]: Prefer plain Go errors")
}

func TestBracketedRouteScopesAndPinnedCompaction(t *testing.T) {
	root := fresh(t)
	bracketFile := "apps/web/src/routes/(admin)/admin/feedback/[slug]/+page.svelte"
	dynamicFile := "apps/web/src/routes/(portal)/[surface]/[slug]/+page.server.js"
	put(t, root, bracketFile, "<h1>v1</h1>")
	put(t, root, dynamicFile, "export const load = () => {};")

	if !isConcreteFileScope(bracketFile) || !isConcreteFileScope(dynamicFile) {
		t.Fatal("bracketed route paths must be treated as concrete file scopes")
	}
	run(t, root, "", 0, "create", "decision", "Bracket rule", "--id", "br-rule", "--scope", bracketFile)
	run(t, root, "", 0, "create", "knowledge", "Bracket warning", "--id", "br-warn", "--warn", "--scope", dynamicFile)
	run(t, root, "", 0, "create", "decision", "Other glob rule", "--id", "glob-rule", "--scope", "apps/web/src/routes/**/+page.svelte")

	has(t, run(t, root, "", 0, "context", bracketFile), "d:br-rule", "d:glob-rule")
	lacks(t, run(t, root, "", 0, "context", "apps/web/src/routes/(admin)/admin/feedback/s/+page.svelte"), "d:br-rule")
	has(t, run(t, root, "", 0, "context", dynamicFile), "k:br-warn")

	// Scoped warning on bracketed path detects [PRIOR_CODE] after disk change.
	run(t, root, "", 0, "check")
	put(t, root, dynamicFile, "export const load = () => ({ changed: true });")
	has(t, run(t, root, "", 3, "check"), "[PRIOR_CODE] [STALE] warning k:br-warn")

	// Pinned compaction prevents brief overflow when many pinned nodes carry long bodies.
	body := "A detailed architectural invariant explaining constraints, rejected alternatives, and operational requirements for this workspace. "
	body = body + body + body + body
	for i := range 9 {
		run(t, root, "", 0, "create", "decision", "Pinned Rule", "--id", "pin-"+string(rune('a'+i)), "--body", body, "--pin")
	}
	run(t, root, "", 0, "create", "task", "Active task remains visible", "--id", "visible-task", "--status", "in_progress")
	briefOut := run(t, root, "", 0, "brief", "--budget", "1000")
	has(t, briefOut, "d:pin-a", "d:pin-i", "(use igotit show d:pin-a)", "t:visible-task")
}

