package plugin

import (
	_ "embed"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

//go:embed mcp.ts
var piMCPExtension []byte

var piMCPName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func (m *MCP) piFiles() (MCPFiles, error) {
	if !m.HasServers() {
		return nil, nil
	}
	seen := make(map[string]string, len(m.servers))
	for _, name := range slices.Sorted(maps.Keys(m.servers)) {
		s := m.servers[name]
		if !piMCPName.MatchString(name) {
			return nil, fmt.Errorf("%s: MCP server %q: Pi names must contain only letters, digits, underscores, or hyphens", MCPFileName, name)
		}
		key := strings.ReplaceAll(name, "-", "_")
		if other, ok := seen[key]; ok {
			return nil, fmt.Errorf("%s: MCP server %q: name collides with %q in Pi", MCPFileName, name, other)
		}
		seen[key] = name
		if s.Type == "sse" {
			return nil, fmt.Errorf("%s: MCP server %q: Pi does not support legacy SSE; use a streamable-http endpoint", MCPFileName, name)
		}
		if !validPluginMCPCwd(s.Cwd) {
			return nil, fmt.Errorf("%s: MCP server %q: cwd must stay inside the plugin root or data directory", MCPFileName, name)
		}
	}
	return MCPFiles{{name: MCPFileName, data: m.portable}, {name: "mcp.ts", data: piMCPExtension}}, nil
}
