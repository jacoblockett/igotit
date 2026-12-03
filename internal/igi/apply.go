package igi

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
)

type Operation struct {
	Op       string         `json:"op"`
	ID       string         `json:"id"`
	Title    *string        `json:"title"`
	Body     *string        `json:"body"`
	Status   *string        `json:"status"`
	Priority *int           `json:"priority"`
	Pinned   *bool          `json:"pinned"`
	Meta     map[string]any `json:"meta"`
	Tags     *[]string      `json:"tags"`
	Replaces string         `json:"replaces"`
	Reason   string         `json:"reason"`
	Task     string         `json:"task"`
	Tried    string         `json:"tried"`
	Outcome  string         `json:"outcome"`
	File     string         `json:"file"`
	Src      string         `json:"src"`
	Dst      string         `json:"dst"`
	Rel      string         `json:"rel"`
	IDs      []string       `json:"ids"`
}

type batchError struct {
	Line int
	Err  error
}

func (e *batchError) Error() string { return fmt.Sprintf("line %d: %v", e.Line, e.Err) }
func (e *batchError) Unwrap() error { return e.Err }

var operationFields = map[string]string{
	"upsert":    "op id title body status priority pinned meta tags",
	"supersede": "op id replaces reason title body pinned meta tags",
	"attempt":   "op task tried outcome file",
	"edge":      "op src dst rel", "unedge": "op src dst rel",
	"verify": "op ids", "archive": "op ids", "delete": "op ids",
}

func (s *Store) apply(b []byte) ([]string, error) {
	generated := []string{}
	for line, text := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(text) == "" {
			continue
		}
		var op Operation
		if err := strictJSON([]byte(text), &op); err != nil {
			return nil, &batchError{line + 1, err}
		}
		fields, ok := operationFields[op.Op]
		if !ok {
			return nil, &batchError{line + 1, fmt.Errorf("unknown op %q", op.Op)}
		}
		var raw map[string]json.RawMessage
		_ = json.Unmarshal([]byte(text), &raw)
		for key, value := range raw {
			if !contains(strings.Fields(fields), key) || string(value) == "null" {
				return nil, &batchError{line + 1, fmt.Errorf("invalid field %q for %s", key, op.Op)}
			}
		}
		if op.ID == "t:auto" && op.Op == "upsert" {
			var err error
			op.ID, err = autoID(s.Graph)
			if err != nil {
				return nil, err
			}
			generated = append(generated, op.ID)
		}
		if err := s.applyOne(op); err != nil {
			return nil, &batchError{line + 1, err}
		}
	}
	return generated, nil
}

func (s *Store) stamp(n *Node) error {
	if n.Kind != "file" || strings.HasSuffix(n.ID, "/") {
		return nil
	}
	h, m, err := diskStamp(s.Root, n.ID[2:])
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	n.Meta["sha256"], n.Meta["mtime_ns"] = h, m
	return nil
}

func (s *Store) upsert(op Operation) (*Node, error) {
	id, err := normalizeID(op.ID, false)
	if err != nil {
		return nil, err
	}
	n := s.Graph.Nodes[id]
	if n == nil {
		n = &Node{ID: id, Kind: kinds[id[0]], Status: "active", Priority: 2, Meta: map[string]any{}, Tags: []string{}, CreatedAt: now()}
		if n.Kind == "task" {
			n.Status = "open"
		}
	}
	if n.Meta == nil {
		n.Meta = map[string]any{}
	}
	if op.Title != nil {
		n.Title = *op.Title
	}
	if op.Body != nil {
		n.Body = *op.Body
	}
	if op.Status != nil {
		n.Status = *op.Status
	}
	if op.Priority != nil {
		n.Priority = *op.Priority
	}
	if op.Pinned != nil {
		n.Pinned = *op.Pinned
	}
	for k, v := range op.Meta {
		n.Meta[k] = v
	}
	if v, ok := op.Meta["priority"]; ok && op.Priority == nil {
		p, ok := integer(v)
		if !ok {
			return nil, fmt.Errorf("meta.priority must be an integer")
		}
		n.Priority = int(p)
	}
	if op.Tags != nil {
		n.Tags = []string{}
		for _, tag := range *op.Tags {
			if strings.TrimSpace(tag) == "" {
				return nil, fmt.Errorf("tags must be nonempty strings")
			}
			if !contains(n.Tags, tag) {
				n.Tags = append(n.Tags, tag)
			}
		}
		sort.Strings(n.Tags)
	}
	if n.Kind == "file" {
		if _, ok := n.Meta["is_dir"]; !ok {
			n.Meta["is_dir"] = strings.HasSuffix(id, "/")
		}
	}
	if n.Kind == "contract" {
		if _, ok := n.Meta["contract_kind"]; !ok {
			n.Meta["contract_kind"] = strings.SplitN(id[2:], ":", 2)[0]
		}
	}
	if err := validateNode(n); err != nil {
		return nil, err
	}
	if _, ok := n.Meta["priority"]; ok {
		n.Meta["priority"] = int64(n.Priority)
	}
	if err := s.stamp(n); err != nil {
		return nil, err
	}
	n.UpdatedAt = now()
	s.Graph.Nodes[id] = n
	return n, nil
}

func (s *Store) applyOne(op Operation) error {
	g := s.Graph
	switch op.Op {
	case "upsert":
		_, err := s.upsert(op)
		return err
	case "supersede":
		id, err := normalizeID(op.ID, false)
		if err != nil {
			return err
		}
		oldID, err := normalizeID(op.Replaces, false)
		if err != nil {
			return err
		}
		if !strings.HasPrefix(id, "d:") || !strings.HasPrefix(oldID, "d:") || id == oldID {
			return fmt.Errorf("supersede requires two distinct d: IDs")
		}
		old := g.Nodes[oldID]
		if old == nil {
			return fmt.Errorf("replaces does not exist: %s", oldID)
		}
		if strings.TrimSpace(op.Reason) == "" || strings.ContainsAny(op.Reason, "\r\n") {
			return fmt.Errorf("reason must be a nonempty single line")
		}
		if op.Meta == nil {
			op.Meta = map[string]any{}
		}
		op.Meta["reason"] = op.Reason
		active := "active"
		op.Status = &active
		n, err := s.upsert(op)
		if err != nil {
			return err
		}
		old.Status, old.UpdatedAt = "superseded", now()
		e := &Edge{n.ID, old.ID, "supersedes", now()}
		g.Edges[edgeID(e.Src, e.Dst, e.Rel)] = e
		return nil
	case "attempt":
		id, err := normalizeID(op.Task, false)
		if err != nil {
			return err
		}
		n := g.Nodes[id]
		if n == nil || n.Kind != "task" {
			return fmt.Errorf("attempt requires an existing task")
		}
		if strings.TrimSpace(op.Tried) == "" || strings.TrimSpace(op.Outcome) == "" {
			return fmt.Errorf("attempt requires tried and outcome")
		}
		a := &Attempt{Task: id, Tried: op.Tried, Outcome: op.Outcome, CreatedAt: now(), ID: 1}
		for id := range g.Attempts {
			if id >= a.ID {
				a.ID = id + 1
			}
		}
		if op.File != "" {
			p, err := normalizePath(op.File)
			if err != nil {
				return err
			}
			if strings.HasSuffix(p, "/") {
				return fmt.Errorf("attempt file must be a file")
			}
			a.File = p
			h, _, err := diskStamp(s.Root, p)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			a.CodeHash = h
		}
		g.Attempts[a.ID] = a
		return nil
	case "edge", "unedge":
		src, err := normalizeID(op.Src, false)
		if err != nil {
			return err
		}
		dst, err := normalizeID(op.Dst, false)
		if err != nil {
			return err
		}
		if !contains(strings.Fields("governs warns supersedes blocks touches calls handles reads writes uses relates"), op.Rel) {
			return fmt.Errorf("unknown relation %q", op.Rel)
		}
		key := edgeID(src, dst, op.Rel)
		if op.Op == "unedge" {
			delete(g.Edges, key)
			return nil
		}
		a, b := g.Nodes[src], g.Nodes[dst]
		if a == nil || b == nil {
			return fmt.Errorf("edge endpoints must exist")
		}
		if err := validateRelation(a, b, op.Rel); err != nil {
			return err
		}
		if op.Rel == "supersedes" {
			if strings.TrimSpace(metaString(a, "reason")) == "" || strings.ContainsAny(metaString(a, "reason"), "\r\n") {
				return fmt.Errorf("use supersede with a reason")
			}
			b.Status, b.UpdatedAt = "superseded", now()
		}
		if op.Rel == "warns" && b.Kind == "file" && !strings.HasSuffix(b.ID, "/") {
			h, _, err := diskStamp(s.Root, b.ID[2:])
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if h != "" {
				a.Meta["code_hash"], a.UpdatedAt = h, now()
			}
		}
		if g.Edges[key] == nil {
			g.Edges[key] = &Edge{src, dst, op.Rel, now()}
		}
		return nil
	case "verify", "archive", "delete":
		if len(op.IDs) == 0 {
			return fmt.Errorf("ids must not be empty")
		}
		for _, rawID := range op.IDs {
			id, err := normalizeID(rawID, false)
			if err != nil {
				return err
			}
			n := g.Nodes[id]
			if n == nil {
				return fmt.Errorf("node does not exist: %s", id)
			}
			switch op.Op {
			case "delete":
				delete(g.Nodes, id)
				for key, e := range g.Edges {
					if e.Src == id || e.Dst == id {
						delete(g.Edges, key)
					}
				}
				for key, a := range g.Attempts {
					if a.Task == id {
						delete(g.Attempts, key)
					}
				}
			case "archive":
				if n.Kind == "task" {
					n.Status = "wontfix"
				} else {
					n.Status = "archived"
				}
				n.UpdatedAt = now()
			case "verify":
				if n.Kind != "file" && n.Kind != "knowledge" {
					return fmt.Errorf("verify requires f: or k: IDs")
				}
				if n.Kind == "file" {
					if _, err := diskPath(s.Root, n.ID[2:]); err != nil {
						return err
					}
				}
				if err := s.stamp(n); err != nil {
					return err
				}
				if n.Kind == "knowledge" {
					for _, e := range g.sortedEdges() {
						if e.Src == id && e.Rel == "warns" && strings.HasPrefix(e.Dst, "f:") && !strings.HasSuffix(e.Dst, "/") {
							h, _, err := diskStamp(s.Root, e.Dst[2:])
							if err != nil {
								return err
							}
							n.Meta["code_hash"] = h
						}
					}
				}
				// Explicit verification acknowledges current evidence while retaining the
				// failed hypothesis. Refresh attempts tied to the verified file too.
				if n.Kind == "file" {
					for _, a := range g.Attempts {
						if "f:"+a.File == id {
							a.CodeHash = metaString(n, "sha256")
						}
					}
				}
				n.UpdatedAt = now()
			}
		}
		return nil
	}
	return fmt.Errorf("unknown operation")
}

func metaString(n *Node, key string) string { s, _ := n.Meta[key].(string); return s }
func validateRelation(a, b *Node, rel string) error {
	valid := false
	fileContract := func(n *Node) bool { return n.Kind == "file" || n.Kind == "contract" }
	switch rel {
	case "governs":
		valid = (a.Kind == "knowledge" || a.Kind == "decision") && fileContract(b)
	case "warns":
		valid = a.Kind == "knowledge" && fileContract(b)
	case "supersedes":
		valid = a.Kind == "decision" && b.Kind == "decision" && a.ID != b.ID
	case "blocks":
		valid = a.Kind == "task" && b.Kind == "task"
	case "touches":
		valid = a.Kind == "task" && fileContract(b)
	default:
		valid = fileContract(a) && fileContract(b)
	}
	if !valid {
		return fmt.Errorf("invalid endpoints for %s", rel)
	}
	return nil
}
