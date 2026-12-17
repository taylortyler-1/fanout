package cli

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/taylortyler-1/fanout/internal/config"
	"github.com/taylortyler-1/fanout/internal/plugin"
	"github.com/taylortyler-1/fanout/internal/skill"
)

const exampleSkill = "explain-code"

const skillTemplate = `---
name: ` + exampleSkill + `
description: Explain how code works. Use when walking through unfamiliar code.
---

Explain the code step by step, including important assumptions and edge cases.
`

const mcpTemplate = `{
  "$schema": "https://agent-plugins.org/schemas/1.0.0/mcp.schema.json",
  "mcpServers": {
    "example": {
      "type": "streamable-http",
      "url": "https://example.com/mcp"
    }
  }
}
`

type initOptions struct {
	mcp         bool
	marketplace bool
}

func newInitCmd() *cobra.Command {
	var o initOptions
	cmd := &cobra.Command{
		Use:   "init [dir]",
		Short: "Create fanout.yaml and (for empty repos) an example skill",
		Long: `Init writes a fanout.yaml to dir (default: current directory), creating dir
if needed. If dir does not already contain any skills, init also writes an
example skill. Pass --marketplace to scaffold a multi-plugin marketplace
instead. Existing files are never overwritten.`,
		Example: `  fanout init my-skills
  fanout init my-skills --mcp
  fanout init my-marketplace --marketplace
  fanout init`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			return runInit(cmd, dir, o)
		},
	}
	cmd.Flags().BoolVar(&o.mcp, "mcp", false, "also create a starter mcp.json")
	cmd.Flags().BoolVar(&o.marketplace, "marketplace", false, "scaffold a multi-plugin marketplace repository")
	return cmd
}

func runInit(cmd *cobra.Command, dir string, o initOptions) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	name := kebab(filepath.Base(abs))
	if name == "" {
		if o.marketplace {
			name = "my-marketplace"
		} else {
			name = "my-skills"
		}
	}
	if o.marketplace {
		return runInitMarketplace(cmd, abs, name, o)
	}

	existingSkills := discoverExistingSkills(abs)

	files := map[string]string{
		config.FileName: renderInitConfig(name, abs),
	}
	if existingSkills == 0 {
		files[filepath.Join(exampleSkill, skill.FileName)] = skillTemplate
	}
	if o.mcp {
		files[plugin.MCPFileName] = mcpTemplate
	}

	// Check everything before writing so a refusal leaves dir untouched.
	for rel := range files {
		if _, err := os.Lstat(filepath.Join(abs, rel)); err == nil {
			return fmt.Errorf("%s already exists; init never overwrites existing files", relPath(filepath.Join(abs, rel)))
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	for rel, content := range files {
		path := filepath.Join(abs, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := createFileExclusive(path, content); err != nil {
			return err
		}
	}

	shown := relPath(abs)
	buildArg := ""
	if shown != "." {
		buildArg = " " + shellQuote(shown)
	}
	var b strings.Builder
	if existingSkills > 0 {
		fmt.Fprintf(&b, "Initialized %s (found %d existing skill(s)) with:\n", shown, existingSkills)
	} else {
		fmt.Fprintf(&b, "Created %s with:\n", shown)
	}
	fmt.Fprintf(&b, "  %-24s plugin name, author, license, and target platforms\n", config.FileName)
	if existingSkills == 0 {
		fmt.Fprintf(&b, "  %-24s an example skill to edit or replace\n", exampleSkill+"/"+skill.FileName)
	}
	if o.mcp {
		fmt.Fprintf(&b, "  %-24s starter MCP server configuration\n", plugin.MCPFileName)
	}
	fmt.Fprintf(&b, "\nNext:\n  fanout validate%s\n  fanout build%s\n", buildArg, buildArg)
	_, err = fmt.Fprint(cmd.OutOrStdout(), b.String())
	return err
}

const examplePlugin = "example-plugin"

func runInitMarketplace(cmd *cobra.Command, abs, name string, o initOptions) error {
	existingPlugins := discoverExistingMarketplacePlugins(abs)

	files := map[string]string{
		config.FileName: renderInitMarketplaceConfig(name, abs),
	}
	if existingPlugins == 0 {
		pluginDir := filepath.Join("plugins", examplePlugin)
		files[filepath.Join(pluginDir, config.FileName)] = renderInitChildPluginConfig(examplePlugin)
		files[filepath.Join(pluginDir, exampleSkill, skill.FileName)] = skillTemplate
		if o.mcp {
			files[filepath.Join(pluginDir, plugin.MCPFileName)] = mcpTemplate
		}
	}

	for rel := range files {
		if _, err := os.Lstat(filepath.Join(abs, rel)); err == nil {
			return fmt.Errorf("%s already exists; init never overwrites existing files", relPath(filepath.Join(abs, rel)))
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	for rel, content := range files {
		p := filepath.Join(abs, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := createFileExclusive(p, content); err != nil {
			return err
		}
	}

	shown := relPath(abs)
	buildArg := ""
	if shown != "." {
		buildArg = " " + shellQuote(shown)
	}
	var b strings.Builder
	if existingPlugins > 0 {
		fmt.Fprintf(&b, "Initialized marketplace %s (found %d existing plugin dir(s) under plugins/) with:\n", shown, existingPlugins)
	} else {
		fmt.Fprintf(&b, "Created marketplace %s with:\n", shown)
	}
	fmt.Fprintf(&b, "  %-36s marketplace name, author, platforms, and plugin list\n", config.FileName)
	if existingPlugins == 0 {
		fmt.Fprintf(&b, "  %-36s example plugin configuration\n", "plugins/"+examplePlugin+"/"+config.FileName)
		fmt.Fprintf(&b, "  %-36s an example skill to edit or replace\n", "plugins/"+examplePlugin+"/"+exampleSkill+"/"+skill.FileName)
		if o.mcp {
			fmt.Fprintf(&b, "  %-36s starter MCP server configuration\n", "plugins/"+examplePlugin+"/"+plugin.MCPFileName)
		}
	}
	fmt.Fprintf(&b, "\nNext:\n  fanout validate%s\n  fanout build%s\n", buildArg, buildArg)
	_, err := fmt.Fprint(cmd.OutOrStdout(), b.String())
	return err
}

func renderInitMarketplaceConfig(name, abs string) string {
	var b strings.Builder
	b.WriteString("# fanout.yaml: marketplace catalog built with fanout.\n")
	b.WriteString("# See https://github.com/taylortyler-1/fanout#plugin-marketplaces\n")
	fmt.Fprintf(&b, "name: %s\n", name)
	b.WriteString("description: Plugin marketplace packaged with fanout\n")
	b.WriteString("author:\n")
	fmt.Fprintf(&b, "  name: %q\n", authorName())
	if email := gitEmail(); email != "" {
		fmt.Fprintf(&b, "  email: %q\n", email)
	}
	if repoURL := gitRepository(abs); repoURL != "" {
		fmt.Fprintf(&b, "repository: %q\n", repoURL)
	}
	b.WriteString("license: MIT\n")
	b.WriteString("platforms: [agent-plugin, claude-code, copilot, cursor]\n")
	b.WriteString("# layout: unified  # unified (default) or per-platform\n")
	b.WriteString("plugins:\n")
	b.WriteString("  - ./plugins/*\n")
	return b.String()
}

func renderInitChildPluginConfig(name string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "name: %s\n", name)
	fmt.Fprintf(&b, "version: %s\n", defaultVersion)
	b.WriteString("description: Example plugin in this marketplace\n")
	return b.String()
}

func discoverExistingMarketplacePlugins(abs string) int {
	entries, err := os.ReadDir(filepath.Join(abs, "plugins"))
	if err != nil {
		return 0
	}
	count := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") || e.Name() == "node_modules" {
			continue
		}
		info, err := os.Stat(filepath.Join(abs, "plugins", e.Name()))
		if err == nil && info.IsDir() {
			count++
		}
	}
	return count
}

func renderInitConfig(name, abs string) string {
	var b strings.Builder
	b.WriteString("# fanout.yaml: metadata for the plugins fanout builds.\n")
	b.WriteString("# See https://github.com/taylortyler-1/fanout#configure-your-build\n")
	fmt.Fprintf(&b, "name: %s\n", name)
	fmt.Fprintf(&b, "version: %s\n", defaultVersion)
	b.WriteString("description: Agent Skills packaged with fanout\n")
	b.WriteString("author:\n")
	fmt.Fprintf(&b, "  name: %q\n", authorName())
	if email := gitEmail(); email != "" {
		fmt.Fprintf(&b, "  email: %q\n", email)
	}
	if repoURL := gitRepository(abs); repoURL != "" {
		fmt.Fprintf(&b, "repository: %q\n", repoURL)
	}
	b.WriteString("license: MIT\n")
	b.WriteString("# icon: ./icon.png\n")
	b.WriteString("# files: [servers/my-mcp]\n")
	b.WriteString("platforms: [agent-plugin, antigravity, claude-code, copilot, cursor, gemini-cli, pi]\n")
	return b.String()
}

func discoverExistingSkills(abs string) int {
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return 0
	}
	skip := make([]string, len(config.DefaultExclude))
	for i, ex := range config.DefaultExclude {
		skip[i] = filepath.Join(abs, filepath.FromSlash(ex))
	}
	skills, _, err := skill.Discover(abs, skip...)
	if err != nil {
		return 0
	}
	return len(skills)
}

// createFileExclusive enforces no-clobber even if a file or symlink appears
// after the preflight check.
func createFileExclusive(path, content string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, writeErr := f.WriteString(content)
	return errors.Join(writeErr, f.Close())
}

// authorName uses the git identity when available so the generated metadata
// is ready to build without edits.
func authorName() string {
	out, err := exec.Command("git", "config", "user.name").Output()
	if name := strings.TrimSpace(string(out)); err == nil && name != "" {
		return name
	}
	return "Your Name"
}

func gitEmail() string {
	out, err := exec.Command("git", "config", "user.email").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func gitRepository(abs string) string {
	if _, err := os.Stat(abs); err != nil {
		return ""
	}
	out, err := exec.Command("git", "-C", abs, "remote", "get-url", "origin").Output()
	if err != nil {
		return ""
	}
	return normalizeRepoURL(strings.TrimSpace(string(out)))
}

func normalizeRepoURL(raw string) string {
	if raw == "" {
		return ""
	}
	// Convert SCP-style SSH URLs like git@github.com:org/repo.git to HTTPS.
	if strings.HasPrefix(raw, "git@") {
		rest := strings.TrimPrefix(raw, "git@")
		host, repoPath, ok := strings.Cut(rest, ":")
		if !ok || host == "" || repoPath == "" {
			return ""
		}
		raw = "https://" + host + "/" + strings.TrimPrefix(repoPath, "/")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return ""
	}
	u.Path = strings.TrimSuffix(u.Path, ".git")
	return u.String()
}
