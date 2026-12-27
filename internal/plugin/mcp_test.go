package plugin

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/taylortyler-1/fanout/internal/platform"
)

func TestLoadMCPAndFormats(t *testing.T) {
	t.Run("missing file returns nil", func(t *testing.T) {
		m, err := LoadMCP(t.TempDir())
		if err != nil || m != nil {
			t.Fatalf("got %v, %v", m, err)
		}
		if m.HasServers() || m.ServerCount() != 0 {
			t.Fatal("nil MCP reported servers")
		}
		files, err := m.FilesFor(platform.MCPAgentPlugin)
		if err != nil || files != nil {
			t.Fatalf("nil FilesFor = %v, %v", files, err)
		}
	})

	t.Run("validation failures", func(t *testing.T) {
		cases := []struct {
			name, json, want string
		}{
			{"null root", `null`, "mcpServers must be an object"},
			{"bad schema type", `{"$schema":123,"mcpServers":{}}`, "$schema must be"},
			{"null mcpServers", `{"mcpServers":null}`, "mcpServers must be an object"},
			{"stdio with url", `{"mcpServers":{"s":{"type":"stdio","command":"cmd","url":"https://example.com"}}}`, "stdio requires a command"},
			{"stdio abs command", `{"mcpServers":{"s":{"command":"/usr/bin/server"}}}`, "command must be a bare executable name"},
			{"stdio backslash", `{"mcpServers":{"s":{"command":"bin\\server"}}}`, "command must be a bare executable name"},
			{"remote with args", `{"mcpServers":{"s":{"url":"https://example.com/mcp","args":["-v"]}}}`, "remote servers do not accept"},
			{"remote with creds", `{"mcpServers":{"s":{"url":"https://user:pass@example.com/mcp"}}}`, "without credentials or a fragment"},
			{"remote with fragment", `{"mcpServers":{"s":{"url":"https://example.com/mcp#frag"}}}`, "without credentials or a fragment"},
			{"unknown type", `{"mcpServers":{"s":{"type":"websocket","url":"https://example.com"}}}`, "type must be"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				dir := t.TempDir()
				writeTestFile(t, filepath.Join(dir, MCPFileName), tc.json, 0o644)
				if _, err := LoadMCP(dir); err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("expected %q, got %v", tc.want, err)
				}
			})
		}
	})

	t.Run("all formats and empty servers", func(t *testing.T) {
		emptyDir := t.TempDir()
		writeTestFile(t, filepath.Join(emptyDir, MCPFileName), `{"mcpServers":{}}`, 0o644)
		emptyMCP, err := LoadMCP(emptyDir)
		if err != nil {
			t.Fatal(err)
		}
		if files, err := emptyMCP.FilesFor(platform.MCPClaudeCode); err != nil || files != nil {
			t.Fatalf("empty servers FilesFor = %v, %v", files, err)
		}

		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, MCPFileName), `{"mcpServers":{
			"local":{"command":"./bin/srv","args":["${PLUGIN_ROOT}/a"],"env":{"K":"${PLUGIN_ROOT}/b"},"cwd":"./"},
			"remote":{"type":"http","url":"https://example.com/mcp"}
		}}`, 0o644)
		m, err := LoadMCP(dir)
		if err != nil {
			t.Fatal(err)
		}
		if m.ServerCount() != 2 {
			t.Fatalf("ServerCount = %d, want 2", m.ServerCount())
		}
		if files, err := m.FilesFor(""); err != nil || files != nil {
			t.Fatalf("empty format FilesFor = %v, %v", files, err)
		}
		if _, err := m.FilesFor("unknown"); err == nil {
			t.Fatal("expected unknown format error")
		}
		for _, format := range []platform.MCPFormat{
			platform.MCPAgentPlugin,
			platform.MCPAntigravity,
			platform.MCPCursor,
			platform.MCPPi,
		} {
			files, err := m.FilesFor(format)
			if err != nil || len(files) == 0 {
				t.Fatalf("FilesFor(%s) = %v, %v", format, files, err)
			}
			out := t.TempDir()
			if err := files.write(out); err != nil {
				t.Fatalf("write(%s): %v", format, err)
			}
			for _, f := range files {
				if _, err := os.Stat(filepath.Join(out, f.name)); err != nil {
					t.Fatalf("missing written file %s: %v", f.name, err)
				}
			}
		}
	})
}

func TestMCPLocalRefs(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, MCPFileName), `{"mcpServers":{
		"a":{
			"command":"./bin/server",
			"cwd":"./work",
			"args":["--config=${PLUGIN_ROOT}/cfg.json","${PLUGIN_DATA}/ignored","${PLUGIN_ROOT}/a:${PLUGIN_ROOT}/b"],
			"env":{"DATA":"${PLUGIN_DATA}/db","FILE":"${PLUGIN_ROOT}/env.txt"}
		},
		"b":{
			"command":"npx",
			"cwd":"."
		},
		"c":{
			"command":"node",
			"cwd":"${PLUGIN_ROOT}/sub"
		},
		"d":{
			"command":"node",
			"cwd":"${PLUGIN_ROOT}"
		},
		"remote":{
			"url":"https://example.com/mcp"
		}
	}}`, 0o644)
	m, err := LoadMCP(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := m.LocalRefs()
	want := []MCPLocalRef{
		{Server: "a", Raw: "./bin/server", Rel: "bin/server"},
		{Server: "a", Raw: "./work", Rel: "work"},
		{Server: "a", Raw: "${PLUGIN_ROOT}/cfg.json", Rel: "cfg.json"},
		{Server: "a", Raw: "${PLUGIN_ROOT}/a", Rel: "a"},
		{Server: "a", Raw: "${PLUGIN_ROOT}/b", Rel: "b"},
		{Server: "a", Raw: "${PLUGIN_ROOT}/env.txt", Rel: "env.txt"},
		{Server: "c", Raw: "${PLUGIN_ROOT}/sub", Rel: "sub"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("LocalRefs():\ngot:  %+v\nwant: %+v", got, want)
	}
}

func TestAntigravityMCPRelativeCommandUsesEnv(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, MCPFileName), `{"mcpServers":{
		"rel-no-args":{"command":"./servers/run.sh"},
		"rel-with-args":{"command":"./servers/run.sh","args":["--root","${PLUGIN_ROOT}"],"cwd":"${PLUGIN_DATA}"},
		"bare":{"command":"node","args":["${PLUGIN_ROOT}/index.js"]}
	}}`, 0o644)
	m, err := LoadMCP(dir)
	if err != nil {
		t.Fatal(err)
	}
	files, err := m.FilesFor(platform.MCPAntigravity)
	if err != nil || len(files) != 1 || files[0].name != "mcp_config.json" {
		t.Fatalf("FilesFor(antigravity) = %v, %v", files, err)
	}
	got := string(files[0].data)
	for _, want := range []string{
		`"command": "env"`,
		`"${PLUGIN_ROOT}/servers/run.sh"`,
		`"command": "node"`,
		`"cwd": "${PLUGIN_DATA}"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("mcp_config.json missing %s:\n%s", want, got)
		}
	}
	if strings.Contains(got, `"command": "${PLUGIN_ROOT}`) || strings.Contains(got, `"command": "${PLUGIN_DATA}`) {
		t.Errorf("antigravity command must not reference ${PLUGIN_ROOT} or ${PLUGIN_DATA}:\n%s", got)
	}
}
