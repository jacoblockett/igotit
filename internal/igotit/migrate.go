package igotit

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const canonicalGitignore = "cache.db\ncache.db-wal\ncache.db-shm\n.lock\n.igotit-tmp-*\n.hook-state.json\nbackups/\n"

type migrateOptions struct {
	dryRun             bool
	rollback           string // "" = forward, "latest" = newest backup, else backup filename
	keepFiles          bool
	pruneArchivedFiles bool
}

type migrateReport struct {
	DryRun          bool     `json:"dry_run,omitempty"`
	RolledBack      bool     `json:"rolled_back,omitempty"`
	AlreadyMigrated bool     `json:"already_migrated,omitempty"`
	Backup          string   `json:"backup,omitempty"`
	ScopesLifted    int      `json:"scopes_lifted"`
	WarningsMarked  int      `json:"warnings_marked"`
	ProsePromoted   int      `json:"prose_promoted"`
	FilesArchived   int      `json:"files_archived"`
	FilesPruned     int      `json:"files_pruned"`
	EdgesPruned     int      `json:"edges_pruned"`
	UnscopedActive  int      `json:"unscoped_active"`
	GitignoreSync   bool     `json:"gitignore_updated,omitempty"`
	Nodes           int      `json:"nodes"`
	Edges           int      `json:"edges"`
	Attempts        int      `json:"attempts"`
	CheckIssues     []string `json:"check_issues,omitempty"`
	AgentFiles      []string `json:"agent_files,omitempty"`
}

func (r *migrateReport) formatText() string {
	var b strings.Builder
	if r.RolledBack {
		fmt.Fprintf(&b, "Rolled back to %s (%d nodes, %d edges, %d attempts)\n", r.Backup, r.Nodes, r.Edges, r.Attempts)
		return b.String()
	}
	if r.AlreadyMigrated && len(r.AgentFiles) == 0 {
		b.WriteString("Already migrated.\n")
		return b.String()
	}
	prefix := "Migrated"
	if r.DryRun {
		prefix = "Migration dry run"
	}
	fmt.Fprintf(&b, "%s:\n", prefix)
	fmt.Fprintf(&b, "  scopes lifted:   %d\n", r.ScopesLifted)
	fmt.Fprintf(&b, "  warnings marked: %d\n", r.WarningsMarked)
	fmt.Fprintf(&b, "  prose promoted:  %d\n", r.ProsePromoted)
	fmt.Fprintf(&b, "  files archived:  %d\n", r.FilesArchived)
	if r.FilesPruned > 0 || r.EdgesPruned > 0 {
		fmt.Fprintf(&b, "  files pruned:    %d (%d edges removed)\n", r.FilesPruned, r.EdgesPruned)
	}
	if r.GitignoreSync {
		b.WriteString("  gitignore:       updated\n")
	}
	if r.Backup != "" {
		fmt.Fprintf(&b, "  backup:          %s\n", r.Backup)
	}
	fmt.Fprintf(&b, "  totals:          %d nodes, %d edges, %d attempts\n", r.Nodes, r.Edges, r.Attempts)
	if r.UnscopedActive > 0 {
		fmt.Fprintf(&b, "  unscoped active: %d decisions/knowledge have no file scope (run igotit get decisions --unscoped or igotit get knowledge --unscoped to review)\n", r.UnscopedActive)
	}
	if len(r.CheckIssues) > 0 {
		b.WriteString("  check issues:\n")
		for _, issue := range r.CheckIssues {
			fmt.Fprintf(&b, "    - %s\n", issue)
		}
	}
	if len(r.AgentFiles) > 0 {
		if r.DryRun {
			b.WriteString("  agent files to update:\n")
		} else {
			b.WriteString("  agent files updated:\n")
		}
		for _, p := range r.AgentFiles {
			fmt.Fprintf(&b, "    - %s\n", p)
		}
	}
	return b.String()
}

func addScopeToNode(n *Node, rawScope string) (bool, error) {
	sc, err := normalizeScope(rawScope)
	if err != nil {
		return false, err
	}
	if n.Meta == nil {
		n.Meta = map[string]any{}
	}
	existing := nodeScopes(n)
	if contains(existing, sc) {
		return false, nil
	}
	existing = append(existing, sc)
	sort.Strings(existing)
	arr := make([]any, len(existing))
	for i, s := range existing {
		arr[i] = s
	}
	n.Meta["scopes"] = arr
	return true, nil
}

func backupDir(root string) string {
	return filepath.Join(root, ".igotit", "backups")
}

func writeBackup(root string, data []byte) (string, error) {
	dir := backupDir(root)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	base := "ledger-" + time.Now().UTC().Format("20060102T150405Z")
	name := base + ".jsonl"
	for i := 1; ; i++ {
		p := filepath.Join(dir, name)
		if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
			if err := atomicWrite(p, data, 0644); err != nil {
				return "", err
			}
			return name, nil
		}
		name = fmt.Sprintf("%s-%d.jsonl", base, i)
	}
}

func resolveBackup(root, requested string) (string, string, error) {
	dir := backupDir(root)
	if requested != "" && requested != "latest" {
		if filepath.Base(requested) != requested || strings.ContainsAny(requested, `/\`) {
			return "", "", fmt.Errorf("backup must be a filename inside .igotit/backups/: %q", requested)
		}
		full := filepath.Join(dir, requested)
		if _, err := os.Stat(full); err != nil {
			return "", "", fmt.Errorf("backup not found: %s", requested)
		}
		return requested, full, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", "", fmt.Errorf("no backups found in .igotit/backups/")
	}
	names := []string{}
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "ledger-") && strings.HasSuffix(e.Name(), ".jsonl") {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return "", "", fmt.Errorf("no ledger backups found in .igotit/backups/")
	}
	sort.Strings(names)
	newest := names[len(names)-1]
	return newest, filepath.Join(dir, newest), nil
}

func (s *Store) rollback(requested string) (*migrateReport, error) {
	name, full, err := resolveBackup(s.Root, requested)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return nil, err
	}
	g, err := decodeLedger(data)
	if err != nil {
		return nil, fmt.Errorf("backup %s is invalid: %w", name, err)
	}
	prev := s.Graph
	s.Graph = g
	if err := s.openDB(); err != nil {
		s.Graph = prev
		return nil, err
	}
	if err := s.rebuild(data); err != nil {
		s.Graph = prev
		return nil, err
	}
	if err := atomicWrite(filepath.Join(s.Root, ".igotit", "ledger.jsonl"), data, 0644); err != nil {
		s.Graph = prev
		_ = s.rebuild(s.Ledger)
		return nil, err
	}
	s.Ledger = data
	return &migrateReport{
		RolledBack: true,
		Backup:     name,
		Nodes:      len(g.Nodes),
		Edges:      len(g.Edges),
		Attempts:   len(g.Attempts),
	}, nil
}

func (s *Store) migrate(opts migrateOptions) (*migrateReport, error) {
	if opts.rollback != "" {
		return s.rollback(opts.rollback)
	}
	encoded, err := s.Graph.encode()
	if err != nil {
		return nil, err
	}
	cloned, err := decodeLedger(encoded)
	if err != nil {
		return nil, err
	}
	rep := &migrateReport{DryRun: opts.dryRun}
	ts := now()
	changed := false

	// 1. Lift governs / warns / touches edges targeting f:<path> into meta.scopes.
	for _, e := range cloned.sortedEdges() {
		if !strings.HasPrefix(e.Dst, "f:") {
			continue
		}
		src := cloned.Nodes[e.Src]
		if src == nil {
			continue
		}
		if e.Rel == "governs" || e.Rel == "warns" || e.Rel == "touches" {
			added, err := addScopeToNode(src, e.Dst[2:])
			if err != nil {
				return nil, err
			}
			if added {
				rep.ScopesLifted++
				src.UpdatedAt = ts
				changed = true
			}
			if e.Rel == "warns" && src.Kind == "knowledge" {
				if !nodeWarn(src) {
					src.Meta["warn"] = true
					rep.WarningsMarked++
					src.UpdatedAt = ts
					changed = true
				}
				if !strings.HasSuffix(e.Dst, "/") {
					if h := warnCodeHash(src, e.Dst); h != "" {
						hashes, _ := src.Meta["code_hashes"].(map[string]any)
						if existing, _ := hashes[e.Dst].(string); existing == "" {
							setWarnCodeHash(src, e.Dst, h)
							src.UpdatedAt = ts
							changed = true
						}
					}
				}
			}
		}
	}

	// 2. Lift structural edges linking an f:<path> node and a live c:<contract> node.
	for _, e := range cloned.sortedEdges() {
		if !traversal(e.Rel) {
			continue
		}
		var contract *Node
		var fileID string
		if strings.HasPrefix(e.Src, "f:") && strings.HasPrefix(e.Dst, "c:") {
			fileID, contract = e.Src, cloned.Nodes[e.Dst]
		} else if strings.HasPrefix(e.Dst, "f:") && strings.HasPrefix(e.Src, "c:") {
			fileID, contract = e.Dst, cloned.Nodes[e.Src]
		}
		if contract == nil || !live(contract) {
			continue
		}
		added, err := addScopeToNode(contract, fileID[2:])
		if err != nil {
			return nil, err
		}
		if added {
			rep.ScopesLifted++
			contract.UpdatedAt = ts
			changed = true
		}
	}

	// 2b. Lift f: <-> d:/k: relates edges onto the live decision or knowledge node.
	for _, e := range cloned.sortedEdges() {
		if e.Rel != "relates" {
			continue
		}
		var target *Node
		var fileID string
		if strings.HasPrefix(e.Src, "f:") && (strings.HasPrefix(e.Dst, "d:") || strings.HasPrefix(e.Dst, "k:")) {
			fileID, target = e.Src, cloned.Nodes[e.Dst]
		} else if strings.HasPrefix(e.Dst, "f:") && (strings.HasPrefix(e.Src, "d:") || strings.HasPrefix(e.Src, "k:")) {
			fileID, target = e.Dst, cloned.Nodes[e.Src]
		}
		if target == nil || !live(target) {
			continue
		}
		fileNode := cloned.Nodes[fileID]
		if fileNode == nil || fileNode.Status != "active" {
			continue
		}
		added, err := addScopeToNode(target, fileID[2:])
		if err != nil {
			return nil, err
		}
		if added {
			rep.ScopesLifted++
			target.UpdatedAt = ts
			changed = true
		}
	}

	// 2c. Propagate contract scopes 1-hop to live governing/warning decisions and knowledge.
	for _, e := range cloned.sortedEdges() {
		if e.Rel != "governs" && e.Rel != "warns" {
			continue
		}
		if !strings.HasPrefix(e.Dst, "c:") || (!strings.HasPrefix(e.Src, "d:") && !strings.HasPrefix(e.Src, "k:")) {
			continue
		}
		src := cloned.Nodes[e.Src]
		contract := cloned.Nodes[e.Dst]
		if src == nil || contract == nil || !live(src) || !live(contract) {
			continue
		}
		for _, sc := range nodeScopes(contract) {
			added, err := addScopeToNode(src, sc)
			if err != nil {
				return nil, err
			}
			if added {
				rep.ScopesLifted++
				src.UpdatedAt = ts
				changed = true
			}
		}
	}

	// 3. Preserve prose notes on active f: nodes as scoped knowledge nodes.
	for _, n := range cloned.sortedNodes() {
		if n.Kind != "file" || n.Status != "active" || strings.TrimSpace(n.Body) == "" {
			continue
		}
		kid := "k:migrated-" + hash([]byte(n.ID))[:8]
		if cloned.Nodes[kid] != nil {
			continue
		}
		tagsCopy := append([]string{}, n.Tags...)
		kn := &Node{
			ID:        kid,
			Kind:      "knowledge",
			Title:     n.Title,
			Body:      n.Body,
			Status:    "active",
			Priority:  n.Priority,
			Pinned:    n.Pinned,
			Meta:      map[string]any{},
			Tags:      tagsCopy,
			CreatedAt: n.CreatedAt,
			UpdatedAt: ts,
		}
		if _, err := addScopeToNode(kn, n.ID[2:]); err != nil {
			return nil, err
		}
		if err := validateNode(kn); err != nil {
			return nil, err
		}
		cloned.Nodes[kid] = kn
		rep.ProsePromoted++
		changed = true
	}

	// 4. Archive active f: nodes unless --keep-files is passed.
	if !opts.keepFiles {
		for _, n := range cloned.sortedNodes() {
			if n.Kind == "file" && n.Status == "active" {
				n.Status = "archived"
				n.UpdatedAt = ts
				rep.FilesArchived++
				changed = true
			}
		}
	}

	// 5. Opt-in destructive contraction: remove archived f: nodes and their edges.
	if opts.pruneArchivedFiles {
		toPrune := map[string]bool{}
		for _, n := range cloned.sortedNodes() {
			if n.Kind == "file" && n.Status == "archived" {
				toPrune[n.ID] = true
			}
		}
		if len(toPrune) > 0 {
			for key, e := range cloned.Edges {
				if toPrune[e.Src] || toPrune[e.Dst] {
					// Verify any lifted relationship was preserved before deletion.
					if (e.Rel == "governs" || e.Rel == "warns" || e.Rel == "touches") && toPrune[e.Dst] {
						if src := cloned.Nodes[e.Src]; src != nil {
							if sc, err := normalizeScope(e.Dst[2:]); err == nil && !contains(nodeScopes(src), sc) {
								return nil, fmt.Errorf("refusing to prune %s: edge %s -%s-> %s scope not lifted", e.Dst, e.Src, e.Rel, e.Dst)
							}
						}
					}
					if e.Rel == "relates" {
						var dk *Node
						var fileID string
						if toPrune[e.Src] && (strings.HasPrefix(e.Dst, "d:") || strings.HasPrefix(e.Dst, "k:")) {
							fileID, dk = e.Src, cloned.Nodes[e.Dst]
						} else if toPrune[e.Dst] && (strings.HasPrefix(e.Src, "d:") || strings.HasPrefix(e.Src, "k:")) {
							fileID, dk = e.Dst, cloned.Nodes[e.Src]
						}
						if dk != nil && live(dk) && strings.HasPrefix(fileID, "f:") {
							if sc, err := normalizeScope(fileID[2:]); err == nil && !contains(nodeScopes(dk), sc) {
								// Only fail if the file node was active before pruning (archived f: nodes were not lifted by step 2b).
								if fNode := s.Graph.Nodes[fileID]; fNode != nil && fNode.Status == "active" {
									return nil, fmt.Errorf("refusing to prune %s: relates scope on %s not lifted", fileID, dk.ID)
								}
							}
						}
					}
					delete(cloned.Edges, key)
					rep.EdgesPruned++
				}
			}
			for id := range toPrune {
				delete(cloned.Nodes, id)
				rep.FilesPruned++
			}
			changed = true
		}
	}

	// Check whether .igotit/.gitignore needs updating.
	gitignorePath := filepath.Join(s.Root, ".igotit", ".gitignore")
	curIgnore, err := os.ReadFile(gitignorePath)
	gitignoreNeedsUpdate := err != nil || !bytes.Equal(curIgnore, []byte(canonicalGitignore))
	rep.GitignoreSync = gitignoreNeedsUpdate

	for _, n := range cloned.Nodes {
		if live(n) && (n.Kind == "decision" || n.Kind == "knowledge") && len(nodeScopes(n)) == 0 {
			rep.UnscopedActive++
		}
	}
	rep.Nodes = len(cloned.Nodes)
	rep.Edges = len(cloned.Edges)
	rep.Attempts = len(cloned.Attempts)

	if !changed && !gitignoreNeedsUpdate {
		rep.AlreadyMigrated = true
		return rep, nil
	}

	if opts.dryRun {
		return rep, nil
	}

	if changed {
		backupName, err := writeBackup(s.Root, s.Ledger)
		if err != nil {
			return nil, err
		}
		rep.Backup = backupName
		s.Graph = cloned
		if err := s.commit(); err != nil {
			return nil, err
		}
	}
	if gitignoreNeedsUpdate {
		if err := atomicWrite(gitignorePath, []byte(canonicalGitignore), 0644); err != nil {
			return nil, err
		}
	}

	issues, err := s.check(false, false)
	if err != nil {
		return nil, err
	}
	for _, item := range issues {
		rep.CheckIssues = append(rep.CheckIssues, item.Text)
	}
	return rep, nil
}
