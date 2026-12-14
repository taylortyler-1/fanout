package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateAndBuildWithAgents(t *testing.T) {
	repo := t.TempDir()
	put(t, filepath.Join(repo, "fanout.yaml"), "name: demo\nversion: 1.0.0\n")
	put(t, filepath.Join(repo, "hello", "SKILL.md"), "---\nname: hello\ndescription: Say hello.\n---\nHi.\n")
	put(t, filepath.Join(repo, "agents", "code-reviewer.md"), `---
name: code-reviewer
description: Reviews code for bugs.
fanout:
  claude-code:
    model: opus
  cursor:
    readonly: true
  copilot:
    model: gpt-5
---

You are a code reviewer.
`)

	stdout, stderr, err := executeSplit("validate", repo, "-p", "all")
	if err != nil {
		t.Fatalf("validate failed: %v\nstderr:\n%s", err, stderr)
	}
	if !strings.Contains(stdout, "✓ code-reviewer") {
		t.Fatalf("validate stdout missing agent:\n%s", stdout)
	}
	for _, plat := range []string{"agent-plugin", "pi"} {
		wantWarn := "warning: " + plat + ": skipping 1 agent(s); " + plat + " does not support plugin subagents"
		if !strings.Contains(stderr, wantWarn) {
			t.Errorf("validate stderr missing warning %q:\n%s", wantWarn, stderr)
		}
	}

	dist := filepath.Join(t.TempDir(), "dist")
	stdout, stderr, err = executeSplit("build", repo, "-p", "all", "-o", dist)
	if err != nil {
		t.Fatalf("build failed: %v\nstderr:\n%s", err, stderr)
	}
	if !strings.Contains(stdout, "1 skill(s), 1 agent(s)") {
		t.Fatalf("build stdout missing agent count:\n%s", stdout)
	}
	if !strings.Contains(stderr, "warning: pi: skipping 1 agent(s)") {
		t.Fatalf("build stderr missing skip warning:\n%s", stderr)
	}

	// Supporting targets receive rendered agents and list them in README.md.
	claudeAgent, err := os.ReadFile(filepath.Join(dist, "claude-code", "agents", "code-reviewer.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(claudeAgent), "model: opus") || strings.Contains(string(claudeAgent), "readonly:") || strings.Contains(string(claudeAgent), "fanout:") {
		t.Fatalf("unexpected claude-code agent:\n%s", claudeAgent)
	}
	cursorAgent, err := os.ReadFile(filepath.Join(dist, "cursor", "agents", "code-reviewer.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cursorAgent), "readonly: true") || strings.Contains(string(cursorAgent), "model: opus") {
		t.Fatalf("unexpected cursor agent:\n%s", cursorAgent)
	}
	agyAgent, err := os.ReadFile(filepath.Join(dist, "antigravity", "agents", "code-reviewer.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(agyAgent), "name: code-reviewer") {
		t.Fatalf("unexpected antigravity agent:\n%s", agyAgent)
	}
	copilotAgent, err := os.ReadFile(filepath.Join(dist, "copilot", "com.github.copilot", "agents", "code-reviewer.agent.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(copilotAgent), "model: gpt-5") || strings.Contains(string(copilotAgent), "readonly:") || strings.Contains(string(copilotAgent), "fanout:") {
		t.Fatalf("unexpected copilot agent:\n%s", copilotAgent)
	}
	for _, plat := range []string{"claude-code", "copilot", "cursor", "antigravity"} {
		readme, err := os.ReadFile(filepath.Join(dist, plat, "README.md"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(readme), "## Agents") || !strings.Contains(string(readme), "**code-reviewer**") {
			t.Errorf("%s README missing Agents section:\n%s", plat, readme)
		}
	}
	// Unsupported targets do not receive agents/.
	for _, plat := range []string{"agent-plugin", "pi"} {
		if _, err := os.Stat(filepath.Join(dist, plat, "agents")); !os.IsNotExist(err) {
			t.Errorf("%s should not have agents/ directory", plat)
		}
	}
}

func TestAgentsOnlyCollection(t *testing.T) {
	repo := t.TempDir()
	put(t, filepath.Join(repo, "fanout.yaml"), "name: agents-only\nversion: 1.0.0\n")
	put(t, filepath.Join(repo, "agents", "reviewer.md"), "---\nname: reviewer\ndescription: Reviews code.\n---\nReview carefully.\n")

	// Valid when all selected targets support agents.
	if _, err := execute("validate", repo, "-p", "claude-code,cursor,antigravity"); err != nil {
		t.Fatalf("agents-only validate failed: %v", err)
	}
	dist := filepath.Join(t.TempDir(), "dist")
	if _, err := execute("build", repo, "-p", "claude-code,cursor", "-o", dist); err != nil {
		t.Fatalf("agents-only build failed: %v", err)
	}

	// Fails when a selected target has no component to package (e.g. pi).
	if _, err := execute("validate", repo, "-p", "claude-code,pi"); err == nil || !strings.Contains(err.Error(), "nothing to package") {
		t.Fatalf("expected nothing to package error for pi, got: %v", err)
	}
}

func TestAgentSelectionFlag(t *testing.T) {
	repo := t.TempDir()
	put(t, filepath.Join(repo, "fanout.yaml"), "name: demo\nversion: 1.0.0\n")
	put(t, filepath.Join(repo, "agents", "a.md"), "---\nname: a\ndescription: Agent A.\n---\nA.\n")
	put(t, filepath.Join(repo, "agents", "b.md"), "---\nname: b\ndescription: Agent B.\n---\nB.\n")

	dist := filepath.Join(t.TempDir(), "dist")
	if _, err := execute("build", repo, "-p", "claude-code", "--agent", "a", "-o", dist); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dist, "claude-code", "agents", "a.md")); err != nil {
		t.Fatalf("expected a.md: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dist, "claude-code", "agents", "b.md")); !os.IsNotExist(err) {
		t.Fatalf("expected b.md to be excluded")
	}
}
