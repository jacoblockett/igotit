package igi

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"unicode"
)

type Item struct {
	Category string  `json:"category"`
	ID       string  `json:"id,omitempty"`
	Text     string  `json:"text"`
	Detail   *Detail `json:"detail,omitempty"`
}
type Detail struct {
	Node     *Node      `json:"node"`
	Edges    []*Edge    `json:"edges"`
	Attempts []*Attempt `json:"attempts"`
}
type Omission struct {
	Category string `json:"category"`
	Count    int    `json:"count"`
}
type Report struct {
	Items   []Item     `json:"items"`
	Omitted []Omission `json:"omitted"`
}

func encodeReport(items []Item, omitted []Omission, asJSON bool) []byte {
	if asJSON {
		b, _ := json.Marshal(Report{items, omitted})
		return append(b, '\n')
	}
	var b strings.Builder
	for _, i := range items {
		b.WriteString(i.Text)
		b.WriteByte('\n')
	}
	if len(omitted) > 0 {
		parts := []string{}
		for _, o := range omitted {
			parts = append(parts, fmt.Sprintf("%d %s", o.Count, o.Category))
		}
		fmt.Fprintf(&b, "[omitted: %s — raise --budget or use igi find]\n", strings.Join(parts, ", "))
	}
	return []byte(b.String())
}

// Render evicts from the lowest priority end. Each item is indivisible; the
// budget includes JSON framing or the exact omission footer, in UTF-8 bytes.
func render(items []Item, budget int, asJSON bool) ([]byte, error) {
	limit := budget * 4
	counts := map[string]int{}
	keep := make([]Item, 0, len(items))
	costs := []int{}
	contentBytes := 0
	for _, i := range items {
		if len(encodeReport([]Item{i}, []Omission{}, asJSON)) > limit {
			counts[i.Category]++
		} else {
			keep = append(keep, i)
			cost := len(i.Text) + 1
			if asJSON {
				b, _ := json.Marshal(i)
				cost = len(b)
			}
			costs = append(costs, cost)
			contentBytes += cost
		}
	}
	for {
		omitted := []Omission{}
		for cat, n := range counts {
			omitted = append(omitted, Omission{cat, n})
		}
		sort.Slice(omitted, func(i, j int) bool { return omitted[i].Category < omitted[j].Category })
		size := contentBytes + len(encodeReport([]Item{}, omitted, asJSON))
		if asJSON && len(keep) > 0 {
			size += len(keep) - 1
		}
		if size <= limit {
			return encodeReport(keep, omitted, asJSON), nil
		}
		if len(keep) == 0 {
			return nil, fmt.Errorf("budget too small for omission footer; raise --budget")
		}
		if keep[len(keep)-1].Category == "pinned" {
			return nil, fmt.Errorf("pinned content and omission footer exceed budget; raise --budget")
		}
		counts[keep[len(keep)-1].Category]++
		contentBytes -= costs[len(keep)-1]
		keep = keep[:len(keep)-1]
	}
}

func summary(n *Node) string { return fmt.Sprintf("%s [%s]: %s", n.ID, n.Status, n.Title) }
func live(n *Node) bool {
	return n.Status != "archived" && n.Status != "superseded" && n.Status != "done" && n.Status != "wontfix"
}
func (g *Graph) tombstones(n *Node) string {
	var b strings.Builder
	for _, e := range g.sortedEdges() {
		if e.Src == n.ID && e.Rel == "supersedes" {
			fmt.Fprintf(&b, "\n  supersedes %s: %s", e.Dst, metaString(n, "reason"))
		}
	}
	return b.String()
}
func nodeText(g *Graph, n *Node) string {
	s := summary(n)
	if n.Body != "" {
		s += "\n" + n.Body
	}
	if n.Kind == "knowledge" {
		if metaString(n, "is") != "" || metaString(n, "not") != "" {
			s = "[CLARIFY] " + s
			if v := metaString(n, "is"); v != "" {
				s += "\n  IS: " + v
			}
			if v := metaString(n, "not"); v != "" {
				s += "\n  NOT: " + v
			}
		}
		for _, e := range g.Edges {
			if e.Src == n.ID && e.Rel == "warns" {
				s = "[WARNING] " + s
				break
			}
		}
	}
	return s + g.tombstones(n)
}

func (s *Store) fileBadge(n *Node) (string, error) {
	if n.Kind != "file" {
		return "", nil
	}
	if strings.HasSuffix(n.ID, "/") {
		p, err := diskPath(s.Root, n.ID[2:])
		if errors.Is(err, os.ErrNotExist) {
			return "[MISSING]", nil
		}
		if err != nil {
			return "", err
		}
		info, err := os.Stat(p)
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			return "[STALE]", nil
		}
		return "", nil
	}
	h, _, err := diskStamp(s.Root, n.ID[2:])
	if errors.Is(err, os.ErrNotExist) {
		return "[MISSING]", nil
	}
	if err != nil {
		return "", err
	}
	if h != metaString(n, "sha256") {
		return "[STALE]", nil
	}
	return "", nil
}
func (s *Store) priorCode(file, codeHash string) (string, error) {
	if file == "" || codeHash == "" {
		return "", nil
	}
	h, _, err := diskStamp(s.Root, file)
	if errors.Is(err, os.ErrNotExist) {
		return "[PRIOR_CODE]", nil
	}
	if err != nil {
		return "", err
	}
	if h != codeHash {
		return "[PRIOR_CODE]", nil
	}
	return "", nil
}
func (s *Store) attemptsText(id string) (string, error) {
	var b strings.Builder
	for _, a := range s.Graph.sortedAttempts() {
		if a.Task == id {
			badge, err := s.priorCode(a.File, a.CodeHash)
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&b, "\n  RULED OUT %s: %s => %s", badge, a.Tried, a.Outcome)
			if a.File != "" {
				fmt.Fprintf(&b, " (%s)", a.File)
			}
		}
	}
	return b.String(), nil
}
func (g *Graph) ready(n *Node) bool {
	if n.Kind != "task" || n.Status != "open" {
		return false
	}
	for _, e := range g.Edges {
		if e.Rel == "blocks" && e.Dst == n.ID {
			blocker := g.Nodes[e.Src]
			if blocker == nil || (blocker.Status != "done" && blocker.Status != "wontfix") {
				return false
			}
		}
	}
	return true
}
func (s *Store) brief() ([]Item, error) {
	g := s.Graph
	items := []Item{}
	seen := map[string]bool{}
	for _, n := range g.sortedNodes() {
		if n.Pinned && live(n) {
			text := nodeText(g, n)
			if n.Kind == "task" {
				a, err := s.attemptsText(n.ID)
				if err != nil {
					return nil, err
				}
				text += a
			}
			items = append(items, Item{Category: "pinned", ID: n.ID, Text: text})
			seen[n.ID] = true
		}
	}
	tasks := []*Node{}
	for _, n := range g.sortedNodes() {
		if n.Kind == "task" {
			tasks = append(tasks, n)
		}
	}
	sort.Slice(tasks, func(i, j int) bool {
		if tasks[i].Priority != tasks[j].Priority {
			return tasks[i].Priority < tasks[j].Priority
		}
		return tasks[i].ID < tasks[j].ID
	})
	for _, n := range tasks {
		if n.Status == "in_progress" && !seen[n.ID] {
			a, err := s.attemptsText(n.ID)
			if err != nil {
				return nil, err
			}
			items = append(items, Item{Category: "in_progress", ID: n.ID, Text: nodeText(g, n) + a})
		}
	}
	for _, n := range tasks {
		if g.ready(n) && !seen[n.ID] {
			items = append(items, Item{Category: "ready", ID: n.ID, Text: summary(n)})
		}
	}
	// Unpinned reversals remain visible without displacing either task tier.
	for _, n := range g.sortedNodes() {
		if n.Kind == "decision" && n.Status == "active" && !seen[n.ID] && g.tombstones(n) != "" {
			items = append(items, Item{Category: "decisions", ID: n.ID, Text: nodeText(g, n)})
		}
	}
	for _, n := range g.sortedNodes() {
		if n.Kind == "file" && n.Status == "active" {
			badge, err := s.fileBadge(n)
			if err != nil {
				return nil, err
			}
			if badge != "" {
				items = append(items, Item{Category: "alerts", ID: n.ID, Text: badge + " " + summary(n)})
			}
		}
	}
	return items, nil
}

func inherits(dst, target string) bool {
	return dst == target || strings.HasPrefix(dst, "f:") && strings.HasSuffix(dst, "/") && strings.HasPrefix(target, dst)
}
func traversal(rel string) bool {
	return contains(strings.Fields("calls handles reads writes uses relates"), rel)
}
func (s *Store) context(target string, depth int) ([]Item, error) {
	g := s.Graph
	sections := [5][]Item{}
	seen := map[string]bool{}
	for _, e := range g.sortedEdges() {
		if (e.Rel != "governs" && e.Rel != "warns" && e.Rel != "touches") || !inherits(e.Dst, target) || (e.Rel == "touches" && e.Dst != target) {
			continue
		}
		n := g.Nodes[e.Src]
		if n == nil || !live(n) {
			continue
		}
		category, index, text := "governing", 2, nodeText(g, n)
		if e.Rel == "touches" {
			category, index = "tasks", 3
		}
		if e.Rel == "governs" && n.Kind == "knowledge" && (metaString(n, "is") != "" || metaString(n, "not") != "") {
			category, index = "clarifications", 0
		}
		if e.Rel == "warns" {
			category, index = "warnings", 1
			file := e.Dst
			if strings.HasSuffix(file, "/") {
				file = target
			}
			badge := ""
			if strings.HasPrefix(file, "f:") && !strings.HasSuffix(file, "/") {
				var err error
				badge, err = s.priorCode(file[2:], metaString(n, "code_hash"))
				if err != nil {
					return nil, err
				}
			}
			if badge != "" {
				text = strings.Replace(text, "[WARNING]", "[WARNING] "+badge, 1)
			}
		}
		key := category + "\x00" + n.ID
		if seen[key] {
			continue
		}
		seen[key] = true
		sections[index] = append(sections[index], Item{Category: category, ID: n.ID, Text: text})
	}
	if n := g.Nodes[target]; n != nil && n.Kind == "task" {
		a, err := s.attemptsText(target)
		if err != nil {
			return nil, err
		}
		if a != "" {
			sections[3] = append(sections[3], Item{Category: "attempts", ID: target, Text: strings.TrimSpace(a)})
		}
	}
	visited := map[string]bool{target: true}
	frontier := []string{target}
	for hop := 0; hop <= depth && len(frontier) > 0; hop++ {
		next := map[string]bool{}
		for _, id := range frontier {
			if n := g.Nodes[id]; n != nil {
				badge, err := s.fileBadge(n)
				if err != nil {
					return nil, err
				}
				text := nodeText(g, n)
				if badge != "" {
					text = badge + " " + text
				}
				sections[4] = append(sections[4], Item{Category: "context", ID: id, Text: text})
			} else if hop == 0 {
				sections[4] = append(sections[4], Item{Category: "context", ID: id, Text: id + " [UNMAPPED]"})
			}
			for _, e := range g.sortedEdges() {
				if !traversal(e.Rel) {
					continue
				}
				other := ""
				if e.Src == id {
					other = e.Dst
				} else if e.Dst == id {
					other = e.Src
				}
				if other != "" && !visited[other] {
					next[other] = true
				}
			}
		}
		frontier = []string{}
		for id := range next {
			visited[id] = true
			frontier = append(frontier, id)
		}
		sort.Strings(frontier)
	}
	items := []Item{}
	for _, section := range sections {
		items = append(items, section...)
	}
	return items, nil
}

func (s *Store) show(ids []string) ([]Item, error) {
	items := []Item{}
	for _, id := range ids {
		n := s.Graph.Nodes[id]
		if n == nil {
			return nil, fmt.Errorf("node not found: %s", id)
		}
		detail := &Detail{Node: n, Edges: []*Edge{}, Attempts: []*Attempt{}}
		for _, e := range s.Graph.sortedEdges() {
			if e.Src == id || e.Dst == id {
				detail.Edges = append(detail.Edges, e)
			}
		}
		for _, a := range s.Graph.sortedAttempts() {
			if a.Task == id {
				detail.Attempts = append(detail.Attempts, a)
			}
		}
		meta, _ := json.Marshal(n.Meta)
		text := nodeText(s.Graph, n) + "\n  meta: " + string(meta) + "\n  tags: " + strings.Join(n.Tags, ", ")
		for _, e := range detail.Edges {
			text += fmt.Sprintf("\n  %s -%s-> %s", e.Src, e.Rel, e.Dst)
		}
		a, err := s.attemptsText(id)
		if err != nil {
			return nil, err
		}
		text += a
		items = append(items, Item{Category: "nodes", ID: id, Text: text, Detail: detail})
	}
	return items, nil
}

// FTS operators, punctuation and unmatched quotes are data, never syntax.
func ftsQuery(query string) string {
	words := strings.FieldsFunc(query, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '_' })
	quoted := []string{}
	for _, word := range words {
		quoted = append(quoted, `"`+strings.ReplaceAll(word, `"`, `""`)+`"`)
	}
	return strings.Join(quoted, " AND ")
}
func (s *Store) find(query, kind, tag string) ([]Item, error) {
	q := ftsQuery(query)
	items := []Item{}
	if q == "" && tag == "" {
		return items, nil
	}
	sqlText := "SELECT n.id FROM nodes n WHERE 1=1"
	args := []any{}
	if q != "" {
		sqlText += " AND n.id IN (SELECT node_id FROM search_fts WHERE search_fts MATCH ?)"
		args = append(args, q)
	}
	if kind != "" {
		sqlText += " AND n.kind=?"
		args = append(args, kind)
	}
	if tag != "" {
		sqlText += " AND EXISTS(SELECT 1 FROM tags t WHERE t.node_id=n.id AND t.tag=?)"
		args = append(args, tag)
	}
	sqlText += " ORDER BY n.id"
	rows, err := s.DB.Query(sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		if n := s.Graph.Nodes[id]; n != nil {
			items = append(items, Item{Category: "matches", ID: id, Text: summary(n)})
		}
	}
	return items, rows.Err()
}

func (s *Store) check(withGit bool) ([]Item, error) {
	g := s.Graph
	items := []Item{}
	add := func(id, text string) { items = append(items, Item{Category: "issues", ID: id, Text: text}) }
	for _, n := range g.sortedNodes() {
		if n.Kind == "file" && n.Status == "active" {
			badge, err := s.fileBadge(n)
			if err != nil {
				return nil, err
			}
			if badge != "" {
				add(n.ID, badge+" "+n.ID)
			}
		}
	}
	for _, e := range g.sortedEdges() {
		if g.Nodes[e.Src] == nil || g.Nodes[e.Dst] == nil {
			add(e.Src, fmt.Sprintf("[ORPHAN] %s -%s-> %s", e.Src, e.Rel, e.Dst))
			continue
		}
		if e.Rel == "warns" && live(g.Nodes[e.Src]) && strings.HasPrefix(e.Dst, "f:") && !strings.HasSuffix(e.Dst, "/") {
			badge, err := s.priorCode(e.Dst[2:], metaString(g.Nodes[e.Src], "code_hash"))
			if err != nil {
				return nil, err
			}
			if badge != "" {
				add(e.Src, badge+" [STALE] warning "+e.Src+" on "+e.Dst)
			}
		}
	}
	for _, a := range g.sortedAttempts() {
		badge, err := s.priorCode(a.File, a.CodeHash)
		if err != nil {
			return nil, err
		}
		if badge != "" {
			add(a.Task, badge+" [STALE] RULED OUT "+a.Task+": "+a.File)
		}
	}
	for _, cycle := range g.cycles() {
		add("", "[CYCLE] "+strings.Join(cycle, " <-> "))
	}
	if withGit {
		cmd := exec.Command("git", "-C", s.Root, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--", ".")
		b, err := cmd.Output()
		if err == nil {
			prefixBytes, prefixErr := exec.Command("git", "-C", s.Root, "rev-parse", "--show-prefix").Output()
			if prefixErr != nil {
				return nil, fmt.Errorf("resolve git project prefix: %w", prefixErr)
			}
			prefix := strings.TrimSuffix(strings.TrimSuffix(string(prefixBytes), "\n"), "\r")
			entries := strings.Split(string(b), "\x00")
			paths := map[string]bool{}
			for i := 0; i < len(entries); i++ {
				entry := entries[i]
				if len(entry) < 4 {
					continue
				}
				p := strings.ReplaceAll(entry[3:], `\`, "/")
				paths[p] = true
				if strings.ContainsAny(entry[:2], "RC") && i+1 < len(entries) {
					i++
					paths[strings.ReplaceAll(entries[i], `\`, "/")] = true
				}
			}
			ordered := []string{}
			for p := range paths {
				ordered = append(ordered, p)
			}
			sort.Strings(ordered)
			for _, p := range ordered {
				if !strings.HasPrefix(p, prefix) {
					continue
				}
				p = strings.TrimPrefix(p, prefix)
				if strings.HasPrefix(p, ".igi/") {
					continue
				}
				if g.Nodes["f:"+p] == nil {
					add("f:"+p, "[UNMAPPED] "+p)
				}
			}
		}
	}
	return items, nil
}

// Strongly connected components report every task in a dependency cycle once.
func (g *Graph) cycles() [][]string {
	adj := map[string][]string{}
	for _, e := range g.sortedEdges() {
		if e.Rel == "blocks" && g.Nodes[e.Src] != nil && g.Nodes[e.Dst] != nil {
			adj[e.Src] = append(adj[e.Src], e.Dst)
		}
	}
	index := 0
	indexes, low := map[string]int{}, map[string]int{}
	on := map[string]bool{}
	stack := []string{}
	result := [][]string{}
	var visit func(string)
	visit = func(v string) {
		index++
		indexes[v], low[v] = index, index
		stack = append(stack, v)
		on[v] = true
		for _, w := range adj[v] {
			if indexes[w] == 0 {
				visit(w)
				if low[w] < low[v] {
					low[v] = low[w]
				}
			} else if on[w] && indexes[w] < low[v] {
				low[v] = indexes[w]
			}
		}
		if low[v] == indexes[v] {
			component := []string{}
			for {
				w := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				on[w] = false
				component = append(component, w)
				if w == v {
					break
				}
			}
			if len(component) > 1 || contains(adj[v], v) {
				sort.Strings(component)
				result = append(result, component)
			}
		}
	}
	for _, n := range g.sortedNodes() {
		if n.Kind == "task" && indexes[n.ID] == 0 {
			visit(n.ID)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i][0] < result[j][0] })
	return result
}
