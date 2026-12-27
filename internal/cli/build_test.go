package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/taylortyler-1/fanout/internal/plugin"
	"github.com/taylortyler-1/fanout/internal/skill"
)

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func execute(args ...string) (string, error) {
	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func executeSplit(args ...string) (string, string, error) {
	cmd := NewRootCmd()
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return stdout.String(), stderr.String(), err
}

func TestCLIFlow(t *testing.T) {
	repo := t.TempDir()
	put(t, filepath.Join(repo, "hello", "SKILL.md"), "---\nname: hello\ndescription: Hello world\n---\nInstructions.\n")
	put(t, filepath.Join(repo, "fanout.yaml"), "name: demo\nversion: 1.2.3\n")
	if _, err := execute("validate", repo); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "plugins")
	args := []string{"build", repo, "-p", "all", "-o", out}
	if _, err := execute(args...); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"claude-code", "pi"} {
		if _, err := os.Stat(filepath.Join(out, p, "skills", "hello", "SKILL.md")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := execute(args...); err == nil {
		t.Fatal("expected refusal to overwrite")
	}
	if _, err := execute(append(args, "--force")...); err != nil {
		t.Fatal(err)
	}
	if _, err := execute("build", repo, "-o", out, "--skill", "missing"); err == nil {
		t.Fatal("expected missing skill error")
	}
	if out, err := execute("--version"); err != nil || !strings.Contains(out, version) {
		t.Fatalf("version: %q, %v", out, err)
	}
}

const testMCPSchema = `"$schema":"https://agent-plugins.org/schemas/1.0.0/mcp.schema.json"`

func assertJSONEqual(t *testing.T, label string, gotBytes []byte, wantJSON string) {
	t.Helper()
	var got, want any
	if err := json.Unmarshal(gotBytes, &got); err != nil {
		t.Fatalf("%s: invalid JSON %s: %v", label, gotBytes, err)
	}
	if err := json.Unmarshal([]byte(wantJSON), &want); err != nil {
		t.Fatalf("%s: invalid expected JSON %s: %v", label, wantJSON, err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s:\ngot:  %s\nwant: %s", label, gotBytes, wantJSON)
	}
}

func TestBuildMCP(t *testing.T) {
	repo := t.TempDir()
	put(t, filepath.Join(repo, "hello", "SKILL.md"), "---\nname: hello\ndescription: Hello\n---\n")
	put(t, filepath.Join(repo, "cfg"), "config")
	put(t, filepath.Join(repo, "env"), "env")
	put(t, filepath.Join(repo, "fanout.yaml"), "files: [cfg, env]\n")
	const source = `{` + testMCPSchema + `,"mcpServers":{
		"local":{"type":"stdio","command":"./skills/hello/server","args":["${PLUGIN_ROOT}/cfg"],"env":{"CFG":"${PLUGIN_ROOT}/env"}},
		"remote":{"type":"streamable-http","url":"https://example.com/mcp","headers":{"X-Example":"test"}}
	}}`
	input := filepath.Join(repo, "mcp.json")
	put(t, input, source)
	out := t.TempDir()
	args := []string{"build", repo, "-p", "all", "-o", out}
	if _, err := execute(args...); err != nil {
		t.Fatal(err)
	}
	portable := filepath.Join(out, "agent-plugin", "mcp.json")
	antigravityMCP := filepath.Join(out, "antigravity", "mcp_config.json")
	claudeMCP := filepath.Join(out, "claude-code", ".mcp.json")
	cursorMCP := filepath.Join(out, "cursor", ".mcp.json")
	piConfig := filepath.Join(out, "pi", "mcp.json")
	piExtension := filepath.Join(out, "pi", "mcp.ts")

	if b, err := os.ReadFile(portable); err != nil || string(b) != source {
		t.Fatalf("portable MCP: %s, %v", b, err)
	}
	b, err := os.ReadFile(antigravityMCP)
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, "Antigravity MCP", b, `{"mcpServers":{
		"local":{"command":"env","args":["${PLUGIN_ROOT}/skills/hello/server","${PLUGIN_ROOT}/cfg"],"env":{"CFG":"${PLUGIN_ROOT}/env"}},
		"remote":{"url":"https://example.com/mcp","headers":{"X-Example":"test"}}
	}}`)

	b, err = os.ReadFile(claudeMCP)
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, "Claude MCP", b, `{"mcpServers":{
		"local":{"type":"stdio","command":"${CLAUDE_PLUGIN_ROOT}/skills/hello/server","args":["${CLAUDE_PLUGIN_ROOT}/cfg"],"env":{"CFG":"${CLAUDE_PLUGIN_ROOT}/env"}},
		"remote":{"type":"http","url":"https://example.com/mcp","headers":{"X-Example":"test"}}
	}}`)

	b, err = os.ReadFile(cursorMCP)
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, "Cursor MCP", b, `{"mcpServers":{
		"local":{"type":"stdio","command":"${CURSOR_PLUGIN_ROOT}/skills/hello/server","args":["${CURSOR_PLUGIN_ROOT}/cfg"],"env":{"CFG":"${CURSOR_PLUGIN_ROOT}/env"}},
		"remote":{"type":"http","url":"https://example.com/mcp","headers":{"X-Example":"test"}}
	}}`)

	if b, err := os.ReadFile(piConfig); err != nil || string(b) != source {
		t.Fatalf("Pi MCP: %s, %v", b, err)
	}
	if _, err := os.Stat(piExtension); err != nil {
		t.Fatal(err)
	}
	checkPiMCPManifest(t, out, true)

	if err := os.Remove(input); err != nil {
		t.Fatal(err)
	}
	if _, err := execute(append(args, "--force")...); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{portable, antigravityMCP, claudeMCP, cursorMCP, piConfig, piExtension} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("stale MCP configuration %s: %v", p, err)
		}
	}
	checkPiMCPManifest(t, out, false)
}

func TestBuildMCPPluginData(t *testing.T) {
	repo, out := t.TempDir(), t.TempDir()
	put(t, filepath.Join(repo, "hello", "SKILL.md"), "---\nname: hello\ndescription: Hello\n---\n")
	put(t, filepath.Join(repo, "mcp.json"), `{`+testMCPSchema+`,"mcpServers":{
		"local":{"type":"stdio","command":"./skills/hello/server","args":["${PLUGIN_DATA}/db"],"env":{"CACHE":"${PLUGIN_DATA}/cache"}}
	}}`)
	if _, err := execute("build", repo, "-p", "agent-plugin,antigravity,claude-code,pi", "-o", out); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(out, "antigravity", "mcp_config.json"))
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, "Antigravity PLUGIN_DATA", b, `{"mcpServers":{
		"local":{"command":"env","args":["${PLUGIN_ROOT}/skills/hello/server","${PLUGIN_DATA}/db"],"env":{"CACHE":"${PLUGIN_DATA}/cache"}}
	}}`)
	b, err = os.ReadFile(filepath.Join(out, "claude-code", ".mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, "Claude PLUGIN_DATA", b, `{"mcpServers":{
		"local":{"type":"stdio","command":"${CLAUDE_PLUGIN_ROOT}/skills/hello/server","args":["${CLAUDE_PLUGIN_DATA}/db"],"env":{"CACHE":"${CLAUDE_PLUGIN_DATA}/cache"}}
	}}`)
	if _, err := execute("build", repo, "-p", "cursor", "-o", out); err == nil || !strings.Contains(err.Error(), "Cursor does not support ${PLUGIN_DATA}") {
		t.Fatalf("expected Cursor PLUGIN_DATA error, got %v", err)
	}
}

func TestBuildFlexibleMCP(t *testing.T) {
	repo, out := t.TempDir(), t.TempDir()
	put(t, filepath.Join(repo, "bin", "server"), "#!/bin/sh\n")
	put(t, filepath.Join(repo, "fanout.yaml"), "files: [bin]\n")
	// Standard mcp.json without $schema, omitting type on command/url servers,
	// using "http" alias, and preserving extra server extension fields.
	put(t, filepath.Join(repo, "mcp.json"), `{"mcpServers":{
		"local":{"command":"./bin/server","args":["--stdio"],"extensions":{"x-custom":true}},
		"inferred-remote":{"url":"https://example.com/mcp"},
		"http-remote":{"type":"http","url":"https://example.com/http","headers":{"X-Test":"1"}}
	}}`)
	if got, err := execute("validate", repo); err != nil || !strings.Contains(got, "3 MCP server(s)") {
		t.Fatalf("validate flexible MCP: %q, %v", got, err)
	}
	if _, err := execute("build", repo, "--name", "example", "-p", "all", "-o", out); err != nil {
		t.Fatal(err)
	}
	const wantPortable = `{` + testMCPSchema + `,"mcpServers":{
		"local":{"type":"stdio","command":"./bin/server","args":["--stdio"],"extensions":{"x-custom":true}},
		"inferred-remote":{"type":"streamable-http","url":"https://example.com/mcp"},
		"http-remote":{"type":"streamable-http","url":"https://example.com/http","headers":{"X-Test":"1"}}
	}}`
	for _, p := range []string{
		filepath.Join(out, "agent-plugin", "mcp.json"),
		filepath.Join(out, "pi", "mcp.json"),
	} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		assertJSONEqual(t, p, b, wantPortable)
	}
}

func checkPiMCPManifest(t *testing.T, out string, wantMCP bool) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(out, "pi", "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Files []string `json:"files"`
		Pi    struct {
			Extensions []string `json:"extensions"`
		} `json:"pi"`
	}
	if err := json.Unmarshal(b, &manifest); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(manifest.Files, "mcp.json") != wantMCP ||
		slices.Contains(manifest.Files, "mcp.ts") != wantMCP ||
		slices.Contains(manifest.Pi.Extensions, "./mcp.ts") != wantMCP {
		t.Fatalf("Pi MCP in manifest: want %t, got %s", wantMCP, b)
	}
}

func TestBuildMCPOnly(t *testing.T) {
	repo, out := t.TempDir(), t.TempDir()
	put(t, filepath.Join(repo, "mcp.json"), `{`+testMCPSchema+`,"mcpServers":{"local":{"type":"stdio","command":"server"}}}`)
	if _, err := execute("build", repo, "--name", "example", "-p", "all", "-o", out); err != nil {
		t.Fatal(err)
	}
}

func TestBuildRejectsBadMCPBeforeReplacingOutput(t *testing.T) {
	for _, tc := range []struct{ name, source, want string }{
		{"malformed", `{`, "unexpected end of JSON"},
		{"wrong schema", `{"$schema":"https://example.com/other.json","mcpServers":{}}`, "$schema must be"},
		{"null server", `{"mcpServers":{"bad":null}}`, "must be an object"},
		{"ambiguous omitted type", `{"mcpServers":{"ambiguous":{}}}`, "type must be"},
		{"both command and url", `{"mcpServers":{"both":{"command":"server","url":"https://example.com/mcp"}}}`, "type must be"},
		{"escaping command", `{` + testMCPSchema + `,"mcpServers":{"local":{"type":"stdio","command":"./../server"}}}`, "command must be a bare executable name"},
		{"missing servers", `{` + testMCPSchema + `}`, "mcpServers must be an object"},
		{"missing URL", `{` + testMCPSchema + `,"mcpServers":{"docs":{"type":"streamable-http"}}}`, `MCP server "docs": remote servers require`},
		{"unsupported cwd", `{` + testMCPSchema + `,"mcpServers":{"local":{"type":"stdio","command":"server","cwd":"./skills"}}}`, `MCP server "local": Claude Code does not support cwd`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, out := t.TempDir(), t.TempDir()
			put(t, filepath.Join(repo, "mcp.json"), tc.source)
			put(t, filepath.Join(repo, "hello", "SKILL.md"), "---\nname: hello\ndescription: Hello\n---\n")
			sentinel := filepath.Join(out, "agent-plugin", "existing.txt")
			put(t, sentinel, "keep me")
			if _, err := execute("build", repo, "-p", "agent-plugin,claude-code", "-o", out, "--force"); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
			if b, err := os.ReadFile(sentinel); err != nil || string(b) != "keep me" {
				t.Fatalf("previous output lost: %q, %v", b, err)
			}
		})
	}
}

func TestBuildAntigravityAndCursorMCP(t *testing.T) {
	t.Run("antigravity cwd and sse", func(t *testing.T) {
		repo, out := t.TempDir(), t.TempDir()
		put(t, filepath.Join(repo, "sub", "README.md"), "sub")
		put(t, filepath.Join(repo, "fanout.yaml"), "files: [sub]\n")
		put(t, filepath.Join(repo, "mcp.json"), `{"mcpServers":{
			"rel":{"command":"server","cwd":"./sub"},
			"dot":{"command":"server","cwd":"."},
			"data":{"command":"server","cwd":"${PLUGIN_DATA}/state"}
		}}`)
		if _, err := execute("build", repo, "--name", "example", "-p", "antigravity", "-o", out); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(out, "antigravity", "mcp_config.json"))
		if err != nil {
			t.Fatal(err)
		}
		assertJSONEqual(t, "antigravity cwd", b, `{"mcpServers":{
			"rel":{"command":"server","cwd":"${PLUGIN_ROOT}/sub"},
			"dot":{"command":"server","cwd":"${PLUGIN_ROOT}"},
			"data":{"command":"server","cwd":"${PLUGIN_DATA}/state"}
		}}`)

		put(t, filepath.Join(repo, "mcp.json"), `{"mcpServers":{"legacy":{"type":"sse","url":"https://example.com/sse"}}}`)
		if _, err := execute("build", repo, "--name", "example", "-p", "antigravity", "-o", out, "--force"); err == nil || !strings.Contains(err.Error(), "Antigravity does not support legacy SSE") {
			t.Fatalf("expected Antigravity SSE error, got %v", err)
		}
		put(t, filepath.Join(repo, "mcp.json"), `{"mcpServers":{"bad":{"command":"server","cwd":"./../escape"}}}`)
		if _, err := execute("build", repo, "--name", "example", "-p", "antigravity", "-o", out, "--force"); err == nil || !strings.Contains(err.Error(), "cwd must stay inside") {
			t.Fatalf("expected Antigravity cwd error, got %v", err)
		}
	})

	t.Run("cursor cwd sse and plugin data", func(t *testing.T) {
		repo, out := t.TempDir(), t.TempDir()
		put(t, filepath.Join(repo, "sub", "README.md"), "sub")
		put(t, filepath.Join(repo, "dir", "README.md"), "dir")
		put(t, filepath.Join(repo, "fanout.yaml"), "files: [sub, dir]\n")
		put(t, filepath.Join(repo, "mcp.json"), `{"mcpServers":{
			"rel":{"command":"server","cwd":"./sub"},
			"root":{"command":"server","cwd":"${PLUGIN_ROOT}/dir"},
			"legacy":{"type":"sse","url":"https://example.com/sse"}
		}}`)
		if _, err := execute("build", repo, "--name", "example", "-p", "cursor", "-o", out); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(out, "cursor", ".mcp.json"))
		if err != nil {
			t.Fatal(err)
		}
		assertJSONEqual(t, "cursor cwd and sse", b, `{"mcpServers":{
			"rel":{"type":"stdio","command":"server","cwd":"${CURSOR_PLUGIN_ROOT}/sub"},
			"root":{"type":"stdio","command":"server","cwd":"${CURSOR_PLUGIN_ROOT}/dir"},
			"legacy":{"type":"sse","url":"https://example.com/sse"}
		}}`)

		for _, servers := range []string{
			`"bad":{"command":"server","cwd":"${PLUGIN_DATA}"}`,
			`"bad":{"command":"server","args":["${PLUGIN_DATA}/db"]}`,
			`"bad":{"command":"server","env":{"DIR":"${PLUGIN_DATA}"}}`,
		} {
			put(t, filepath.Join(repo, "mcp.json"), `{"mcpServers":{`+servers+`}}`)
			if _, err := execute("build", repo, "--name", "example", "-p", "cursor", "-o", out, "--force"); err == nil || !strings.Contains(err.Error(), "Cursor does not support ${PLUGIN_DATA}") {
				t.Fatalf("expected Cursor PLUGIN_DATA error for %s, got %v", servers, err)
			}
		}

		put(t, filepath.Join(repo, "mcp.json"), `{"mcpServers":{"bad":{"command":"server","cwd":"${PLUGIN_ROOT}/../escape"}}}`)
		if _, err := execute("build", repo, "--name", "example", "-p", "cursor", "-o", out, "--force"); err == nil || !strings.Contains(err.Error(), "cwd must stay inside") {
			t.Fatalf("expected Cursor cwd error, got %v", err)
		}
	})
}

func TestValidateMCP(t *testing.T) {
	t.Run("mcp only repo", func(t *testing.T) {
		repo := t.TempDir()
		put(t, filepath.Join(repo, "mcp.json"), `{"mcpServers":{"docs":{"url":"https://example.com/mcp"}}}`)
		got, err := execute("validate", repo)
		if err != nil || !strings.Contains(got, "1 MCP server(s)") {
			t.Fatalf("validate MCP-only: %q, %v", got, err)
		}
	})

	t.Run("empty mcpServers without skills fails", func(t *testing.T) {
		repo := t.TempDir()
		put(t, filepath.Join(repo, "mcp.json"), `{"mcpServers":{}}`)
		if _, err := execute("validate", repo); err == nil || !strings.Contains(err.Error(), "at least one server") {
			t.Fatalf("expected empty mcpServers error, got %v", err)
		}
	})

	t.Run("defaults to claude-code when no config or platform flag", func(t *testing.T) {
		repo := t.TempDir()
		put(t, filepath.Join(repo, "sub", "keep"), "ok")
		put(t, filepath.Join(repo, "mcp.json"), `{"mcpServers":{"local":{"command":"server","cwd":"./sub"}}}`)
		if _, err := execute("validate", repo); err == nil || !strings.Contains(err.Error(), "Claude Code does not support cwd") {
			t.Fatalf("expected Claude Code cwd error by default, got %v", err)
		}
		put(t, filepath.Join(repo, "fanout.yaml"), "files: [sub]\n")
		if _, err := execute("validate", repo, "-p", "antigravity"); err != nil {
			t.Fatalf("validate with -p antigravity failed: %v", err)
		}
		put(t, filepath.Join(repo, "fanout.yaml"), "platforms: [antigravity]\nfiles: [sub]\n")
		if _, err := execute("validate", repo); err != nil {
			t.Fatalf("validate with configured antigravity failed: %v", err)
		}
		put(t, filepath.Join(repo, "fanout.yaml"), "platforms: [claude-code]\nfiles: [sub]\n")
		if _, err := execute("validate", repo); err == nil || !strings.Contains(err.Error(), "Claude Code does not support cwd") {
			t.Fatalf("expected configured platform cwd error, got %v", err)
		}
		if _, err := execute("validate", repo, "-p", "antigravity,cursor,pi"); err != nil {
			t.Fatalf("explicit platform override failed: %v", err)
		}
	})

	t.Run("skills-only repo validates with no config", func(t *testing.T) {
		repo := t.TempDir()
		put(t, filepath.Join(repo, "hello", "SKILL.md"), "---\nname: hello\ndescription: Hello\n---\n")
		if got, err := execute("validate", repo); err != nil || !strings.Contains(got, "hello") {
			t.Fatalf("skills-only validate: %q, %v", got, err)
		}
	})

	t.Run("reports both skill and mcp errors", func(t *testing.T) {
		repo := t.TempDir()
		put(t, filepath.Join(repo, "bad-skill", "SKILL.md"), "---\nname: wrong-name\ndescription: Bad\n---\n")
		put(t, filepath.Join(repo, "mcp.json"), `{"mcpServers":{"bad":{"url":"not-a-url"}}}`)
		got, err := execute("validate", repo)
		if err == nil || !strings.Contains(got, "bad-skill") || !strings.Contains(got, "mcp.json") {
			t.Fatalf("expected both errors reported, got %q, %v", got, err)
		}
	})
}

func TestBuildPiMCPTransportAndPaths(t *testing.T) {
	for _, tc := range []struct{ name, servers, want string }{
		{"cwd", `"local":{"type":"stdio","command":"server","cwd":"${PLUGIN_DATA}/cache"}`, ""},
		{"sse", `"legacy":{"type":"sse","url":"https://example.com/sse"}`, `MCP server "legacy": Pi does not support legacy SSE`},
		{"name", `"not.valid":{"type":"stdio","command":"server"}`, "Pi names must contain only"},
		{"collision", `"my-tools":{"type":"stdio","command":"server"},"my_tools":{"type":"stdio","command":"server"}`, "name collides"},
		{"escaping cwd", `"local":{"type":"stdio","command":"server","cwd":"${PLUGIN_DATA}/../other"}`, "cwd must stay inside"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, out := t.TempDir(), t.TempDir()
			put(t, filepath.Join(repo, "mcp.json"), `{`+testMCPSchema+`,"mcpServers":{`+tc.servers+`}}`)
			_, err := execute("build", repo, "--name", "example", "-p", "pi", "-o", out)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				checkPiMCPManifest(t, out, true)
			} else if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}
}

func TestCheckOutputProtectsSources(t *testing.T) {
	repo := t.TempDir()
	skillDir := filepath.Join(repo, "hello")
	put(t, filepath.Join(skillDir, "SKILL.md"), "sentinel")
	bundledDir := filepath.Join(repo, "servers")
	put(t, filepath.Join(bundledDir, "index.js"), "console.log('hi')")
	skills := []*skill.Skill{{Name: "hello", Dir: skillDir}}
	files := []plugin.BundledFile{{Rel: "servers", Source: bundledDir}}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(repo, alias); err != nil {
		t.Fatal(err)
	}
	for _, dst := range []string{
		repo,
		filepath.Dir(repo),
		skillDir,
		filepath.Join(skillDir, "dist", "claude-code"),
		bundledDir,
		filepath.Join(bundledDir, "dist", "claude-code"),
		alias,
		filepath.Join(alias, "hello", "dist", "claude-code"),
		filepath.Join(alias, "servers", "dist", "claude-code"),
	} {
		t.Run(dst, func(t *testing.T) {
			if err := checkOutput(dst, repo, skills, files, nil, true); err == nil {
				t.Fatalf("allowed unsafe output %s", dst)
			}
		})
	}
	if err := checkOutput(filepath.Join(repo, "dist", "claude-code"), repo, skills, files, nil, true); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(skillDir, "SKILL.md")); err != nil || string(b) != "sentinel" {
		t.Fatalf("source modified: %q, %v", b, err)
	}
}

func TestBuildProtectsUnselectedSkills(t *testing.T) {
	for _, fromConfig := range []bool{false, true} {
		for _, alias := range []bool{false, true} {
			name := fmt.Sprintf("config=%t/alias=%t", fromConfig, alias)
			t.Run(name, func(t *testing.T) {
				repo := t.TempDir()
				const source = "---\nname: b\ndescription: B\n---\nKeep me.\n"
				put(t, filepath.Join(repo, "a", "SKILL.md"), "---\nname: a\ndescription: A\n---\n")
				put(t, filepath.Join(repo, "b", "SKILL.md"), source)
				custom := t.TempDir()
				put(t, filepath.Join(custom, "platform.yaml"), "name: b\n")
				put(t, filepath.Join(custom, "files", "README.md"), "scaffold")
				out := repo
				if alias {
					out = filepath.Join(t.TempDir(), "alias")
					if err := os.Symlink(repo, out); err != nil {
						t.Fatal(err)
					}
				}
				// A safe target comes first: preflight must reject the entire build
				// before publishing even that target.
				args := []string{"build", repo, "-p", "pi", "--platform-dir", custom, "--out", out, "--force"}
				if fromConfig {
					put(t, filepath.Join(repo, "fanout.yaml"), "skills: [a]\n")
				} else {
					args = append(args, "--skill", "a")
				}
				if _, err := execute(args...); err == nil || !strings.Contains(err.Error(), "overlaps skill b") {
					t.Fatalf("expected source-overlap refusal, got %v", err)
				}
				if b, err := os.ReadFile(filepath.Join(repo, "b", "SKILL.md")); err != nil || string(b) != source {
					t.Fatalf("unselected source modified: %q, %v", b, err)
				}
				if _, err := os.Stat(filepath.Join(repo, "pi")); !os.IsNotExist(err) {
					t.Fatalf("safe target published before refusal: %v", err)
				}
				stages, err := filepath.Glob(filepath.Join(repo, ".fanout-*"))
				if err != nil || len(stages) != 0 {
					t.Fatalf("staging directories left behind: %v, %v", stages, err)
				}
			})
		}
	}
}

func TestFailedBuildPreservesOutput(t *testing.T) {
	repo := t.TempDir()
	put(t, filepath.Join(repo, "hello", "SKILL.md"), "---\nname: hello\ndescription: Hello\n---\n")
	custom := t.TempDir()
	put(t, filepath.Join(custom, "platform.yaml"), "name: custom\n")
	put(t, filepath.Join(custom, "files", "manifest.json.tmpl"), "not json")
	out := t.TempDir()
	sentinel := filepath.Join(out, "custom", "existing.txt")
	put(t, sentinel, "keep me")
	if _, err := execute("build", repo, "--platform-dir", custom, "-o", out, "--force"); err == nil {
		t.Fatal("expected rendering failure")
	}
	if b, err := os.ReadFile(sentinel); err != nil || string(b) != "keep me" {
		t.Fatalf("previous output lost: %q, %v", b, err)
	}
	stages, err := filepath.Glob(filepath.Join(out, ".fanout-*"))
	if err != nil || len(stages) != 0 {
		t.Fatalf("staging directories left behind: %v, %v", stages, err)
	}
}

func TestInitScaffoldsBuildableRepo(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "My Skills")
	if out, err := execute("init", repo); err != nil || !strings.Contains(out, "fanout build") {
		t.Fatalf("init: %q, %v", out, err)
	}
	cfg, err := os.ReadFile(filepath.Join(repo, "fanout.yaml"))
	if err != nil || !strings.Contains(string(cfg), "name: my-skills\n") {
		t.Fatalf("config: %q, %v", cfg, err)
	}
	out := filepath.Join(t.TempDir(), "plugins")
	got, err := execute("build", repo, "-o", out)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"claude --plugin-dir", "pi -e"} {
		if !strings.Contains(got, want) {
			t.Errorf("build output missing %q:\n%s", want, got)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "pi", "skills", "explain-code", "SKILL.md")); err != nil {
		t.Fatal(err)
	}

	put(t, filepath.Join(repo, "explain-code", "SKILL.md"), "edited")
	if err := os.Remove(filepath.Join(repo, "fanout.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := execute("init", repo); err == nil {
		t.Fatal("expected init to refuse existing skill")
	}
	if b, _ := os.ReadFile(filepath.Join(repo, "explain-code", "SKILL.md")); string(b) != "edited" {
		t.Fatalf("init overwrote skill: %q", b)
	}
	if _, err := os.Stat(filepath.Join(repo, "fanout.yaml")); !os.IsNotExist(err) {
		t.Fatal("init wrote files after refusing")
	}
}

func TestMCPSkipWarning(t *testing.T) {
	custom := t.TempDir()
	put(t, filepath.Join(custom, "platform.yaml"), "name: my-client\n")
	put(t, filepath.Join(custom, "files", "README.md"), "scaffold\n")

	t.Run("warns on stderr when custom platform has no mcpFormat", func(t *testing.T) {
		repo, out := t.TempDir(), t.TempDir()
		put(t, filepath.Join(repo, "hello", "SKILL.md"), "---\nname: hello\ndescription: Hello\n---\n")
		put(t, filepath.Join(repo, "mcp.json"), `{"mcpServers":{
			"a":{"url":"https://example.com/a"},
			"b":{"url":"https://example.com/b"}
		}}`)
		const wantWarn = "warning: my-client: skipping 2 MCP server(s); my-client does not package MCP servers"

		stdout, stderr, err := executeSplit("validate", repo, "--platform-dir", custom)
		if err != nil {
			t.Fatalf("validate failed: %v", err)
		}
		if !strings.Contains(stderr, wantWarn) {
			t.Fatalf("validate stderr missing warning:\n%s", stderr)
		}
		if strings.Contains(stdout, "warning:") {
			t.Fatalf("validate wrote warning to stdout:\n%s", stdout)
		}

		stdout, stderr, err = executeSplit("build", repo, "--name", "demo", "--platform-dir", custom, "-o", out)
		if err != nil {
			t.Fatalf("build failed: %v", err)
		}
		if !strings.Contains(stderr, wantWarn) {
			t.Fatalf("build stderr missing warning:\n%s", stderr)
		}
		if strings.Contains(stdout, "warning:") {
			t.Fatalf("build wrote warning to stdout:\n%s", stdout)
		}
	})

	t.Run("no warning when mcp.json is absent or empty", func(t *testing.T) {
		repo, out := t.TempDir(), t.TempDir()
		put(t, filepath.Join(repo, "hello", "SKILL.md"), "---\nname: hello\ndescription: Hello\n---\n")

		_, stderr, err := executeSplit("validate", repo, "--platform-dir", custom)
		if err != nil || stderr != "" {
			t.Fatalf("absent mcp.json validate: stderr=%q, err=%v", stderr, err)
		}
		_, stderr, err = executeSplit("build", repo, "--name", "demo", "--platform-dir", custom, "-o", out)
		if err != nil || stderr != "" {
			t.Fatalf("absent mcp.json build: stderr=%q, err=%v", stderr, err)
		}

		put(t, filepath.Join(repo, "mcp.json"), `{"mcpServers":{}}`)
		_, stderr, err = executeSplit("validate", repo, "--platform-dir", custom)
		if err != nil || stderr != "" {
			t.Fatalf("empty mcp.json validate: stderr=%q, err=%v", stderr, err)
		}
		_, stderr, err = executeSplit("build", repo, "--name", "demo", "--platform-dir", custom, "-o", out, "--force")
		if err != nil || stderr != "" {
			t.Fatalf("empty mcp.json build: stderr=%q, err=%v", stderr, err)
		}
	})

	t.Run("no warning for builtin platforms", func(t *testing.T) {
		repo, out := t.TempDir(), t.TempDir()
		put(t, filepath.Join(repo, "hello", "SKILL.md"), "---\nname: hello\ndescription: Hello\n---\n")
		put(t, filepath.Join(repo, "mcp.json"), `{"mcpServers":{"docs":{"url":"https://example.com/mcp"}}}`)

		_, stderr, err := executeSplit("validate", repo, "-p", "all")
		if err != nil || stderr != "" {
			t.Fatalf("builtins validate: stderr=%q, err=%v", stderr, err)
		}
		_, stderr, err = executeSplit("build", repo, "--name", "demo", "-p", "all", "-o", out)
		if err != nil || stderr != "" {
			t.Fatalf("builtins build: stderr=%q, err=%v", stderr, err)
		}
	})
}

func TestEmptyCollectionRule(t *testing.T) {
	custom := t.TempDir()
	put(t, filepath.Join(custom, "platform.yaml"), "name: my-client\n")
	put(t, filepath.Join(custom, "files", "README.md"), "scaffold\n")

	t.Run("mcp-only with non-MCP target fails in build and validate", func(t *testing.T) {
		repo, out := t.TempDir(), t.TempDir()
		put(t, filepath.Join(repo, "mcp.json"), `{"mcpServers":{"docs":{"url":"https://example.com/mcp"}}}`)

		if _, err := execute("validate", repo, "--platform-dir", custom); err == nil || !strings.Contains(err.Error(), "my-client") {
			t.Fatalf("expected non-MCP target error in validate, got %v", err)
		}
		if _, err := execute("build", repo, "--name", "demo", "-p", "claude-code", "--platform-dir", custom, "-o", out); err == nil || !strings.Contains(err.Error(), "my-client") {
			t.Fatalf("expected non-MCP target error in build, got %v", err)
		}
		if entries, err := os.ReadDir(out); err != nil || len(entries) != 0 {
			t.Fatalf("build wrote output despite empty-target error: %v, %v", entries, err)
		}
	})

	t.Run("empty mcpServers without skills fails in build", func(t *testing.T) {
		repo, out := t.TempDir(), t.TempDir()
		put(t, filepath.Join(repo, "mcp.json"), `{"mcpServers":{}}`)
		if _, err := execute("build", repo, "--name", "demo", "-o", out); err == nil || !strings.Contains(err.Error(), "at least one server") {
			t.Fatalf("expected empty mcpServers error in build, got %v", err)
		}
	})

	t.Run("no skills and no mcp fails in build and validate", func(t *testing.T) {
		repo, out := t.TempDir(), t.TempDir()
		if _, err := execute("validate", repo); err == nil || !strings.Contains(err.Error(), "no skills found") {
			t.Fatalf("expected no skills error in validate, got %v", err)
		}
		if _, err := execute("build", repo, "--name", "demo", "-o", out); err == nil || !strings.Contains(err.Error(), "no skills found") {
			t.Fatalf("expected no skills error in build, got %v", err)
		}
	})
}
