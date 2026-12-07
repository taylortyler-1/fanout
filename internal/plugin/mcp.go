package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/taylortyler-1/fanout/internal/platform"
)

const (
	MCPFileName = "mcp.json"
	mcpSchema   = "https://agent-plugins.org/schemas/1.0.0/mcp.schema.json"
)

type mcpServer struct {
	Type    string            `json:"type"`
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	Cwd     string            `json:"cwd,omitempty"`
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

// MCP is an optional portable Agent Plugins configuration. Preserve the
// original document for clients that read it directly, including extensions.
type MCP struct {
	source  []byte
	servers map[string]mcpServer
}

func LoadMCP(repo string) (*MCP, error) {
	path := filepath.Join(repo, MCPFileName)
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var doc struct {
		Schema  string               `json:"$schema"`
		Servers map[string]mcpServer `json:"mcpServers"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if doc.Schema != mcpSchema {
		return nil, fmt.Errorf("%s: $schema must be %s", path, mcpSchema)
	}
	if doc.Servers == nil {
		return nil, fmt.Errorf("%s: mcpServers must be an object", path)
	}
	for _, name := range slices.Sorted(maps.Keys(doc.Servers)) {
		if err := doc.Servers[name].validate(); err != nil {
			return nil, fmt.Errorf("%s: MCP server %q: %w", path, name, err)
		}
	}
	return &MCP{source: b, servers: doc.Servers}, nil
}

func (s mcpServer) validate() error {
	switch s.Type {
	case "stdio":
		if strings.TrimSpace(s.Command) == "" || s.URL != "" || s.Headers != nil {
			return errors.New("stdio requires a command and does not accept url or headers")
		}
		if !validMCPCommand(s.Command) {
			return errors.New("command must be a bare executable name or a ./ path inside the plugin")
		}
	case "streamable-http", "sse":
		u, err := url.Parse(s.URL)
		if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || strings.Contains(s.URL, "#") {
			return errors.New("remote servers require an absolute HTTP(S) url without credentials or a fragment")
		}
		if s.Command != "" || s.Args != nil || s.Env != nil || s.Cwd != "" {
			return errors.New("remote servers do not accept command, args, env, or cwd")
		}
	default:
		return errors.New("type must be stdio, streamable-http, or sse")
	}
	return nil
}

func validMCPCommand(command string) bool {
	if strings.ContainsAny(command, `\:`) || command == "." || command == ".." {
		return false
	}
	if !strings.Contains(command, "/") {
		return true
	}
	clean := path.Clean(command)
	return strings.HasPrefix(command, "./") && clean != "." && clean != ".." && !strings.HasPrefix(clean, "../")
}

func (m *MCP) HasServers() bool {
	return m != nil && len(m.servers) > 0
}

// MCPFile is the generated configuration for a platform, or the zero value
// when there is nothing to write.
type MCPFile struct {
	name string
	data []byte
}

func (m *MCP) FileFor(format platform.MCPFormat) (MCPFile, error) {
	if m == nil || format == "" {
		return MCPFile{}, nil
	}
	switch format {
	case platform.MCPAgentPlugin:
		return MCPFile{name: MCPFileName, data: m.source}, nil
	case platform.MCPClaudeCode:
		return m.claudeFile()
	default:
		return MCPFile{}, fmt.Errorf("unknown MCP format %q", format)
	}
}

func (m *MCP) claudeFile() (MCPFile, error) {
	replace := strings.NewReplacer("${PLUGIN_ROOT}", "${CLAUDE_PLUGIN_ROOT}", "${PLUGIN_DATA}", "${CLAUDE_PLUGIN_DATA}").Replace
	servers := make(map[string]mcpServer, len(m.servers))
	for _, name := range slices.Sorted(maps.Keys(m.servers)) {
		s := m.servers[name]
		switch s.Type {
		case "streamable-http":
			s.Type = "http"
		case "stdio":
			if s.Cwd != "" {
				return MCPFile{}, fmt.Errorf("%s: MCP server %q: Claude Code does not support cwd", MCPFileName, name)
			}
			if strings.HasPrefix(s.Command, "./") {
				s.Command = "${CLAUDE_PLUGIN_ROOT}/" + strings.TrimPrefix(s.Command, "./")
			}
			s.Args = slices.Clone(s.Args)
			for i, arg := range s.Args {
				s.Args[i] = replace(arg)
			}
			s.Env = maps.Clone(s.Env)
			for key, value := range s.Env {
				s.Env[key] = replace(value)
			}
		}
		servers[name] = s
	}
	b, err := json.MarshalIndent(struct {
		Servers map[string]mcpServer `json:"mcpServers"`
	}{Servers: servers}, "", "  ")
	if err != nil {
		return MCPFile{}, err
	}
	return MCPFile{name: ".mcp.json", data: append(b, '\n')}, nil
}

func (m MCPFile) Write(dir string) error {
	if m.name == "" {
		return nil
	}
	f, err := os.OpenFile(filepath.Join(dir, m.name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(m.data)
	return errors.Join(err, f.Close())
}
