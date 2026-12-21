package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/taylortyler-1/fanout/internal/platform"
)

func writeAgent(t *testing.T, repo, rel, content string) string {
	t.Helper()
	p := filepath.Join(repo, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDiscoverAndRender(t *testing.T) {
	repo := t.TempDir()
	writeAgent(t, repo, "agents/code-reviewer.md", `---
name: code-reviewer
description: Reviews pull requests for correctness and edge cases.
fanout:
  claude-code:
    model: opus
    tools: Read, Grep, Glob
  cursor:
    model: inherit
    readonly: true
  antigravity:
    model: pro
---

You are a thorough code reviewer.
`)
	// Nested files and non-.md files must be ignored.
	writeAgent(t, repo, "agents/nested/ignored.md", "---\nname: ignored\ndescription: x\n---\nBody\n")
	writeAgent(t, repo, "agents/notes.txt", "ignore me")

	agents, perrs, err := Discover(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(perrs) != 0 {
		t.Fatalf("unexpected parse errors: %v", perrs)
	}
	if len(agents) != 1 || agents[0].Name != "code-reviewer" {
		t.Fatalf("got agents %v, want [code-reviewer]", agents)
	}
	a := agents[0]
	if err := a.Validate(); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}

	builtins, err := platform.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	known := make(map[string]*platform.Platform, len(builtins))
	for _, p := range builtins {
		known[p.Name] = p
	}
	warnings, err := a.ValidateOverrides(known)
	if err != nil || len(warnings) != 0 {
		t.Fatalf("ValidateOverrides = (%v, %v), want no warnings/errors", warnings, err)
	}

	// Claude Code output includes its overrides in source order, no fanout block.
	claudeOut, err := a.Render("claude-code")
	if err != nil {
		t.Fatal(err)
	}
	wantClaude := "---\nname: code-reviewer\ndescription: Reviews pull requests for correctness and edge cases.\nmodel: opus\ntools: Read, Grep, Glob\n---\n\nYou are a thorough code reviewer.\n"
	if string(claudeOut) != wantClaude {
		t.Fatalf("claude-code render mismatch:\ngot:\n%s\nwant:\n%s", claudeOut, wantClaude)
	}

	// Cursor output includes readonly: true and model: inherit.
	cursorOut, err := a.Render("cursor")
	if err != nil {
		t.Fatal(err)
	}
	wantCursor := "---\nname: code-reviewer\ndescription: Reviews pull requests for correctness and edge cases.\nmodel: inherit\nreadonly: true\n---\n\nYou are a thorough code reviewer.\n"
	if string(cursorOut) != wantCursor {
		t.Fatalf("cursor render mismatch:\ngot:\n%s\nwant:\n%s", cursorOut, wantCursor)
	}

	// Platform without overrides gets only portable core.
	customOut, err := a.Render("other-platform")
	if err != nil {
		t.Fatal(err)
	}
	wantCustom := "---\nname: code-reviewer\ndescription: Reviews pull requests for correctness and edge cases.\n---\n\nYou are a thorough code reviewer.\n"
	if string(customOut) != wantCustom {
		t.Fatalf("other-platform render mismatch:\ngot:\n%s\nwant:\n%s", customOut, wantCustom)
	}
}

func TestParseAndValidateErrors(t *testing.T) {
	cases := []struct {
		name    string
		file    string
		content string
		want    string
	}{
		{
			name:    "unsupported top-level field",
			file:    "agents/rev.md",
			content: "---\nname: rev\ndescription: Reviews code.\nmodel: opus\n---\nBody.\n",
			want:    `unsupported top-level frontmatter field "model"`,
		},
		{
			name:    "fanout not mapping",
			file:    "agents/rev.md",
			content: "---\nname: rev\ndescription: Reviews code.\nfanout: [claude-code]\n---\nBody.\n",
			want:    "fanout must be a YAML mapping",
		},
		{
			name:    "override core field",
			file:    "agents/rev.md",
			content: "---\nname: rev\ndescription: Reviews code.\nfanout:\n  claude-code:\n    name: other\n---\nBody.\n",
			want:    `cannot override core field "name"`,
		},
		{
			name:    "filename mismatch",
			file:    "agents/rev.md",
			content: "---\nname: different\ndescription: Reviews code.\n---\nBody.\n",
			want:    `must match filename "rev.md"`,
		},
		{
			name:    "empty body",
			file:    "agents/rev.md",
			content: "---\nname: rev\ndescription: Reviews code.\n---\n   \n",
			want:    "body (system prompt) is required",
		},
		{
			name:    "override core field in fanout.all",
			file:    "agents/rev.md",
			content: "---\nname: rev\ndescription: Reviews code.\nfanout:\n  all:\n    description: other\n---\nBody.\n",
			want:    `cannot override core field "description"`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := t.TempDir()
			p := writeAgent(t, repo, tc.file, tc.content)
			a, err := Parse(p)
			if err == nil {
				err = a.Validate()
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got err %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestValidateOverridesRules(t *testing.T) {
	builtins, err := platform.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	known := make(map[string]*platform.Platform, len(builtins))
	for _, p := range builtins {
		known[p.Name] = p
	}

	t.Run("unsupported builtin platform errors", func(t *testing.T) {
		repo := t.TempDir()
		p := writeAgent(t, repo, "agents/rev.md", "---\nname: rev\ndescription: Reviews code.\nfanout:\n  pi:\n    model: x\n---\nBody.\n")
		a, err := Parse(p)
		if err != nil {
			t.Fatal(err)
		}
		_, err = a.ValidateOverrides(known)
		if err == nil || !strings.Contains(err.Error(), "does not support plugin subagents") {
			t.Fatalf("expected unsupported platform error, got %v", err)
		}
	})

	t.Run("ignored field errors on claude-code", func(t *testing.T) {
		repo := t.TempDir()
		p := writeAgent(t, repo, "agents/rev.md", "---\nname: rev\ndescription: Reviews code.\nfanout:\n  claude-code:\n    mcpServers: [linear]\n---\nBody.\n")
		a, err := Parse(p)
		if err != nil {
			t.Fatal(err)
		}
		_, err = a.ValidateOverrides(known)
		if err == nil || !strings.Contains(err.Error(), `field "mcpServers" is ignored by claude-code`) {
			t.Fatalf("expected ignored field error, got %v", err)
		}
	})

	t.Run("unknown platform warns instead of failing", func(t *testing.T) {
		repo := t.TempDir()
		p := writeAgent(t, repo, "agents/rev.md", "---\nname: rev\ndescription: Reviews code.\nfanout:\n  my-custom-ide:\n    model: fast\n---\nBody.\n")
		a, err := Parse(p)
		if err != nil {
			t.Fatal(err)
		}
		warnings, err := a.ValidateOverrides(known)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(warnings) != 1 || !strings.Contains(warnings[0], `unknown platform "my-custom-ide"`) {
			t.Fatalf("unexpected warnings: %v", warnings)
		}
	})

	t.Run("ignored field inherited from fanout.all errors on claude-code", func(t *testing.T) {
		repo := t.TempDir()
		p := writeAgent(t, repo, "agents/rev.md", "---\nname: rev\ndescription: Reviews code.\nfanout:\n  all:\n    permissionMode: plan\n---\nBody.\n")
		a, err := Parse(p)
		if err != nil {
			t.Fatal(err)
		}
		_, err = a.ValidateOverrides(known)
		if err == nil || !strings.Contains(err.Error(), `fanout.all: field "permissionMode" is ignored by claude-code`) {
			t.Fatalf("expected fanout.all ignored field error, got %v", err)
		}
	})
}

func TestFanoutAllMergeAndRender(t *testing.T) {
	builtins, err := platform.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	known := make(map[string]*platform.Platform, len(builtins))
	for _, p := range builtins {
		known[p.Name] = p
	}

	repo := t.TempDir()
	p := writeAgent(t, repo, "agents/code-reviewer.md", `---
name: code-reviewer
description: Reviews pull requests.
fanout:
  all:
    model: inherit
    temperature: 0.2
  claude-code:
    model: opus
    tools: Read, Grep, Glob
  cursor:
    readonly: true
---

Be thorough.
`)
	a, err := Parse(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Validate(); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	warnings, err := a.ValidateOverrides(known)
	if err != nil || len(warnings) != 0 {
		t.Fatalf("ValidateOverrides = (%v, %v), want none", warnings, err)
	}

	// Platform override replaces matching key in place and appends new keys.
	claudeOut, err := a.Render("claude-code")
	if err != nil {
		t.Fatal(err)
	}
	wantClaude := "---\nname: code-reviewer\ndescription: Reviews pull requests.\nmodel: opus\ntemperature: 0.2\ntools: Read, Grep, Glob\n---\n\nBe thorough.\n"
	if string(claudeOut) != wantClaude {
		t.Fatalf("claude-code render mismatch:\ngot:\n%s\nwant:\n%s", claudeOut, wantClaude)
	}

	// Platform with disjoint override keeps all fields first, then appends its own.
	cursorOut, err := a.Render("cursor")
	if err != nil {
		t.Fatal(err)
	}
	wantCursor := "---\nname: code-reviewer\ndescription: Reviews pull requests.\nmodel: inherit\ntemperature: 0.2\nreadonly: true\n---\n\nBe thorough.\n"
	if string(cursorOut) != wantCursor {
		t.Fatalf("cursor render mismatch:\ngot:\n%s\nwant:\n%s", cursorOut, wantCursor)
	}

	// Platform with no specific override inherits fanout.all only.
	agyOut, err := a.Render("antigravity")
	if err != nil {
		t.Fatal(err)
	}
	wantAgy := "---\nname: code-reviewer\ndescription: Reviews pull requests.\nmodel: inherit\ntemperature: 0.2\n---\n\nBe thorough.\n"
	if string(agyOut) != wantAgy {
		t.Fatalf("antigravity render mismatch:\ngot:\n%s\nwant:\n%s", agyOut, wantAgy)
	}

	// Second render still reflects unmodified source nodes.
	agyOut2, err := a.Render("antigravity")
	if err != nil {
		t.Fatal(err)
	}
	if string(agyOut2) != wantAgy {
		t.Fatalf("antigravity second render mutated:\ngot:\n%s\nwant:\n%s", agyOut2, wantAgy)
	}
}
