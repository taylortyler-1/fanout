package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/taylortyler-1/fanout/internal/agent"
	"github.com/taylortyler-1/fanout/internal/config"
	"github.com/taylortyler-1/fanout/internal/skill"
)

type addOptions struct {
	description string
}

func newAddCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "add",
		Short: "Scaffold a new skill or subagent",
		Long: `Add creates a new starter skill (<repo>/<name>/SKILL.md) or subagent
(<repo>/agents/<name>.md) with valid frontmatter. Existing files are never
overwritten.`,
	}
	cmd.AddCommand(newAddSkillCmd(), newAddAgentCmd())
	return cmd
}

func newAddSkillCmd() *cobra.Command {
	var o addOptions
	cmd := &cobra.Command{
		Use:   "skill <name> [repo]",
		Short: "Create a starter skill (<name>/SKILL.md)",
		Long: `Create <repo>/<name>/SKILL.md (default repo: current directory) with valid
Agent Skills frontmatter and a starter body. Existing files are never
overwritten.`,
		Example: `  fanout add skill review-pr
  fanout add skill review-pr ./my-skills
  fanout add skill review-pr --description "Review pull requests for bugs and edge cases."`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			repo := "."
			if len(args) == 2 {
				repo = args[1]
			}
			return runAddSkill(cmd, args[0], repo, o)
		},
	}
	cmd.Flags().StringVar(&o.description, "description", "", "skill description for SKILL.md frontmatter")
	return cmd
}

func newAddAgentCmd() *cobra.Command {
	var o addOptions
	cmd := &cobra.Command{
		Use:   "agent <name> [repo]",
		Short: "Create a starter subagent (agents/<name>.md)",
		Long: `Create <repo>/agents/<name>.md (default repo: current directory) with valid
subagent frontmatter, a commented fanout override example, and a starter
system prompt. Existing files are never overwritten.`,
		Example: `  fanout add agent code-reviewer
  fanout add agent code-reviewer ./my-skills
  fanout add agent code-reviewer --description "Reviews pull requests for correctness and edge cases."`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			repo := "."
			if len(args) == 2 {
				repo = args[1]
			}
			return runAddAgent(cmd, args[0], repo, o)
		},
	}
	cmd.Flags().StringVar(&o.description, "description", "", "subagent description for frontmatter")
	return cmd
}

func runAddSkill(cmd *cobra.Command, name, repo string, o addOptions) error {
	if err := skill.ValidateName(name); err != nil {
		return err
	}
	desc := o.description
	if !cmd.Flags().Changed("description") {
		desc = fmt.Sprintf("Describe what %s does and when to use it.", name)
	}
	if err := skill.ValidateDescription(desc); err != nil {
		return err
	}
	content, err := renderAddSkill(name, desc)
	if err != nil {
		return err
	}
	return writeScaffoldedComponent(cmd, "skill", name, repo, filepath.Join(name, skill.FileName), content)
}

func runAddAgent(cmd *cobra.Command, name, repo string, o addOptions) error {
	if err := agent.ValidateName(name); err != nil {
		return err
	}
	desc := o.description
	if !cmd.Flags().Changed("description") {
		desc = fmt.Sprintf("Describe what %s does and when to delegate to it.", name)
	}
	if err := agent.ValidateDescription(desc); err != nil {
		return err
	}
	content, err := renderAddAgent(name, desc)
	if err != nil {
		return err
	}
	return writeScaffoldedComponent(cmd, "agent", name, repo, filepath.Join(agent.DirName, name+".md"), content)
}

func writeScaffoldedComponent(cmd *cobra.Command, kind, name, repo, targetRel, content string) error {
	abs, err := filepath.Abs(repo)
	if err != nil {
		return err
	}
	cfg, err := config.Load(abs, "")
	if err != nil {
		return err
	}
	if cfg.IsMarketplace() {
		return fmt.Errorf(
			"%s declares a marketplace (plugins:); pass a specific plugin directory instead (e.g., \"fanout add %s %s plugins/<plugin>\")",
			relPath(filepath.Join(abs, config.FileName)),
			kind,
			name,
		)
	}

	target := filepath.Join(abs, targetRel)
	if _, err := os.Lstat(target); err == nil {
		return fmt.Errorf("%s already exists; add never overwrites existing files", relPath(target))
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if err := createFileExclusive(target, content); err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("%s already exists; add never overwrites existing files", relPath(target))
		}
		return err
	}

	shownRepo := relPath(abs)
	repoArg := ""
	if shownRepo != "." {
		repoArg = " " + shellQuote(shownRepo)
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Created %s\n\nNext:\n  fanout validate%s\n", relPath(target), repoArg)
	return err
}

func renderAddSkill(name, description string) (string, error) {
	descYAML, err := formatYAMLField("description", description)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "name: %s\n", name)
	b.WriteString(descYAML)
	b.WriteString("---\n\n")
	fmt.Fprintf(&b, "Describe the steps, guidelines, and edge cases for %s.\n", name)
	return b.String(), nil
}

func renderAddAgent(name, description string) (string, error) {
	descYAML, err := formatYAMLField("description", description)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "name: %s\n", name)
	b.WriteString(descYAML)
	b.WriteString("# fanout:\n")
	b.WriteString("#   all:\n")
	b.WriteString("#     model: inherit\n")
	b.WriteString("#   claude-code:\n")
	b.WriteString("#     tools: Read, Grep, Glob\n")
	b.WriteString("#   cursor:\n")
	b.WriteString("#     readonly: true\n")
	b.WriteString("---\n\n")
	fmt.Fprintf(&b, "You are a focused specialist for %s. Describe your role, workflow, and output expectations here.\n", name)
	return b.String(), nil
}

func formatYAMLField(key, value string) (string, error) {
	mapping := &yaml.Node{
		Kind: yaml.MappingNode,
		Tag:  "!!map",
		Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: value},
		},
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(mapping); err != nil {
		return "", err
	}
	if err := enc.Close(); err != nil {
		return "", err
	}
	return buf.String(), nil
}
