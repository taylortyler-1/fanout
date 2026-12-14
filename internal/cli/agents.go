package cli

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/taylortyler-1/fanout/internal/agent"
	"github.com/taylortyler-1/fanout/internal/platform"
)

func knownPlatforms(selected []*platform.Platform) (map[string]*platform.Platform, error) {
	builtins, err := platform.Builtin()
	if err != nil {
		return nil, err
	}
	known := make(map[string]*platform.Platform, len(builtins)+len(selected))
	for _, p := range builtins {
		known[p.Name] = p
	}
	for _, p := range selected {
		known[p.Name] = p
	}
	return known, nil
}

// loadAgents discovers and validates every root agents/*.md file in repo,
// reporting all problems before failing.
func loadAgents(cmd *cobra.Command, repo string, selected []*platform.Platform) ([]*agent.Agent, error) {
	agents, perrs, err := agent.Discover(repo)
	if err != nil {
		return nil, err
	}
	if len(agents) == 0 && len(perrs) == 0 {
		return nil, nil
	}
	known, err := knownPlatforms(selected)
	if err != nil {
		return nil, err
	}

	stderr := cmd.ErrOrStderr()
	failed := len(perrs)
	for _, pe := range perrs {
		_, _ = fmt.Fprintf(stderr, "✗ %s\n    %v\n", relPath(pe.Path), pe.Err)
	}
	seen := map[string]string{}
	for _, a := range agents {
		err := a.Validate()
		if prev, ok := seen[a.Name]; ok && a.Name != "" {
			err = errors.Join(err, fmt.Errorf("duplicate agent name %q (also in %s)", a.Name, relPath(prev)))
		}
		seen[a.Name] = a.Path
		warnings, ovErr := a.ValidateOverrides(known)
		for _, w := range warnings {
			_, _ = fmt.Fprintf(stderr, "warning: %s: %s\n", relPath(a.Path), w)
		}
		err = errors.Join(err, ovErr)
		if err != nil {
			failed++
			_, _ = fmt.Fprintf(stderr, "✗ %s\n    %s\n", relPath(a.Path), strings.ReplaceAll(err.Error(), "\n", "\n    "))
		}
	}
	if failed > 0 {
		return nil, fmt.Errorf("%d agent(s) failed validation", failed)
	}
	return agents, nil
}

func selectAgents(all []*agent.Agent, names []string) ([]*agent.Agent, error) {
	if len(names) == 0 {
		return all, nil
	}
	var out []*agent.Agent
	for _, n := range names {
		i := slices.IndexFunc(all, func(a *agent.Agent) bool { return a.Name == n })
		if i < 0 {
			return nil, fmt.Errorf("agent %q not found", n)
		}
		if !slices.Contains(out, all[i]) {
			out = append(out, all[i])
		}
	}
	return out, nil
}

func warnSkippedAgents(cmd *cobra.Command, platforms []*platform.Platform, agentCount int) {
	if agentCount <= 0 {
		return
	}
	for _, p := range platforms {
		if p.AgentsDir == "" {
			warnSkipped(cmd, p.Name, agentCount, "agent(s)", "does not support plugin subagents")
		}
	}
}
