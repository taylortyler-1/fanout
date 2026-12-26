package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/taylortyler-1/fanout/internal/agent"
	"github.com/taylortyler-1/fanout/internal/skill"
)

func TestAddSkill(t *testing.T) {
	repo := t.TempDir()
	out, err := execute("add", "skill", "review-pr", repo)
	if err != nil {
		t.Fatalf("add skill failed: %v\n%s", err, out)
	}
	target := filepath.Join(repo, "review-pr", skill.FileName)
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("expected %s to exist: %v", target, err)
	}
	if !strings.Contains(out, "Created ") || !strings.Contains(out, "review-pr/SKILL.md") {
		t.Fatalf("expected created path in output:\n%s", out)
	}
	if !strings.Contains(out, "fanout validate "+shellQuote(repo)) {
		t.Fatalf("expected next-step validate hint in output:\n%s", out)
	}

	s, err := skill.Parse(filepath.Join(repo, "review-pr"))
	if err != nil {
		t.Fatalf("parse generated skill: %v", err)
	}
	if s.Name != "review-pr" {
		t.Fatalf("skill name = %q, want %q", s.Name, "review-pr")
	}
	if err := s.Validate(); err != nil {
		t.Fatalf("generated skill invalid: %v", err)
	}
	if out, err := execute("validate", repo, "-p", "all"); err != nil {
		t.Fatalf("validate failed on generated skill: %v\n%s", err, out)
	}
}

func TestAddAgent(t *testing.T) {
	repo := t.TempDir()
	out, err := execute("add", "agent", "code-reviewer", repo)
	if err != nil {
		t.Fatalf("add agent failed: %v\n%s", err, out)
	}
	target := filepath.Join(repo, agent.DirName, "code-reviewer.md")
	raw, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read generated agent: %v", err)
	}
	if !strings.Contains(string(raw), "# fanout:") {
		t.Fatalf("expected commented fanout override example in generated agent:\n%s", raw)
	}
	if !strings.Contains(out, "Created ") || !strings.Contains(out, "agents/code-reviewer.md") {
		t.Fatalf("expected created path in output:\n%s", out)
	}
	if !strings.Contains(out, "fanout validate "+shellQuote(repo)) {
		t.Fatalf("expected next-step validate hint in output:\n%s", out)
	}

	a, err := agent.Parse(target)
	if err != nil {
		t.Fatalf("parse generated agent: %v", err)
	}
	if a.Name != "code-reviewer" {
		t.Fatalf("agent name = %q, want %q", a.Name, "code-reviewer")
	}
	if err := a.Validate(); err != nil {
		t.Fatalf("generated agent invalid: %v", err)
	}
	if out, err := execute("validate", repo); err != nil {
		t.Fatalf("validate failed on generated agent: %v\n%s", err, out)
	}

	// Uncommenting the sample fanout override block should also validate cleanly.
	uncommented := strings.ReplaceAll(string(raw), "\n# ", "\n")
	if err := os.WriteFile(target, []byte(uncommented), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := execute("validate", repo); err != nil {
		t.Fatalf("validate failed after uncommenting fanout overrides: %v\n%s", err, out)
	}
}

func TestAddDefaultsRepoToCurrentDirectory(t *testing.T) {
	repo := t.TempDir()
	t.Chdir(repo)

	out, err := execute("add", "skill", "deploy-check")
	if err != nil {
		t.Fatalf("add skill in cwd failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Created deploy-check/SKILL.md\n\nNext:\n  fanout validate\n") {
		t.Fatalf("unexpected cwd skill output:\n%s", out)
	}

	out, err = execute("add", "agent", "security-auditor")
	if err != nil {
		t.Fatalf("add agent in cwd failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Created agents/security-auditor.md\n\nNext:\n  fanout validate\n") {
		t.Fatalf("unexpected cwd agent output:\n%s", out)
	}

	if out, err := execute("validate"); err != nil {
		t.Fatalf("validate in cwd failed: %v\n%s", err, out)
	}
}

func TestAddCustomDescription(t *testing.T) {
	descriptions := []string{
		"Review pull requests for correctness and edge cases.",
		"Review PRs: check edge cases & #1",
		"[Brackets] and {braces}: *special* 'single' \"double\" quotes",
		"true",
		"---",
		"First line.\nSecond line with: colon.",
	}
	for _, desc := range descriptions {
		t.Run(desc, func(t *testing.T) {
			repo := t.TempDir()
			if out, err := execute("add", "skill", "my-skill", repo, "--description", desc); err != nil {
				t.Fatalf("add skill failed: %v\n%s", err, out)
			}
			s, err := skill.Parse(filepath.Join(repo, "my-skill"))
			if err != nil {
				t.Fatalf("parse skill: %v", err)
			}
			if s.Description != desc {
				t.Fatalf("skill description = %q, want %q", s.Description, desc)
			}

			if out, err := execute("add", "agent", "my-agent", repo, "--description", desc); err != nil {
				t.Fatalf("add agent failed: %v\n%s", err, out)
			}
			a, err := agent.Parse(filepath.Join(repo, agent.DirName, "my-agent.md"))
			if err != nil {
				t.Fatalf("parse agent: %v", err)
			}
			if a.Description != desc {
				t.Fatalf("agent description = %q, want %q", a.Description, desc)
			}

			if out, err := execute("validate", repo, "-p", "all"); err != nil {
				t.Fatalf("validate failed: %v\n%s", err, out)
			}
		})
	}
}

func TestAddInvalidDescription(t *testing.T) {
	tooLong := strings.Repeat("a", 1025)
	for _, kind := range []string{"skill", "agent"} {
		for _, desc := range []string{"", "   ", tooLong} {
			t.Run(kind+"_"+desc[:min(len(desc), 8)], func(t *testing.T) {
				repo := t.TempDir()
				if out, err := execute("add", kind, "valid-name", repo, "--description", desc); err == nil {
					t.Fatalf("expected description validation failure for %s, got output:\n%s", kind, out)
				}
				entries, err := os.ReadDir(repo)
				if err != nil {
					t.Fatal(err)
				}
				if len(entries) != 0 {
					t.Fatalf("expected repo to remain untouched on invalid description, found %d entries", len(entries))
				}
			})
		}
	}
}

func TestAddInvalidNames(t *testing.T) {
	invalid := []string{
		"",
		"ReviewPR",
		"review_pr",
		"-review",
		"review-",
		"review--pr",
		"review pr",
		"nested/skill",
		"../escape",
		strings.Repeat("a", 65),
	}
	for _, kind := range []string{"skill", "agent"} {
		for _, name := range invalid {
			t.Run(kind+"_"+name, func(t *testing.T) {
				repo := t.TempDir()
				if out, err := execute("add", kind, name, repo); err == nil {
					t.Fatalf("expected error for invalid %s name %q, got:\n%s", kind, name, out)
				}
				entries, err := os.ReadDir(repo)
				if err != nil {
					t.Fatal(err)
				}
				if len(entries) != 0 {
					t.Fatalf("expected repo to remain untouched on invalid name %q", name)
				}
			})
		}

		// Boundary check: 64-character kebab-case name is allowed.
		maxValid := strings.Repeat("a", 64)
		t.Run(kind+"_max64", func(t *testing.T) {
			repo := t.TempDir()
			if out, err := execute("add", kind, maxValid, repo); err != nil {
				t.Fatalf("expected 64-char %s name to succeed: %v\n%s", kind, err, out)
			}
			if out, err := execute("validate", repo); err != nil {
				t.Fatalf("validate failed for 64-char %s: %v\n%s", kind, err, out)
			}
		})
	}
}

func TestAddRefusesOverwrite(t *testing.T) {
	t.Run("skill existing file", func(t *testing.T) {
		repo := t.TempDir()
		target := filepath.Join(repo, "review-pr", skill.FileName)
		put(t, target, "original skill content")

		out, err := execute("add", "skill", "review-pr", repo)
		if err == nil || !strings.Contains(out, "already exists") {
			t.Fatalf("expected overwrite refusal, got err=%v out=%q", err, out)
		}
		b, err := os.ReadFile(target)
		if err != nil || string(b) != "original skill content" {
			t.Fatalf("existing skill modified: %q, %v", b, err)
		}
	})

	t.Run("agent existing file", func(t *testing.T) {
		repo := t.TempDir()
		target := filepath.Join(repo, agent.DirName, "code-reviewer.md")
		put(t, target, "original agent content")

		out, err := execute("add", "agent", "code-reviewer", repo)
		if err == nil || !strings.Contains(out, "already exists") {
			t.Fatalf("expected overwrite refusal, got err=%v out=%q", err, out)
		}
		b, err := os.ReadFile(target)
		if err != nil || string(b) != "original agent content" {
			t.Fatalf("existing agent modified: %q, %v", b, err)
		}
	})

	t.Run("dangling symlink refused", func(t *testing.T) {
		cases := []struct {
			kind string
			name string
			rel  string
		}{
			{"skill", "review-pr", filepath.Join("review-pr", skill.FileName)},
			{"agent", "code-reviewer", filepath.Join(agent.DirName, "code-reviewer.md")},
		}
		for _, tc := range cases {
			t.Run(tc.kind, func(t *testing.T) {
				repo := t.TempDir()
				linkPath := filepath.Join(repo, tc.rel)
				if err := os.MkdirAll(filepath.Dir(linkPath), 0o755); err != nil {
					t.Fatal(err)
				}
				missingTarget := filepath.Join(t.TempDir(), "missing")
				if err := os.Symlink(missingTarget, linkPath); err != nil {
					t.Fatal(err)
				}
				out, err := execute("add", tc.kind, tc.name, repo)
				if err == nil || !strings.Contains(out, "already exists") {
					t.Fatalf("expected symlink refusal, got err=%v out=%q", err, out)
				}
				if _, err := os.Stat(missingTarget); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("dangling symlink target was created: %v", err)
				}
			})
		}
	})
}

func TestAddRefusesMarketplaceRoot(t *testing.T) {
	mkt := filepath.Join(t.TempDir(), "my-marketplace")
	if out, err := execute("init", mkt, "--marketplace"); err != nil {
		t.Fatalf("init --marketplace failed: %v\n%s", err, out)
	}

	for _, tc := range []struct {
		kind string
		name string
		rel  string
	}{
		{"skill", "review-pr", filepath.Join("review-pr", skill.FileName)},
		{"agent", "code-reviewer", filepath.Join(agent.DirName, "code-reviewer.md")},
	} {
		t.Run(tc.kind+"_at_root", func(t *testing.T) {
			out, err := execute("add", tc.kind, tc.name, mkt)
			if err == nil {
				t.Fatalf("expected marketplace-root refusal for %s, got:\n%s", tc.kind, out)
			}
			wantHint := "fanout add " + tc.kind + " " + tc.name + " plugins/<plugin>"
			if !strings.Contains(out, "marketplace") || !strings.Contains(out, wantHint) {
				t.Fatalf("expected marketplace hint %q in error:\n%s", wantHint, out)
			}
			if _, err := os.Lstat(filepath.Join(mkt, tc.rel)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("add wrote file at marketplace root: %v", err)
			}
		})
	}

	// Targeting a child plugin directory inside the marketplace works and validates.
	childPlugin := filepath.Join(mkt, "plugins", examplePlugin)
	if out, err := execute("add", "skill", "review-pr", childPlugin); err != nil {
		t.Fatalf("add skill in child plugin failed: %v\n%s", err, out)
	}
	if out, err := execute("add", "agent", "code-reviewer", childPlugin); err != nil {
		t.Fatalf("add agent in child plugin failed: %v\n%s", err, out)
	}
	if out, err := execute("validate", mkt); err != nil {
		t.Fatalf("validate marketplace failed after adding skill and agent to child plugin: %v\n%s", err, out)
	}
}
