package cli

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/taylortyler-1/fanout/internal/platform"
	"github.com/taylortyler-1/fanout/internal/plugin"
	"github.com/taylortyler-1/fanout/internal/skill"
)

// loadSkills discovers and validates every skill in repo, reporting all
// problems before failing.
func loadSkills(cmd *cobra.Command, repo string, skip ...string) ([]*skill.Skill, error) {
	skills, perrs, err := skill.Discover(repo, skip...)
	if err != nil {
		return nil, err
	}
	stderr := cmd.ErrOrStderr()
	failed := len(perrs)
	for _, pe := range perrs {
		_, _ = fmt.Fprintf(stderr, "✗ %s\n    %v\n", relPath(pe.Dir), pe.Err)
	}
	seen := map[string]string{}
	for _, s := range skills {
		err := s.Validate()
		if prev, ok := seen[s.Name]; ok && s.Name != "" {
			err = errors.Join(err, fmt.Errorf("duplicate skill name %q (also in %s)", s.Name, relPath(prev)))
		}
		seen[s.Name] = s.Dir
		if err != nil {
			failed++
			_, _ = fmt.Fprintf(stderr, "✗ %s\n    %s\n", relPath(s.Dir), strings.ReplaceAll(err.Error(), "\n", "\n    "))
		}
	}
	if failed > 0 {
		return nil, fmt.Errorf("%d skill(s) failed validation", failed)
	}
	return skills, nil
}

func warnSkipped(cmd *cobra.Command, platformName string, count int, component, reason string) {
	if count <= 0 {
		return
	}
	_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s: skipping %d %s; %s %s\n", platformName, count, component, platformName, reason)
}

// checkComponents ensures every selected target receives at least one
// packaged component (a selected skill or, for supporting targets, an MCP server).
func checkComponents(repo string, platforms []*platform.Platform, skillCount int, mcp *plugin.MCP) error {
	hasMCP := mcp.HasServers()
	if skillCount == 0 && !hasMCP {
		if mcp != nil {
			mcpRel := relPath(filepath.Join(repo, plugin.MCPFileName))
			return fmt.Errorf("%s: mcpServers must contain at least one server when no skills are present", mcpRel)
		}
		return noSkillsError(repo)
	}
	for _, p := range platforms {
		count := skillCount
		if p.MCPFormat != "" && hasMCP {
			count += mcp.ServerCount()
		}
		if count == 0 {
			return fmt.Errorf("%s: nothing to package (no skills found, and %s does not package MCP servers)", p.Name, p.Name)
		}
	}
	return nil
}

func noSkillsError(repo string) error {
	return fmt.Errorf("no skills found under %s (looking for %s files)\nRun \"fanout init\" to create a starter skills repo", relPath(repo), skill.FileName)
}
