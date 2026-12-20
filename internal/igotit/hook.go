package igotit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	hookStateFile   = ".hook-state.json"
	maxHookSessions = 32
	defaultHookBudg = 600
)

type hookPayload struct {
	SessionID           string          `json:"session_id"`
	ConversationID      string          `json:"conversationId"`
	ConversationIDSnake string          `json:"conversation_id"`
	HookEventName       string          `json:"hook_event_name"`
	EventNameCamel      string          `json:"hookEventName"`
	InvocationNum       *int            `json:"invocationNum"`
	LastUserInput       string          `json:"lastUserInput"`
	Prompt              json.RawMessage `json:"prompt"`
	UserPrompt          string          `json:"user_prompt"`
	Session             *struct {
		SessionID  string `json:"sessionId"`
		ProjectDir string `json:"projectDir"`
	} `json:"session"`
	ToolName  string         `json:"tool_name"`
	ToolInput map[string]any `json:"tool_input"`
	ToolCall  *struct {
		Name string         `json:"name"`
		Args map[string]any `json:"args"`
	} `json:"toolCall"`
	Cwd            string   `json:"cwd"`
	WorkspacePaths []string `json:"workspacePaths"`
}

func (p *hookPayload) sessionID() string {
	if p.SessionID != "" {
		return p.SessionID
	}
	if p.ConversationID != "" {
		return p.ConversationID
	}
	if p.ConversationIDSnake != "" {
		return p.ConversationIDSnake
	}
	if p.Session != nil && p.Session.SessionID != "" {
		return p.Session.SessionID
	}
	return "default"
}

func (p *hookPayload) promptText() string {
	if strings.TrimSpace(p.LastUserInput) != "" {
		return p.LastUserInput
	}
	if strings.TrimSpace(p.UserPrompt) != "" {
		return p.UserPrompt
	}
	if len(p.Prompt) == 0 {
		return ""
	}
	var asStr string
	if err := json.Unmarshal(p.Prompt, &asStr); err == nil {
		return asStr
	}
	var asObj struct {
		Content string `json:"content"`
		Text    string `json:"text"`
	}
	if err := json.Unmarshal(p.Prompt, &asObj); err == nil {
		if asObj.Content != "" {
			return asObj.Content
		}
		return asObj.Text
	}
	return ""
}

func (p *hookPayload) eventName() string {
	if p.HookEventName != "" {
		return p.HookEventName
	}
	return p.EventNameCamel
}

func (p *hookPayload) toolName() string {
	if p.ToolName != "" {
		return p.ToolName
	}
	if p.ToolCall != nil {
		return p.ToolCall.Name
	}
	return ""
}

func (p *hookPayload) toolArgs() map[string]any {
	if p.ToolInput != nil {
		return p.ToolInput
	}
	if p.ToolCall != nil && p.ToolCall.Args != nil {
		return p.ToolCall.Args
	}
	return nil
}

type hookSessionState struct {
	Injected       map[string]string `json:"injected,omitempty"`
	Recalled       map[string]string `json:"recalled,omitempty"`
	LastPromptHash string            `json:"last_prompt_hash,omitempty"`
	Pending        []string          `json:"pending,omitempty"`
	UpdatedAt      int64             `json:"updated_at"`
}

type hookState struct {
	Sessions map[string]*hookSessionState `json:"sessions"`
}

func loadHookState(root string) *hookState {
	st := &hookState{Sessions: map[string]*hookSessionState{}}
	p := filepath.Join(root, ".igotit", hookStateFile)
	b, err := os.ReadFile(p)
	if err != nil {
		return st
	}
	_ = json.Unmarshal(b, st)
	if st.Sessions == nil {
		st.Sessions = map[string]*hookSessionState{}
	}
	return st
}

func saveHookState(root string, st *hookState) {
	if len(st.Sessions) > maxHookSessions {
		type entry struct {
			id string
			ts int64
		}
		entries := make([]entry, 0, len(st.Sessions))
		for id, s := range st.Sessions {
			entries = append(entries, entry{id: id, ts: s.UpdatedAt})
		}
		sort.Slice(entries, func(i, j int) bool {
			if entries[i].ts != entries[j].ts {
				return entries[i].ts > entries[j].ts
			}
			return entries[i].id < entries[j].id
		})
		for _, e := range entries[maxHookSessions:] {
			delete(st.Sessions, e.id)
		}
	}
	b, err := json.Marshal(st)
	if err != nil {
		return
	}
	_ = atomicWrite(filepath.Join(root, ".igotit", hookStateFile), b, 0644)
}

func (st *hookState) session(id string) *hookSessionState {
	s := st.Sessions[id]
	if s == nil {
		s = &hookSessionState{Injected: map[string]string{}}
		st.Sessions[id] = s
	}
	if s.Injected == nil {
		s.Injected = map[string]string{}
	}
	if s.Recalled == nil {
		s.Recalled = map[string]string{}
	}
	s.UpdatedAt = time.Now().UnixNano()
	return s
}

func normalizeHookEvent(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "pre-tool", "pretooluse", "beforetool", "pre_tool_use":
		return "pre-tool"
	case "prompt", "user-prompt", "userpromptsubmit", "user_prompt_submit", "beforeagent", "before_agent", "beforesubmitprompt", "before_submit_prompt":
		return "prompt"
	case "session-start", "sessionstart", "session_start":
		return "session-start"
	case "pre-invocation", "preinvocation", "pre_invocation":
		return "pre-invocation"
	default:
		return ""
	}
}

func normalizeHookAgent(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "claude", "claude-code":
		return "claude-code"
	case "gemini", "gemini-cli":
		return "gemini-cli"
	case "cursor":
		return "cursor"
	case "codex":
		return "codex"
	case "antigravity", "agy":
		return "antigravity"
	default:
		return "claude-code"
	}
}

var hookWriteTools = map[string]bool{
	"edit": true, "write": true, "multiedit": true, "strreplace": true,
	"replace": true, "edit_file": true, "write_file": true,
	"replace_file_content": true, "multi_replace_file_content": true,
	"write_to_file": true, "notebookedit": true, "apply_patch": true,
}

func isWriteTool(name string) bool {
	return hookWriteTools[strings.ToLower(strings.TrimSpace(name))]
}

var hookPathKeys = map[string]bool{
	"file_path": true, "path": true, "target_file": true, "targetfile": true,
	"absolutepath": true, "filepath": true, "filename": true, "file": true,
}

var hookTextKeys = map[string]bool{
	"new_string": true, "content": true, "replacement": true,
	"replacementcontent": true, "codecontent": true, "new_str": true, "patch": true,
}

var hookNestedKeys = map[string]bool{
	"edits": true, "replacementchunks": true,
}

func extractHookPaths(root, payloadCwd string, args map[string]any) []string {
	if len(args) == 0 {
		return nil
	}
	seen := map[string]bool{}
	out := []string{}
	baseDir := root
	if payloadCwd != "" {
		if abs, err := filepath.Abs(payloadCwd); err == nil {
			baseDir = abs
		}
	}
	for k, v := range args {
		if !hookPathKeys[strings.ToLower(k)] {
			continue
		}
		raw, ok := v.(string)
		if !ok || strings.TrimSpace(raw) == "" {
			continue
		}
		rel, ok := resolveRelToRoot(root, baseDir, raw)
		if !ok || seen[rel] {
			continue
		}
		seen[rel] = true
		out = append(out, rel)
	}
	sort.Strings(out)
	return out
}

func resolveRelToRoot(root, baseDir, raw string) (string, bool) {
	p := strings.TrimSpace(raw)
	if strings.HasPrefix(p, "f:") {
		p = p[2:]
	}
	if p == "" {
		return "", false
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", false
	}
	var absTarget string
	if filepath.IsAbs(p) {
		absTarget = filepath.Clean(p)
	} else {
		// Try resolving relative to payload cwd first, then fallback to root.
		absTarget = filepath.Clean(filepath.Join(baseDir, filepath.FromSlash(p)))
		if _, ok := relWithin(absRoot, absTarget); !ok {
			absTarget = filepath.Clean(filepath.Join(absRoot, filepath.FromSlash(p)))
		}
	}
	rel, ok := relWithin(absRoot, absTarget)
	if !ok {
		return "", false
	}
	norm, err := normalizePath(rel)
	if err != nil {
		return "", false
	}
	return norm, true
}

func relWithin(root, target string) (string, bool) {
	r := filepath.Clean(root)
	t := filepath.Clean(target)
	if runtime.GOOS == "windows" {
		rl := strings.ToLower(r)
		tl := strings.ToLower(t)
		if tl == rl {
			return "", false
		}
		prefix := rl
		if !strings.HasSuffix(prefix, `\`) {
			prefix += `\`
		}
		if !strings.HasPrefix(tl, prefix) {
			return "", false
		}
		return strings.ReplaceAll(t[len(prefix):], `\`, "/"), true
	}
	rel, err := filepath.Rel(r, t)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return strings.ReplaceAll(rel, `\`, "/"), true
}

func extractWriteText(args map[string]any) string {
	if len(args) == 0 {
		return ""
	}
	var parts []string
	var walk func(m map[string]any)
	walk = func(m map[string]any) {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			kl := strings.ToLower(k)
			v := m[k]
			if hookTextKeys[kl] {
				if s, ok := v.(string); ok && s != "" {
					parts = append(parts, s)
				}
			} else if hookNestedKeys[kl] {
				if arr, ok := v.([]any); ok {
					for _, elem := range arr {
						if sub, ok := elem.(map[string]any); ok {
							walk(sub)
						}
					}
				}
			}
		}
	}
	walk(args)
	return strings.Join(parts, "\n")
}

func (s *Store) checkHardBlocks(paths []string, writeText string) string {
	g := s.Graph
	idx := g.index()
	type match struct {
		id     string
		reason string
	}
	seen := map[string]bool{}
	var blocks []match
	for _, relPath := range paths {
		target := "f:" + relPath
		candidates := map[string]*Node{}
		for _, e := range idx.edges {
			if (e.Rel != "governs" && e.Rel != "warns") || !inherits(e.Dst, target) {
				continue
			}
			n := g.Nodes[e.Src]
			if n != nil && live(n) && (n.Kind == "decision" || n.Kind == "knowledge") {
				candidates[n.ID] = n
			}
		}
		for _, n := range g.sortedNodes() {
			if !live(n) || (n.Kind != "decision" && n.Kind != "knowledge") || nodeEnforce(n) != "block" {
				continue
			}
			for _, sc := range nodeScopes(n) {
				if matchScope(sc, relPath) {
					candidates[n.ID] = n
					break
				}
			}
		}
		ids := make([]string, 0, len(candidates))
		for id := range candidates {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			if seen[id] {
				continue
			}
			n := candidates[id]
			if nodeEnforce(n) != "block" {
				continue
			}
			pat := nodeDenyPattern(n)
			if pat != "" {
				re, err := regexp.Compile(pat)
				if err != nil || !re.MatchString(writeText) {
					continue
				}
			}
			seen[id] = true
			msg := fmt.Sprintf("Blocked by igotit %s (%s) on %s", n.ID, n.Title, relPath)
			if pat != "" {
				msg += fmt.Sprintf(" [matched deny_pattern: %s]", pat)
			}
			if body := strings.TrimSpace(n.Body); body != "" {
				msg += ": " + body
			}
			blocks = append(blocks, match{id: id, reason: msg})
		}
	}
	if len(blocks) == 0 {
		return ""
	}
	lines := make([]string, len(blocks))
	for i, b := range blocks {
		lines[i] = b.reason
	}
	return strings.Join(lines, "\n")
}

func renderHookItems(items []Item, budget int) string {
	if len(items) == 0 {
		return ""
	}
	b, err := render(items, budget, false)
	if err == nil {
		return strings.TrimSpace(string(b))
	}
	// Graceful truncation fallback so oversized items never break a hook.
	limit := budget * 4
	if limit < 120 {
		limit = 120
	}
	var sb strings.Builder
	for _, item := range items {
		line := item.Text
		if sb.Len()+len(line)+1 > limit {
			remaining := limit - sb.Len() - 16
			if remaining > 32 {
				sb.WriteString(line[:remaining])
				sb.WriteString("\n[truncated]\n")
			}
			break
		}
		sb.WriteString(line)
		sb.WriteByte('\n')
	}
	return strings.TrimSpace(sb.String())
}

func writeHookJSON(out io.Writer, v any) int {
	b, err := json.Marshal(v)
	if err != nil {
		_, _ = out.Write([]byte("{}\n"))
		return 0
	}
	_, _ = out.Write(append(b, '\n'))
	return 0
}

func writeHookNoop(out io.Writer) int {
	_, _ = out.Write([]byte("{}\n"))
	return 0
}

func emitHookAllow(agent, event, text string, out io.Writer) int {
	if text == "" {
		if agent == "antigravity" && event == "pre-tool" {
			return writeHookJSON(out, map[string]any{"decision": "allow"})
		}
		return writeHookNoop(out)
	}
	switch agent {
	case "claude-code":
		ev := "PreToolUse"
		if event == "session-start" {
			ev = "SessionStart"
			return writeHookJSON(out, map[string]any{
				"hookSpecificOutput": map[string]any{
					"hookEventName":     ev,
					"additionalContext": text,
				},
			})
		}
		return writeHookJSON(out, map[string]any{
			"hookSpecificOutput": map[string]any{
				"hookEventName":      ev,
				"permissionDecision": "allow",
				"additionalContext":  text,
			},
		})
	case "gemini-cli":
		return writeHookJSON(out, map[string]any{
			"decision": "allow",
			"hookSpecificOutput": map[string]any{
				"additionalContext": text,
			},
		})
	case "cursor":
		return writeHookJSON(out, map[string]any{
			"additional_context": text,
		})
	case "codex":
		ev := "PreToolUse"
		if event == "session-start" {
			ev = "SessionStart"
		}
		return writeHookJSON(out, map[string]any{
			"hookSpecificOutput": map[string]any{
				"hookEventName":     ev,
				"additionalContext": text,
			},
		})
	case "antigravity":
		return writeHookJSON(out, map[string]any{
			"injectSteps": []map[string]any{
				{"systemMessage": map[string]any{"systemMessage": text}},
			},
		})
	default:
		return writeHookNoop(out)
	}
}

func emitHookBlock(agent, reason string, out, stderr io.Writer) int {
	switch agent {
	case "claude-code":
		return writeHookJSON(out, map[string]any{
			"hookSpecificOutput": map[string]any{
				"hookEventName":            "PreToolUse",
				"permissionDecision":       "deny",
				"permissionDecisionReason": reason,
			},
		})
	case "gemini-cli", "antigravity":
		return writeHookJSON(out, map[string]any{
			"decision": "deny",
			"reason":   reason,
		})
	case "cursor":
		return writeHookJSON(out, map[string]any{
			"permission":         "deny",
			"additional_context": reason,
		})
	case "codex":
		fmt.Fprintln(stderr, reason)
		return 2
	default:
		return writeHookJSON(out, map[string]any{
			"decision": "deny",
			"reason":   reason,
		})
	}
}

func emitHookPrompt(agent, text string, out io.Writer) int {
	if text == "" {
		return writeHookNoop(out)
	}
	switch agent {
	case "claude-code", "codex":
		return writeHookJSON(out, map[string]any{
			"hookSpecificOutput": map[string]any{
				"hookEventName":     "UserPromptSubmit",
				"additionalContext": text,
			},
		})
	case "gemini-cli":
		return writeHookJSON(out, map[string]any{
			"hookSpecificOutput": map[string]any{
				"hookEventName":     "BeforeAgent",
				"additionalContext": text,
			},
		})
	case "cursor":
		return writeHookJSON(out, map[string]any{
			"continue":           true,
			"additional_context": text,
		})
	case "antigravity":
		return writeHookJSON(out, map[string]any{
			"injectSteps": []map[string]any{
				{"systemMessage": map[string]any{"systemMessage": text}},
			},
		})
	default:
		return writeHookNoop(out)
	}
}

func compactRecallText(id, text string, maxBytes int) string {
	if len(text) <= maxBytes {
		return text
	}
	suffix := "... (use igotit show " + id + ")"
	keep := maxBytes - len(suffix)
	if keep < 48 {
		if nl := strings.IndexByte(text, '\n'); nl > 0 {
			return text[:nl] + " (use igotit show " + id + ")"
		}
		return text
	}
	runes := []rune(text)
	var b strings.Builder
	for _, r := range runes {
		if b.Len()+len(string(r)) > keep {
			break
		}
		b.WriteRune(r)
	}
	s := strings.TrimSpace(b.String())
	if sp := strings.LastIndexAny(s, " \t\n"); sp > len(s)/2 {
		s = strings.TrimSpace(s[:sp])
	}
	return s + suffix
}

func (s *Store) buildPromptRecall(sess *hookSessionState, ledgerHash, prompt string, budget int) (string, bool) {
	trimmed := strings.TrimSpace(prompt)
	if trimmed == "" {
		return "", false
	}
	pHash := hash([]byte(ledgerHash + "\x00" + trimmed))
	if sess.LastPromptHash == pHash {
		return "", false
	}
	items, err := s.promptRecall(trimmed, 3)
	if err != nil || len(items) == 0 {
		sess.LastPromptHash = pHash
		return "", true
	}
	fresh := []Item{}
	freshHashes := map[string]string{}
	for _, item := range items {
		itemHash := hash([]byte(ledgerHash + "\x00" + item.Text))
		if sess.Recalled[item.ID] == itemHash {
			continue
		}
		fresh = append(fresh, item)
		freshHashes[item.ID] = itemHash
	}
	sess.LastPromptHash = pHash
	if len(fresh) == 0 {
		return "", true
	}
	// Compact oversized spec-lock decisions so the top matches always fit
	// cleanly instead of collapsing into an empty "[omitted: N recalled]" note.
	totalBytes := 0
	for _, item := range fresh {
		totalBytes += len(item.Text) + 1
	}
	limitBytes := budget * 4
	if totalBytes > limitBytes {
		perItemLimit := max(limitBytes/len(fresh)-4, 240)
		compacted := make([]Item, len(fresh))
		for i, item := range fresh {
			compacted[i] = Item{
				Category: item.Category,
				ID:       item.ID,
				Text:     compactRecallText(item.ID, item.Text, perItemLimit),
			}
		}
		fresh = compacted
	}
	rendered := renderHookItems(fresh, budget)
	if rendered == "" {
		return "", true
	}
	renderedAny := false
	for _, item := range fresh {
		if strings.Contains(rendered, item.ID) {
			sess.Recalled[item.ID] = freshHashes[item.ID]
			renderedAny = true
		}
	}
	if !renderedAny {
		return "", true
	}
	return "[igotit relevant decisions & knowledge]\n" + rendered, true
}

func findHookRoot(cwd string, p *hookPayload) (string, error) {
	candidates := []string{}
	if p != nil && p.Cwd != "" {
		candidates = append(candidates, p.Cwd)
	}
	if p != nil && p.Session != nil && p.Session.ProjectDir != "" {
		candidates = append(candidates, p.Session.ProjectDir)
	}
	if p != nil {
		candidates = append(candidates, p.WorkspacePaths...)
	}
	candidates = append(candidates, cwd)
	for _, c := range candidates {
		if root, err := findRoot(c); err == nil {
			return root, nil
		}
	}
	return "", errors.New("no .igotit root found")
}

func runHook(cwd, eventArg, agentArg string, budget int, in io.Reader, out, stderr io.Writer) int {
	raw, err := io.ReadAll(io.LimitReader(in, 4<<20))
	if err != nil || len(strings.TrimSpace(string(raw))) == 0 {
		return writeHookNoop(out)
	}
	raw = bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})
	var payload hookPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return writeHookNoop(out)
	}
	event := normalizeHookEvent(eventArg)
	if event == "" {
		event = normalizeHookEvent(payload.eventName())
	}
	if event == "" {
		return writeHookNoop(out)
	}
	agent := normalizeHookAgent(agentArg)

	root, err := findHookRoot(cwd, &payload)
	if err != nil {
		return writeHookNoop(out)
	}
	s, err := openStoreRead(root)
	if err != nil {
		return writeHookNoop(out)
	}
	defer s.Close()

	ledgerHash := hash(s.Ledger)
	st := loadHookState(root)
	sess := st.session(payload.sessionID())

	switch event {
	case "session-start":
		items, err := s.briefForBudget(budget)
		if err != nil || len(items) == 0 {
			return writeHookNoop(out)
		}
		text := renderHookItems(items, budget)
		if text == "" {
			return writeHookNoop(out)
		}
		return emitHookAllow(agent, event, "igotit workspace context:\n"+text, out)

	case "prompt":
		text, dirty := s.buildPromptRecall(sess, ledgerHash, payload.promptText(), budget)
		if dirty {
			saveHookState(root, st)
		}
		if text == "" {
			return writeHookNoop(out)
		}
		return emitHookPrompt(agent, text, out)

	case "pre-invocation":
		if agent != "antigravity" {
			return writeHookNoop(out)
		}
		chunks := []string{}
		dirty := false
		if payload.InvocationNum == nil || *payload.InvocationNum == 0 {
			text, changed := s.buildPromptRecall(sess, ledgerHash, payload.promptText(), budget)
			if changed {
				dirty = true
			}
			if text != "" {
				chunks = append(chunks, text)
			}
		}
		if len(sess.Pending) > 0 {
			chunks = append(chunks, sess.Pending...)
			sess.Pending = nil
			dirty = true
		}
		if dirty {
			saveHookState(root, st)
		}
		if len(chunks) == 0 {
			return writeHookNoop(out)
		}
		return emitHookAllow(agent, event, strings.Join(chunks, "\n\n"), out)

	case "pre-tool":
		paths := extractHookPaths(root, payload.Cwd, payload.toolArgs())
		if len(paths) == 0 {
			if agent == "antigravity" {
				return writeHookJSON(out, map[string]any{"decision": "allow"})
			}
			return writeHookNoop(out)
		}

		// Hard guard checks run on write/edit tools and are never deduplicated.
		if isWriteTool(payload.toolName()) {
			writeText := extractWriteText(payload.toolArgs())
			if reason := s.checkHardBlocks(paths, writeText); reason != "" {
				return emitHookBlock(agent, reason, out, stderr)
			}
		}

		// Advisory context with per-session content-hash deduplication.
		chunks := []string{}
		perPathBudget := budget
		if len(paths) > 1 {
			perPathBudget = max(budget/len(paths), 120)
		}
		changed := false
		for _, relPath := range paths {
			items, err := s.hookContext(relPath)
			if err != nil || len(items) == 0 {
				continue
			}
			rendered := renderHookItems(items, perPathBudget)
			if rendered == "" {
				continue
			}
			digest := hash([]byte(ledgerHash + "\x00" + rendered))
			if sess.Injected[relPath] == digest {
				continue
			}
			sess.Injected[relPath] = digest
			changed = true
			chunks = append(chunks, fmt.Sprintf("[igotit context for %s]\n%s", relPath, rendered))
		}
		if len(chunks) == 0 {
			if agent == "antigravity" {
				return writeHookJSON(out, map[string]any{"decision": "allow"})
			}
			return writeHookNoop(out)
		}
		combined := strings.Join(chunks, "\n\n")
		if agent == "antigravity" {
			sess.Pending = append(sess.Pending, combined)
			saveHookState(root, st)
			return writeHookJSON(out, map[string]any{"decision": "allow"})
		}
		if changed {
			saveHookState(root, st)
		}
		return emitHookAllow(agent, event, combined, out)
	default:
		return writeHookNoop(out)
	}
}
