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

func TestRunInitNonInteractiveFlagsAndScopes(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	project1 := filepath.Join(root, "project1")
	project2 := filepath.Join(root, "project2")
	project3 := filepath.Join(root, "project3")
	for _, d := range []string{home, project1, project2, project3} {
		_ = os.MkdirAll(d, 0755)
	}

	var out, stderr bytes.Buffer
	// 1. --user on fresh home installs user skill + user AGENTS.md.
	if code := runInitWithHome(project1, home, []string{"--user", "--agents", "codex"}, &out, &stderr); code != 0 {
		t.Fatalf("init --user failed (%d): %s", code, stderr.String())
	}
	userSkill := filepath.Join(home, ".agents", "skills", "igotit", "SKILL.md")
	userAgents := filepath.Join(home, ".codex", "AGENTS.md")
	if !exists(userSkill) || !strings.Contains(get(t, userAgents), start) {
		t.Fatalf("missing user-scope skill or instructions:\n%s", out.String())
	}

	// 2. --user again recognizes existing user-scope skill and instructions.
	out.Reset()
	if code := runInitWithHome(project1, home, []string{"--user", "--agents", "codex"}, &out, &stderr); code != 0 {
		t.Fatalf("second init --user failed (%d): %s", code, stderr.String())
	}
	if !strings.Contains(out.String(), "already installed") || !strings.Contains(out.String(), "already present") {
		t.Fatalf("expected user-scope detection messages, got:\n%s", out.String())
	}

	// 3. Default (no --user) installs locally regardless of existing user scope.
	out.Reset()
	if code := runInitWithHome(project2, home, []string{"--agents", "codex"}, &out, &stderr); code != 0 {
		t.Fatalf("local init failed (%d): %s", code, stderr.String())
	}
	if !exists(filepath.Join(project2, ".agents", "skills", "igotit", "SKILL.md")) {
		t.Fatal("local init skipped local skill when user scope existed")
	}
	if !strings.Contains(get(t, filepath.Join(project2, "AGENTS.md")), start) {
		t.Fatal("local init skipped local AGENTS.md")
	}

	// 4. --no-skill-file and --no-agents-file work cleanly.
	out.Reset()
	if code := runInitWithHome(project3, home, []string{"--agents", "codex", "--no-skill-file"}, &out, &stderr); code != 0 {
		t.Fatalf("init --no-skill-file failed (%d): %s", code, stderr.String())
	}
	if exists(filepath.Join(project3, ".agents", "skills", "igotit", "SKILL.md")) {
		t.Fatal("--no-skill-file still installed skill")
	}
	if !strings.Contains(get(t, filepath.Join(project3, "AGENTS.md")), start) {
		t.Fatal("--no-skill-file should still inject AGENTS.md")
	}
	project4 := filepath.Join(root, "project4")
	_ = os.MkdirAll(project4, 0755)
	out.Reset()
	if code := runInitWithHome(project4, home, []string{"--agents", "codex", "--no-agents-file"}, &out, &stderr); code != 0 {
		t.Fatalf("init --no-agents-file failed (%d): %s", code, stderr.String())
	}
	if !exists(filepath.Join(project4, ".agents", "skills", "igotit", "SKILL.md")) {
		t.Fatal("--no-agents-file should still install skill")
	}
	if exists(filepath.Join(project4, "AGENTS.md")) {
		t.Fatal("--no-agents-file still created AGENTS.md")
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
