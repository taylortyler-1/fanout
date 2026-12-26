// Package agent discovers, parses, validates, and renders plugin subagents
// stored under a collection's root agents/ directory.
package agent

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/taylortyler-1/fanout/internal/platform"
)

// DirName is the root directory searched for subagent definitions.
const DirName = "agents"

const (
	maxNameLen        = 64
	maxDescriptionLen = 1024
)

var nameRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Agent is a parsed subagent definition from agents/<name>.md.
type Agent struct {
	Name        string
	Description string
	// Path is the absolute path of the agent Markdown file.
	Path string
	// Body is the Markdown system prompt following the frontmatter.
	Body string

	overrides    map[string]*yaml.Node
	overrideKeys []string
}

// ParseError records an agent file that could not be parsed.
type ParseError struct {
	Path string
	Err  error
}

func (e *ParseError) Error() string { return e.Err.Error() }
func (e *ParseError) Unwrap() error { return e.Err }

// Discover finds every agents/*.md file at the root of repo.
// Nested subdirectories and non-.md files are ignored.
func Discover(repo string) ([]*Agent, []*ParseError, error) {
	absRepo, err := filepath.Abs(repo)
	if err != nil {
		return nil, nil, err
	}
	dir := filepath.Join(absRepo, DirName)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}

	var agents []*Agent
	var perrs []*ParseError
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".md") {
			continue
		}
		p := filepath.Join(dir, name)
		info, err := os.Stat(p)
		if err != nil {
			perrs = append(perrs, &ParseError{Path: p, Err: err})
			continue
		}
		if info.IsDir() {
			continue
		}
		a, err := Parse(p)
		if err != nil {
			perrs = append(perrs, &ParseError{Path: p, Err: err})
			continue
		}
		agents = append(agents, a)
	}
	return agents, perrs, nil
}

// Parse reads and parses a single agent Markdown file.
func Parse(filePath string) (*Agent, error) {
	b, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	front, body, err := splitFrontmatter(string(b))
	if err != nil {
		return nil, err
	}

	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(front), &doc); err != nil {
		return nil, fmt.Errorf("invalid frontmatter: %w", err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("frontmatter must be a YAML mapping")
	}

	abs, err := filepath.Abs(filePath)
	if err != nil {
		return nil, err
	}
	a := &Agent{
		Path: abs,
		Body: body,
	}

	root := doc.Content[0]
	seenTop := map[string]bool{}
	for i := 0; i < len(root.Content); i += 2 {
		kNode, vNode := root.Content[i], root.Content[i+1]
		key := kNode.Value
		if seenTop[key] {
			return nil, fmt.Errorf("duplicate frontmatter field %q", key)
		}
		seenTop[key] = true

		switch key {
		case "name":
			if vNode.Kind != yaml.ScalarNode {
				return nil, errors.New("name must be a string")
			}
			var s string
			if err := vNode.Decode(&s); err != nil {
				return nil, fmt.Errorf("name: %w", err)
			}
			a.Name = s
		case "description":
			if vNode.Kind != yaml.ScalarNode {
				return nil, errors.New("description must be a string")
			}
			var s string
			if err := vNode.Decode(&s); err != nil {
				return nil, fmt.Errorf("description: %w", err)
			}
			a.Description = s
		case "fanout":
			if err := parseFanoutOverrides(a, vNode); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("unsupported top-level frontmatter field %q; put client-specific fields under a \"fanout:\" platform override block", key)
		}
	}
	return a, nil
}

func parseFanoutOverrides(a *Agent, node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return errors.New("fanout must be a YAML mapping")
	}
	a.overrides = make(map[string]*yaml.Node, len(node.Content)/2)
	for i := 0; i < len(node.Content); i += 2 {
		pkNode, pvNode := node.Content[i], node.Content[i+1]
		if pkNode.Kind != yaml.ScalarNode {
			return errors.New("fanout keys must be platform names")
		}
		plat := pkNode.Value
		if _, dup := a.overrides[plat]; dup {
			return fmt.Errorf("duplicate fanout override for platform %q", plat)
		}
		if pvNode.Kind != yaml.MappingNode {
			return fmt.Errorf("fanout.%s must be a YAML mapping", plat)
		}
		seenFields := map[string]bool{}
		for j := 0; j < len(pvNode.Content); j += 2 {
			fkNode := pvNode.Content[j]
			fk := fkNode.Value
			if seenFields[fk] {
				return fmt.Errorf("fanout.%s: duplicate field %q", plat, fk)
			}
			seenFields[fk] = true
			if fk == "name" || fk == "description" {
				return fmt.Errorf("fanout.%s: cannot override core field %q", plat, fk)
			}
		}
		a.overrides[plat] = pvNode
		a.overrideKeys = append(a.overrideKeys, plat)
	}
	slices.Sort(a.overrideKeys)
	return nil
}

// ValidateName checks that name conforms to the subagent naming rules
// (non-empty kebab-case, at most 64 characters).
func ValidateName(name string) error {
	switch {
	case name == "":
		return errors.New("name is required")
	case utf8.RuneCountInString(name) > maxNameLen:
		return fmt.Errorf("name must be at most %d characters", maxNameLen)
	case !nameRE.MatchString(name):
		return fmt.Errorf("name %q must be kebab-case (lowercase letters, digits, hyphens)", name)
	default:
		return nil
	}
}

// ValidateDescription checks that desc conforms to the subagent description
// rules (non-empty after trimming whitespace, at most 1024 characters).
func ValidateDescription(desc string) error {
	switch n := utf8.RuneCountInString(strings.TrimSpace(desc)); {
	case n == 0:
		return errors.New("description is required")
	case n > maxDescriptionLen:
		return fmt.Errorf("description must be at most %d characters (got %d)", maxDescriptionLen, n)
	default:
		return nil
	}
}

// Validate checks the agent's portable core fields and fanout key syntax.
func (a *Agent) Validate() error {
	var errs []error
	if err := ValidateName(a.Name); err != nil {
		errs = append(errs, err)
	}
	stem := strings.TrimSuffix(filepath.Base(a.Path), ".md")
	if a.Name != "" && stem != a.Name {
		errs = append(errs, fmt.Errorf("name %q must match filename %q", a.Name, filepath.Base(a.Path)))
	}
	if err := ValidateDescription(a.Description); err != nil {
		errs = append(errs, err)
	}
	if strings.TrimSpace(a.Body) == "" {
		errs = append(errs, errors.New("body (system prompt) is required"))
	}
	for _, plat := range a.overrideKeys {
		if !nameRE.MatchString(plat) {
			errs = append(errs, fmt.Errorf("fanout.%s: platform name must be kebab-case", plat))
		}
	}
	return errors.Join(errs...)
}

// ValidateOverrides checks the agent's fanout: override keys and merged fields
// (fanout.all + fanout.<platform>) against all known platforms (builtin plus
// any --platform-dir platforms). Unknown platform keys produce warnings rather
// than errors.
func (a *Agent) ValidateOverrides(known map[string]*platform.Platform) (warnings []string, err error) {
	var errs []error
	for _, plat := range a.overrideKeys {
		if plat == "all" || !nameRE.MatchString(plat) {
			continue
		}
		p, ok := known[plat]
		if !ok {
			warnings = append(warnings, fmt.Sprintf("unknown platform %q in fanout overrides", plat))
			continue
		}
		if p.AgentsDir == "" {
			errs = append(errs, fmt.Errorf("fanout.%s: platform %s does not support plugin subagents", plat, plat))
		}
	}

	knownNames := make([]string, 0, len(known))
	for name := range known {
		knownNames = append(knownNames, name)
	}
	slices.Sort(knownNames)
	for _, plat := range knownNames {
		p := known[plat]
		if p.AgentsDir == "" || len(p.AgentsIgnoredFields) == 0 {
			continue
		}
		merged, sources := a.mergeOverrides(plat)
		for i := 0; i < len(merged); i += 2 {
			field := merged[i].Value
			if slices.Contains(p.AgentsIgnoredFields, field) {
				errs = append(errs, fmt.Errorf("fanout.%s: field %q is ignored by %s for plugin subagents", sources[field], field, plat))
			}
		}
	}
	return warnings, errors.Join(errs...)
}

// mergeOverrides merges fanout.all with fanout.<platformName> one level deep.
// Keys from fanout.all keep their source order; matching platform keys replace
// values in place, and new platform keys are appended in source order.
func (a *Agent) mergeOverrides(platformName string) (content []*yaml.Node, sources map[string]string) {
	allNode := a.overrides["all"]
	platNode := a.overrides[platformName]
	if allNode == nil && platNode == nil {
		return nil, nil
	}
	size := 0
	if allNode != nil {
		size += len(allNode.Content)
	}
	if platNode != nil {
		size += len(platNode.Content)
	}
	content = make([]*yaml.Node, 0, size)
	sources = make(map[string]string, size/2)
	positions := make(map[string]int, size/2)
	if allNode != nil {
		for i := 0; i < len(allNode.Content); i += 2 {
			k, v := allNode.Content[i], allNode.Content[i+1]
			positions[k.Value] = len(content)
			sources[k.Value] = "all"
			content = append(content, k, v)
		}
	}
	if platNode != nil {
		for i := 0; i < len(platNode.Content); i += 2 {
			k, v := platNode.Content[i], platNode.Content[i+1]
			sources[k.Value] = platformName
			if pos, ok := positions[k.Value]; ok {
				content[pos+1] = v
			} else {
				positions[k.Value] = len(content)
				content = append(content, k, v)
			}
		}
	}
	return content, sources
}

// Render produces the final Markdown file for platformName, containing the
// portable core frontmatter (name, description), merged fanout.all and
// platform override fields in source order, and the body.
func (a *Agent) Render(platformName string) ([]byte, error) {
	mapping := &yaml.Node{
		Kind: yaml.MappingNode,
		Tag:  "!!map",
		Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "name"},
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: a.Name},
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "description"},
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: a.Description},
		},
	}
	if merged, _ := a.mergeOverrides(platformName); len(merged) > 0 {
		mapping.Content = append(mapping.Content, merged...)
	}

	var front bytes.Buffer
	enc := yaml.NewEncoder(&front)
	enc.SetIndent(2)
	if err := enc.Encode(mapping); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}

	var out bytes.Buffer
	out.WriteString("---\n")
	out.Write(front.Bytes())
	out.WriteString("---\n")
	out.WriteString(a.Body)
	return out.Bytes(), nil
}

func splitFrontmatter(s string) (front, body string, err error) {
	s = strings.TrimPrefix(s, "\uFEFF")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	rest, ok := strings.CutPrefix(s, "---\n")
	if !ok {
		return "", "", errors.New("missing YAML frontmatter (file must start with ---)")
	}
	lines := strings.SplitAfter(rest, "\n")
	for i, l := range lines {
		if strings.TrimRight(l, " \t\n") == "---" {
			return strings.Join(lines[:i], ""), strings.Join(lines[i+1:], ""), nil
		}
	}
	return "", "", errors.New("unterminated YAML frontmatter (missing closing ---)")
}
