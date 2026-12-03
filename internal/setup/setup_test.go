package setup

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func put(t *testing.T, name, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAddAndRemoveAgentBlocksPreservesUserContent(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	project := filepath.Join(root, "project")
	_ = os.MkdirAll(home, 0755)
	_ = os.MkdirAll(project, 0755)

	agentsMD := filepath.Join(project, "AGENTS.md")
	put(t, agentsMD, "# Existing rules\nKeep this intact.\n")

	var out, stderr bytes.Buffer
	if code := runAgentCmd(project, home, true, []string{"--agents", "codex,antigravity"}, &out, &stderr); code != 0 {
		t.Fatalf("add-agents failed (%d): %s", code, stderr.String())
	}
	// Shared AGENTS.md, no duplicate GEMINI.md.
	if exists(filepath.Join(project, "GEMINI.md")) {
		t.Fatal("antigravity created duplicate GEMINI.md when AGENTS.md exists")
	}
	content := get(t, agentsMD)
	if strings.Count(content, start) != 1 || !strings.Contains(content, "Keep this intact.") {
		t.Fatalf("unexpected AGENTS.md:\n%s", content)
	}

	// Idempotent second run.
	out.Reset()
	if code := runAgentCmd(project, home, true, []string{"--agents", "codex,antigravity"}, &out, &stderr); code != 0 {
		t.Fatalf("second add-agents failed (%d): %s", code, stderr.String())
	}
	if strings.Count(get(t, agentsMD), start) != 1 {
		t.Fatal("duplicate block added")
	}

	// Remove block cleanly, preserving user text.
	out.Reset()
	if code := runAgentCmd(project, home, false, []string{"--agents", "codex,antigravity"}, &out, &stderr); code != 0 {
		t.Fatalf("remove-agents failed (%d): %s", code, stderr.String())
	}
	if got := get(t, agentsMD); got != "# Existing rules\nKeep this intact.\n" {
		t.Fatalf("user content altered:\n%q", got)
	}
}

func TestRemoveLegacyBlockAndDedicatedCursorRule(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	project := filepath.Join(root, "project")
	_ = os.MkdirAll(home, 0755)
	_ = os.MkdirAll(project, 0755)

	// Legacy <!-- igotit:start --> block is still cleanly stripped.
	agentsMD := filepath.Join(project, "AGENTS.md")
	put(t, agentsMD, "Keep me\n\n<!-- igotit:start -->\nold block\n<!-- igotit:end -->\n")
	var out, stderr bytes.Buffer
	if code := runAgentCmd(project, home, false, []string{"--agents", "codex"}, &out, &stderr); code != 0 {
		t.Fatalf("remove legacy failed (%d): %s", code, stderr.String())
	}
	if got := get(t, agentsMD); got != "Keep me\n" {
		t.Fatalf("unexpected remaining content: %q", got)
	}

	// Dedicated Cursor rule file is deleted when stripped.
	if code := runAgentCmd(project, home, true, []string{"--agents", "cursor"}, &out, &stderr); code != 0 {
		t.Fatalf("add cursor failed (%d): %s", code, stderr.String())
	}
	cursorRule := filepath.Join(project, ".cursor", "rules", "igotit.mdc")
	if !exists(cursorRule) {
		t.Fatal("missing cursor rule")
	}
	if code := runAgentCmd(project, home, false, []string{"--agents", "cursor"}, &out, &stderr); code != 0 {
		t.Fatalf("remove cursor failed (%d): %s", code, stderr.String())
	}
	if exists(cursorRule) {
		t.Fatal("empty cursor rule file not deleted")
	}
}

func TestRunInitDiffUpdateAndConfirm(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	project1 := filepath.Join(root, "project1")
	project2 := filepath.Join(root, "project2")
	project3 := filepath.Join(root, "project3")
	for _, d := range []string{home, project1, project2, project3} {
		_ = os.MkdirAll(d, 0755)
	}
	fakeStore := func(project string) int {
		put(t, filepath.Join(project, ".igotit", "ledger.jsonl"), "")
		return 0
	}

	var out, stderr bytes.Buffer
	// 1. Fresh --user init writes user skill + user AGENTS.md and prints "Done.".
	if code := runInitInternal(project1, home, []string{"--user", "--agents", "codex"}, fakeStore, nil, &out, &stderr); code != 0 {
		t.Fatalf("init --user failed (%d): %s", code, stderr.String())
	}
	if out.String() != "Done.\n" {
		t.Fatalf("expected 'Done.\\n', got %q", out.String())
	}
	userSkill := filepath.Join(home, ".agents", "skills", "igotit", "SKILL.md")
	userAgents := filepath.Join(home, ".codex", "AGENTS.md")
	if !exists(userSkill) || !strings.Contains(get(t, userAgents), start) {
		t.Fatal("missing user-scope skill or instructions")
	}
	skillEntries, err := os.ReadDir(filepath.Dir(userSkill))
	if err != nil || len(skillEntries) != 1 || skillEntries[0].Name() != "SKILL.md" {
		t.Fatalf("expected only SKILL.md in skill dir, got %v (err=%v)", skillEntries, err)
	}

	// 2. Re-running --user when nothing would change errors with "already initialized".
	out.Reset()
	stderr.Reset()
	if code := runInitInternal(project1, home, []string{"--user", "--agents", "codex"}, fakeStore, nil, &out, &stderr); code == 0 {
		t.Fatalf("expected already initialized error, got exit 0")
	}
	if !strings.Contains(stderr.String(), "already initialized") {
		t.Fatalf("unexpected stderr: %q", stderr.String())
	}

	// 3. Modify user SKILL.md (simulating outdated version):
	//    a) Non-interactive without --update fails and leaves file untouched.
	put(t, userSkill, "old skill content")
	out.Reset()
	stderr.Reset()
	if code := runInitInternal(project1, home, []string{"--user", "--agents", "codex"}, fakeStore, nil, &out, &stderr); code == 0 {
		t.Fatal("expected error without --update")
	}
	if get(t, userSkill) != "old skill content" {
		t.Fatal("overwrote file without --update")
	}

	//    b) Interactive confirmation declined -> exits 0 silently, leaves file untouched.
	out.Reset()
	stderr.Reset()
	var seenScope string
	var seenDiffs []string
	decline := func(scopeWord string, diffs []string) (bool, error) {
		seenScope, seenDiffs = scopeWord, diffs
		return false, nil
	}
	if code := runInitInternal(project1, home, []string{"--user", "--agents", "codex"}, fakeStore, decline, &out, &stderr); code != 0 {
		t.Fatalf("declined confirm exited %d: %s", code, stderr.String())
	}
	if out.String() != "" || stderr.String() != "" {
		t.Fatalf("expected silent cancel, got out=%q err=%q", out.String(), stderr.String())
	}
	if seenScope != "globally" || len(seenDiffs) != 1 || seenDiffs[0] != userSkill {
		t.Fatalf("unexpected confirm args: scope=%q diffs=%v", seenScope, seenDiffs)
	}
	if get(t, userSkill) != "old skill content" {
		t.Fatal("overwrote file after decline")
	}

	//    c) With --update -> updates file and prints "Done.".
	out.Reset()
	stderr.Reset()
	if code := runInitInternal(project1, home, []string{"--user", "--agents", "codex", "--update"}, fakeStore, nil, &out, &stderr); code != 0 {
		t.Fatalf("init --user --update failed (%d): %s", code, stderr.String())
	}
	if out.String() != "Done.\n" || get(t, userSkill) == "old skill content" {
		t.Fatalf("update did not refresh file: out=%q", out.String())
	}

	// 4. Local init (no --user) runs locally regardless of existing user scope.
	out.Reset()
	stderr.Reset()
	if code := runInitInternal(project2, home, []string{"--agents", "codex"}, fakeStore, nil, &out, &stderr); code != 0 {
		t.Fatalf("local init failed (%d): %s", code, stderr.String())
	}
	if out.String() != "Done.\n" {
		t.Fatalf("expected 'Done.\\n', got %q", out.String())
	}
	if !exists(filepath.Join(project2, ".agents", "skills", "igotit", "SKILL.md")) || !strings.Contains(get(t, filepath.Join(project2, "AGENTS.md")), start) {
		t.Fatal("local init did not install local skill and AGENTS.md")
	}

	// 5. Local outdated AGENTS.md with interactive confirm accepted -> updates and prints "Done.".
	put(t, filepath.Join(project2, "AGENTS.md"), start+"\nold block\n"+end+"\n")
	out.Reset()
	stderr.Reset()
	accept := func(scopeWord string, diffs []string) (bool, error) {
		seenScope, seenDiffs = scopeWord, diffs
		return true, nil
	}
	if code := runInitInternal(project2, home, []string{"--agents", "codex"}, fakeStore, accept, &out, &stderr); code != 0 {
		t.Fatalf("accepted confirm failed (%d): %s", code, stderr.String())
	}
	if seenScope != "locally" || len(seenDiffs) != 1 || out.String() != "Done.\n" {
		t.Fatalf("unexpected local confirm result: scope=%q diffs=%v out=%q", seenScope, seenDiffs, out.String())
	}

	// 6. --no-skill-file and --no-agents-file flags.
	out.Reset()
	stderr.Reset()
	if code := runInitInternal(project3, home, []string{"--agents", "codex", "--no-skill-file"}, fakeStore, nil, &out, &stderr); code != 0 {
		t.Fatalf("init --no-skill-file failed (%d): %s", code, stderr.String())
	}
	if exists(filepath.Join(project3, ".agents", "skills", "igotit", "SKILL.md")) || !strings.Contains(get(t, filepath.Join(project3, "AGENTS.md")), start) {
		t.Fatal("--no-skill-file behavior wrong")
	}
	project4 := filepath.Join(root, "project4")
	_ = os.MkdirAll(project4, 0755)
	out.Reset()
	stderr.Reset()
	if code := runInitInternal(project4, home, []string{"--agents", "codex", "--no-agents-file"}, fakeStore, nil, &out, &stderr); code != 0 {
		t.Fatalf("init --no-agents-file failed (%d): %s", code, stderr.String())
	}
	if !exists(filepath.Join(project4, ".agents", "skills", "igotit", "SKILL.md")) || exists(filepath.Join(project4, "AGENTS.md")) {
		t.Fatal("--no-agents-file behavior wrong")
	}
}

func TestHelpAndSymlinkRejection(t *testing.T) {
	var out, stderr bytes.Buffer
	if code := RunInit(t.TempDir(), []string{"--help"}, nil, &out, &stderr); code != 0 || !strings.Contains(out.String(), "igotit init") || !strings.Contains(out.String(), "--update") {
		t.Fatalf("init --help: %d %s", code, out.String())
	}
	out.Reset()
	if code := RunAddAgents(t.TempDir(), []string{"--help"}, &out, &stderr); code != 0 || !strings.Contains(out.String(), "igotit add-agents") {
		t.Fatalf("add-agents --help: %d %s", code, out.String())
	}
	out.Reset()
	if code := RunRemoveAgents(t.TempDir(), []string{"-h"}, &out, &stderr); code != 0 || !strings.Contains(out.String(), "igotit remove-agents") {
		t.Fatalf("remove-agents -h: %d %s", code, out.String())
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "real.md")
	put(t, target, "real")
	link := filepath.Join(dir, "link.md")
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			return
		}
		t.Fatal(err)
	}
	if err := safePath(link); err == nil {
		t.Fatal("symlink accepted")
	}
}
