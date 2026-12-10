package cli

import (
	"fmt"
	"path/filepath"
	"slices"

	"github.com/spf13/cobra"

	"github.com/taylortyler-1/fanout/internal/config"
	"github.com/taylortyler-1/fanout/internal/platform"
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
		Short: "Validate skills and mcp.json in a repo",
		Long: `Validate checks every SKILL.md under the repo against the Agent Skills spec
and validates an optional root mcp.json. When platforms are configured in
fanout.yaml or selected with --platform / --platform-dir, MCP servers are also
checked for compatibility with those targets.`,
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
	f.StringSliceVarP(&o.platforms, "platform", "p", nil, `target platform to check MCP compatibility against, repeatable or comma-separated; "all" for every builtin (default from config if set)`)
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
	var targets []*platform.Platform
	selectedNames := orDefault(o.platforms, cfg.Platforms)
	if len(selectedNames) > 0 || len(o.platformDirs) > 0 {
		targets, err = resolvePlatforms(selectedNames, o.platformDirs)
		if err != nil {
			return err
		}
	}

	skills, skillsErr := loadSkills(cmd, repo, cfg.ExcludeDirs(repo)...)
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

	if len(skills) == 0 {
		if mcp == nil {
			return noSkillsError(repo)
		}
		if !mcp.HasServers() {
			return fmt.Errorf("%s: mcpServers must contain at least one server when no skills are present", mcpRel)
		}
		if len(targets) > 0 && slices.ContainsFunc(targets, func(p *platform.Platform) bool { return p.MCPFormat == "" }) {
			return noSkillsError(repo)
		}
	}

	for _, s := range skills {
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "✓ %s (%s)\n", s.Name, relPath(s.Dir)); err != nil {
			return err
		}
	}
	if mcp != nil {
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "✓ %s (%d MCP server(s))\n", mcpRel, mcp.ServerCount()); err != nil {
			return err
		}
	}
	return nil
}
