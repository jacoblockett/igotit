package igotit

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Node struct {
	ID        string         `json:"id"`
	Kind      string         `json:"kind"`
	Title     string         `json:"title"`
	Body      string         `json:"body"`
	Status    string         `json:"status"`
	Priority  int            `json:"priority"`
	Pinned    bool           `json:"pinned"`
	Meta      map[string]any `json:"meta"`
	Tags      []string       `json:"tags"`
	CreatedAt string         `json:"created_at"`
	UpdatedAt string         `json:"updated_at"`
}

type Edge struct {
	Src       string `json:"src"`
	Dst       string `json:"dst"`
	Rel       string `json:"rel"`
	CreatedAt string `json:"created_at"`
}

type Attempt struct {
	ID        int64  `json:"id"`
	Task      string `json:"task"`
	Tried     string `json:"tried"`
	Outcome   string `json:"outcome"`
	File      string `json:"file"`
	CodeHash  string `json:"code_hash"`
	CreatedAt string `json:"created_at"`
}

// Record is the version-1 canonical NDJSON envelope. Tags travel with their node.
type Record struct {
	Type    string   `json:"record_type"`
	ID      string   `json:"id"`
	Node    *Node    `json:"node,omitempty"`
	Edge    *Edge    `json:"edge,omitempty"`
	Attempt *Attempt `json:"attempt,omitempty"`
}

type Graph struct {
	Nodes    map[string]*Node
	Edges    map[string]*Edge
	Attempts map[int64]*Attempt
}

func emptyGraph() *Graph { return &Graph{map[string]*Node{}, map[string]*Edge{}, map[int64]*Attempt{}} }
func now() string        { return time.Now().UTC().Format(time.RFC3339Nano) }
func edgeID(src, dst, rel string) string {
	b, _ := json.Marshal([]string{src, dst, rel})
	return string(b)
}
func hash(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

var kinds = map[byte]string{'k': "knowledge", 'd': "decision", 't': "task", 'f': "file", 'c': "contract"}

// Guardrails preventing runaway agent writes from bloating canonical memory.
const (
	maxIDBytes           = 256
	maxTitleBytes        = 1024
	maxBodyBytes         = 8192
	maxReasonBytes       = 512
	maxClarifyBytes      = 512
	maxLinesBytes        = 64
	maxTagCount          = 20
	maxTagBytes          = 64
	maxAliasCount        = 32
	maxExportCount       = 128
	maxListItemBytes     = 128
	maxAttemptTriedBytes = 512
	maxAttemptOutBytes   = 1024
	maxScopeCount        = 64
	maxDenyPatternBytes  = 256
	maxBatchBytes        = 4 << 20
	maxBatchOps          = 2000
)

func isGlobScope(scope string) bool {
	return strings.ContainsAny(scope, "*?")
}

func isConcreteFileScope(scope string) bool {
	return !isGlobScope(scope) && !strings.HasSuffix(scope, "/")
}

func normalizeScope(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "f:") {
		s = s[2:]
	}
	s = strings.ReplaceAll(s, `\`, "/")
	for strings.HasPrefix(s, "./") {
		s = strings.TrimPrefix(s, "./")
	}
	if s == "" || strings.HasPrefix(s, "/") || strings.ContainsAny(s, ":\x00\r\n") {
		return "", fmt.Errorf("expected a relative scope path or glob: %q", raw)
	}
	dir := strings.HasSuffix(s, "/")
	for _, seg := range strings.Split(s, "/") {
		if seg == ".." {
			return "", fmt.Errorf("parent traversal is forbidden in scope: %q", raw)
		}
	}
	s = path.Clean(s)
	if s == "." {
		return "", fmt.Errorf("scope must name a file, directory, or glob: %q", raw)
	}
	if dir && !strings.HasSuffix(s, "/") {
		s += "/"
	}
	return s, nil
}

// matchWildcard matches * and ? within a single path segment while treating
// brackets like [slug] and [id] as literal characters.
func matchWildcard(pattern, text string) bool {
	p := []rune(pattern)
	t := []rune(text)
	pi, ti := 0, 0
	starIdx := -1
	matchIdx := 0
	for ti < len(t) {
		if pi < len(p) && (p[pi] == '?' || p[pi] == t[ti]) {
			pi++
			ti++
			continue
		}
		if pi < len(p) && p[pi] == '*' {
			starIdx = pi
			matchIdx = ti
			pi++
			continue
		}
		if starIdx != -1 {
			pi = starIdx + 1
			matchIdx++
			ti = matchIdx
			continue
		}
		return false
	}
	for pi < len(p) && p[pi] == '*' {
		pi++
	}
	return pi == len(p)
}

func matchSegments(pat, target []string) bool {
	pi, ti := 0, 0
	starIdx := -1
	matchIdx := 0
	for ti < len(target) {
		if pi < len(pat) && pat[pi] == "**" {
			starIdx = pi
			matchIdx = ti
			pi++
			continue
		}
		if pi < len(pat) && matchWildcard(pat[pi], target[ti]) {
			pi++
			ti++
			continue
		}
		if starIdx != -1 {
			pi = starIdx + 1
			matchIdx++
			ti = matchIdx
			continue
		}
		return false
	}
	for pi < len(pat) && pat[pi] == "**" {
		pi++
	}
	return pi == len(pat)
}

func matchScope(scope, targetPath string) bool {
	sc, err := normalizeScope(scope)
	if err != nil {
		return false
	}
	tp := strings.TrimPrefix(strings.ReplaceAll(targetPath, `\`, "/"), "f:")
	tp = path.Clean(tp)
	if tp == "" || tp == "." {
		return false
	}
	if tp == sc {
		return true
	}
	if strings.HasSuffix(sc, "/") {
		if isGlobScope(sc) {
			dirPat := strings.Split(strings.TrimSuffix(sc, "/"), "/")
			tSegs := strings.Split(tp, "/")
			if len(tSegs) > len(dirPat) && matchSegments(dirPat, tSegs[:len(tSegs)-1]) {
				return true
			}
			// Also allow ** inside directory prefix to match nested directories.
			for i := 1; i < len(tSegs); i++ {
				if matchSegments(dirPat, tSegs[:i]) {
					return true
				}
			}
			return false
		}
		return strings.HasPrefix(tp, sc)
	}
	if isGlobScope(sc) {
		return matchSegments(strings.Split(sc, "/"), strings.Split(tp, "/"))
	}
	return false
}

func nodeScopes(n *Node) []string {
	if n == nil || n.Meta == nil {
		return nil
	}
	raw, ok := n.Meta["scopes"].([]any)
	if !ok || len(raw) == 0 {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		if s, ok := v.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

func nodeWarn(n *Node) bool {
	if n == nil || n.Meta == nil {
		return false
	}
	b, _ := n.Meta["warn"].(bool)
	return b
}

func nodeEnforce(n *Node) string {
	if n == nil || n.Meta == nil {
		return ""
	}
	s, _ := n.Meta["enforce"].(string)
	return s
}

func nodeDenyPattern(n *Node) string {
	if n == nil || n.Meta == nil {
		return ""
	}
	s, _ := n.Meta["deny_pattern"].(string)
	return s
}

func normalizePath(s string) (string, error) {
	s = strings.ReplaceAll(s, `\`, "/")
	if s == "" || strings.HasPrefix(s, "/") || strings.ContainsAny(s, ":\x00\r\n") {
		return "", fmt.Errorf("expected a relative path: %q", s)
	}
	for _, p := range strings.Split(s, "/") {
		if p == ".." {
			return "", fmt.Errorf("parent traversal is forbidden: %q", s)
		}
	}
	dir := strings.HasSuffix(s, "/")
	s = path.Clean(s)
	if s == "." {
		return "", fmt.Errorf("path must name a file or directory")
	}
	if dir {
		s += "/"
	}
	return s, nil
}

func normalizeID(id string, rawPath bool) (string, error) {
	if len(id) < 2 || id[1] != ':' {
		if !rawPath {
			return "", fmt.Errorf("expected a prefixed node ID: %q", id)
		}
		p, err := normalizePath(id)
		return "f:" + p, err
	}
	if kinds[id[0]] == "" || len(id) == 2 || strings.ContainsAny(id, "\x00\r\n\t") {
		return "", fmt.Errorf("invalid node ID: %q", id)
	}
	if id[0] == 'f' {
		p, err := normalizePath(id[2:])
		return "f:" + p, err
	}
	if id[0] == 'c' {
		parts := strings.SplitN(id[2:], ":", 2)
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return "", fmt.Errorf("contract ID must be c:<kind>:<name>")
		}
	} else if strings.ContainsAny(id[2:], " /\\:") {
		return "", fmt.Errorf("invalid slug in %q", id)
	}
	return id, nil
}

func validateNode(n *Node) error {
	id, err := normalizeID(n.ID, false)
	if err != nil {
		return err
	}
	if id != n.ID || n.Kind != kinds[n.ID[0]] {
		return fmt.Errorf("noncanonical ID or kind for %s", n.ID)
	}
	if len(n.ID) > maxIDBytes {
		return fmt.Errorf("id exceeds %d bytes", maxIDBytes)
	}
	if strings.TrimSpace(n.Title) == "" || strings.ContainsAny(n.Title, "\r\n") {
		return fmt.Errorf("title must be nonempty and one line")
	}
	if len(n.Title) > maxTitleBytes {
		return fmt.Errorf("title exceeds %d bytes", maxTitleBytes)
	}
	if len(n.Body) > maxBodyBytes {
		return fmt.Errorf("body exceeds %d bytes", maxBodyBytes)
	}
	if len(n.Tags) > maxTagCount {
		return fmt.Errorf("tags exceed limit of %d per node", maxTagCount)
	}
	for _, tag := range n.Tags {
		if strings.TrimSpace(tag) == "" || strings.ContainsAny(tag, "\x00\r\n\t,") {
			return fmt.Errorf("invalid tag %q", tag)
		}
		if len(tag) > maxTagBytes {
			return fmt.Errorf("tag %q exceeds %d bytes", tag, maxTagBytes)
		}
	}
	valid := "active archived"
	if n.Kind == "decision" {
		valid = "active superseded archived"
	}
	if n.Kind == "task" {
		valid = "open in_progress blocked done wontfix"
	}
	if !contains(strings.Fields(valid), n.Status) {
		return fmt.Errorf("invalid %s status %q", n.Kind, n.Status)
	}
	if n.Priority < 0 || n.Priority > 3 {
		return fmt.Errorf("priority must be 0..3")
	}
	for key, value := range n.Meta {
		switch key {
		case "aliases", "exports", "scopes":
			a, ok := value.([]any)
			if !ok {
				return fmt.Errorf("meta.%s must be an array of strings", key)
			}
			limit := maxAliasCount
			if key == "exports" {
				limit = maxExportCount
			} else if key == "scopes" {
				limit = maxScopeCount
			}
			if len(a) > limit {
				return fmt.Errorf("meta.%s exceeds limit of %d items", key, limit)
			}
			for _, v := range a {
				s, ok := v.(string)
				if !ok {
					return fmt.Errorf("meta.%s must contain strings", key)
				}
				if len(s) > maxListItemBytes {
					return fmt.Errorf("meta.%s item exceeds %d bytes", key, maxListItemBytes)
				}
				if key == "scopes" {
					if _, err := normalizeScope(s); err != nil {
						return err
					}
				}
			}
		case "warn":
			if _, ok := value.(bool); !ok {
				return fmt.Errorf("meta.warn must be boolean")
			}
		case "enforce":
			s, ok := value.(string)
			if !ok || (s != "warn" && s != "block") {
				return fmt.Errorf("meta.enforce must be \"warn\" or \"block\"")
			}
		case "deny_pattern":
			s, ok := value.(string)
			if !ok {
				return fmt.Errorf("meta.deny_pattern must be a string")
			}
			if len(s) > maxDenyPatternBytes {
				return fmt.Errorf("meta.deny_pattern exceeds %d bytes", maxDenyPatternBytes)
			}
			if s != "" {
				if _, err := regexp.Compile(s); err != nil {
					return fmt.Errorf("meta.deny_pattern invalid regex: %w", err)
				}
			}
		case "is_dir":
			if _, ok := value.(bool); !ok {
				return fmt.Errorf("meta.is_dir must be boolean")
			}
		case "mtime_ns":
			if _, ok := integer(value); !ok {
				return fmt.Errorf("meta.mtime_ns must be an integer")
			}
		case "priority":
			if v, ok := integer(value); !ok || v < 0 || v > 3 {
				return fmt.Errorf("meta.priority must be 0..3")
			}
		case "is", "not":
			s, ok := value.(string)
			if !ok {
				return fmt.Errorf("meta.%s must be a string", key)
			}
			if len(s) > maxClarifyBytes {
				return fmt.Errorf("meta.%s exceeds %d bytes", key, maxClarifyBytes)
			}
		case "reason":
			s, ok := value.(string)
			if !ok {
				return fmt.Errorf("meta.reason must be a string")
			}
			if len(s) > maxReasonBytes {
				return fmt.Errorf("meta.reason exceeds %d bytes", maxReasonBytes)
			}
		case "lines":
			s, ok := value.(string)
			if !ok {
				return fmt.Errorf("meta.lines must be a string")
			}
			if strings.ContainsAny(s, "\r\n") || len(s) > maxLinesBytes {
				return fmt.Errorf("meta.lines must be single line and at most %d bytes", maxLinesBytes)
			}
		case "code_hash", "sha256", "contract_kind":
			s, ok := value.(string)
			if !ok {
				return fmt.Errorf("meta.%s must be a string", key)
			}
			if len(s) > maxListItemBytes {
				return fmt.Errorf("meta.%s exceeds %d bytes", key, maxListItemBytes)
			}
		case "code_hashes":
			m, ok := value.(map[string]any)
			if !ok {
				return fmt.Errorf("meta.code_hashes must be an object of strings")
			}
			for _, v := range m {
				if _, ok := v.(string); !ok {
					return fmt.Errorf("meta.code_hashes must contain strings")
				}
			}
		default:
			return fmt.Errorf("unknown meta key %q", key)
		}
	}
	if n.Kind == "file" {
		isDir := strings.HasSuffix(n.ID, "/")
		if v, ok := n.Meta["is_dir"]; ok && v != isDir {
			return fmt.Errorf("directory IDs must end with / and agree with meta.is_dir")
		}
	}
	return nil
}

func contains(a []string, s string) bool {
	for _, v := range a {
		if v == s {
			return true
		}
	}
	return false
}
func integer(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case json.Number:
		i, err := strconv.ParseInt(string(n), 10, 64)
		return i, err == nil
	}
	return 0, false
}
func (g *Graph) sortedNodes() []*Node {
	nodes := make([]*Node, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		nodes = append(nodes, n)
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].ID < nodes[j].ID })
	return nodes
}
func (g *Graph) sortedEdges() []*Edge {
	edges := make([]*Edge, 0, len(g.Edges))
	for _, e := range g.Edges {
		edges = append(edges, e)
	}
	sort.Slice(edges, func(i, j int) bool {
		return edgeID(edges[i].Src, edges[i].Dst, edges[i].Rel) < edgeID(edges[j].Src, edges[j].Dst, edges[j].Rel)
	})
	return edges
}
func (g *Graph) sortedAttempts() []*Attempt {
	a := make([]*Attempt, 0, len(g.Attempts))
	for _, v := range g.Attempts {
		a = append(a, v)
	}
	sort.Slice(a, func(i, j int) bool { return a[i].ID < a[j].ID })
	return a
}
func (g *Graph) encode() ([]byte, error) {
	records := []Record{}
	for _, n := range g.Nodes {
		records = append(records, Record{Type: "node", ID: n.ID, Node: n})
	}
	for _, e := range g.Edges {
		records = append(records, Record{Type: "edge", ID: edgeID(e.Src, e.Dst, e.Rel), Edge: e})
	}
	for _, a := range g.Attempts {
		records = append(records, Record{Type: "attempt", ID: fmt.Sprintf("%020d", a.ID), Attempt: a})
	}
	sort.Slice(records, func(i, j int) bool {
		if records[i].Type != records[j].Type {
			return records[i].Type < records[j].Type
		}
		return records[i].ID < records[j].ID
	})
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	for _, r := range records {
		if err := enc.Encode(r); err != nil {
			return nil, err
		}
	}
	return []byte(b.String()), nil
}

func decodeLedger(b []byte) (*Graph, error) {
	g := emptyGraph()
	seen := map[string]bool{}
	for line, s := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(s) == "" {
			continue
		}
		var r Record
		if err := strictJSON([]byte(s), &r); err != nil {
			return nil, fmt.Errorf("ledger line %d: %w", line+1, err)
		}
		key := r.Type + "\x00" + r.ID
		if seen[key] {
			return nil, fmt.Errorf("duplicate ledger record %q", r.ID)
		}
		seen[key] = true
		valid := false
		switch r.Type {
		case "node":
			if r.Node != nil && r.Edge == nil && r.Attempt == nil && r.ID == r.Node.ID {
				if r.Node.Meta == nil {
					r.Node.Meta = map[string]any{}
				}
				if err := validateNode(r.Node); err != nil {
					return nil, fmt.Errorf("ledger line %d: %w", line+1, err)
				}
				g.Nodes[r.ID] = r.Node
				valid = true
			}
		case "edge":
			if r.Edge != nil && r.Node == nil && r.Attempt == nil && r.ID == edgeID(r.Edge.Src, r.Edge.Dst, r.Edge.Rel) {
				g.Edges[r.ID] = r.Edge
				valid = true
			}
		case "attempt":
			if r.Attempt != nil && r.Node == nil && r.Edge == nil && r.Attempt.ID > 0 && r.ID == fmt.Sprintf("%020d", r.Attempt.ID) {
				g.Attempts[r.Attempt.ID] = r.Attempt
				valid = true
			}
		}
		if !valid {
			return nil, fmt.Errorf("invalid ledger record at line %d", line+1)
		}
	}
	return g, nil
}

func autoID(g *Graph) (string, error) {
	return autoKindID(g, "t")
}

func autoKindID(g *Graph, prefix string) (string, error) {
	const alphabet = "0123456789abcdefghijklmnopqrstuvwxyz"
	for {
		b := make([]byte, 6)
		for i := range b {
			n, err := rand.Int(rand.Reader, big.NewInt(36))
			if err != nil {
				return "", err
			}
			b[i] = alphabet[n.Int64()]
		}
		id := prefix + ":" + string(b)
		if g.Nodes[id] == nil && id != "t:auto" {
			return id, nil
		}
	}
}

// Resolve symlinks as well as lexical paths before reading disk evidence.
func diskPath(root, rel string) (string, error) {
	base, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	return diskPathWithBase(root, base, rel)
}
func diskPathWithBase(root, resolvedBase, rel string) (string, error) {
	p, err := normalizePath(rel)
	if err != nil {
		return "", err
	}
	full := filepath.Join(root, filepath.FromSlash(p))
	if _, err := os.Lstat(full); err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", err
	}
	r, err := filepath.Rel(resolvedBase, resolved)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes project through symlink: %s", rel)
	}
	return resolved, nil
}
func diskStamp(root, rel string) (string, int64, error) {
	base, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", 0, err
	}
	return diskStampWithBase(root, base, rel)
}
func diskStampWithBase(root, resolvedBase, rel string) (string, int64, error) {
	p, err := diskPathWithBase(root, resolvedBase, rel)
	if err != nil {
		return "", 0, err
	}
	f, err := os.Open(p)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", 0, err
	}
	if !info.Mode().IsRegular() {
		return "", 0, fmt.Errorf("expected regular file: %s", rel)
	}
	// Read the same open handle that supplies the timestamp.
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), info.ModTime().UnixNano(), nil
}
