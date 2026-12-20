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
