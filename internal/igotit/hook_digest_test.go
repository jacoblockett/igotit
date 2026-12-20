package igotit

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runHookCmd(t *testing.T, cwd, stdin string, want int, args ...string) (string, string) {
	t.Helper()
	var out, stderr bytes.Buffer
	fullArgs := append([]string{"hook"}, args...)
	code := Run(cwd, fullArgs, strings.NewReader(stdin), &out, &stderr)
	if code != want {
		t.Fatalf("igotit %v: exit %d, want %d\nstdout: %s\nstderr: %s", fullArgs, code, want, out.String(), stderr.String())
	}
	return out.String(), stderr.String()
}

func TestHookFailOpen(t *testing.T) {
	empty := t.TempDir()
	out, _ := runHookCmd(t, empty, `{"tool_name":"Read","tool_input":{"file_path":"a.go"}}`, 0, "pre-tool")
	if strings.TrimSpace(out) != "{}" {
		t.Fatalf("expected {}, got %q", out)
	}
	root := fresh(t)
	for _, bad := range []string{"", "not json", `{}`} {
		out, _ = runHookCmd(t, root, bad, 0, "pre-tool")
		if strings.TrimSpace(out) != "{}" {
			t.Fatalf("expected {} on %q, got %q", bad, out)
		}
	}
}

func TestHookProtocolsHardBlockAndDedup(t *testing.T) {
	root := fresh(t)
	put(t, root, "internal/auth/token.go", "package auth")
	run(t, root, "", 0, "create", "decision", "Forbid HS256", "--id", "no-hs256", "--body", "Use Ed25519 only", "--scope", "internal/auth/", "--enforce", "block", "--deny-pattern", "HS256")
	run(t, root, "", 0, "create", "knowledge", "Watch clock skew", "--id", "skew", "--warn", "--scope", "internal/auth/token.go")

	// 1. Claude Code advisory injection + session dedup + invalidation on ledger change.
	readPayload := `{"session_id":"s1","tool_name":"Read","tool_input":{"file_path":"internal/auth/token.go"}}`
	out, _ := runHookCmd(t, root, readPayload, 0, "pre-tool", "--agent", "claude-code")
	has(t, out, `"hookEventName":"PreToolUse"`, `"permissionDecision":"allow"`, `"additionalContext"`, "d:no-hs256", "k:skew")
	// Second read in same session is deduplicated.
	out, _ = runHookCmd(t, root, readPayload, 0, "pre-tool", "--agent", "claude-code")
	if strings.TrimSpace(out) != "{}" {
		t.Fatalf("expected dedup {}, got %q", out)
	}
	// Mutating ledger invalidates dedup and re-injects.
	run(t, root, "", 0, "set", "k:skew", "body", "Allow 30s leeway")
	out, _ = runHookCmd(t, root, readPayload, 0, "pre-tool", "--agent", "claude-code")
	has(t, out, "Allow 30s leeway")

	// 2. Hard block on write matching deny_pattern (never deduplicated).
	badEdit := `{"session_id":"s1","tool_name":"Edit","tool_input":{"file_path":"internal/auth/token.go","new_string":"alg := HS256"}}`
	for range 2 {
		out, _ = runHookCmd(t, root, badEdit, 0, "pre-tool", "--agent", "claude-code")
		has(t, out, `"permissionDecision":"deny"`, "d:no-hs256", "Use Ed25519 only")
	}
	// Non-matching edit is allowed.
	goodEdit := `{"session_id":"s1","tool_name":"Edit","tool_input":{"file_path":"internal/auth/token.go","new_string":"alg := Ed25519"}}`
	out, _ = runHookCmd(t, root, goodEdit, 0, "pre-tool", "--agent", "claude-code")
	lacks(t, out, `"deny"`)

	// 3. Gemini CLI schema.
	out, _ = runHookCmd(t, root, `{"session_id":"g1","tool_name":"read_file","tool_input":{"file_path":"internal/auth/token.go"}}`, 0, "pre-tool", "--agent", "gemini-cli")
	has(t, out, `"decision":"allow"`, `"additionalContext"`, "d:no-hs256")
	out, _ = runHookCmd(t, root, `{"session_id":"g1","tool_name":"write_file","tool_input":{"path":"internal/auth/token.go","content":"HS256"}}`, 0, "pre-tool", "--agent", "gemini-cli")
	has(t, out, `"decision":"deny"`, `"reason"`, "d:no-hs256")

	// 4. Cursor schema.
	out, _ = runHookCmd(t, root, `{"session_id":"c1","tool_name":"Read","tool_input":{"file_path":"internal/auth/token.go"}}`, 0, "pre-tool", "--agent", "cursor")
	has(t, out, `"additional_context"`, "d:no-hs256")
	out, _ = runHookCmd(t, root, `{"session_id":"c1","tool_name":"StrReplace","tool_input":{"path":"internal/auth/token.go","new_string":"HS256"}}`, 0, "pre-tool", "--agent", "cursor")
	has(t, out, `"permission":"deny"`, `"additional_context"`, "d:no-hs256")

	// 5. Codex schema (exit 2 + stderr on block).
	out, _ = runHookCmd(t, root, `{"session_id":"x1","tool_name":"Read","tool_input":{"file_path":"internal/auth/token.go"}}`, 0, "pre-tool", "--agent", "codex")
	has(t, out, `"additionalContext"`, "d:no-hs256")
	_, stderr := runHookCmd(t, root, `{"session_id":"x1","tool_name":"Edit","tool_input":{"file_path":"internal/auth/token.go","new_string":"HS256"}}`, 2, "pre-tool", "--agent", "codex")
	has(t, stderr, "d:no-hs256")

	// 6. Antigravity strict protojson + PreToolUse -> PreInvocation queue handoff.
	absPath := filepath.Join(root, "internal", "auth", "token.go")
	agyPayload, _ := json.Marshal(map[string]any{
		"conversationId": "agy-1",
		"hookEventName":  "PreToolUse",
		"cwd":            root,
		"toolCall": map[string]any{
			"name": "read_file",
			"args": map[string]any{"Path": absPath},
		},
	})
	out, _ = runHookCmd(t, root, string(agyPayload), 0, "pre-tool", "--agent", "antigravity")
	var agyAllow map[string]any
	if err := json.Unmarshal([]byte(out), &agyAllow); err != nil || agyAllow["decision"] != "allow" || len(agyAllow) != 1 {
		t.Fatalf("unexpected antigravity PreToolUse output: %s (%v)", out, err)
	}
	preInv, _ := json.Marshal(map[string]any{
		"conversationId": "agy-1",
		"hookEventName":  "PreInvocation",
		"cwd":            root,
	})
	out, _ = runHookCmd(t, root, string(preInv), 0, "pre-invocation", "--agent", "antigravity")
	var agyInject map[string]any
	if err := json.Unmarshal([]byte(out), &agyInject); err != nil || len(agyInject) != 1 || agyInject["injectSteps"] == nil {
		t.Fatalf("unexpected antigravity PreInvocation output: %s (%v)", out, err)
	}
	has(t, out, "d:no-hs256", "k:skew")
	// Queue is drained on next PreInvocation.
	out, _ = runHookCmd(t, root, string(preInv), 0, "pre-invocation", "--agent", "antigravity")
	if strings.TrimSpace(out) != "{}" {
		t.Fatalf("expected drained queue {}, got %q", out)
	}
	// Hard block in Antigravity returns decision=deny + reason.
	agyBlock, _ := json.Marshal(map[string]any{
		"conversationId": "agy-1",
		"hookEventName":  "PreToolUse",
		"cwd":            root,
		"toolCall": map[string]any{
			"name": "edit_file",
			"args": map[string]any{"Path": absPath, "Replacement": "use HS256"},
		},
	})
	out, _ = runHookCmd(t, root, string(agyBlock), 0, "pre-tool", "--agent", "antigravity")
	has(t, out, `"decision":"deny"`, `"reason"`, "d:no-hs256")
}

func TestDigestReportsAffectedStaleTasksAndSuggestions(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	root := fresh(t)
	if b, err := exec.Command("git", "init", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, b)
	}
	put(t, root, "covered/a.go", "v1")
	put(t, root, "uncovered/b.go", "v1")

	run(t, root, "", 0, "create", "decision", "Keep a.go pure", "--id", "pure", "--scope", "covered/")
	run(t, root, "", 0, "create", "knowledge", "Trap in a.go", "--id", "trap-a", "--warn", "--scope", "covered/a.go")
	run(t, root, "", 0, "create", "task", "Refactor covered", "--id", "ref", "--status", "in_progress", "--scope", "covered/a.go")

	// Modify a.go so k:trap-a becomes [PRIOR_CODE].
	put(t, root, "covered/a.go", "v2")

	out := run(t, root, "", 0, "digest")
	has(t, out, "changed files: 2", "d:pure", "k:trap-a", "[PRIOR_CODE]", "t:ref", "uncovered/", "igotit create decision", "igotit create knowledge")

	jout := run(t, root, "", 0, "digest", "--json")
	var rep digestReport
	if err := json.Unmarshal([]byte(jout), &rep); err != nil {
		t.Fatalf("bad digest json: %v\n%s", err, jout)
	}
	if len(rep.ChangedFiles) != 2 || len(rep.UncoveredDirs) != 1 || rep.UncoveredDirs[0] != "uncovered/" {
		t.Fatalf("unexpected digest report: %+v", rep)
	}
}

func TestHookSessionStartCompactsPinnedRules(t *testing.T) {
	root := fresh(t)
	body := "Detailed architectural policy explaining why this invariant exists and what alternatives were rejected in previous reviews. "
	body = body + body + body + body
	for i := range 9 {
		run(t, root, "", 0, "create", "decision", "Pinned Policy", "--id", "pol-"+string(rune('a'+i)), "--body", body, "--pin")
	}
	run(t, root, "", 0, "create", "task", "Follow-up task", "--id", "next-task", "--status", "open")
	out, _ := runHookCmd(t, root, `{"session_id":"ss1","hook_event_name":"SessionStart"}`, 0, "session-start", "--agent", "claude-code")
	has(t, out, "d:pol-a", "d:pol-i", "(use igotit show d:pol-a)", "t:next-task")
	lacks(t, out, "[truncated]")
}

func TestPromptRecallAcrossAgentsDedupAndNoiseGate(t *testing.T) {
	root := fresh(t)
	run(t, root, "", 0, "create", "decision", "Embeddable In-App Widget and iframe embeds", "--id", "widget", "--body", "Use a chromeless iframe mode with signed SDK handoff.")
	run(t, root, "", 0, "create", "decision", "Ban toast notifications across admin", "--id", "no-toast", "--body", "Use inline state updates with undo instead of toast popups.")
	run(t, root, "", 0, "create", "decision", "Seat permissions and team member roles", "--id", "seats", "--body", "Account Admin owns billing; Team Member uses preset permissions.")
	run(t, root, "", 0, "create", "knowledge", "Workspace admin portal overview", "--id", "generic-note", "--body", "General background note mentioning admin portal pages.")

	// 1. Casual / noise prompts return {} cleanly.
	for _, noise := range []string{
		"yes please go ahead",
		"run the unit tests and commit",
		"fix that typo please",
	} {
		payload, _ := json.Marshal(map[string]any{"session_id": "p1", "prompt": noise})
		out, _ := runHookCmd(t, root, string(payload), 0, "prompt", "--agent", "claude-code")
		if strings.TrimSpace(out) != "{}" {
			t.Fatalf("expected {} for noise prompt %q, got %s", noise, out)
		}
	}

	// 2. Claude Code UserPromptSubmit recalls unscoped widget decision and deduplicates on repeat.
	widgetPayload := `{"session_id":"p1","hook_event_name":"UserPromptSubmit","prompt":"Let's change the embeddable widget iframe auth"}`
	out, _ := runHookCmd(t, root, widgetPayload, 0, "prompt", "--agent", "claude-code")
	has(t, out, `"hookEventName":"UserPromptSubmit"`, `"additionalContext"`, "d:widget")
	lacks(t, out, "d:no-toast", "d:seats")

	// Exact same prompt or another mention in the same session deduplicates to {}.
	out, _ = runHookCmd(t, root, widgetPayload, 0, "prompt", "--agent", "claude-code")
	if strings.TrimSpace(out) != "{}" {
		t.Fatalf("expected dedup {}, got %s", out)
	}
	out, _ = runHookCmd(t, root, `{"session_id":"p1","prompt":"Let's also check widget sizing"}`, 0, "prompt", "--agent", "claude-code")
	if strings.TrimSpace(out) != "{}" {
		t.Fatalf("expected node-level dedup {}, got %s", out)
	}

	// Mutating ledger invalidates dedup and re-injects updated rationale.
	run(t, root, "", 0, "set", "d:widget", "body", "Updated signed token rotation rule.")
	out, _ = runHookCmd(t, root, `{"session_id":"p1","prompt":"Revisit embeddable widget iframe"}`, 0, "prompt", "--agent", "claude-code")
	has(t, out, "Updated signed token rotation rule.")

	// 3. Gemini CLI BeforeAgent with nested prompt.content object.
	out, _ = runHookCmd(t, root, `{"session":{"sessionId":"g1"},"hookEventName":"BeforeAgent","prompt":{"content":"Can we add a toast notification on save?"}}`, 0, "prompt", "--agent", "gemini-cli")
	has(t, out, `"hookEventName":"BeforeAgent"`, `"additionalContext"`, "d:no-toast")

	// 4. Cursor beforeSubmitPrompt/UserPromptSubmit format includes continue:true + additional_context.
	out, _ = runHookCmd(t, root, `{"conversation_id":"c1","prompt":"How should seat permissions work?"}`, 0, "prompt", "--agent", "cursor")
	has(t, out, `"continue":true`, `"additional_context"`, "d:seats")

	// 5. Codex UserPromptSubmit format.
	out, _ = runHookCmd(t, root, `{"session_id":"x1","prompt":"How should toast notifications work?"}`, 0, "prompt", "--agent", "codex")
	has(t, out, `"hookEventName":"UserPromptSubmit"`, `"additionalContext"`, "d:no-toast")

	// 6. Antigravity PreInvocation runs prompt recall on invocationNum == 0 only.
	out, _ = runHookCmd(t, root, `{"conversationId":"a1","hookEventName":"PreInvocation","invocationNum":0,"lastUserInput":"How do seat permissions and team member roles work?"}`, 0, "pre-invocation", "--agent", "antigravity")
	has(t, out, `"injectSteps"`, "d:seats")
	out, _ = runHookCmd(t, root, `{"conversationId":"a2","hookEventName":"PreInvocation","invocationNum":1,"lastUserInput":"How do seat permissions and team member roles work?"}`, 0, "pre-invocation", "--agent", "antigravity")
	if strings.TrimSpace(out) != "{}" {
		t.Fatalf("expected {} when invocationNum > 0, got %s", out)
	}

	// 7. Oversized recalled decisions compact cleanly instead of collapsing into "[omitted: N recalled]".
	hugeBody := strings.Repeat("Detailed billing invariant and iframe security rationale. ", 80)
	run(t, root, "", 0, "create", "decision", "Huge iframe specification", "--id", "huge-spec", "--body", hugeBody)
	out, _ = runHookCmd(t, root, `{"session_id":"big1","prompt":"Let us review the huge iframe specification"}`, 0, "prompt", "--agent", "claude-code")
	has(t, out, "d:huge-spec", "(use igotit show d:huge-spec)")
	lacks(t, out, "[omitted:")
}
