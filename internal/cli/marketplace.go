package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/taylortyler-1/fanout/internal/agent"
	"github.com/taylortyler-1/fanout/internal/config"
	"github.com/taylortyler-1/fanout/internal/platform"
	"github.com/taylortyler-1/fanout/internal/plugin"
	"github.com/taylortyler-1/fanout/internal/skill"
)

type resolvedEntry struct {
	dir      string
	realDir  string
	category string
	fanout   map[string]map[string]any
}

type preparedPlugin struct {
	dir       string
	realDir   string
	meta      plugin.Metadata
	category  string
	fanout    map[string]map[string]any
	platforms []*platform.Platform
	allSkills []*skill.Skill
	skills    []*skill.Skill
	agents    []*agent.Agent
	mcp       *plugin.MCP
	mcpFiles  map[string]plugin.MCPFiles
	files     []plugin.BundledFile
	icon      *plugin.Icon
}

type preparedMarketplace struct {
	repo      string
	meta      plugin.MarketplaceMetadata
	layout    config.Layout
	fanout    map[string]map[string]any
	platforms []*platform.Platform
	plugins   []*preparedPlugin
	allPlugin []*preparedPlugin
}

func runMarketplaceBuildOnce(cmd *cobra.Command, repo string, cfg config.Config, o buildOptions) error {
	if len(o.skills) > 0 {
		return errors.New("--skill is only valid for single-plugin builds; use --plugin to filter marketplace plugins")
	}
	if len(o.agents) > 0 {
		return errors.New("--agent is only valid for single-plugin builds; use --plugin to filter marketplace plugins")
	}
	if o.version != "" {
		return errors.New("--plugin-version is only valid for single-plugin builds")
	}

	outDir, err := filepath.Abs(o.outDir)
	if err != nil {
		return err
	}
	layout := cfg.Layout
	if o.layout != "" {
		layout, err = config.ParseLayout(o.layout)
		if err != nil {
			return err
		}
	}
	if layout == "" {
		layout = config.LayoutUnified
	}

	pm, err := prepareMarketplace(cmd, repo, cfg, marketplacePrepareOpts{
		platforms:    o.platforms,
		platformDirs: o.platformDirs,
		pluginFilter: o.plugins,
		layout:       layout,
		name:         o.name,
		description:  o.description,
		outDir:       outDir,
	})
	if err != nil {
		return err
	}

	byPlatform := groupPluginsByPlatform(pm)
	activeCount := 0
	for _, p := range pm.platforms {
		if len(byPlatform[p.Name]) == 0 {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s: no plugins to package; skipping\n", p.Name)
			continue
		}
		activeCount++
		if !p.SupportsMarketplace() {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s: no marketplace manifest format; building plugin directories only\n", p.Name)
		}
	}
	if activeCount == 0 {
		return errors.New("no platforms have any plugins to package")
	}

	if pm.layout == config.LayoutUnified {
		if err := checkMarketplaceManifestCollisions(pm.platforms, byPlatform); err != nil {
			return err
		}
		if err := checkMarketplaceOutput(outDir, pm, o.force); err != nil {
			return err
		}
		if err := buildUnifiedMarketplace(cmd, pm, byPlatform, outDir); err != nil {
			return err
		}
	} else {
		for _, p := range pm.platforms {
			if len(byPlatform[p.Name]) == 0 {
				continue
			}
			dst := filepath.Join(outDir, p.Name)
			if err := checkMarketplaceOutput(dst, pm, o.force); err != nil {
				return err
			}
		}
		if err := buildPerPlatformMarketplace(cmd, pm, byPlatform, outDir); err != nil {
			return err
		}
	}

	if o.quietTry {
		return nil
	}
	return printMarketplaceTryCommands(cmd, pm, byPlatform, outDir)
}

func runMarketplaceValidate(cmd *cobra.Command, repo string, cfg config.Config, o validateOptions) error {
	layout := cfg.Layout
	if layout == "" {
		layout = config.LayoutUnified
	}
	pm, err := prepareMarketplace(cmd, repo, cfg, marketplacePrepareOpts{
		platforms:    o.platforms,
		platformDirs: o.platformDirs,
		layout:       layout,
	})
	if err != nil {
		return err
	}

	byPlatform := groupPluginsByPlatform(pm)
	activeCount := 0
	for _, p := range pm.platforms {
		if len(byPlatform[p.Name]) == 0 {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s: no plugins to package; skipping\n", p.Name)
			continue
		}
		activeCount++
		if !p.SupportsMarketplace() {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s: no marketplace manifest format; building plugin directories only\n", p.Name)
		}
	}
	if activeCount == 0 {
		return errors.New("no platforms have any plugins to package")
	}
	if pm.layout == config.LayoutUnified {
		if err := checkMarketplaceManifestCollisions(pm.platforms, byPlatform); err != nil {
			return err
		}
	}

	out := cmd.OutOrStdout()
	if _, err := fmt.Fprintf(out, "✓ marketplace %s (%d plugin(s), layout: %s)\n", pm.meta.Name, len(pm.plugins), pm.layout); err != nil {
		return err
	}
	for _, pl := range pm.plugins {
		parts := []string{fmt.Sprintf("%d skill(s)", len(pl.skills))}
		if len(pl.agents) > 0 {
			parts = append(parts, fmt.Sprintf("%d agent(s)", len(pl.agents)))
		}
		if pl.mcp != nil && pl.mcp.HasServers() {
			parts = append(parts, fmt.Sprintf("%d MCP server(s)", pl.mcp.ServerCount()))
		}
		if _, err := fmt.Fprintf(out, "✓ %s@%s (%s: %s)\n", pl.meta.Name, pl.meta.Version, relPath(pl.dir), strings.Join(parts, ", ")); err != nil {
			return err
		}
	}
	return nil
}

type marketplacePrepareOpts struct {
	platforms    []string
	platformDirs []string
	pluginFilter []string
	layout       config.Layout
	name         string
	description  string
	outDir       string
}

func prepareMarketplace(cmd *cobra.Command, repo string, cfg config.Config, opts marketplacePrepareOpts) (*preparedMarketplace, error) {
	meta := plugin.MarketplaceMetadata{
		Name:        cfg.Name,
		DisplayName: cfg.DisplayName,
		Description: cfg.Description,
		Author:      cfg.Author,
		Homepage:    cfg.Homepage,
		Repository:  cfg.Repository,
		License:     cfg.License,
	}
	if opts.name != "" {
		meta.Name = opts.name
	}
	if meta.Name == "" {
		meta.Name = kebab(filepath.Base(repo))
	}
	if opts.description != "" {
		meta.Description = opts.description
	}
	if err := meta.Validate(); err != nil {
		return nil, err
	}

	marketPlatforms, err := resolvePlatforms(orDefault(opts.platforms, cfg.Platforms), opts.platformDirs)
	if err != nil {
		return nil, err
	}
	known, err := knownPlatforms(marketPlatforms)
	if err != nil {
		return nil, err
	}

	warnings, err := plugin.ValidateMarketplaceOverrides(cfg.Fanout, known, plugin.MarketplaceProtectedRootKeys, "marketplace")
	for _, w := range warnings {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", w)
	}
	if err != nil {
		return nil, err
	}

	excludeDirs := cfg.ExcludeDirs(repo)
	entries, err := resolveMarketplaceEntries(repo, cfg.Plugins, excludeDirs, opts.outDir)
	if err != nil {
		return nil, err
	}

	allPrepared := make([]*preparedPlugin, 0, len(entries))
	seenNames := make(map[string]string, len(entries))
	for _, entry := range entries {
		pl, err := prepareMarketplacePlugin(cmd, entry, meta, marketPlatforms, known, opts.outDir)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", relPath(entry.dir), err)
		}
		if prev, dup := seenNames[pl.meta.Name]; dup {
			return nil, fmt.Errorf("duplicate plugin name %q (%s and %s)", pl.meta.Name, relPath(prev), relPath(pl.dir))
		}
		seenNames[pl.meta.Name] = pl.dir
		allPrepared = append(allPrepared, pl)
	}

	selected, err := selectMarketplacePlugins(allPrepared, opts.pluginFilter)
	if err != nil {
		return nil, err
	}

	return &preparedMarketplace{
		repo:      repo,
		meta:      meta,
		layout:    opts.layout,
		fanout:    cfg.Fanout,
		platforms: marketPlatforms,
		plugins:   selected,
		allPlugin: allPrepared,
	}, nil
}

func resolveMarketplaceEntries(repo string, entries []config.PluginEntry, excludeDirs []string, outDir string) ([]resolvedEntry, error) {
	realRepo, err := canonicalPath(repo)
	if err != nil {
		return nil, err
	}
	var skipCanonical []string
	for _, d := range excludeDirs {
		if r, err := canonicalPath(d); err == nil {
			skipCanonical = append(skipCanonical, r)
		}
	}
	if outDir != "" {
		if r, err := canonicalPath(outDir); err == nil {
			skipCanonical = append(skipCanonical, r)
		}
	}

	var resolved []resolvedEntry
	addDir := func(dir string, category string, fanout map[string]map[string]any) error {
		realDir, err := canonicalPath(dir)
		if err != nil {
			return err
		}
		if realDir == realRepo {
			return fmt.Errorf("plugin directory %s cannot be the marketplace root", relPath(dir))
		}
		for _, prev := range resolved {
			if prev.realDir == realDir {
				return fmt.Errorf("plugin directory %s is listed more than once", relPath(dir))
			}
			if containsPath(prev.realDir, realDir) || containsPath(realDir, prev.realDir) {
				return fmt.Errorf("plugin directories %s and %s overlap", relPath(prev.dir), relPath(dir))
			}
		}
		resolved = append(resolved, resolvedEntry{
			dir:      dir,
			realDir:  realDir,
			category: category,
			fanout:   fanout,
		})
		return nil
	}

	for _, entry := range entries {
		clean, isGlob, err := cleanPluginEntryPath(entry.Path, !entry.IsObject)
		if err != nil {
			return nil, err
		}
		if isGlob {
			pattern := filepath.Join(repo, filepath.FromSlash(clean))
			matches, err := filepath.Glob(pattern)
			if err != nil {
				return nil, fmt.Errorf("plugins glob %q: %w", entry.Path, err)
			}
			slices.Sort(matches)
			matched := 0
			for _, m := range matches {
				base := filepath.Base(m)
				if strings.HasPrefix(base, ".") || base == "node_modules" {
					continue
				}
				info, err := os.Stat(m)
				if err != nil || !info.IsDir() {
					continue
				}
				realM, err := canonicalPath(m)
				if err != nil {
					return nil, err
				}
				if realM == realRepo {
					continue
				}
				skipped := false
				for _, s := range skipCanonical {
					if containsPath(s, realM) {
						skipped = true
						break
					}
				}
				if skipped {
					continue
				}
				if err := addDir(m, entry.Category, entry.Fanout); err != nil {
					return nil, err
				}
				matched++
			}
			if matched == 0 {
				return nil, fmt.Errorf("plugins glob %q matched no plugin directories", entry.Path)
			}
			continue
		}

		dir := filepath.Join(repo, filepath.FromSlash(clean))
		info, err := os.Stat(dir)
		if err != nil {
			return nil, fmt.Errorf("plugins entry %q: %w", entry.Path, err)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("plugins entry %q must be a directory", entry.Path)
		}
		if err := addDir(dir, entry.Category, entry.Fanout); err != nil {
			return nil, err
		}
	}
	if len(resolved) == 0 {
		return nil, errors.New("plugins must resolve to at least one plugin directory")
	}
	return resolved, nil
}

func cleanPluginEntryPath(raw string, allowGlob bool) (string, bool, error) {
	if raw == "" || strings.HasPrefix(raw, "/") || strings.ContainsAny(raw, `\:`) {
		return "", false, fmt.Errorf("plugins entry %q must be a relative slash-separated path inside the repo", raw)
	}
	for seg := range strings.SplitSeq(raw, "/") {
		if seg == ".." {
			return "", false, fmt.Errorf("plugins entry %q must stay inside the repo", raw)
		}
	}
	clean := path.Clean(raw)
	if clean == "." || strings.HasPrefix(clean, "../") || clean == ".." {
		return "", false, fmt.Errorf("plugins entry %q must be a subdirectory inside the repo", raw)
	}
	isGlob := strings.ContainsAny(clean, "*?[")
	if isGlob && !allowGlob {
		return "", false, fmt.Errorf("plugins entry %q cannot use glob patterns in a mapping entry", raw)
	}
	if !isGlob && !fs.ValidPath(clean) {
		return "", false, fmt.Errorf("plugins entry %q must be a relative slash-separated path inside the repo", raw)
	}
	return clean, isGlob, nil
}

func prepareMarketplacePlugin(cmd *cobra.Command, entry resolvedEntry, marketMeta plugin.MarketplaceMetadata, marketPlatforms []*platform.Platform, known map[string]*platform.Platform, outDir string) (*preparedPlugin, error) {
	childCfg, err := config.Load(entry.dir, "")
	if err != nil {
		return nil, err
	}
	if childCfg.IsMarketplace() {
		return nil, errors.New("nested marketplaces (plugins: in a child fanout.yaml) are not supported")
	}

	meta := childCfg.Metadata
	if meta.Name == "" {
		meta.Name = kebab(filepath.Base(entry.dir))
	}
	if meta.Version == "" {
		meta.Version = defaultVersion
	}
	if meta.Author == (plugin.Author{}) {
		meta.Author = marketMeta.Author
	}
	if meta.License == "" {
		meta.License = marketMeta.License
	}
	if meta.Homepage == "" {
		meta.Homepage = marketMeta.Homepage
	}
	if meta.Repository == "" {
		meta.Repository = marketMeta.Repository
	}
	if err := meta.Validate(); err != nil {
		return nil, err
	}

	warnings, err := plugin.ValidateMarketplaceOverrides(entry.fanout, known, plugin.MarketplaceProtectedPluginKeys, "plugin "+meta.Name)
	for _, w := range warnings {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", w)
	}
	if err != nil {
		return nil, err
	}

	effPlatforms, err := intersectPluginPlatforms(cmd, meta.Name, marketPlatforms, childCfg.Platforms, known)
	if err != nil {
		return nil, err
	}

	mcp, mcpFiles, err := prepareMCP(cmd, entry.dir, effPlatforms)
	if err != nil {
		return nil, err
	}
	excludeDirs := childCfg.ExcludeDirs(entry.dir)
	skipDirs := slices.Clone(excludeDirs)
	if outDir != "" {
		skipDirs = append(skipDirs, outDir)
	}
	allSkills, err := loadSkills(cmd, entry.dir, skipDirs...)
	if err != nil {
		return nil, err
	}
	skills, err := selectSkills(allSkills, childCfg.Skills)
	if err != nil {
		return nil, err
	}
	allAgents, err := loadAgents(cmd, entry.dir, effPlatforms)
	if err != nil {
		return nil, err
	}
	agents, err := selectAgents(allAgents, childCfg.Agents)
	if err != nil {
		return nil, err
	}
	warnSkippedAgents(cmd, effPlatforms, len(agents))
	if err := checkComponents(entry.dir, effPlatforms, len(skills), len(agents), mcp); err != nil {
		return nil, err
	}
	files, err := prepareFiles(entry.dir, childCfg.Files, effPlatforms, allSkills, excludeDirs, outDir)
	if err != nil {
		return nil, err
	}
	icon, err := plugin.LoadIcon(entry.dir, meta.Icon)
	if err != nil {
		return nil, err
	}
	if err := checkMCPPaths(entry.dir, mcp, effPlatforms, skills, files); err != nil {
		return nil, err
	}

	return &preparedPlugin{
		dir:       entry.dir,
		realDir:   entry.realDir,
		meta:      meta,
		category:  entry.category,
		fanout:    entry.fanout,
		platforms: effPlatforms,
		allSkills: allSkills,
		skills:    skills,
		agents:    agents,
		mcp:       mcp,
		mcpFiles:  mcpFiles,
		files:     files,
		icon:      icon,
	}, nil
}

func intersectPluginPlatforms(cmd *cobra.Command, pluginName string, marketPlatforms []*platform.Platform, childNames []string, known map[string]*platform.Platform) ([]*platform.Platform, error) {
	if len(childNames) == 0 {
		return marketPlatforms, nil
	}
	allowed := make(map[string]bool, len(childNames))
	if slices.Contains(childNames, "all") {
		builtins, err := platform.Builtin()
		if err != nil {
			return nil, err
		}
		for _, p := range builtins {
			allowed[p.Name] = true
		}
	}
	for _, n := range childNames {
		if n == "all" {
			continue
		}
		if _, ok := known[n]; !ok {
			if _, err := platform.Lookup(n); err != nil {
				return nil, err
			}
		}
		allowed[n] = true
	}

	var eff []*platform.Platform
	for _, p := range marketPlatforms {
		if allowed[p.Name] {
			eff = append(eff, p)
		} else {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s: skipping %s (not in plugin platforms)\n", pluginName, p.Name)
		}
	}
	if len(eff) == 0 {
		return nil, fmt.Errorf("plugin %q has no platforms in common with marketplace targets", pluginName)
	}
	return eff, nil
}

func selectMarketplacePlugins(all []*preparedPlugin, names []string) ([]*preparedPlugin, error) {
	if len(names) == 0 {
		return all, nil
	}
	var out []*preparedPlugin
	for _, n := range names {
		i := slices.IndexFunc(all, func(p *preparedPlugin) bool { return p.meta.Name == n })
		if i < 0 {
			return nil, fmt.Errorf("plugin %q not found in marketplace", n)
		}
		if !slices.Contains(out, all[i]) {
			out = append(out, all[i])
		}
	}
	return out, nil
}

func groupPluginsByPlatform(pm *preparedMarketplace) map[string][]*preparedPlugin {
	out := make(map[string][]*preparedPlugin, len(pm.platforms))
	for _, pl := range pm.plugins {
		for _, p := range pl.platforms {
			out[p.Name] = append(out[p.Name], pl)
		}
	}
	return out
}

func checkMarketplaceManifestCollisions(platforms []*platform.Platform, byPlatform map[string][]*preparedPlugin) error {
	owners := map[string]string{
		"README.md": "marketplace README",
		"plugins":   "plugins directory",
	}
	for _, p := range platforms {
		if len(byPlatform[p.Name]) == 0 || !p.SupportsMarketplace() {
			continue
		}
		paths, err := p.MarketplacePaths()
		if err != nil {
			return fmt.Errorf("%s: %w", p.Name, err)
		}
		for _, mp := range paths {
			for existing, owner := range owners {
				if relPathsOverlap(mp, existing) {
					return fmt.Errorf("unified marketplace path %q from %s conflicts with %s (%q)", mp, p.Name, owner, existing)
				}
			}
			owners[mp] = p.Name
		}
	}
	return nil
}

func checkMarketplaceOutput(dst string, pm *preparedMarketplace, force bool) error {
	realDst, err := canonicalPath(dst)
	if err != nil {
		return err
	}
	realRepo, err := canonicalPath(pm.repo)
	if err != nil {
		return err
	}
	if containsPath(realDst, realRepo) {
		return fmt.Errorf("output directory %s would contain the marketplace repo; choose another --out", relPath(dst))
	}
	for _, pl := range pm.allPlugin {
		if containsPath(realDst, pl.realDir) || containsPath(pl.realDir, filepath.Dir(realDst)) || containsPath(pl.realDir, realDst) {
			return fmt.Errorf("output directory %s overlaps plugin %s; choose another --out", relPath(dst), pl.meta.Name)
		}
		if err := checkOutput(dst, pl.dir, pl.allSkills, pl.files, pl.icon, force); err != nil {
			return err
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

func buildUnifiedMarketplace(cmd *cobra.Command, pm *preparedMarketplace, byPlatform map[string][]*preparedPlugin, outDir string) error {
	if err := os.MkdirAll(filepath.Dir(outDir), 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(outDir), ".fanout-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(stage) }()

	var readmeTargets []plugin.MarketplaceREADMEPlatform
	var builtPlatforms []string

	for _, p := range pm.platforms {
		platPlugins := byPlatform[p.Name]
		if len(platPlugins) == 0 {
			continue
		}
		mPlugins := make([]plugin.MarketplacePlugin, 0, len(platPlugins))
		for _, pl := range platPlugins {
			pluginDst := filepath.Join(stage, "plugins", p.Name, pl.meta.Name)
			assets := plugin.Assets{
				MCP:           pl.mcpFiles[p.Name],
				Files:         pl.files,
				Icon:          pl.icon,
				Agents:        pl.agents,
				InMarketplace: true,
			}
			if err := plugin.BuildWithAssets(p, pl.meta, pl.skills, assets, pluginDst); err != nil {
				return fmt.Errorf("%s/%s: %w", p.Name, pl.meta.Name, err)
			}
			mPlugins = append(mPlugins, plugin.MarketplacePlugin{
				Metadata:   pl.meta,
				Category:   pl.category,
				SourcePath: "./plugins/" + p.Name + "/" + pl.meta.Name,
				Overrides:  plugin.MergeMarketplaceOverrides(pl.fanout, p.Name),
			})
		}
		if p.SupportsMarketplace() {
			rootOverrides := plugin.MergeMarketplaceOverrides(pm.fanout, p.Name)
			if err := plugin.BuildMarketplaceManifest(p, pm.meta, mPlugins, rootOverrides, stage); err != nil {
				return fmt.Errorf("%s: %w", p.Name, err)
			}
		}
		readmeTargets = append(readmeTargets, plugin.MarketplaceREADMEPlatform{
			Platform: p,
			Plugins:  mPlugins,
		})
		builtPlatforms = append(builtPlatforms, p.Name)
	}

	allEntries := make([]plugin.MarketplacePlugin, 0, len(pm.plugins))
	for _, pl := range pm.plugins {
		allEntries = append(allEntries, plugin.MarketplacePlugin{
			Metadata: pl.meta,
			Category: pl.category,
		})
	}
	if err := plugin.WriteMarketplaceREADME(stage, pm.meta, allEntries, readmeTargets, true); err != nil {
		return err
	}
	if err := os.Chmod(stage, 0o755); err != nil {
		return err
	}
	if err := os.RemoveAll(outDir); err != nil {
		return err
	}
	if err := os.Rename(stage, outDir); err != nil {
		return err
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "built marketplace %s (%d plugin(s), platforms: %s) -> %s\n",
		pm.meta.Name, len(pm.plugins), strings.Join(builtPlatforms, ", "), relPath(outDir))
	return err
}

func buildPerPlatformMarketplace(cmd *cobra.Command, pm *preparedMarketplace, byPlatform map[string][]*preparedPlugin, outDir string) error {
	for _, p := range pm.platforms {
		platPlugins := byPlatform[p.Name]
		if len(platPlugins) == 0 {
			continue
		}
		dst := filepath.Join(outDir, p.Name)
		if err := buildOnePlatformMarketplace(p, pm, platPlugins, dst); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "built %s marketplace %s (%d plugin(s)) -> %s\n",
			p.Name, pm.meta.Name, len(platPlugins), relPath(dst)); err != nil {
			return err
		}
	}
	return nil
}

func buildOnePlatformMarketplace(p *platform.Platform, pm *preparedMarketplace, platPlugins []*preparedPlugin, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(dst), ".fanout-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(stage) }()

	mPlugins := make([]plugin.MarketplacePlugin, 0, len(platPlugins))
	for _, pl := range platPlugins {
		var pluginDst string
		var sourcePath string
		if p.SupportsMarketplace() {
			pluginDst = filepath.Join(stage, "plugins", pl.meta.Name)
			sourcePath = "./plugins/" + pl.meta.Name
		} else {
			pluginDst = filepath.Join(stage, pl.meta.Name)
			sourcePath = "./" + pl.meta.Name
		}
		assets := plugin.Assets{
			MCP:           pl.mcpFiles[p.Name],
			Files:         pl.files,
			Icon:          pl.icon,
			Agents:        pl.agents,
			InMarketplace: true,
		}
		if err := plugin.BuildWithAssets(p, pl.meta, pl.skills, assets, pluginDst); err != nil {
			return fmt.Errorf("%s/%s: %w", p.Name, pl.meta.Name, err)
		}
		mPlugins = append(mPlugins, plugin.MarketplacePlugin{
			Metadata:   pl.meta,
			Category:   pl.category,
			SourcePath: sourcePath,
			Overrides:  plugin.MergeMarketplaceOverrides(pl.fanout, p.Name),
		})
	}

	if p.SupportsMarketplace() {
		rootOverrides := plugin.MergeMarketplaceOverrides(pm.fanout, p.Name)
		if err := plugin.BuildMarketplaceManifest(p, pm.meta, mPlugins, rootOverrides, stage); err != nil {
			return fmt.Errorf("%s: %w", p.Name, err)
		}
	}
	if err := plugin.WriteMarketplaceREADME(stage, pm.meta, mPlugins, []plugin.MarketplaceREADMEPlatform{{Platform: p, Plugins: mPlugins}}, false); err != nil {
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

func printMarketplaceTryCommands(cmd *cobra.Command, pm *preparedMarketplace, byPlatform map[string][]*preparedPlugin, outDir string) error {
	var lines []string
	formatPath := func(p string) string {
		r := relPath(p)
		if !filepath.IsAbs(r) {
			r = "." + string(filepath.Separator) + r
		}
		return shellQuote(r)
	}

	for _, p := range pm.platforms {
		platPlugins := byPlatform[p.Name]
		if len(platPlugins) == 0 {
			continue
		}
		first := platPlugins[0].meta.Name
		marketRoot := outDir
		if pm.layout == config.LayoutPerPlatform {
			marketRoot = filepath.Join(outDir, p.Name)
		}
		var pluginDir string
		if pm.layout == config.LayoutUnified {
			pluginDir = filepath.Join(outDir, "plugins", p.Name, first)
		} else {
			pluginDir = filepath.Join(outDir, p.Name, first)
		}
		switch p.Name {
		case "claude-code":
			lines = append(lines, "  claude plugin marketplace add "+formatPath(marketRoot))
		case "agent-plugin":
			lines = append(lines, "  codex plugin marketplace add "+formatPath(marketRoot))
		case "copilot":
			lines = append(lines, "  copilot plugin marketplace add "+formatPath(marketRoot))
		case "antigravity":
			lines = append(lines, "  agy plugin install "+formatPath(pluginDir))
		case "gemini-cli":
			lines = append(lines, "  gemini extensions link "+formatPath(pluginDir))
		case "pi":
			lines = append(lines, "  pi -e "+formatPath(pluginDir))
		}
	}
	if len(lines) == 0 {
		return nil
	}
	_, err := fmt.Fprintf(cmd.OutOrStdout(), "\nTry or install:\n%s\n", strings.Join(lines, "\n"))
	return err
}
