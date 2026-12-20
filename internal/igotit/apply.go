package igotit

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
)

type Operation struct {
	Op         string         `json:"op"`
	ID         string         `json:"id"`
	Title      *string        `json:"title"`
	Body       *string        `json:"body"`
	Status     *string        `json:"status"`
	Priority   *int           `json:"priority"`
	Pinned     *bool          `json:"pinned"`
	Meta       map[string]any `json:"meta"`
	Tags       *[]string      `json:"tags"`
	AddTags    []string       `json:"add_tags"`
	RemoveTags []string       `json:"remove_tags"`
	Replaces   string         `json:"replaces"`
	Reason     string         `json:"reason"`
	Task       string         `json:"task"`
	Tried      string         `json:"tried"`
	Outcome    string         `json:"outcome"`
	File       string         `json:"file"`
	Src        string         `json:"src"`
	Dst        string         `json:"dst"`
	Rel        string         `json:"rel"`
	IDs        []string       `json:"ids"`
}

type batchError struct {
	Line int
	Err  error
}

func (e *batchError) Error() string { return fmt.Sprintf("line %d: %v", e.Line, e.Err) }
func (e *batchError) Unwrap() error { return e.Err }

var operationFields = map[string]string{
	"upsert":    "op id title body status priority pinned meta tags add_tags remove_tags",
	"supersede": "op id replaces reason title body pinned meta tags",
	"attempt":   "op task tried outcome file",
	"edge":      "op src dst rel", "unedge": "op src dst rel",
	"verify": "op ids", "archive": "op ids", "delete": "op ids",
}

func resolveRef(id string, refs map[string]string) (string, error) {
	if strings.HasPrefix(id, "t:auto:") {
		resolved, ok := refs[id]
		if !ok {
			return "", fmt.Errorf("unknown batch reference %q", id)
		}
		return resolved, nil
	}
	return id, nil
}

func (s *Store) apply(b []byte) ([]string, error) {
	if len(b) > maxBatchBytes {
		return nil, &batchError{1, fmt.Errorf("batch exceeds %d bytes", maxBatchBytes)}
	}
	generated := []string{}
	refs := map[string]string{}
	opCount := 0
	for line, text := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(text) == "" {
			continue
		}
		opCount++
		if opCount > maxBatchOps {
			return nil, &batchError{line + 1, fmt.Errorf("batch exceeds limit of %d operations", maxBatchOps)}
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
		if op.Op == "upsert" && (op.ID == "t:auto" || strings.HasPrefix(op.ID, "t:auto:")) {
			ref := op.ID
			if ref != "t:auto" {
				slug := strings.TrimPrefix(ref, "t:auto:")
				if slug == "" || strings.ContainsAny(slug, " /\\:\x00\r\n\t") {
					return nil, &batchError{line + 1, fmt.Errorf("invalid auto reference %q", ref)}
				}
				if _, exists := refs[ref]; exists {
					return nil, &batchError{line + 1, fmt.Errorf("duplicate batch reference %q", ref)}
				}
			}
			var err error
			op.ID, err = autoID(s.Graph)
			if err != nil {
				return nil, err
			}
			if ref != "t:auto" {
				refs[ref] = op.ID
			}
			generated = append(generated, op.ID)
		} else if op.ID != "" {
			var err error
			if op.ID, err = resolveRef(op.ID, refs); err != nil {
				return nil, &batchError{line + 1, err}
			}
		}
		var err error
		if op.Src, err = resolveRef(op.Src, refs); err != nil {
			return nil, &batchError{line + 1, err}
		}
		if op.Dst, err = resolveRef(op.Dst, refs); err != nil {
			return nil, &batchError{line + 1, err}
		}
		if op.Task, err = resolveRef(op.Task, refs); err != nil {
			return nil, &batchError{line + 1, err}
		}
		for i, id := range op.IDs {
			if op.IDs[i], err = resolveRef(id, refs); err != nil {
				return nil, &batchError{line + 1, err}
			}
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
	h, m, err := diskStampWithBase(s.Root, s.resolvedRoot, n.ID[2:])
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
	if op.Tags != nil && (len(op.AddTags) > 0 || len(op.RemoveTags) > 0) {
		return nil, fmt.Errorf("cannot combine tags with add_tags or remove_tags")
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
	if len(op.AddTags) > 0 {
		for _, tag := range op.AddTags {
			if strings.TrimSpace(tag) == "" {
				return nil, fmt.Errorf("add_tags must contain nonempty strings")
			}
			if !contains(n.Tags, tag) {
				n.Tags = append(n.Tags, tag)
			}
		}
		sort.Strings(n.Tags)
	}
	if len(op.RemoveTags) > 0 {
		for _, tag := range op.RemoveTags {
			if strings.TrimSpace(tag) == "" {
				return nil, fmt.Errorf("remove_tags must contain nonempty strings")
			}
		}
		kept := []string{}
		for _, existing := range n.Tags {
			if !contains(op.RemoveTags, existing) {
				kept = append(kept, existing)
			}
		}
		n.Tags = kept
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
	if rawScopes, ok := n.Meta["scopes"].([]any); ok {
		seenScope := map[string]bool{}
		clean := make([]string, 0, len(rawScopes))
		for _, item := range rawScopes {
			s, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("meta.scopes must contain strings")
			}
			sc, err := normalizeScope(s)
			if err != nil {
				return nil, err
			}
			if !seenScope[sc] {
				seenScope[sc] = true
				clean = append(clean, sc)
			}
		}
		sort.Strings(clean)
		arr := make([]any, len(clean))
		for i, sc := range clean {
			arr[i] = sc
		}
		n.Meta["scopes"] = arr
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
	if n.Kind == "knowledge" && nodeWarn(n) {
		for _, sc := range nodeScopes(n) {
			if !isConcreteFileScope(sc) {
				continue
			}
			h, _, err := diskStampWithBase(s.Root, s.resolvedRoot, sc)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
			if h != "" {
				setWarnCodeHash(n, "f:"+sc, h)
			}
		}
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
		if len(op.Reason) > maxReasonBytes {
			return fmt.Errorf("reason exceeds %d bytes", maxReasonBytes)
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
		if len(op.Tried) > maxAttemptTriedBytes {
			return fmt.Errorf("attempt tried exceeds %d bytes", maxAttemptTriedBytes)
		}
		if len(op.Outcome) > maxAttemptOutBytes {
			return fmt.Errorf("attempt outcome exceeds %d bytes", maxAttemptOutBytes)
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
			h, _, err := diskStampWithBase(s.Root, s.resolvedRoot, p)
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
			if op.Rel == "warns" {
				removeWarnCodeHash(g.Nodes[src], dst)
			}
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
			h, _, err := diskStampWithBase(s.Root, s.resolvedRoot, b.ID[2:])
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if h != "" {
				setWarnCodeHash(a, b.ID, h)
				a.UpdatedAt = now()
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
						if e.Dst == id && e.Rel == "warns" {
							removeWarnCodeHash(g.Nodes[e.Src], id)
						}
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
					p, err := diskPathWithBase(s.Root, s.resolvedRoot, n.ID[2:])
					if err != nil {
						return err
					}
					if strings.HasSuffix(n.ID, "/") {
						info, err := os.Stat(p)
						if err != nil {
							return err
						}
						if !info.IsDir() {
							return fmt.Errorf("expected directory: %s", n.ID[2:])
						}
					}
				}
				if err := s.stamp(n); err != nil {
					return err
				}
				if n.Kind == "knowledge" {
					for _, e := range g.sortedEdges() {
						if e.Src == id && e.Rel == "warns" && strings.HasPrefix(e.Dst, "f:") && !strings.HasSuffix(e.Dst, "/") {
							h, _, err := diskStampWithBase(s.Root, s.resolvedRoot, e.Dst[2:])
							if err != nil {
								return err
							}
							setWarnCodeHash(n, e.Dst, h)
						}
					}
					if nodeWarn(n) {
						for _, sc := range nodeScopes(n) {
							if !isConcreteFileScope(sc) {
								continue
							}
							h, _, err := diskStampWithBase(s.Root, s.resolvedRoot, sc)
							if err != nil {
								return err
							}
							setWarnCodeHash(n, "f:"+sc, h)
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
func setWarnCodeHash(n *Node, dst, h string) {
	if n.Meta == nil {
		n.Meta = map[string]any{}
	}
	n.Meta["code_hash"] = h
	hashes, ok := n.Meta["code_hashes"].(map[string]any)
	if !ok {
		hashes = map[string]any{}
		n.Meta["code_hashes"] = hashes
	}
	hashes[dst] = h
}
func warnCodeHash(n *Node, dst string) string {
	if hashes, ok := n.Meta["code_hashes"].(map[string]any); ok {
		if h, ok := hashes[dst].(string); ok && h != "" {
			return h
		}
	}
	return metaString(n, "code_hash")
}
func removeWarnCodeHash(n *Node, dst string) {
	if n == nil || n.Meta == nil {
		return
	}
	if hashes, ok := n.Meta["code_hashes"].(map[string]any); ok {
		delete(hashes, dst)
		if len(hashes) == 0 {
			delete(n.Meta, "code_hashes")
		}
	}
}
func validateRelation(a, b *Node, rel string) error {
	valid := false
	fileContract := func(n *Node) bool { return n.Kind == "file" || n.Kind == "contract" }
	switch rel {
	case "governs":
		valid = (a.Kind == "knowledge" || a.Kind == "decision") && (fileContract(b) || b.Kind == "task")
	case "warns":
		valid = a.Kind == "knowledge" && fileContract(b)
	case "supersedes":
		valid = a.Kind == "decision" && b.Kind == "decision" && a.ID != b.ID
	case "blocks":
		valid = a.Kind == "task" && b.Kind == "task"
	case "touches":
		valid = a.Kind == "task" && fileContract(b)
	case "relates":
		valid = a.ID != b.ID
	default:
		valid = fileContract(a) && fileContract(b)
	}
	if !valid {
		return fmt.Errorf("invalid endpoints for %s", rel)
	}
	return nil
}
