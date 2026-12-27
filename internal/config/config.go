// Package config loads the optional fanout.yaml at the root of a skills repo.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	"github.com/taylortyler-1/fanout/internal/plugin"
)

// FileName is the config file looked up in the skills repo root.
const FileName = "fanout.yaml"

// Layout controls how marketplace outputs are arranged under --out.
type Layout string

const (
	LayoutUnified     Layout = "unified"
	LayoutPerPlatform Layout = "per-platform"
)

// ParseLayout validates a marketplace layout value.
func ParseLayout(raw string) (Layout, error) {
	switch Layout(raw) {
	case LayoutUnified:
		return LayoutUnified, nil
	case LayoutPerPlatform:
		return LayoutPerPlatform, nil
	default:
		return "", fmt.Errorf("unknown layout %q (expected %q or %q)", raw, LayoutUnified, LayoutPerPlatform)
	}
}

// PluginEntry references a local plugin directory inside a marketplace repo.
// In YAML it may be written as a string path/glob or as a mapping with path,
// optional category, and optional shared (all) or per-platform fanout overrides.
type PluginEntry struct {
	Path     string                    `yaml:"path"`
	Category string                    `yaml:"category"`
	Fanout   map[string]map[string]any `yaml:"fanout"`
	// IsObject reports whether the entry was written as a YAML mapping.
	IsObject bool `yaml:"-"`
}

// UnmarshalYAML parses either a string path/glob or a mapping plugin entry.
func (e *PluginEntry) UnmarshalYAML(value *yaml.Node) error {
	switch value.Kind {
	case yaml.ScalarNode:
		if value.Tag != "!!str" {
			return fmt.Errorf("plugins entry must be a string path or mapping")
		}
		var s string
		if err := value.Decode(&s); err != nil {
			return err
		}
		if s == "" {
			return errors.New("plugins entry path must not be empty")
		}
		*e = PluginEntry{Path: s}
		return nil
	case yaml.MappingNode:
		var out PluginEntry
		out.IsObject = true
		seen := make(map[string]bool, len(value.Content)/2)
		for i := 0; i < len(value.Content); i += 2 {
			kNode, vNode := value.Content[i], value.Content[i+1]
			key := kNode.Value
			if seen[key] {
				return fmt.Errorf("duplicate field %q in plugins entry", key)
			}
			seen[key] = true
			switch key {
			case "path":
				if vNode.Kind != yaml.ScalarNode || vNode.Tag != "!!str" {
					return errors.New("plugins entry path must be a string")
				}
				if err := vNode.Decode(&out.Path); err != nil {
					return fmt.Errorf("plugins entry path: %w", err)
				}
			case "category":
				if vNode.Kind != yaml.ScalarNode || vNode.Tag != "!!str" {
					return errors.New("plugins entry category must be a string")
				}
				if err := vNode.Decode(&out.Category); err != nil {
					return fmt.Errorf("plugins entry category: %w", err)
				}
			case "fanout":
				if vNode.Kind != yaml.MappingNode {
					return errors.New("plugins entry fanout must be a mapping")
				}
				m, err := decodeFanoutMap(vNode)
				if err != nil {
					return fmt.Errorf("plugins entry fanout: %w", err)
				}
				out.Fanout = m
			default:
				return fmt.Errorf("unknown field %q in plugins entry", key)
			}
		}
		if out.Path == "" {
			return errors.New("plugins entry must set a non-empty path")
		}
		*e = out
		return nil
	default:
		return errors.New("plugins entry must be a string path or mapping")
	}
}

func decodeFanoutMap(node *yaml.Node) (map[string]map[string]any, error) {
	if node.Kind != yaml.MappingNode {
		return nil, errors.New("must be a mapping")
	}
	out := make(map[string]map[string]any, len(node.Content)/2)
	for i := 0; i < len(node.Content); i += 2 {
		kNode, vNode := node.Content[i], node.Content[i+1]
		if kNode.Kind != yaml.ScalarNode || kNode.Tag != "!!str" {
			return nil, errors.New("platform keys must be strings")
		}
		platKey := kNode.Value
		if _, dup := out[platKey]; dup {
			return nil, fmt.Errorf("duplicate platform %q", platKey)
		}
		if vNode.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("%s: override must be a mapping", platKey)
		}
		var m map[string]any
		if err := vNode.Decode(&m); err != nil {
			return nil, fmt.Errorf("%s: %w", platKey, err)
		}
		out[platKey] = m
	}
	return out, nil
}

// Config is the contents of fanout.yaml.
type Config struct {
	plugin.Metadata `yaml:",inline"`
	// DisplayName is an optional human-readable marketplace title (defaults to
	// Name). Marketplace-only.
	DisplayName string `yaml:"displayName"`
	// Layout selects unified (default) or per-platform marketplace output.
	// Marketplace-only.
	Layout Layout `yaml:"layout"`
	// Fanout holds shared (all) and per-platform overrides merged into each
	// platform's marketplace manifest. Marketplace-only.
	Fanout map[string]map[string]any `yaml:"fanout"`
	// Plugins lists local plugin directories (or globs) included in a
	// marketplace. Non-nil switches fanout into marketplace mode.
	Plugins []PluginEntry `yaml:"plugins"`

	// Skills limits the build to these skill names. Empty means all.
	Skills []string `yaml:"skills"`
	// Agents limits the build to these subagent names. Empty means all.
	Agents []string `yaml:"agents"`
	// Platforms are the default build targets. Empty means claude-code.
	Platforms []string `yaml:"platforms"`
	// Exclude lists directories, relative to the repo, that are not searched
	// for skills or matched by marketplace globs. Nil means DefaultExclude.
	Exclude []string `yaml:"exclude"`
	// Files lists paths, relative to the repo root, to copy into every built
	// plugin root.
	Files []string `yaml:"files"`
}

// IsMarketplace reports whether this config declares a plugin marketplace.
func (c Config) IsMarketplace() bool {
	return c.Plugins != nil
}

// Validate checks internal consistency between single-plugin and marketplace fields.
func (c Config) Validate() error {
	if c.IsMarketplace() {
		if c.Version != "" {
			return errors.New("version cannot be set in a marketplace fanout.yaml (with plugins:)")
		}
		if c.Skills != nil {
			return errors.New("skills cannot be set in a marketplace fanout.yaml (with plugins:)")
		}
		if c.Agents != nil {
			return errors.New("agents cannot be set in a marketplace fanout.yaml (with plugins:)")
		}
		if c.Files != nil {
			return errors.New("files cannot be set in a marketplace fanout.yaml (with plugins:)")
		}
		if c.Icon != "" {
			return errors.New("icon cannot be set in a marketplace fanout.yaml (with plugins:)")
		}
		if c.Keywords != nil {
			return errors.New("keywords cannot be set in a marketplace fanout.yaml (with plugins:)")
		}
		if c.Layout != "" {
			if _, err := ParseLayout(string(c.Layout)); err != nil {
				return err
			}
		}
		if len(c.Plugins) == 0 {
			return errors.New("plugins must contain at least one plugin entry")
		}
		var nilKey string
		for k, v := range c.Fanout {
			if v == nil && (nilKey == "" || k < nilKey) {
				nilKey = k
			}
		}
		if nilKey != "" {
			return fmt.Errorf("fanout.%s: override must be a mapping", nilKey)
		}
		return nil
	}
	if c.DisplayName != "" {
		return errors.New("displayName is only valid in a marketplace fanout.yaml (with plugins:)")
	}
	if c.Layout != "" {
		return errors.New("layout is only valid in a marketplace fanout.yaml (with plugins:)")
	}
	if c.Fanout != nil {
		return errors.New("fanout is only valid in a marketplace fanout.yaml (with plugins:)")
	}
	return nil
}

// DefaultExclude keeps fanout's default output directory out of discovery.
var DefaultExclude = []string{"dist"}

// ExcludeDirs returns the absolute paths of the excluded directories.
func (c Config) ExcludeDirs(repo string) []string {
	ex := c.Exclude
	if ex == nil {
		ex = DefaultExclude
	}
	dirs := make([]string, len(ex))
	for i, e := range ex {
		dirs[i] = filepath.Join(repo, filepath.FromSlash(e))
	}
	return dirs
}

// Load reads path. If path is empty, it reads FileName from repo if present
// and otherwise returns a zero Config.
func Load(repo, path string) (Config, error) {
	explicit := path != ""
	if !explicit {
		path = filepath.Join(repo, FileName)
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) && !explicit {
		return Config{}, nil
	}
	if err != nil {
		return Config{}, err
	}
	var c Config
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	if err := c.Validate(); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}
