package setup

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const igotitHookCmdPrefix = "igotit hook "

func (c Config) hookTarget(agent, scope string) (file, manual string) {
	if scope == "project" {
		switch agent {
		case "claude-code":
			return c.Project + string(os.PathSeparator) + ".claude" + string(os.PathSeparator) + "settings.json", ""
		case "gemini-cli":
			return c.Project + string(os.PathSeparator) + ".gemini" + string(os.PathSeparator) + "settings.json", ""
		case "cursor":
			return c.Project + string(os.PathSeparator) + ".cursor" + string(os.PathSeparator) + "hooks.json", ""
		case "codex":
			return c.Project + string(os.PathSeparator) + ".codex" + string(os.PathSeparator) + "hooks.json", ""
		case "antigravity":
			return c.Project + string(os.PathSeparator) + ".agents" + string(os.PathSeparator) + "hooks.json", ""
		case "opencode":
			return "", "OpenCode: configure a plugin/hook invoking `igotit hook prompt --agent claude-code`, `igotit hook pre-tool --agent claude-code`, and `igotit hook session-start --agent claude-code`."
		}
	}
	switch agent {
	case "claude-code":
		return c.claudeRoot() + string(os.PathSeparator) + "settings.json", ""
	case "gemini-cli":
		return c.Home + string(os.PathSeparator) + ".gemini" + string(os.PathSeparator) + "settings.json", ""
	case "cursor":
		return c.Home + string(os.PathSeparator) + ".cursor" + string(os.PathSeparator) + "hooks.json", ""
	case "codex":
		return c.codexRoot() + string(os.PathSeparator) + "hooks.json", ""
	case "antigravity":
		return c.Home + string(os.PathSeparator) + ".gemini" + string(os.PathSeparator) + "config" + string(os.PathSeparator) + "hooks.json", ""
	case "opencode":
		return "", "OpenCode: configure a plugin/hook invoking `igotit hook prompt --agent claude-code`, `igotit hook pre-tool --agent claude-code`, and `igotit hook session-start --agent claude-code`."
	}
	return "", "unsupported agent"
}

func isIgotitHandler(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	cmd, ok := m["command"].(string)
	return ok && strings.HasPrefix(cmd, igotitHookCmdPrefix)
}

func stripIgotitFromEventList(list []any) []any {
	out := make([]any, 0, len(list))
	for _, entry := range list {
		if isIgotitHandler(entry) {
			continue
		}
		m, ok := entry.(map[string]any)
		if !ok {
			out = append(out, entry)
			continue
		}
		rawHooks, hasHooks := m["hooks"].([]any)
		if !hasHooks {
			out = append(out, entry)
			continue
		}
		kept := make([]any, 0, len(rawHooks))
		for _, h := range rawHooks {
			if !isIgotitHandler(h) {
				kept = append(kept, h)
			}
		}
		if len(kept) == 0 {
			continue
		}
		cp := map[string]any{}
		for k, v := range m {
			cp[k] = v
		}
		cp["hooks"] = kept
		out = append(out, cp)
	}
	return out
}

func parseJSONObject(before []byte) (map[string]any, error) {
	if len(bytes.TrimSpace(before)) == 0 {
		return map[string]any{}, nil
	}
	var root map[string]any
	if err := json.Unmarshal(before, &root); err != nil {
		return nil, fmt.Errorf("existing JSON config is invalid: %w", err)
	}
	if root == nil {
		return nil, fmt.Errorf("existing JSON config must be an object")
	}
	return root, nil
}

func marshalHookJSON(root map[string]any) ([]byte, error) {
	b, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

func antigravityIgotitSpec() map[string]any {
	return map[string]any{
		"SessionStart": []any{
			map[string]any{
				"type":    "command",
				"command": "igotit hook session-start --agent antigravity",
				"timeout": 5,
			},
		},
		"PreToolUse": []any{
			map[string]any{
				"matcher": "read_file|edit_file|write_file|replace_file_content|multi_replace_file_content|view_file",
				"hooks": []any{
					map[string]any{
						"type":    "command",
						"command": "igotit hook pre-tool --agent antigravity",
						"timeout": 5,
					},
				},
			},
		},
		"PreInvocation": []any{
			map[string]any{
				"type":    "command",
				"command": "igotit hook pre-invocation --agent antigravity",
				"timeout": 5,
			},
		},
	}
}

func standardEventEntries(agent string) map[string][]any {
	if agent == "gemini-cli" {
		return map[string][]any{
			"SessionStart": {
				map[string]any{
					"hooks": []any{
						map[string]any{
							"type":    "command",
							"command": "igotit hook session-start --agent gemini-cli",
							"timeout": 5000,
						},
					},
				},
			},
			"BeforeAgent": {
				map[string]any{
					"matcher": "*",
					"hooks": []any{
						map[string]any{
							"type":    "command",
							"command": "igotit hook prompt --agent gemini-cli",
							"timeout": 5000,
						},
					},
				},
			},
			"BeforeTool": {
				map[string]any{
					"matcher": "read_file|write_file|replace|edit_file",
					"hooks": []any{
						map[string]any{
							"type":    "command",
							"command": "igotit hook pre-tool --agent gemini-cli",
							"timeout": 5000,
						},
					},
				},
			},
		}
	}
	return map[string][]any{
		"SessionStart": {
			map[string]any{
				"hooks": []any{
					map[string]any{
						"type":    "command",
						"command": "igotit hook session-start --agent " + agent,
						"timeout": 5,
					},
				},
			},
		},
		"UserPromptSubmit": {
			map[string]any{
				"matcher": "",
				"hooks": []any{
					map[string]any{
						"type":    "command",
						"command": "igotit hook prompt --agent " + agent,
						"timeout": 5,
					},
				},
			},
		},
		"PreToolUse": {
			map[string]any{
				"matcher": "Read|Edit|Write|MultiEdit|StrReplace|NotebookEdit",
				"hooks": []any{
					map[string]any{
						"type":    "command",
						"command": "igotit hook pre-tool --agent " + agent,
						"timeout": 5,
					},
				},
			},
		},
	}
}

func mergeHookConfig(agent string, before []byte) ([]byte, error) {
	root, err := parseJSONObject(before)
	if err != nil {
		return nil, err
	}
	if agent == "antigravity" {
		root["igotit"] = antigravityIgotitSpec()
		return marshalHookJSON(root)
	}
	var hooksMap map[string]any
	if raw, ok := root["hooks"]; ok {
		hm, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("existing hooks field must be an object")
		}
		hooksMap = hm
	} else {
		hooksMap = map[string]any{}
	}
	events := standardEventEntries(agent)
	for event, additions := range events {
		var existing []any
		if raw, ok := hooksMap[event]; ok {
			list, ok := raw.([]any)
			if !ok {
				return nil, fmt.Errorf("existing hooks.%s field must be an array", event)
			}
			existing = stripIgotitFromEventList(list)
		}
		existing = append(existing, additions...)
		hooksMap[event] = existing
	}
	root["hooks"] = hooksMap
	return marshalHookJSON(root)
}

func stripHookConfig(agent string, before []byte) ([]byte, bool, error) {
	root, err := parseJSONObject(before)
	if err != nil {
		return nil, false, err
	}
	changed := false
	if agent == "antigravity" {
		if _, ok := root["igotit"]; ok {
			delete(root, "igotit")
			changed = true
		}
		if !changed {
			return before, false, nil
		}
		if len(root) == 0 {
			return nil, true, nil
		}
		after, err := marshalHookJSON(root)
		return after, false, err
	}
	rawHooks, ok := root["hooks"]
	if !ok {
		return before, false, nil
	}
	hooksMap, ok := rawHooks.(map[string]any)
	if !ok {
		return nil, false, fmt.Errorf("existing hooks field must be an object")
	}
	for event, raw := range hooksMap {
		list, ok := raw.([]any)
		if !ok {
			continue
		}
		stripped := stripIgotitFromEventList(list)
		if len(stripped) != len(list) {
			changed = true
			if len(stripped) == 0 {
				delete(hooksMap, event)
			} else {
				hooksMap[event] = stripped
			}
		}
	}
	if !changed {
		return before, false, nil
	}
	if len(hooksMap) == 0 {
		delete(root, "hooks")
	}
	if len(root) == 0 {
		return nil, true, nil
	}
	after, err := marshalHookJSON(root)
	return after, false, err
}

func addAgentHooks(c Config, agents []string, scope string, out io.Writer) error {
	touched := map[string]bool{}
	for _, agent := range orderedAgents(agents) {
		target, manual := c.hookTarget(agent, scope)
		if manual != "" {
			fmt.Fprintf(out, "MANUAL (%s): %s\n", agent, manual)
			continue
		}
		if touched[target] {
			continue
		}
		touched[target] = true
		before, err := os.ReadFile(target)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		after, err := mergeHookConfig(agent, before)
		if err != nil {
			return fmt.Errorf("%s: %w", target, err)
		}
		if bytes.Equal(before, after) {
			continue
		}
		if err := writeAtomic(target, after, 0644); err != nil {
			return err
		}
	}
	return nil
}

func removeAgentHooks(c Config, agents []string, scope string, out io.Writer) error {
	checked := map[string]bool{}
	for _, agent := range orderedAgents(agents) {
		target, manual := c.hookTarget(agent, scope)
		if manual != "" {
			continue
		}
		if checked[target] {
			continue
		}
		checked[target] = true
		before, err := os.ReadFile(target)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		after, removeFile, err := stripHookConfig(agent, before)
		if err != nil {
			return fmt.Errorf("%s: %w", target, err)
		}
		if !removeFile && bytes.Equal(before, after) {
			continue
		}
		if err := safePath(target); err != nil {
			return err
		}
		if removeFile {
			if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		} else {
			if err := writeAtomic(target, after, 0644); err != nil {
				return err
			}
		}
	}
	return nil
}
