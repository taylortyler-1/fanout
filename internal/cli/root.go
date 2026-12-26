// Package cli implements the fanout command line.
package cli

import (
	"github.com/spf13/cobra"
)

// defaultVersion is the initial version of generated plugins, not fanout itself.
const defaultVersion = "0.1.0"

// version is set at build time with -ldflags "-X .../internal/cli.version=...".
var version = "dev"

// NewRootCmd returns the fanout root command.
func NewRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "fanout",
		Short: "Package Agent Skills, subagents, and MCP servers into plugins and marketplaces",
		Long: `fanout takes a repository of Agent Skills (https://agentskills.io), optional
subagents (agents/*.md), and optional MCP servers (mcp.json) and packages
them into platform-specific plugins, Pi packages, and multi-plugin marketplaces.

Metadata is read from an optional fanout.yaml in the repo root and can be
overridden with flags.`,
		Version:      version,
		SilenceUsage: true,
	}
	root.AddCommand(newInitCmd(), newAddCmd(), newBuildCmd(), newValidateCmd(), newPlatformsCmd())
	return root
}
