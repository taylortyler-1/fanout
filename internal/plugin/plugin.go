// Package plugin renders a platform scaffold and copies skills into it.
package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"

	"github.com/taylortyler-1/fanout/internal/agent"
	"github.com/taylortyler-1/fanout/internal/fsutil"
	"github.com/taylortyler-1/fanout/internal/platform"
	"github.com/taylortyler-1/fanout/internal/skill"
)

const templateExt = ".tmpl"

var nameRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Author identifies the plugin author.
type Author struct {
	Name  string `yaml:"name"`
	Email string `yaml:"email"`
	URL   string `yaml:"url"`
}

// Metadata describes the generated plugin. It is shared by every platform.
type Metadata struct {
	Name        string   `yaml:"name"`
	Version     string   `yaml:"version"`
	Description string   `yaml:"description"`
	Author      Author   `yaml:"author"`
	Homepage    string   `yaml:"homepage"`
	Repository  string   `yaml:"repository"`
	License     string   `yaml:"license"`
	Keywords    []string `yaml:"keywords"`
	Icon        string   `yaml:"icon"`
}

// Validate checks the fields every platform depends on.
func (m Metadata) Validate() error {
	if !nameRE.MatchString(m.Name) {
		return fmt.Errorf("plugin name %q must be kebab-case (lowercase letters, digits, hyphens)", m.Name)
	}
	if m.Version == "" {
		return fmt.Errorf("plugin version is required")
	}
	return nil
}

// BundledFile is a validated file or directory copied into the plugin root.
type BundledFile struct {
	// Rel is the clean slash-separated path relative to the plugin root.
	Rel string
	// Source is the absolute path on disk.
	Source string
}

// Assets holds optional collection components prepared for one platform.
type Assets struct {
	MCP           MCPFiles
	Files         []BundledFile
	Icon          *Icon
	Agents        []*agent.Agent
	InMarketplace bool
}

// Data is the value passed to every template.
type Data struct {
	Plugin        Metadata
	Platform      *platform.Platform
	Skills        []*skill.Skill
	SkillsDir     string
	Agents        []*agent.Agent
	HasAgents     bool
	IconPath      string
	Files         []string
	HasMCP        bool
	MCPServers    string
	InMarketplace bool
}

var funcs = template.FuncMap{
	"json": func(v any) (string, error) {
		b, err := json.Marshal(v)
		return string(b), err
	},
	"join": strings.Join,
}

// Build writes the plugin for p into outDir, which must not exist or be empty.
func Build(p *platform.Platform, meta Metadata, skills []*skill.Skill, outDir string) error {
	return BuildWithAssets(p, meta, skills, Assets{}, outDir)
}

// BuildWithMCP writes the scaffold, skills, and prepared MCP assets.
func BuildWithMCP(p *platform.Platform, meta Metadata, skills []*skill.Skill, mcp MCPFiles, outDir string) error {
	return BuildWithAssets(p, meta, skills, Assets{MCP: mcp}, outDir)
}

// BuildWithAssets writes the scaffold, skills, bundled files, and prepared MCP assets.
func BuildWithAssets(p *platform.Platform, meta Metadata, skills []*skill.Skill, assets Assets, outDir string) error {
	if err := meta.Validate(); err != nil {
		return err
	}
	fileRels := make([]string, len(assets.Files))
	for i, f := range assets.Files {
		fileRels[i] = f.Rel
	}
	var iconPath string
	if assets.Icon != nil && p.IconPath != "" {
		iconPath = p.IconPath
	}
	var platAgents []*agent.Agent
	if p.AgentsDir != "" && len(assets.Agents) > 0 {
		platAgents = assets.Agents
	}
	data := Data{
		Plugin:        meta,
		Platform:      p,
		Skills:        skills,
		SkillsDir:     p.SkillsDir,
		Agents:        platAgents,
		HasAgents:     len(platAgents) > 0,
		IconPath:      iconPath,
		Files:         fileRels,
		HasMCP:        len(assets.MCP) > 0,
		MCPServers:    assets.MCP.inlineJSON(),
		InMarketplace: assets.InMarketplace,
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	err := fs.WalkDir(p.Files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		dst := filepath.Join(outDir, filepath.FromSlash(name))
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		if !strings.HasSuffix(name, templateExt) {
			return copyFSFile(p.Files, name, dst)
		}
		dst = strings.TrimSuffix(dst, templateExt)
		out, err := render(p.Files, name, data)
		if err != nil {
			return err
		}
		if strings.HasSuffix(dst, ".json") && !json.Valid(out) {
			return fmt.Errorf("template %s rendered invalid JSON:\n%s", name, out)
		}
		return os.WriteFile(dst, out, 0o644)
	})
	if err != nil {
		return fmt.Errorf("%s: %w", p.Name, err)
	}
	if !assets.InMarketplace && p.StandaloneMarketplace && p.SupportsMarketplace() {
		mMeta := MarketplaceMetadata{
			Name:        meta.Name,
			Description: meta.Description,
			Author:      meta.Author,
			Homepage:    meta.Homepage,
			Repository:  meta.Repository,
			License:     meta.License,
		}
		mPlugins := []MarketplacePlugin{{Metadata: meta, SourcePath: "./"}}
		if err := BuildMarketplaceManifest(p, mMeta, mPlugins, nil, outDir); err != nil {
			return fmt.Errorf("%s: %w", p.Name, err)
		}
	}
	if iconPath != "" {
		dst := filepath.Join(outDir, filepath.FromSlash(iconPath))
		if err := copyIcon(assets.Icon.Source, dst); err != nil {
			return fmt.Errorf("%s: copy icon: %w", p.Name, err)
		}
	}
	for _, s := range skills {
		dst := filepath.Join(outDir, filepath.FromSlash(p.SkillsDir), s.Name)
		if err := copyDir(s.Dir, dst); err != nil {
			return fmt.Errorf("copy skill %s: %w", s.Name, err)
		}
	}
	if len(platAgents) > 0 {
		agentsRoot := filepath.Join(outDir, filepath.FromSlash(p.AgentsDir))
		if err := os.MkdirAll(agentsRoot, 0o755); err != nil {
			return fmt.Errorf("%s: create agents dir: %w", p.Name, err)
		}
		ext := p.AgentsExt
		if ext == "" {
			ext = ".md"
		}
		for _, a := range platAgents {
			rendered, err := a.Render(p.Name)
			if err != nil {
				return fmt.Errorf("%s: render agent %s: %w", p.Name, a.Name, err)
			}
			dst := filepath.Join(agentsRoot, a.Name+ext)
			if err := os.WriteFile(dst, rendered, 0o644); err != nil {
				return fmt.Errorf("%s: write agent %s: %w", p.Name, a.Name, err)
			}
		}
	}
	for _, f := range assets.Files {
		dst := filepath.Join(outDir, filepath.FromSlash(f.Rel))
		if err := copyBundled(f.Source, dst); err != nil {
			return fmt.Errorf("copy bundled file %s: %w", f.Rel, err)
		}
	}
	if err := assets.MCP.write(outDir); err != nil {
		return fmt.Errorf("%s: write MCP assets: %w", p.Name, err)
	}
	return nil
}

func copyBundled(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%s: broken symlink or missing file", src)
		}
		return err
	}
	if info.IsDir() {
		return copyDir(src, dst)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s: must be a regular file or directory", src)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return writeFile(dst, f, info.Mode().Perm())
}

func render(fsys fs.FS, name string, data any) ([]byte, error) {
	src, err := fs.ReadFile(fsys, name)
	if err != nil {
		return nil, err
	}
	t, err := template.New(path.Base(name)).Funcs(funcs).Option("missingkey=error").Parse(string(src))
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func copyFSFile(fsys fs.FS, name, dst string) error {
	src, err := fsys.Open(name)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	return writeFile(dst, src, 0o644)
}

// copyDir copies the files under src to dst, preserving permissions.
// Symlinks are followed and their targets copied as ordinary files and
// directories, so the plugin is self-contained. VCS metadata and OS junk
// files are skipped, as are special files such as sockets.
func copyDir(src, dst string) error {
	return fsutil.Walk(src, func(p string, info fs.FileInfo, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("%s: broken symlink", p)
			}
			return err
		}
		if info.Name() == ".git" || info.Name() == ".DS_Store" {
			if info.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		return writeFile(target, f, info.Mode().Perm())
	})
}

func writeFile(dst string, r io.Reader, perm fs.FileMode) error {
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		return errors.Join(err, f.Close())
	}
	return f.Close()
}
