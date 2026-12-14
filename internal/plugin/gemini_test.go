package plugin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/taylortyler-1/fanout/internal/agent"
	"github.com/taylortyler-1/fanout/internal/platform"
	"github.com/taylortyler-1/fanout/internal/skill"
)

func TestGeminiCLIMCPAndManifest(t *testing.T) {
	repo := t.TempDir()
	writeTestFile(t, filepath.Join(repo, MCPFileName), `{
  "mcpServers": {
    "remote": {
      "type": "streamable-http",
      "url": "https://example.com/mcp",
      "headers": { "X-Env": "dev" }
    },
    "legacy": {
      "type": "sse",
      "url": "https://example.com/sse"
    },
    "local": {
      "type": "stdio",
      "command": "./bin/server",
      "args": ["--cfg", "${PLUGIN_ROOT}/cfg.json"],
      "env": { "ROOT": "${PLUGIN_ROOT}/data" },
      "cwd": "./servers"
    }
  }
}`, 0o644)

	mcp, err := LoadMCP(repo)
	if err != nil {
		t.Fatal(err)
	}
	p, err := platform.Lookup("gemini-cli")
	if err != nil {
		t.Fatal(err)
	}
	mcpFiles, err := mcp.FilesFor(p.MCPFormat)
	if err != nil {
		t.Fatal(err)
	}

	s := testSkill(t)
	a := &agent.Agent{Name: "reviewer", Description: "Reviews code.", Body: "Review.\n"}
	out := t.TempDir()
	meta := Metadata{Name: "demo", Version: "1.2.3", Description: "Demo extension"}
	if err := BuildWithAssets(p, meta, []*skill.Skill{s}, Assets{MCP: mcpFiles, Agents: []*agent.Agent{a}}, out); err != nil {
		t.Fatal(err)
	}

	b, err := os.ReadFile(filepath.Join(out, "gemini-extension.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Name        string                     `json:"name"`
		Version     string                     `json:"version"`
		Description string                     `json:"description"`
		MCPServers  map[string]geminiMCPServer `json:"mcpServers"`
	}
	if err := json.Unmarshal(b, &manifest); err != nil {
		t.Fatalf("invalid gemini-extension.json: %v\n%s", err, b)
	}
	if manifest.Name != "demo" || manifest.Version != "1.2.3" || manifest.Description != "Demo extension" {
		t.Fatalf("unexpected manifest metadata: %+v", manifest)
	}
	if got := manifest.MCPServers["remote"]; got.HTTPURL != "https://example.com/mcp" || got.URL != "" || got.Headers["X-Env"] != "dev" {
		t.Fatalf("unexpected remote server: %+v", got)
	}
	if got := manifest.MCPServers["legacy"]; got.URL != "https://example.com/sse" || got.HTTPURL != "" {
		t.Fatalf("unexpected sse server: %+v", got)
	}
	local := manifest.MCPServers["local"]
	if local.Command != "${extensionPath}/bin/server" || local.Cwd != "${extensionPath}/servers" ||
		len(local.Args) != 2 || local.Args[1] != "${extensionPath}/cfg.json" ||
		local.Env["ROOT"] != "${extensionPath}/data" {
		t.Fatalf("unexpected stdio server: %+v", local)
	}
	if _, err := os.Stat(filepath.Join(out, "agents", "reviewer.md")); err != nil {
		t.Fatalf("missing agent file: %v", err)
	}
}

func TestGeminiCLIRejectsPluginData(t *testing.T) {
	repo := t.TempDir()
	writeTestFile(t, filepath.Join(repo, MCPFileName), `{
  "mcpServers": {
    "local": {
      "type": "stdio",
      "command": "node",
      "args": ["${PLUGIN_DATA}/db"]
    }
  }
}`, 0o644)
	mcp, err := LoadMCP(repo)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mcp.FilesFor(platform.MCPGeminiCLI); err == nil || !strings.Contains(err.Error(), "Gemini CLI does not support ${PLUGIN_DATA}") {
		t.Fatalf("expected ${PLUGIN_DATA} error, got: %v", err)
	}
}
