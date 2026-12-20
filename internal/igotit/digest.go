package igotit

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"path"
	"sort"
	"strings"
)

type digestReport struct {
	ChangedFiles  []string `json:"changed_files"`
	Affected      []string `json:"affected"`
	Stale         []string `json:"stale"`
	ActiveTasks   []string `json:"active_tasks"`
	UncoveredDirs []string `json:"uncovered_dirs"`
	Suggestions   []string `json:"suggestions"`
}

func collectGitChangedFiles(root, since string) ([]string, error) {
	prefixBytes, err := exec.Command("git", "-C", root, "rev-parse", "--show-prefix").Output()
	if err != nil {
		return nil, fmt.Errorf("resolve git project prefix: %w", err)
	}
	prefix := strings.TrimSuffix(strings.TrimSuffix(string(prefixBytes), "\n"), "\r")

	paths := map[string]bool{}
	addPath := func(raw string) {
		p := strings.ReplaceAll(raw, `\`, "/")
		if !strings.HasPrefix(p, prefix) {
			return
		}
		p = strings.TrimPrefix(p, prefix)
		if p == "" || strings.HasPrefix(p, ".igotit/") {
			return
		}
		if norm, err := normalizePath(p); err == nil {
			paths[norm] = true
		}
	}

	if b, err := exec.Command("git", "-C", root, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--", ".").Output(); err == nil {
		entries := strings.Split(string(b), "\x00")
		for i := 0; i < len(entries); i++ {
			entry := entries[i]
			if len(entry) < 4 {
				continue
			}
			xy := entry[:2]
			if strings.ContainsAny(xy, "RC") && i+1 < len(entries) {
				i++
			}
			if xy[0] == 'D' || xy[1] == 'D' {
				continue
			}
			addPath(entry[3:])
		}
	}

	diffRef := since
	if diffRef == "" && len(paths) == 0 {
		if err := exec.Command("git", "-C", root, "rev-parse", "--verify", "HEAD~1").Run(); err == nil {
			diffRef = "HEAD~1"
		}
	}
	if diffRef != "" {
		b, err := exec.Command("git", "-C", root, "diff", "--name-only", "-z", diffRef+"...HEAD", "--", ".").Output()
		if err != nil {
			return nil, fmt.Errorf("git diff %s...HEAD: %w", diffRef, err)
		}
		for _, entry := range strings.Split(string(b), "\x00") {
			if entry != "" {
				addPath(entry)
			}
		}
	}

	out := make([]string, 0, len(paths))
	for p := range paths {
		out = append(out, p)
	}
	sort.Strings(out)
	return out, nil
}

func (s *Store) digest(since string) (*digestReport, error) {
	changed, err := collectGitChangedFiles(s.Root, since)
	if err != nil {
		return nil, err
	}
	g := s.Graph
	idx := g.index()
	rep := &digestReport{
		ChangedFiles:  changed,
		Affected:      []string{},
		Stale:         []string{},
		ActiveTasks:   []string{},
		UncoveredDirs: []string{},
		Suggestions:   []string{},
	}
	changedSet := map[string]bool{}
	dirs := map[string][]string{}
	for _, p := range changed {
		changedSet[p] = true
		d := path.Dir(p)
		if d == "." {
			d = "./"
		} else {
			d += "/"
		}
		dirs[d] = append(dirs[d], p)
	}

	seenAffected := map[string]bool{}
	seenStale := map[string]bool{}
	seenTasks := map[string]bool{}

	for _, relPath := range changed {
		target := "f:" + relPath
		for _, e := range idx.edges {
			if (e.Rel != "governs" && e.Rel != "warns" && e.Rel != "touches") || !inherits(e.Dst, target) || (e.Rel == "touches" && e.Dst != target) {
				continue
			}
			n := g.Nodes[e.Src]
			if n == nil || !live(n) {
				continue
			}
			if e.Rel == "touches" && n.Kind == "task" && n.Status == "in_progress" && !seenTasks[n.ID] {
				seenTasks[n.ID] = true
				rep.ActiveTasks = append(rep.ActiveTasks, summary(n))
			} else if (n.Kind == "decision" || n.Kind == "knowledge" || n.Kind == "contract") && !seenAffected[n.ID] {
				seenAffected[n.ID] = true
				rep.Affected = append(rep.Affected, summary(n))
			}
			if e.Rel == "warns" && n.Kind == "knowledge" && strings.HasPrefix(e.Dst, "f:") && !strings.HasSuffix(e.Dst, "/") {
				if badge, _ := s.priorCode(e.Dst[2:], warnCodeHash(n, e.Dst)); badge != "" {
					line := fmt.Sprintf("%s warning %s on %s", badge, n.ID, e.Dst)
					if !seenStale[line] {
						seenStale[line] = true
						rep.Stale = append(rep.Stale, line)
					}
				}
			}
		}
		for _, n := range g.sortedNodes() {
			if !live(n) {
				continue
			}
			matched := false
			for _, sc := range nodeScopes(n) {
				if matchScope(sc, relPath) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
			switch n.Kind {
			case "decision", "knowledge", "contract":
				if !seenAffected[n.ID] {
					seenAffected[n.ID] = true
					rep.Affected = append(rep.Affected, summary(n))
				}
				if n.Kind == "knowledge" && nodeWarn(n) {
					if badge, _ := s.scopedWarnBadge(n, relPath); badge != "" {
						line := fmt.Sprintf("%s warning %s on f:%s", badge, n.ID, relPath)
						if !seenStale[line] {
							seenStale[line] = true
							rep.Stale = append(rep.Stale, line)
						}
					}
				}
			case "task":
				if n.Status == "in_progress" && !seenTasks[n.ID] {
					seenTasks[n.ID] = true
					rep.ActiveTasks = append(rep.ActiveTasks, summary(n))
				}
			}
		}
	}

	for _, a := range g.sortedAttempts() {
		if !changedSet[a.File] {
			continue
		}
		task := g.Nodes[a.Task]
		if task == nil || !live(task) {
			continue
		}
		if badge, _ := s.priorCode(a.File, a.CodeHash); badge != "" {
			line := fmt.Sprintf("%s RULED OUT %s on %s", badge, a.Task, a.File)
			if !seenStale[line] {
				seenStale[line] = true
				rep.Stale = append(rep.Stale, line)
			}
		}
	}

	dirNames := make([]string, 0, len(dirs))
	for d := range dirs {
		dirNames = append(dirNames, d)
	}
	sort.Strings(dirNames)
	for _, d := range dirNames {
		covered := false
		sampleFile := dirs[d][0]
		for _, n := range g.sortedNodes() {
			if !live(n) || (n.Kind != "decision" && n.Kind != "knowledge") {
				continue
			}
			for _, f := range dirs[d] {
				for _, sc := range nodeScopes(n) {
					if matchScope(sc, f) {
						covered = true
						break
					}
				}
				if covered {
					break
				}
			}
			if covered {
				break
			}
		}
		if !covered {
			// Also check legacy governs/warns edges targeting the directory or its files.
			for _, e := range idx.edges {
				if e.Rel != "governs" && e.Rel != "warns" {
					continue
				}
				src := g.Nodes[e.Src]
				if src == nil || !live(src) {
					continue
				}
				for _, f := range dirs[d] {
					if inherits(e.Dst, "f:"+f) {
						covered = true
						break
					}
				}
				if covered {
					break
				}
			}
		}
		if !covered {
			rep.UncoveredDirs = append(rep.UncoveredDirs, d)
			scopeArg := d
			if scopeArg == "./" {
				scopeArg = sampleFile
			}
			rep.Suggestions = append(rep.Suggestions,
				fmt.Sprintf(`igotit create decision "<why this choice>" --scope %q`, scopeArg),
				fmt.Sprintf(`igotit create knowledge "<trap or invariant>" --warn --scope %q`, sampleFile),
			)
		}
	}

	sort.Strings(rep.Affected)
	sort.Strings(rep.Stale)
	sort.Strings(rep.ActiveTasks)
	return rep, nil
}

func (rep *digestReport) formatText() string {
	var b strings.Builder
	fmt.Fprintf(&b, "changed files: %d\n", len(rep.ChangedFiles))
	if len(rep.Affected) > 0 {
		b.WriteString("\nAffected decisions, rules, and contracts:\n")
		for _, line := range rep.Affected {
			fmt.Fprintf(&b, "  - %s\n", line)
		}
	}
	if len(rep.Stale) > 0 {
		b.WriteString("\nStale warnings or attempts needing verify/archive:\n")
		for _, line := range rep.Stale {
			fmt.Fprintf(&b, "  - %s\n", line)
		}
	}
	if len(rep.ActiveTasks) > 0 {
		b.WriteString("\nActive in_progress tasks on changed files:\n")
		for _, line := range rep.ActiveTasks {
			fmt.Fprintf(&b, "  - %s\n", line)
		}
	}
	if len(rep.UncoveredDirs) > 0 {
		b.WriteString("\nChanged directories with no governing decisions or warnings:\n")
		for _, d := range rep.UncoveredDirs {
			fmt.Fprintf(&b, "  - %s\n", d)
		}
		b.WriteString("\nSuggested capture commands (record only durable rationale or traps):\n")
		for _, cmd := range rep.Suggestions {
			fmt.Fprintf(&b, "  %s\n", cmd)
		}
	}
	return b.String()
}

func encodeDigestJSON(rep *digestReport) ([]byte, error) {
	b, err := json.Marshal(rep)
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}
