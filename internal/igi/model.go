package igi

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
	if strings.TrimSpace(n.Title) == "" || strings.ContainsAny(n.Title, "\r\n") {
		return fmt.Errorf("title must be nonempty and one line")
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
		case "aliases", "exports":
			a, ok := value.([]any)
			if !ok {
				return fmt.Errorf("meta.%s must be an array of strings", key)
			}
			for _, v := range a {
				if _, ok := v.(string); !ok {
					return fmt.Errorf("meta.%s must contain strings", key)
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
		case "is", "not", "code_hash", "reason", "sha256", "contract_kind":
			if _, ok := value.(string); !ok {
				return fmt.Errorf("meta.%s must be a string", key)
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
		id := "t:" + string(b)
		if g.Nodes[id] == nil && id != "t:auto" {
			return id, nil
		}
	}
}

// Resolve symlinks as well as lexical paths before reading disk evidence.
func diskPath(root, rel string) (string, error) {
	p, err := normalizePath(rel)
	if err != nil {
		return "", err
	}
	full := filepath.Join(root, filepath.FromSlash(p))
	resolved, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", err
	}
	base, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	r, err := filepath.Rel(base, resolved)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes project through symlink: %s", rel)
	}
	return resolved, nil
}
func diskStamp(root, rel string) (string, int64, error) {
	p, err := diskPath(root, rel)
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
