// Package platform defines plugin targets. Each platform is a directory
// containing a platform.yaml descriptor and a files/ tree of Go text
// templates (*.tmpl) and static files that make up the plugin scaffold.
package platform

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed all:platforms
var builtinFS embed.FS

const (
	descriptorFile = "platform.yaml"
	filesDir       = "files"
	marketplaceDir = "marketplace"
	templateExt    = ".tmpl"
)

var nameRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// MCPFormat selects the plugin's MCP configuration format. The zero value
// means the platform does not package MCP servers.
type MCPFormat string

const (
	MCPAgentPlugin MCPFormat = "agent-plugin"
	MCPAntigravity MCPFormat = "antigravity"
	MCPClaudeCode  MCPFormat = "claude-code"
	MCPCursor      MCPFormat = "cursor"
	MCPGeminiCLI   MCPFormat = "gemini-cli"
	MCPPi          MCPFormat = "pi"
)

// FileNames returns the plugin-relative paths written for this MCP format.
func (f MCPFormat) FileNames() []string {
	switch f {
	case MCPAgentPlugin:
		return []string{"mcp.json"}
	case MCPAntigravity:
		return []string{"mcp_config.json"}
	case MCPClaudeCode, MCPCursor:
		return []string{".mcp.json"}
	case MCPGeminiCLI:
		// MCP servers are embedded inline in gemini-extension.json.
		return nil
	case MCPPi:
		return []string{"mcp.json", "mcp.ts"}
	default:
		return nil
	}
}

// Platform describes how to package skills and MCP servers for one agent platform.
type Platform struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	// SkillsDir is where skill directories are copied, relative to the
	// plugin root.
	SkillsDir string `yaml:"skillsDir"`
	// AgentsDir is where subagent Markdown files are written, relative to the
	// plugin root. Empty means the platform does not package subagents.
	AgentsDir string `yaml:"agentsDir"`
	// AgentsExt is the filename extension for written subagent files
	// (defaults to ".md" when AgentsDir is set, e.g. ".agent.md" for Copilot).
	AgentsExt string `yaml:"agentsExt"`
	// AgentsIgnoredFields lists frontmatter fields that the platform ignores
	// for plugin-bundled subagents, so fanout can reject them early.
	AgentsIgnoredFields []string `yaml:"agentsIgnoredFields"`
	// IconPath is the optional destination path for a configured collection
	// icon, relative to the plugin root.
	IconPath  string    `yaml:"iconPath"`
	MCPFormat MCPFormat `yaml:"mcpFormat"`
	// MarketplaceManifest is the optional marketplace-root-relative path to
	// the JSON catalog rendered from marketplace/.
	MarketplaceManifest string `yaml:"marketplaceManifest"`
	// StandaloneMarketplace renders MarketplaceFiles into standalone
	// single-plugin builds with a single entry at source "./".
	StandaloneMarketplace bool `yaml:"standaloneMarketplace"`

	// Files is the scaffold tree rendered into the plugin root.
	Files fs.FS `yaml:"-"`
	// MarketplaceFiles is the optional scaffold tree rendered into a marketplace root.
	MarketplaceFiles fs.FS `yaml:"-"`
}

// SupportsMarketplace reports whether this platform generates a marketplace catalog.
func (p *Platform) SupportsMarketplace() bool {
	return p.MarketplaceManifest != "" && p.MarketplaceFiles != nil
}

// Load reads a platform from fsys, which is rooted at the platform directory.
func Load(fsys fs.FS) (*Platform, error) {
	b, err := fs.ReadFile(fsys, descriptorFile)
	if err != nil {
		return nil, err
	}
	var p Platform
	dec := yaml.NewDecoder(strings.NewReader(string(b)))
	dec.KnownFields(true)
	if err := dec.Decode(&p); err != nil {
		return nil, fmt.Errorf("%s: %w", descriptorFile, err)
	}
	if !nameRE.MatchString(p.Name) {
		return nil, fmt.Errorf("%s: name must be kebab-case (lowercase letters, digits, hyphens)", descriptorFile)
	}
	if p.Name == "all" {
		return nil, fmt.Errorf("%s: name %q is reserved", descriptorFile, p.Name)
	}
	if p.SkillsDir == "" {
		p.SkillsDir = "skills"
	}
	if !validPluginPath(p.SkillsDir) {
		return nil, fmt.Errorf("%s: skillsDir %q must be a relative path inside the plugin", descriptorFile, p.SkillsDir)
	}
	if p.AgentsDir != "" {
		if !validPluginPath(p.AgentsDir) {
			return nil, fmt.Errorf("%s: agentsDir %q must be a relative path inside the plugin", descriptorFile, p.AgentsDir)
		}
		if pluginPathsOverlap(p.AgentsDir, p.SkillsDir) {
			return nil, fmt.Errorf("%s: agentsDir %q overlaps skillsDir %q", descriptorFile, p.AgentsDir, p.SkillsDir)
		}
		if p.AgentsExt == "" {
			p.AgentsExt = ".md"
		}
	}
	if p.AgentsExt != "" {
		if !strings.HasPrefix(p.AgentsExt, ".") || len(p.AgentsExt) == 1 || strings.ContainsAny(p.AgentsExt, `/\:`) || strings.Contains(p.AgentsExt, "..") {
			return nil, fmt.Errorf("%s: agentsExt %q must be a filename extension like .md or .agent.md", descriptorFile, p.AgentsExt)
		}
	}
	if p.IconPath != "" {
		if !validPluginPath(p.IconPath) {
			return nil, fmt.Errorf("%s: iconPath %q must be a relative path inside the plugin", descriptorFile, p.IconPath)
		}
		if pluginPathsOverlap(p.IconPath, p.SkillsDir) {
			return nil, fmt.Errorf("%s: iconPath %q overlaps skillsDir %q", descriptorFile, p.IconPath, p.SkillsDir)
		}
		if p.AgentsDir != "" && pluginPathsOverlap(p.IconPath, p.AgentsDir) {
			return nil, fmt.Errorf("%s: iconPath %q overlaps agentsDir %q", descriptorFile, p.IconPath, p.AgentsDir)
		}
	}
	switch p.MCPFormat {
	case "", MCPAgentPlugin, MCPAntigravity, MCPClaudeCode, MCPCursor, MCPGeminiCLI, MCPPi:
	default:
		return nil, fmt.Errorf("%s: unknown mcpFormat %q", descriptorFile, p.MCPFormat)
	}
	files, err := fs.Sub(fsys, filesDir)
	if err != nil {
		return nil, err
	}
	p.Files = files
	hasMarketplaceDir := false
	if info, err := fs.Stat(fsys, marketplaceDir); err == nil {
		if !info.IsDir() {
			return nil, fmt.Errorf("%s: %s must be a directory", descriptorFile, marketplaceDir)
		}
		hasMarketplaceDir = true
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if p.MarketplaceManifest != "" {
		if !validPluginPath(p.MarketplaceManifest) || !strings.HasSuffix(p.MarketplaceManifest, ".json") {
			return nil, fmt.Errorf("%s: marketplaceManifest %q must be a relative .json path inside the marketplace root", descriptorFile, p.MarketplaceManifest)
		}
		if !hasMarketplaceDir {
			return nil, fmt.Errorf("%s: marketplaceManifest %q requires a %s/ directory", descriptorFile, p.MarketplaceManifest, marketplaceDir)
		}
		mfs, err := fs.Sub(fsys, marketplaceDir)
		if err != nil {
			return nil, err
		}
		if _, errStatic := fs.Stat(mfs, p.MarketplaceManifest); errStatic != nil {
			if _, errTmpl := fs.Stat(mfs, p.MarketplaceManifest+templateExt); errTmpl != nil {
				return nil, fmt.Errorf("%s: marketplaceManifest %q not found under %s/", descriptorFile, p.MarketplaceManifest, marketplaceDir)
			}
		}
		p.MarketplaceFiles = mfs
	} else {
		if p.StandaloneMarketplace {
			return nil, fmt.Errorf("%s: standaloneMarketplace requires marketplaceManifest", descriptorFile)
		}
		if hasMarketplaceDir {
			return nil, fmt.Errorf("%s: %s/ directory requires marketplaceManifest", descriptorFile, marketplaceDir)
		}
	}
	return &p, nil
}

// LoadDir reads a platform definition from a directory on disk.
func LoadDir(dir string) (*Platform, error) {
	p, err := Load(os.DirFS(dir))
	if err != nil {
		return nil, fmt.Errorf("platform %s: %w", dir, err)
	}
	return p, nil
}

// Builtin returns the platforms embedded in the binary, sorted by name.
func Builtin() ([]*Platform, error) {
	entries, err := fs.ReadDir(builtinFS, "platforms")
	if err != nil {
		return nil, err
	}
	var ps []*Platform
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		sub, err := fs.Sub(builtinFS, "platforms/"+e.Name())
		if err != nil {
			return nil, err
		}
		p, err := Load(sub)
		if err != nil {
			return nil, fmt.Errorf("builtin platform %s: %w", e.Name(), err)
		}
		ps = append(ps, p)
	}
	slices.SortFunc(ps, func(a, b *Platform) int { return strings.Compare(a.Name, b.Name) })
	return ps, nil
}

// Lookup returns the builtin platform with the given name.
func Lookup(name string) (*Platform, error) {
	ps, err := Builtin()
	if err != nil {
		return nil, err
	}
	for _, p := range ps {
		if p.Name == name {
			return p, nil
		}
	}
	names := make([]string, len(ps))
	for i, p := range ps {
		names[i] = p.Name
	}
	return nil, errors.New("unknown platform " + name + " (available: " + strings.Join(names, ", ") + ")")
}

// validPluginPath reports whether p is a clean, non-root slash-separated path
// that stays inside a plugin root.
func validPluginPath(p string) bool {
	return p != "." && fs.ValidPath(p) && !strings.ContainsAny(p, `\:`)
}

func pluginPathsOverlap(a, b string) bool {
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

// ReservedPaths returns the sorted, deduplicated plugin-relative paths
// generated by this platform: scaffold files and directories (with .tmpl
// stripped), MCP output files, skillsDir, and iconPath.
func (p *Platform) ReservedPaths() ([]string, error) {
	var paths []string
	if p.Files != nil {
		if err := collectFSPaths(p.Files, &paths); err != nil {
			return nil, err
		}
	}
	if p.StandaloneMarketplace && p.MarketplaceFiles != nil {
		if err := collectFSPaths(p.MarketplaceFiles, &paths); err != nil {
			return nil, err
		}
	}
	paths = append(paths, p.MCPFormat.FileNames()...)
	if p.SkillsDir != "" {
		paths = append(paths, p.SkillsDir)
	}
	if p.AgentsDir != "" {
		paths = append(paths, p.AgentsDir)
	}
	if p.IconPath != "" {
		paths = append(paths, p.IconPath)
	}
	slices.Sort(paths)
	return slices.Compact(paths), nil
}

// MarketplacePaths returns the sorted, deduplicated rendered file paths from
// MarketplaceFiles (with .tmpl stripped).
func (p *Platform) MarketplacePaths() ([]string, error) {
	if p.MarketplaceFiles == nil {
		return nil, nil
	}
	var paths []string
	err := fs.WalkDir(p.MarketplaceFiles, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == "." || d.IsDir() {
			return nil
		}
		paths = append(paths, strings.TrimSuffix(name, templateExt))
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(paths)
	return slices.Compact(paths), nil
}

func collectFSPaths(fsys fs.FS, paths *[]string) error {
	return fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		if !d.IsDir() {
			name = strings.TrimSuffix(name, templateExt)
		}
		*paths = append(*paths, name)
		return nil
	})
}
