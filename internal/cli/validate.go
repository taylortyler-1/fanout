package cli

import (
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/taylortyler-1/fanout/internal/config"
	"github.com/taylortyler-1/fanout/internal/plugin"
)

type validateOptions struct {
	configPath   string
	platforms    []string
	platformDirs []string
}

func newValidateCmd() *cobra.Command {
	var o validateOptions
	cmd := &cobra.Command{
		Use:   "validate [skills-repo]",
		Short: "Validate skills, subagents, mcp.json, and config in a repo",
		Long: `Validate checks fanout.yaml, SKILL.md directories (against the Agent Skills
spec), optional subagents (agents/*.md), an optional root mcp.json, optional
icons, and bundled files for compatibility with the selected targets (from
--platform / --platform-dir, fanout.yaml, or claude-code by default).
When fanout.yaml declares plugins:, validate checks the full marketplace.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repo := "."
			if len(args) == 1 {
				repo = args[0]
			}
			return runValidate(cmd, repo, o)
		},
	}
	f := cmd.Flags()
	f.StringVarP(&o.configPath, "config", "c", "", "config file (default <skills-repo>/fanout.yaml if present)")
	f.StringSliceVarP(&o.platforms, "platform", "p", nil, `target platform to check compatibility against, repeatable or comma-separated; "all" for every builtin (default from config, else claude-code)`)
	f.StringSliceVar(&o.platformDirs, "platform-dir", nil, "custom platform definition directory, repeatable")
	return cmd
}

func runValidate(cmd *cobra.Command, repo string, o validateOptions) error {
	repo, err := filepath.Abs(repo)
	if err != nil {
		return err
	}
	cfg, err := config.Load(repo, o.configPath)
	if err != nil {
		return err
	}
	if cfg.IsMarketplace() {
		return runMarketplaceValidate(cmd, repo, cfg, o)
	}
	targets, err := resolvePlatforms(orDefault(o.platforms, cfg.Platforms), o.platformDirs)
	if err != nil {
		return err
	}

	excludeDirs := cfg.ExcludeDirs(repo)
	skills, skillsErr := loadSkills(cmd, repo, excludeDirs...)
	mcp, mcpErr := plugin.LoadMCP(repo)
	if mcpErr == nil && mcp != nil {
		for _, p := range targets {
			if p.MCPFormat == "" {
				continue
			}
			if _, err := mcp.FilesFor(p.MCPFormat); err != nil {
				mcpErr = fmt.Errorf("%s: %w", p.Name, err)
				break
			}
		}
	}

	mcpRel := relPath(filepath.Join(repo, plugin.MCPFileName))
	if skillsErr != nil && mcpErr != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "✗ %s\n    %v\n", mcpRel, mcpErr)
		return fmt.Errorf("%w; %w", skillsErr, mcpErr)
	}
	if skillsErr != nil {
		return skillsErr
	}
	if mcpErr != nil {
		return mcpErr
	}

	selectedSkills, err := selectSkills(skills, cfg.Skills)
	if err != nil {
		return err
	}
	agents, err := loadAgents(cmd, repo, targets)
	if err != nil {
		return err
	}
	selectedAgents, err := selectAgents(agents, cfg.Agents)
	if err != nil {
		return err
	}
	if mcp.HasServers() {
		for _, p := range targets {
			if p.MCPFormat == "" {
				warnSkipped(cmd, p.Name, mcp.ServerCount(), "MCP server(s)", "does not package MCP servers")
			}
		}
	}
	warnSkippedAgents(cmd, targets, len(selectedAgents))
	if err := checkComponents(repo, targets, len(selectedSkills), len(selectedAgents), mcp); err != nil {
		return err
	}
	files, err := prepareFiles(repo, cfg.Files, targets, skills, excludeDirs, "")
	if err != nil {
		return err
	}
	icon, err := plugin.LoadIcon(repo, cfg.Icon)
	if err != nil {
		return err
	}
	if err := checkMCPPaths(repo, mcp, targets, selectedSkills, files); err != nil {
		return err
	}

	for _, s := range skills {
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "✓ %s (%s)\n", s.Name, relPath(s.Dir)); err != nil {
			return err
		}
	}
	for _, a := range agents {
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "✓ %s (%s)\n", a.Name, relPath(a.Path)); err != nil {
			return err
		}
	}
	if mcp != nil {
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "✓ %s (%d MCP server(s))\n", mcpRel, mcp.ServerCount()); err != nil {
			return err
		}
	}
	if icon != nil {
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "✓ %s (%dx%d PNG)\n", relPath(icon.Source), icon.Width, icon.Height); err != nil {
			return err
		}
	}
	return nil
}
