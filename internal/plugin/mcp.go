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
// original document for clients that read it directly when it already conforms
// to the portable schema, and normalize standard mcp.json inputs otherwise.
type MCP struct {
	portable []byte
	servers  map[string]mcpServer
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
	var rawDoc map[string]json.RawMessage
	if err := json.Unmarshal(b, &rawDoc); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if rawDoc == nil {
		return nil, fmt.Errorf("%s: mcpServers must be an object", path)
	}

	alreadyPortable := false
	if rawSchema, ok := rawDoc["$schema"]; ok {
		var schema string
		if err := json.Unmarshal(rawSchema, &schema); err != nil || schema != mcpSchema {
			return nil, fmt.Errorf("%s: $schema must be %s", path, mcpSchema)
		}
		alreadyPortable = true
	}

	rawServersBytes, ok := rawDoc["mcpServers"]
	if !ok {
		return nil, fmt.Errorf("%s: mcpServers must be an object", path)
	}
	var rawServers map[string]json.RawMessage
	if err := json.Unmarshal(rawServersBytes, &rawServers); err != nil || rawServers == nil {
		return nil, fmt.Errorf("%s: mcpServers must be an object", path)
	}

	servers := make(map[string]mcpServer, len(rawServers))
	for _, name := range slices.Sorted(maps.Keys(rawServers)) {
		var rawServer map[string]json.RawMessage
		if err := json.Unmarshal(rawServers[name], &rawServer); err != nil || rawServer == nil {
			return nil, fmt.Errorf("%s: MCP server %q: must be an object", path, name)
		}
		var s mcpServer
		if err := json.Unmarshal(rawServers[name], &s); err != nil {
			return nil, fmt.Errorf("%s: MCP server %q: %w", path, name, err)
		}
		rawType := s.Type
		switch s.Type {
		case "":
			switch {
			case strings.TrimSpace(s.Command) != "" && s.URL == "":
				s.Type = "stdio"
			case s.URL != "" && strings.TrimSpace(s.Command) == "":
				s.Type = "streamable-http"
			default:
				return nil, fmt.Errorf("%s: MCP server %q: type must be stdio, streamable-http, http, or sse (or set command or url)", path, name)
			}
		case "http":
			s.Type = "streamable-http"
		}
		if err := s.validate(); err != nil {
			return nil, fmt.Errorf("%s: MCP server %q: %w", path, name, err)
		}
		if rawType != s.Type {
			alreadyPortable = false
			typeJSON, err := json.Marshal(s.Type)
			if err != nil {
				return nil, err
			}
			rawServer["type"] = typeJSON
			serverJSON, err := json.Marshal(rawServer)
			if err != nil {
				return nil, err
			}
			rawServers[name] = serverJSON
		}
		servers[name] = s
	}

	portable := b
	if !alreadyPortable {
		schemaJSON, err := json.Marshal(mcpSchema)
		if err != nil {
			return nil, err
		}
		rawDoc["$schema"] = schemaJSON
		serversJSON, err := json.Marshal(rawServers)
		if err != nil {
			return nil, err
		}
		rawDoc["mcpServers"] = serversJSON
		portable, err = json.MarshalIndent(rawDoc, "", "  ")
		if err != nil {
			return nil, err
		}
		portable = append(portable, '\n')
	}
	return &MCP{portable: portable, servers: servers}, nil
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
		return errors.New("type must be stdio, streamable-http, http, or sse")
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

func (m *MCP) ServerCount() int {
	if m == nil {
		return 0
	}
	return len(m.servers)
}

// MCPLocalRef is a plugin-relative path referenced by a stdio MCP server.
type MCPLocalRef struct {
	Server string
	Raw    string
	Rel    string
}

// LocalRefs returns every plugin-relative path referenced by stdio servers in
// command (./...), cwd (./... or ${PLUGIN_ROOT}/...), and args or env
// (${PLUGIN_ROOT}/...). ${PLUGIN_DATA} references are never included.
func (m *MCP) LocalRefs() []MCPLocalRef {
	if !m.HasServers() {
		return nil
	}
	var refs []MCPLocalRef
	for _, name := range slices.Sorted(maps.Keys(m.servers)) {
		s := m.servers[name]
		if s.Type != "stdio" {
			continue
		}
		if after, ok := strings.CutPrefix(s.Command, "./"); ok {
			refs = append(refs, MCPLocalRef{
				Server: name,
				Raw:    s.Command,
				Rel:    path.Clean(after),
			})
		}
		for _, prefix := range []string{"./", "${PLUGIN_ROOT}/"} {
			if after, ok := strings.CutPrefix(s.Cwd, prefix); ok {
				clean := path.Clean(after)
				if clean != "." {
					refs = append(refs, MCPLocalRef{
						Server: name,
						Raw:    s.Cwd,
						Rel:    clean,
					})
				}
				break
			}
		}
		for _, arg := range s.Args {
			for _, rawRel := range extractPluginRootRefs(arg) {
				clean := path.Clean(rawRel)
				if clean != "." {
					refs = append(refs, MCPLocalRef{
						Server: name,
						Raw:    "${PLUGIN_ROOT}/" + rawRel,
						Rel:    clean,
					})
				}
			}
		}
		for _, key := range slices.Sorted(maps.Keys(s.Env)) {
			for _, rawRel := range extractPluginRootRefs(s.Env[key]) {
				clean := path.Clean(rawRel)
				if clean != "." {
					refs = append(refs, MCPLocalRef{
						Server: name,
						Raw:    "${PLUGIN_ROOT}/" + rawRel,
						Rel:    clean,
					})
				}
			}
		}
	}
	return refs
}

func extractPluginRootRefs(val string) []string {
	const prefix = "${PLUGIN_ROOT}/"
	var out []string
	for i := 0; i < len(val); {
		idx := strings.Index(val[i:], prefix)
		if idx < 0 {
			break
		}
		start := i + idx + len(prefix)
		end := start
		for end < len(val) && isPluginRootPathChar(val[end]) {
			end++
		}
		if end > start {
			out = append(out, val[start:end])
		}
		i = end
	}
	return out
}

func isPluginRootPathChar(c byte) bool {
	return c > ' ' && !strings.ContainsRune("\"'`:;,()[]{}$\\", rune(c))
}

// MCPFiles holds the configuration and any loader required by a platform.
// A nil slice means no MCP artifacts should be written.
type MCPFiles []mcpFile

type mcpFile struct {
	name string
	data []byte
}

func (m *MCP) FilesFor(format platform.MCPFormat) (MCPFiles, error) {
	if !m.HasServers() || format == "" {
		return nil, nil
	}
	switch format {
	case platform.MCPAgentPlugin:
		return MCPFiles{{name: MCPFileName, data: m.portable}}, nil
	case platform.MCPAntigravity:
		return m.antigravityFiles()
	case platform.MCPClaudeCode:
		return m.claudeFiles()
	case platform.MCPCursor:
		return m.cursorFiles()
	case platform.MCPGeminiCLI:
		return m.geminiFiles()
	case platform.MCPPi:
		return m.piFiles()
	default:
		return nil, fmt.Errorf("unknown MCP format %q", format)
	}
}

type antigravityMCPServer struct {
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	Cwd     string            `json:"cwd,omitempty"`
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

func (m *MCP) antigravityFiles() (MCPFiles, error) {
	servers := make(map[string]antigravityMCPServer, len(m.servers))
	for _, name := range slices.Sorted(maps.Keys(m.servers)) {
		s := m.servers[name]
		switch s.Type {
		case "sse":
			return nil, fmt.Errorf("%s: MCP server %q: Antigravity does not support legacy SSE; use a streamable-http endpoint", MCPFileName, name)
		case "streamable-http":
			servers[name] = antigravityMCPServer{
				URL:     s.URL,
				Headers: maps.Clone(s.Headers),
			}
		case "stdio":
			if !validPluginMCPCwd(s.Cwd) {
				return nil, fmt.Errorf("%s: MCP server %q: cwd must stay inside the plugin root or data directory", MCPFileName, name)
			}
			cmd := s.Command
			args := slices.Clone(s.Args)
			if after, ok := strings.CutPrefix(cmd, "./"); ok {
				// Antigravity expands ${PLUGIN_ROOT} in args, env, and cwd, but not in
				// command. Invoke plugin-relative executables via env so the expanded
				// path lives in args and continues to work with any configured cwd.
				cmd = "env"
				args = append([]string{"${PLUGIN_ROOT}/" + after}, args...)
			}
			servers[name] = antigravityMCPServer{
				Command: cmd,
				Args:    args,
				Env:     maps.Clone(s.Env),
				Cwd:     anchorPluginCwd(s.Cwd, "${PLUGIN_ROOT}"),
			}
		}
	}
	b, err := json.MarshalIndent(struct {
		Servers map[string]antigravityMCPServer `json:"mcpServers"`
	}{Servers: servers}, "", "  ")
	if err != nil {
		return nil, err
	}
	return MCPFiles{{name: "mcp_config.json", data: append(b, '\n')}}, nil
}

func (m *MCP) cursorFiles() (MCPFiles, error) {
	replace := strings.NewReplacer("${PLUGIN_ROOT}", "${CURSOR_PLUGIN_ROOT}").Replace
	servers := make(map[string]mcpServer, len(m.servers))
	for _, name := range slices.Sorted(maps.Keys(m.servers)) {
		s := m.servers[name]
		switch s.Type {
		case "streamable-http":
			s.Type = "http"
		case "stdio":
			if usesPluginData(s) {
				return nil, fmt.Errorf("%s: MCP server %q: Cursor does not support ${PLUGIN_DATA}", MCPFileName, name)
			}
			if !validPluginMCPCwd(s.Cwd) {
				return nil, fmt.Errorf("%s: MCP server %q: cwd must stay inside the plugin root", MCPFileName, name)
			}
			if strings.HasPrefix(s.Command, "./") {
				s.Command = "${CURSOR_PLUGIN_ROOT}/" + strings.TrimPrefix(s.Command, "./")
			}
			s.Cwd = replace(anchorPluginCwd(s.Cwd, "${CURSOR_PLUGIN_ROOT}"))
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
		return nil, err
	}
	return MCPFiles{{name: ".mcp.json", data: append(b, '\n')}}, nil
}

func usesPluginData(s mcpServer) bool {
	if strings.Contains(s.Cwd, "${PLUGIN_DATA}") {
		return true
	}
	if slices.ContainsFunc(s.Args, func(a string) bool { return strings.Contains(a, "${PLUGIN_DATA}") }) {
		return true
	}
	for _, v := range s.Env {
		if strings.Contains(v, "${PLUGIN_DATA}") {
			return true
		}
	}
	return false
}

func anchorPluginCwd(cwd, rootVar string) string {
	if cwd == "." {
		return rootVar
	}
	if rel, ok := strings.CutPrefix(cwd, "./"); ok {
		clean := path.Clean(rel)
		if clean == "." {
			return rootVar
		}
		return rootVar + "/" + clean
	}
	return cwd
}

func validPluginMCPCwd(cwd string) bool {
	if cwd == "" || cwd == "." || cwd == "${PLUGIN_ROOT}" || cwd == "${PLUGIN_DATA}" {
		return true
	}
	for _, prefix := range []string{"./", "${PLUGIN_ROOT}/", "${PLUGIN_DATA}/"} {
		if rel, ok := strings.CutPrefix(cwd, prefix); ok {
			clean := path.Clean(rel)
			return !strings.ContainsAny(rel, `\:$`) && !strings.HasPrefix(rel, "/") && clean != ".." && !strings.HasPrefix(clean, "../")
		}
	}
	return false
}

func (m *MCP) claudeFiles() (MCPFiles, error) {
	replace := strings.NewReplacer("${PLUGIN_ROOT}", "${CLAUDE_PLUGIN_ROOT}", "${PLUGIN_DATA}", "${CLAUDE_PLUGIN_DATA}").Replace
	servers := make(map[string]mcpServer, len(m.servers))
	for _, name := range slices.Sorted(maps.Keys(m.servers)) {
		s := m.servers[name]
		switch s.Type {
		case "streamable-http":
			s.Type = "http"
		case "stdio":
			if s.Cwd != "" {
				return nil, fmt.Errorf("%s: MCP server %q: Claude Code does not support cwd", MCPFileName, name)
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
		return nil, err
	}
	return MCPFiles{{name: ".mcp.json", data: append(b, '\n')}}, nil
}

type geminiMCPServer struct {
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	Cwd     string            `json:"cwd,omitempty"`
	HTTPURL string            `json:"httpUrl,omitempty"`
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

func (m *MCP) geminiFiles() (MCPFiles, error) {
	replace := strings.NewReplacer("${PLUGIN_ROOT}", "${extensionPath}").Replace
	servers := make(map[string]geminiMCPServer, len(m.servers))
	for _, name := range slices.Sorted(maps.Keys(m.servers)) {
		s := m.servers[name]
		switch s.Type {
		case "streamable-http":
			servers[name] = geminiMCPServer{
				HTTPURL: s.URL,
				Headers: maps.Clone(s.Headers),
			}
		case "sse":
			servers[name] = geminiMCPServer{
				URL:     s.URL,
				Headers: maps.Clone(s.Headers),
			}
		case "stdio":
			if usesPluginData(s) {
				return nil, fmt.Errorf("%s: MCP server %q: Gemini CLI does not support ${PLUGIN_DATA}", MCPFileName, name)
			}
			if !validPluginMCPCwd(s.Cwd) {
				return nil, fmt.Errorf("%s: MCP server %q: cwd must stay inside the plugin root", MCPFileName, name)
			}
			cmd := s.Command
			if strings.HasPrefix(cmd, "./") {
				cmd = "${extensionPath}/" + strings.TrimPrefix(cmd, "./")
			}
			args := slices.Clone(s.Args)
			for i, arg := range args {
				args[i] = replace(arg)
			}
			env := maps.Clone(s.Env)
			for key, value := range env {
				env[key] = replace(value)
			}
			servers[name] = geminiMCPServer{
				Command: cmd,
				Args:    args,
				Env:     env,
				Cwd:     replace(anchorPluginCwd(s.Cwd, "${extensionPath}")),
			}
		}
	}
	b, err := json.MarshalIndent(servers, "  ", "  ")
	if err != nil {
		return nil, err
	}
	// Empty name marks inline MCP config rendered into gemini-extension.json.
	return MCPFiles{{name: "", data: b}}, nil
}

func (files MCPFiles) inlineJSON() string {
	for _, file := range files {
		if file.name == "" {
			return string(file.data)
		}
	}
	return ""
}

func (files MCPFiles) write(dir string) error {
	for _, file := range files {
		if file.name == "" {
			continue
		}
		f, err := os.OpenFile(filepath.Join(dir, file.name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return err
		}
		_, err = f.Write(file.data)
		if err := errors.Join(err, f.Close()); err != nil {
			return fmt.Errorf("%s: %w", file.name, err)
		}
	}
	return nil
}
