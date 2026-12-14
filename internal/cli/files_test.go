package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func putExec(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestBundledFilesCopyAndPiManifest(t *testing.T) {
	repo, out := t.TempDir(), t.TempDir()
	put(t, filepath.Join(repo, "hello", "SKILL.md"), "---\nname: hello\ndescription: Hello\n---\n")
	putExec(t, filepath.Join(repo, "bin", "server"), "#!/bin/sh\necho hi\n")
	put(t, filepath.Join(repo, "servers", "docs", "index.js"), "console.log('docs')\n")
	putExec(t, filepath.Join(repo, "tool.sh"), "#!/bin/sh\n")
	put(t, filepath.Join(repo, "mcp.json"), `{"mcpServers":{"srv":{"command":"./bin/server"}}}`)
	put(t, filepath.Join(repo, "fanout.yaml"), "name: demo\nversion: 1.0.0\nfiles:\n  - bin\n  - servers/docs\n  - tool.sh\n")

	if _, err := execute("validate", repo, "-p", "all"); err != nil {
		t.Fatalf("validate failed: %v", err)
	}
	if _, err := execute("build", repo, "-p", "all", "-o", out); err != nil {
		t.Fatalf("build failed: %v", err)
	}

	for _, p := range []string{"agent-plugin", "antigravity", "claude-code", "copilot", "cursor", "gemini-cli", "pi"} {
		srvPath := filepath.Join(out, p, "bin", "server")
		info, err := os.Stat(srvPath)
		if err != nil {
			t.Fatalf("%s: missing bundled dir file: %v", p, err)
		}
		if info.Mode().Perm()&0o100 == 0 {
			t.Errorf("%s: bin/server lost executable bit (%v)", p, info.Mode().Perm())
		}
		if _, err := os.Stat(filepath.Join(out, p, "servers", "docs", "index.js")); err != nil {
			t.Fatalf("%s: missing servers/docs/index.js: %v", p, err)
		}
		toolPath := filepath.Join(out, p, "tool.sh")
		info, err = os.Stat(toolPath)
		if err != nil {
			t.Fatalf("%s: missing single bundled file: %v", p, err)
		}
		if info.Mode().Perm()&0o100 == 0 {
			t.Errorf("%s: tool.sh lost executable bit (%v)", p, info.Mode().Perm())
		}
	}

	// Verify Pi package.json includes bundled paths in "files".
	b, err := os.ReadFile(filepath.Join(out, "pi", "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	var pkg struct {
		Files []string `json:"files"`
	}
	if err := json.Unmarshal(b, &pkg); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"bin", "servers/docs", "tool.sh"} {
		if !slices.Contains(pkg.Files, want) {
			t.Errorf("pi package.json files = %v, missing %q", pkg.Files, want)
		}
	}
}

func TestBundledFilesValidationErrors(t *testing.T) {
	setup := func(t *testing.T) (string, string) {
		t.Helper()
		repo, out := t.TempDir(), t.TempDir()
		put(t, filepath.Join(repo, "hello", "SKILL.md"), "---\nname: hello\ndescription: Hello\n---\n")
		put(t, filepath.Join(repo, "hello", "extra.txt"), "inside skill")
		put(t, filepath.Join(repo, "nested", "subskill", "SKILL.md"), "---\nname: subskill\ndescription: Sub\n---\n")
		put(t, filepath.Join(repo, "bin", "sub", "tool"), "x")
		put(t, filepath.Join(repo, "dist", "artifact.txt"), "built")
		put(t, filepath.Join(repo, ".mcp.json"), "{}")
		put(t, filepath.Join(repo, "mcp_config.json"), "{}")
		put(t, filepath.Join(repo, "skills", "file.txt"), "x")
		put(t, filepath.Join(repo, "package.json"), "{}")
		return repo, out
	}

	for _, tc := range []struct {
		name      string
		filesYAML string
		platforms string
		want      string
	}{
		{"absolute path", "files: [/etc/passwd]\n", "claude-code", "relative slash-separated path"},
		{"parent traversal", "files: [../escape]\n", "claude-code", "must stay inside the repo"},
		{"backslash", "files: ['bin\\\\sub']\n", "claude-code", "relative slash-separated path"},
		{"colon", "files: ['C:bin']\n", "claude-code", "relative slash-separated path"},
		{"dot", "files: ['.']\n", "claude-code", "relative slash-separated path"},
		{"missing path", "files: [does-not-exist]\n", "claude-code", "does-not-exist"},
		{"duplicate", "files: [bin, ./bin]\n", "claude-code", "listed more than once"},
		{"parent child overlap", "files: [bin, bin/sub]\n", "claude-code", "overlap"},
		{"child parent overlap", "files: [bin/sub, bin]\n", "claude-code", "overlap"},
		{"contains skill", "files: [nested]\n", "claude-code", "overlaps skill"},
		{"inside skill", "files: [hello/extra.txt]\n", "claude-code", "overlaps skill"},
		{"inside default exclude dist", "files: [dist/artifact.txt]\n", "claude-code", "excluded directory"},
		{"equals default exclude dist", "files: [dist]\n", "claude-code", "excluded directory"},
		{"collides with .mcp.json", "files: [.mcp.json]\n", "claude-code", "conflicts with reserved path"},
		{"collides with mcp_config.json", "files: [mcp_config.json]\n", "antigravity", "conflicts with reserved path"},
		{"collides with skills", "files: [skills]\n", "claude-code", "conflicts with reserved path"},
		{"package.json rejected for pi", "files: [package.json]\n", "pi", "platform pi"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, out := setup(t)
			put(t, filepath.Join(repo, "fanout.yaml"), tc.filesYAML)
			// Sentinel verifies nothing is overwritten when validation fails.
			sentinel := filepath.Join(out, tc.platforms, "keep.txt")
			put(t, sentinel, "keep me")

			if _, err := execute("validate", repo, "-p", tc.platforms); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("validate: expected %q, got %v", tc.want, err)
			}
			if _, err := execute("build", repo, "--name", "demo", "-p", tc.platforms, "-o", out, "--force"); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("build: expected %q, got %v", tc.want, err)
			}
			if b, err := os.ReadFile(sentinel); err != nil || string(b) != "keep me" {
				t.Fatalf("existing output lost on validation failure: %q, %v", b, err)
			}
		})
	}

	t.Run("package.json accepted for claude-code", func(t *testing.T) {
		repo, out := setup(t)
		put(t, filepath.Join(repo, "fanout.yaml"), "files: [package.json]\n")
		if _, err := execute("validate", repo, "-p", "claude-code"); err != nil {
			t.Fatalf("validate failed: %v", err)
		}
		if _, err := execute("build", repo, "--name", "demo", "-p", "claude-code", "-o", out); err != nil {
			t.Fatalf("build failed: %v", err)
		}
		if _, err := os.Stat(filepath.Join(out, "claude-code", "package.json")); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("collides with custom platform scaffold file", func(t *testing.T) {
		repo, out := setup(t)
		custom := t.TempDir()
		put(t, filepath.Join(custom, "platform.yaml"), "name: custom\n")
		put(t, filepath.Join(custom, "files", "custom-manifest.json.tmpl"), `{}`)
		put(t, filepath.Join(repo, "custom-manifest.json"), `{}`)
		put(t, filepath.Join(repo, "fanout.yaml"), "files: [custom-manifest.json]\n")

		if _, err := execute("validate", repo, "--platform-dir", custom); err == nil || !strings.Contains(err.Error(), "platform custom") {
			t.Fatalf("validate: expected custom scaffold conflict, got %v", err)
		}
		if _, err := execute("build", repo, "--name", "demo", "--platform-dir", custom, "-o", out); err == nil || !strings.Contains(err.Error(), "platform custom") {
			t.Fatalf("build: expected custom scaffold conflict, got %v", err)
		}
	})

	t.Run("overlaps output directory", func(t *testing.T) {
		repo := t.TempDir()
		put(t, filepath.Join(repo, "hello", "SKILL.md"), "---\nname: hello\ndescription: Hello\n---\n")
		put(t, filepath.Join(repo, "out", "file.txt"), "x")
		put(t, filepath.Join(repo, "fanout.yaml"), "files: [out]\n")
		out := filepath.Join(repo, "out")
		if _, err := execute("build", repo, "--name", "demo", "-o", out); err == nil || !strings.Contains(err.Error(), "output directory") {
			t.Fatalf("expected output directory overlap error, got %v", err)
		}
	})
}

func TestMCPPathCrossCheck(t *testing.T) {
	t.Run("unbundled ./bin/x fails with actionable message", func(t *testing.T) {
		repo, out := t.TempDir(), t.TempDir()
		put(t, filepath.Join(repo, "mcp.json"), `{"mcpServers":{"srv":{"command":"./bin/x"}}}`)
		const want = `add it to "files" in fanout.yaml`
		if _, err := execute("validate", repo); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("validate: expected %q, got %v", want, err)
		}
		if _, err := execute("build", repo, "--name", "demo", "-o", out); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("build: expected %q, got %v", want, err)
		}
	})

	t.Run("bundled dir with missing referenced file fails", func(t *testing.T) {
		repo, out := t.TempDir(), t.TempDir()
		put(t, filepath.Join(repo, "bin", "other"), "x")
		put(t, filepath.Join(repo, "fanout.yaml"), "files: [bin]\n")
		put(t, filepath.Join(repo, "mcp.json"), `{"mcpServers":{"srv":{"command":"./bin/missing"}}}`)
		if _, err := execute("validate", repo); err == nil || !strings.Contains(err.Error(), "does not exist") {
			t.Fatalf("validate: expected missing file error, got %v", err)
		}
		if _, err := execute("build", repo, "--name", "demo", "-o", out); err == nil || !strings.Contains(err.Error(), "does not exist") {
			t.Fatalf("build: expected missing file error, got %v", err)
		}
	})

	t.Run("embedded --config=${PLUGIN_ROOT}/cfg.json detected", func(t *testing.T) {
		repo, out := t.TempDir(), t.TempDir()
		put(t, filepath.Join(repo, "mcp.json"), `{"mcpServers":{"srv":{"command":"node","args":["--config=${PLUGIN_ROOT}/cfg.json"]}}}`)
		if _, err := execute("validate", repo); err == nil || !strings.Contains(err.Error(), "${PLUGIN_ROOT}/cfg.json") {
			t.Fatalf("validate: expected embedded path error, got %v", err)
		}
		put(t, filepath.Join(repo, "cfg.json"), "{}")
		put(t, filepath.Join(repo, "fanout.yaml"), "files: [cfg.json]\n")
		if _, err := execute("validate", repo); err != nil {
			t.Fatalf("validate after bundling failed: %v", err)
		}
		if _, err := execute("build", repo, "--name", "demo", "-o", out); err != nil {
			t.Fatalf("build after bundling failed: %v", err)
		}
	})

	t.Run("selected vs unselected skill path", func(t *testing.T) {
		repo, out := t.TempDir(), t.TempDir()
		put(t, filepath.Join(repo, "a", "SKILL.md"), "---\nname: a\ndescription: A\n---\n")
		put(t, filepath.Join(repo, "b", "SKILL.md"), "---\nname: b\ndescription: B\n---\n")
		put(t, filepath.Join(repo, "mcp.json"), `{"mcpServers":{"srv":{"command":"python3","args":["${PLUGIN_ROOT}/skills/a/x.py"]}}}`)

		// Selected by default -> passes without files.
		if _, err := execute("validate", repo); err != nil {
			t.Fatalf("validate selected skill path: %v", err)
		}
		if _, err := execute("build", repo, "--name", "demo", "-o", out); err != nil {
			t.Fatalf("build selected skill path: %v", err)
		}

		// Unselected via --skill b -> fails.
		if _, err := execute("build", repo, "--name", "demo", "--skill", "b", "-o", out, "--force"); err == nil || !strings.Contains(err.Error(), `add it to "files"`) {
			t.Fatalf("expected unselected skill error in build, got %v", err)
		}
		// Unselected via fanout.yaml skills: [b] -> fails in validate too.
		put(t, filepath.Join(repo, "fanout.yaml"), "skills: [b]\n")
		if _, err := execute("validate", repo); err == nil || !strings.Contains(err.Error(), `add it to "files"`) {
			t.Fatalf("expected unselected skill error in validate, got %v", err)
		}
	})

	t.Run("PLUGIN_DATA ignored and cwd dot needs no entry", func(t *testing.T) {
		repo, out := t.TempDir(), t.TempDir()
		put(t, filepath.Join(repo, "mcp.json"), `{"mcpServers":{"srv":{
			"command":"server",
			"cwd":".",
			"args":["${PLUGIN_DATA}/x"],
			"env":{"CACHE":"${PLUGIN_DATA}/cache"}
		}}}`)
		if _, err := execute("validate", repo, "-p", "antigravity,pi"); err != nil {
			t.Fatalf("validate failed: %v", err)
		}
		if _, err := execute("build", repo, "--name", "demo", "-p", "antigravity,pi", "-o", out); err != nil {
			t.Fatalf("build failed: %v", err)
		}
	})
}
