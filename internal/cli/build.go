package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/taylortyler-1/fanout/internal/config"
	"github.com/taylortyler-1/fanout/internal/platform"
	"github.com/taylortyler-1/fanout/internal/plugin"
	"github.com/taylortyler-1/fanout/internal/skill"
)

type buildOptions struct {
	configPath   string
	platforms    []string
	platformDirs []string
	outDir       string
	force        bool
	watch        bool
	zip          bool
	quietTry     bool
	skills       []string
	agents       []string
	plugins      []string
	layout       string
	name         string
	version      string
	description  string
}

func newBuildCmd() *cobra.Command {
	var o buildOptions
	cmd := &cobra.Command{
		Use:   "build [skills-repo]",
		Short: "Build plugins or marketplaces from a repository",
		Long: `Build discovers SKILL.md directories, optional subagents (agents/*.md),
and an optional root mcp.json under the repo (default: current directory),
validates them, and writes one plugin per platform to <out>/<platform>.
When fanout.yaml declares plugins:, build runs in marketplace mode instead
(unified layout at <out> by default, or <out>/<platform> with --layout per-platform).

Use "all" as a platform to build every builtin platform, and
--platform-dir to build from a custom platform template directory.`,
		Example: `  fanout build
  fanout build ./my-skills -p claude-code -p pi -o dist
  fanout build -p all --watch --force
  fanout build -p all --name my-skills --plugin-version 1.2.0 --force`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repo := "."
			if len(args) == 1 {
				repo = args[0]
			}
			return runBuild(cmd, repo, o)
		},
	}
	f := cmd.Flags()
	f.StringVarP(&o.configPath, "config", "c", "", "config file (default <skills-repo>/fanout.yaml if present)")
	f.StringSliceVarP(&o.platforms, "platform", "p", nil, `target platform, repeatable or comma-separated; "all" for every builtin (default from config, else claude-code)`)
	f.StringSliceVar(&o.platformDirs, "platform-dir", nil, "custom platform definition directory, repeatable")
	f.StringVarP(&o.outDir, "out", "o", "dist", "output directory (<out>/<platform> for single-plugin or per-platform marketplace builds; marketplace root for unified layout)")
	f.BoolVarP(&o.force, "force", "f", false, "replace existing output directories and .zip archives")
	f.BoolVarP(&o.watch, "watch", "w", false, "rebuild automatically when files in the repo change")
	f.BoolVarP(&o.zip, "zip", "z", false, "also write a <out>/<platform>.zip archive for each built platform (single-plugin mode only)")
	f.StringSliceVarP(&o.skills, "skill", "s", nil, "only include these skills, repeatable (default from config, else all)")
	f.StringSliceVarP(&o.agents, "agent", "a", nil, "only include these agents, repeatable (default from config, else all)")
	f.StringSliceVar(&o.plugins, "plugin", nil, "only include these marketplace plugins, repeatable (marketplace mode only)")
	f.StringVar(&o.layout, "layout", "", `marketplace output layout: "unified" (default) or "per-platform" (marketplace mode only)`)
	f.StringVar(&o.name, "name", "", "plugin or marketplace name (default from config, else the repo directory name)")
	f.StringVar(&o.version, "plugin-version", "", "plugin version (single-plugin mode only; default from config, else "+defaultVersion+")")
	f.StringVar(&o.description, "description", "", "plugin or marketplace description (default from config)")
	return cmd
}

func runBuild(cmd *cobra.Command, repo string, o buildOptions) error {
	if err := runBuildOnce(cmd, repo, o); err != nil {
		return err
	}
	if !o.watch {
		return nil
	}
	return watchBuild(cmd, repo, o)
}

func runBuildOnce(cmd *cobra.Command, repo string, o buildOptions) error {
	repo, err := filepath.Abs(repo)
	if err != nil {
		return err
	}
	cfg, err := config.Load(repo, o.configPath)
	if err != nil {
		return err
	}
	if cfg.IsMarketplace() {
		if o.zip {
			return errors.New("--zip is not supported in marketplace mode")
		}
		return runMarketplaceBuildOnce(cmd, repo, cfg, o)
	}
	if o.layout != "" {
		return errors.New("--layout is only valid for marketplace builds (fanout.yaml with plugins:)")
	}
	if len(o.plugins) > 0 {
		return errors.New("--plugin is only valid for marketplace builds (fanout.yaml with plugins:)")
	}
	meta := cfg.Metadata
	if o.name != "" {
		meta.Name = o.name
	}
	if meta.Name == "" {
		meta.Name = kebab(filepath.Base(repo))
	}
	if o.version != "" {
		meta.Version = o.version
	}
	if meta.Version == "" {
		meta.Version = defaultVersion
	}
	if o.description != "" {
		meta.Description = o.description
	}
	if err := meta.Validate(); err != nil {
		return err
	}

	platforms, err := resolvePlatforms(orDefault(o.platforms, cfg.Platforms), o.platformDirs)
	if err != nil {
		return err
	}

	mcp, mcpFiles, err := prepareMCP(cmd, repo, platforms)
	if err != nil {
		return err
	}

	outDir, err := filepath.Abs(o.outDir)
	if err != nil {
		return err
	}
	excludeDirs := cfg.ExcludeDirs(repo)
	allSkills, err := loadSkills(cmd, repo, append(slices.Clone(excludeDirs), outDir)...)
	if err != nil {
		return err
	}
	skills, err := selectSkills(allSkills, orDefault(o.skills, cfg.Skills))
	if err != nil {
		return err
	}
	allAgents, err := loadAgents(cmd, repo, platforms)
	if err != nil {
		return err
	}
	agents, err := selectAgents(allAgents, orDefault(o.agents, cfg.Agents))
	if err != nil {
		return err
	}
	warnSkippedAgents(cmd, platforms, len(agents))
	if err := checkComponents(repo, platforms, len(skills), len(agents), mcp); err != nil {
		return err
	}
	files, err := prepareFiles(repo, cfg.Files, platforms, allSkills, excludeDirs, outDir)
	if err != nil {
		return err
	}
	icon, err := plugin.LoadIcon(repo, meta.Icon)
	if err != nil {
		return err
	}
	if err := checkMCPPaths(repo, mcp, platforms, skills, files); err != nil {
		return err
	}

	// Check every target against all discovered skills and bundled sources,
	// including unselected skills, before writing or deleting anything.
	for _, p := range platforms {
		dst := filepath.Join(outDir, p.Name)
		if err := checkOutput(dst, repo, allSkills, files, icon, o.force); err != nil {
			return err
		}
		if o.zip {
			if err := checkZipOutput(dst+".zip", o.force); err != nil {
				return err
			}
		}
	}
	for _, p := range platforms {
		dst := filepath.Join(outDir, p.Name)
		assets := plugin.Assets{MCP: mcpFiles[p.Name], Files: files, Icon: icon, Agents: agents}
		if err := buildPlatform(p, meta, skills, assets, dst); err != nil {
			return err
		}
		outLabel := relPath(dst)
		if o.zip {
			dstZip := dst + ".zip"
			if err := writeZipArchive(dst, dstZip); err != nil {
				return err
			}
			outLabel += " (+ " + relPath(dstZip) + ")"
		}
		summary := fmt.Sprintf("%d skill(s)", len(skills))
		if p.AgentsDir != "" && len(agents) > 0 {
			summary += fmt.Sprintf(", %d agent(s)", len(agents))
		}
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "built %s %s@%s with %s -> %s\n",
			p.Name, meta.Name, meta.Version, summary, outLabel); err != nil {
			return err
		}
	}
	if o.quietTry {
		return nil
	}
	return printTryCommands(cmd, platforms, outDir, meta.Name)
}

// Prepare every conversion before publishing any platform's output.
func prepareMCP(cmd *cobra.Command, repo string, platforms []*platform.Platform) (*plugin.MCP, map[string]plugin.MCPFiles, error) {
	mcp, err := plugin.LoadMCP(repo)
	if err != nil || mcp == nil {
		return nil, nil, err
	}
	files := make(map[string]plugin.MCPFiles, len(platforms))
	for _, p := range platforms {
		if p.MCPFormat == "" {
			continue
		}
		assets, err := mcp.FilesFor(p.MCPFormat)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", p.Name, err)
		}
		files[p.Name] = assets
	}
	if mcp.HasServers() {
		for _, p := range platforms {
			if p.MCPFormat == "" {
				warnSkipped(cmd, p.Name, mcp.ServerCount(), "MCP server(s)", "does not package MCP servers")
			}
		}
	}
	return mcp, files, nil
}

func printTryCommands(cmd *cobra.Command, platforms []*platform.Platform, outDir, pluginName string) error {
	var lines []string
	for _, p := range platforms {
		dst := relPath(filepath.Join(outDir, p.Name))
		if !filepath.IsAbs(dst) {
			dst = "." + string(filepath.Separator) + dst
		}
		quoted := shellQuote(dst)
		switch p.Name {
		case "antigravity":
			lines = append(lines, "  agy plugin install "+quoted)
		case "claude-code":
			lines = append(lines, "  claude --plugin-dir "+quoted)
		case "cursor":
			lines = append(lines, "  cp -R "+quoted+" ~/.cursor/plugins/local/"+pluginName)
		case "gemini-cli":
			lines = append(lines, "  gemini extensions link "+quoted)
		case "pi":
			lines = append(lines, "  pi -e "+quoted)
		}
	}
	if len(lines) == 0 {
		return nil
	}
	_, err := fmt.Fprintf(cmd.OutOrStdout(), "\nTry or install:\n%s\n", strings.Join(lines, "\n"))
	return err
}

func selectSkills(all []*skill.Skill, names []string) ([]*skill.Skill, error) {
	if len(names) == 0 {
		return all, nil
	}
	var out []*skill.Skill
	for _, n := range names {
		i := slices.IndexFunc(all, func(s *skill.Skill) bool { return s.Name == n })
		if i < 0 {
			return nil, fmt.Errorf("skill %q not found", n)
		}
		if !slices.Contains(out, all[i]) {
			out = append(out, all[i])
		}
	}
	return out, nil
}

func resolvePlatforms(names, dirs []string) ([]*platform.Platform, error) {
	if len(names) == 0 && len(dirs) == 0 {
		names = []string{"claude-code"}
	}
	var ps []*platform.Platform
	add := func(p *platform.Platform) error {
		if slices.ContainsFunc(ps, func(q *platform.Platform) bool { return q.Name == p.Name }) {
			return fmt.Errorf("platform %q selected more than once", p.Name)
		}
		ps = append(ps, p)
		return nil
	}
	if slices.Contains(names, "all") {
		builtin, err := platform.Builtin()
		if err != nil {
			return nil, err
		}
		for _, p := range builtin {
			if err := add(p); err != nil {
				return nil, err
			}
		}
		names = slices.DeleteFunc(slices.Clone(names), func(n string) bool { return n == "all" })
		names = slices.DeleteFunc(names, func(n string) bool {
			return slices.ContainsFunc(builtin, func(p *platform.Platform) bool { return p.Name == n })
		})
	}
	for _, n := range names {
		p, err := platform.Lookup(n)
		if err != nil {
			return nil, err
		}
		if err := add(p); err != nil {
			return nil, err
		}
	}
	for _, d := range dirs {
		p, err := platform.LoadDir(d)
		if err != nil {
			return nil, err
		}
		if err := add(p); err != nil {
			return nil, err
		}
	}
	return ps, nil
}

// canonicalPath resolves symlinks even when the final path does not exist yet.
func canonicalPath(p string) (string, error) {
	p, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(p)
	if err == nil {
		return real, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	parent := filepath.Dir(p)
	if parent == p {
		return "", err
	}
	real, err = canonicalPath(parent)
	return filepath.Join(real, filepath.Base(p)), err
}

func containsPath(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// checkOutput never mutates the filesystem. Resolve aliases before checking
// containment so --force cannot delete source skills, bundled files, or icons
// through a symlink.
func checkOutput(dst, repo string, skills []*skill.Skill, files []plugin.BundledFile, icon *plugin.Icon, force bool) error {
	realDst, err := canonicalPath(dst)
	if err != nil {
		return err
	}
	realRepo, err := canonicalPath(repo)
	if err != nil {
		return err
	}
	if containsPath(realDst, realRepo) {
		return fmt.Errorf("output directory %s would contain the skills repo; choose another --out", relPath(dst))
	}
	for _, s := range skills {
		realSkill, err := canonicalPath(s.Dir)
		if err != nil {
			return err
		}
		// Staging happens next to dst, so its parent must not be inside a skill.
		if containsPath(realDst, realSkill) || containsPath(realSkill, filepath.Dir(realDst)) || containsPath(realSkill, realDst) {
			return fmt.Errorf("output directory %s overlaps skill %s; choose another --out", relPath(dst), s.Name)
		}
	}
	for _, f := range files {
		realFile, err := canonicalPath(f.Source)
		if err != nil {
			return err
		}
		if containsPath(realDst, realFile) || containsPath(realFile, filepath.Dir(realDst)) || containsPath(realFile, realDst) {
			return fmt.Errorf("output directory %s overlaps bundled file %s; choose another --out", relPath(dst), f.Rel)
		}
	}
	if icon != nil {
		realIcon, err := canonicalPath(icon.Source)
		if err != nil {
			return err
		}
		if containsPath(realDst, realIcon) {
			return fmt.Errorf("output directory %s overlaps icon %s; choose another --out", relPath(dst), icon.Rel)
		}
	}
	entries, err := os.ReadDir(dst)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return nil
	}
	if !force {
		return fmt.Errorf("output directory %s is not empty; use --force to replace it", relPath(dst))
	}
	return nil
}

// Render and copy completely before replacing an existing plugin. A template
// or copy failure leaves the previous output intact. Publication is per platform.
func buildPlatform(p *platform.Platform, meta plugin.Metadata, skills []*skill.Skill, assets plugin.Assets, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(dst), ".fanout-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	if err := plugin.BuildWithAssets(p, meta, skills, assets, stage); err != nil {
		return err
	}
	if err := os.Chmod(stage, 0o755); err != nil {
		return err
	}
	if err := os.RemoveAll(dst); err != nil {
		return err
	}
	return os.Rename(stage, dst)
}

// orDefault returns a if it is non-empty, else b.
func orDefault(a, b []string) []string {
	if len(a) > 0 {
		return a
	}
	return b
}
