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

func TestRunInitInteractiveOnboarding(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	project1 := filepath.Join(root, "project1")
	project2 := filepath.Join(root, "project2")
	_ = os.MkdirAll(home, 0755)
	_ = os.MkdirAll(project1, 0755)
	_ = os.MkdirAll(project2, 0755)

	var out, stderr bytes.Buffer
	// Project 1: install local skill (1) + AGENTS.md (y).
	if code := RunInitWithHome(home, project1, strings.NewReader("codex\n1\ny\n"), &out, &stderr); code != 0 {
		t.Fatalf("RunInitWithHome p1 failed (%d): %s", code, stderr.String())
	}
	if !exists(filepath.Join(project1, ".agents", "skills", "igotit", "SKILL.md")) {
		t.Fatal("missing project-local skill")
	}
	if !strings.Contains(get(t, filepath.Join(project1, "AGENTS.md")), start) {
		t.Fatal("missing project AGENTS.md")
	}

	// Install user-level skill via add-agents --scope user --skill.
	out.Reset()
	if code := runAgentCmd(project1, home, true, []string{"--agents", "codex", "--scope", "user", "--skill"}, &out, &stderr); code != 0 {
		t.Fatalf("user skill install failed (%d): %s", code, stderr.String())
	}

	// Project 2: detects user-level skill, notes it's optional, defaults to skipping local skill + injecting AGENTS.md.
	out.Reset()
	if code := RunInitWithHome(home, project2, strings.NewReader("codex\n\n\n"), &out, &stderr); code != 0 {
		t.Fatalf("RunInitWithHome p2 failed (%d): %s", code, stderr.String())
	}
	if !strings.Contains(out.String(), "already installed at user level") {
		t.Fatalf("expected user-level skill hint:\n%s", out.String())
	}
	if exists(filepath.Join(project2, ".agents", "skills", "igotit", "SKILL.md")) {
		t.Fatal("should not have installed local skill when user accepted default N")
	}
	if !strings.Contains(get(t, filepath.Join(project2, "AGENTS.md")), start) {
		t.Fatal("missing AGENTS.md in project2")
	}
}

func TestHelpAndSymlinkRejection(t *testing.T) {
	var out, stderr bytes.Buffer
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
