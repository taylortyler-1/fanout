package plugin

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/taylortyler-1/fanout/internal/platform"
)

// Protected override keys that cannot be overwritten via fanout.all or
// fanout.<platform>.
var (
	MarketplaceProtectedRootKeys   = []string{"name", "plugins"}
	MarketplaceProtectedPluginKeys = []string{"name", "source"}
)

// MarketplaceMetadata describes a multi-plugin marketplace catalog.
type MarketplaceMetadata struct {
	Name        string
	DisplayName string
	Description string
	Author      Author
	Homepage    string
	Repository  string
	License     string
}

// Validate checks required marketplace metadata fields.
func (m MarketplaceMetadata) Validate() error {
	if !nameRE.MatchString(m.Name) {
		return fmt.Errorf("marketplace name %q must be kebab-case (lowercase letters, digits, hyphens)", m.Name)
	}
	return nil
}

// MarketplacePlugin describes one plugin entry inside a marketplace catalog.
type MarketplacePlugin struct {
	Metadata   Metadata
	Category   string
	SourcePath string
	Overrides  map[string]any
}

// MarketplaceData is passed to templates under a platform's marketplace/ tree.
type MarketplaceData struct {
	Marketplace MarketplaceMetadata
	Platform    *platform.Platform
	Plugins     []MarketplacePlugin
}

// ValidateMarketplaceOverrides checks a fanout: override map (supporting
// shared fanout.all and per-platform fanout.<platform> blocks) for marketplace
// root or plugin entries against known platforms and protected keys.
func ValidateMarketplaceOverrides(fanout map[string]map[string]any, known map[string]*platform.Platform, protectedKeys []string, scope string) (warnings []string, err error) {
	if len(fanout) == 0 {
		return nil, nil
	}
	keys := make([]string, 0, len(fanout))
	for k := range fanout {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	for _, k := range keys {
		if k != "all" {
			if !nameRE.MatchString(k) {
				return warnings, fmt.Errorf("%s: fanout platform key %q must be kebab-case", scope, k)
			}
			if p, ok := known[k]; ok {
				if !p.SupportsMarketplace() {
					return warnings, fmt.Errorf("%s: fanout.%s: platform %s does not support marketplace manifests", scope, k, k)
				}
			} else {
				warnings = append(warnings, fmt.Sprintf("%s: unknown platform %q in fanout overrides (ignoring)", scope, k))
			}
		}
		ov := fanout[k]
		for _, pk := range protectedKeys {
			if _, exists := ov[pk]; exists {
				return warnings, fmt.Errorf("%s: fanout.%s cannot override protected key %q", scope, k, pk)
			}
		}
		if err := validateJSONValue(ov); err != nil {
			return warnings, fmt.Errorf("%s: fanout.%s: %w", scope, k, err)
		}
	}
	return warnings, nil
}

// MergeMarketplaceOverrides resolves the effective override map for
// platformName by merging shared fanout.all keys first and then applying
// fanout.<platformName> keys on top (recursively for nested objects, with
// platform keys winning on collision). Returns nil if neither block is set.
func MergeMarketplaceOverrides(fanout map[string]map[string]any, platformName string) map[string]any {
	if len(fanout) == 0 {
		return nil
	}
	allOv := fanout["all"]
	var platOv map[string]any
	if platformName != "all" {
		platOv = fanout[platformName]
	}
	if len(allOv) == 0 && len(platOv) == 0 {
		return nil
	}
	merged := make(map[string]any, len(allOv)+len(platOv))
	if len(allOv) > 0 {
		mergeJSONMaps(merged, allOv)
	}
	if len(platOv) > 0 {
		mergeJSONMaps(merged, platOv)
	}
	return merged
}

func validateJSONValue(v any) error {
	switch x := v.(type) {
	case nil, bool, string, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return nil
	case map[string]any:
		for _, val := range x {
			if err := validateJSONValue(val); err != nil {
				return err
			}
		}
		return nil
	case map[any]any:
		return fmt.Errorf("nested mapping keys must be strings")
	case []any:
		for _, elem := range x {
			if err := validateJSONValue(elem); err != nil {
				return err
			}
		}
		return nil
	default:
		if _, err := json.Marshal(x); err != nil {
			return fmt.Errorf("override value is not JSON-serializable: %w", err)
		}
		return nil
	}
}

// BuildMarketplaceManifest renders p.MarketplaceFiles into outDir and merges
// any resolved root and plugin-entry overrides into p.MarketplaceManifest.
func BuildMarketplaceManifest(p *platform.Platform, meta MarketplaceMetadata, plugins []MarketplacePlugin, rootOverrides map[string]any, outDir string) error {
	if err := meta.Validate(); err != nil {
		return err
	}
	if !p.SupportsMarketplace() {
		return fmt.Errorf("%s: platform does not support marketplace manifests", p.Name)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	data := MarketplaceData{
		Marketplace: meta,
		Platform:    p,
		Plugins:     plugins,
	}
	hasOverrides := len(rootOverrides) > 0
	if !hasOverrides {
		for _, pl := range plugins {
			if len(pl.Overrides) > 0 {
				hasOverrides = true
				break
			}
		}
	}

	return fs.WalkDir(p.MarketplaceFiles, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		dst := filepath.Join(outDir, filepath.FromSlash(name))
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		var out []byte
		relOut := name
		if strings.HasSuffix(name, templateExt) {
			relOut = strings.TrimSuffix(name, templateExt)
			dst = strings.TrimSuffix(dst, templateExt)
			out, err = render(p.MarketplaceFiles, name, data)
			if err != nil {
				return err
			}
		} else {
			out, err = fs.ReadFile(p.MarketplaceFiles, name)
			if err != nil {
				return err
			}
		}
		if relOut == p.MarketplaceManifest && hasOverrides {
			out, err = mergeMarketplaceJSON(out, rootOverrides, plugins)
			if err != nil {
				return fmt.Errorf("%s: %w", relOut, err)
			}
		}
		if strings.HasSuffix(dst, ".json") && !json.Valid(out) {
			return fmt.Errorf("template %s rendered invalid JSON:\n%s", name, out)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dst, out, 0o644)
	})
}

func mergeMarketplaceJSON(raw []byte, rootOverrides map[string]any, plugins []MarketplacePlugin) ([]byte, error) {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("invalid manifest JSON before merging overrides: %w", err)
	}
	if len(rootOverrides) > 0 {
		for _, pk := range MarketplaceProtectedRootKeys {
			if _, exists := rootOverrides[pk]; exists {
				return nil, fmt.Errorf("cannot override protected key %q", pk)
			}
		}
		mergeJSONMaps(doc, rootOverrides)
	}

	byName := make(map[string]map[string]any)
	for _, pl := range plugins {
		if len(pl.Overrides) > 0 {
			for _, pk := range MarketplaceProtectedPluginKeys {
				if _, exists := pl.Overrides[pk]; exists {
					return nil, fmt.Errorf("plugin %q: cannot override protected key %q", pl.Metadata.Name, pk)
				}
			}
			byName[pl.Metadata.Name] = pl.Overrides
		}
	}
	if len(byName) > 0 {
		rawPlugins, ok := doc["plugins"].([]any)
		if !ok {
			return nil, fmt.Errorf("manifest does not have a \"plugins\" array to merge plugin overrides into")
		}
		for _, item := range rawPlugins {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			name, _ := entry["name"].(string)
			if ov, found := byName[name]; found {
				mergeJSONMaps(entry, ov)
			}
		}
	}

	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

// mergeJSONMaps recursively merges src into dst. Nested objects are merged by
// key; scalars and arrays in src replace dst.
func mergeJSONMaps(dst, src map[string]any) {
	for k, sv := range src {
		if sm, ok := sv.(map[string]any); ok {
			if dm, ok := dst[k].(map[string]any); ok {
				mergeJSONMaps(dm, sm)
				continue
			}
			cloned := make(map[string]any, len(sm))
			mergeJSONMaps(cloned, sm)
			dst[k] = cloned
			continue
		}
		dst[k] = sv
	}
}

// MarketplaceREADMEPlatform describes one target platform included in a
// marketplace build for README generation.
type MarketplaceREADMEPlatform struct {
	Platform *platform.Platform
	Plugins  []MarketplacePlugin
}

// WriteMarketplaceREADME writes a README.md at outDir/README.md describing the
// marketplace plugins and client installation instructions.
func WriteMarketplaceREADME(outDir string, meta MarketplaceMetadata, allPlugins []MarketplacePlugin, targets []MarketplaceREADMEPlatform, unified bool) error {
	var b strings.Builder
	title := meta.DisplayName
	if title == "" {
		title = meta.Name
	}
	fmt.Fprintf(&b, "# %s\n", title)
	if meta.Description != "" {
		fmt.Fprintf(&b, "\n%s\n", meta.Description)
	}

	hasCategory := false
	for _, p := range allPlugins {
		if p.Category != "" {
			hasCategory = true
			break
		}
	}
	b.WriteString("\n## Plugins\n\n")
	if hasCategory {
		b.WriteString("| Plugin | Version | Category | Description |\n")
		b.WriteString("| --- | --- | --- | --- |\n")
		for _, p := range allPlugins {
			fmt.Fprintf(&b, "| `%s` | %s | %s | %s |\n",
				p.Metadata.Name, p.Metadata.Version, escapeTableCell(p.Category), escapeTableCell(p.Metadata.Description))
		}
	} else {
		b.WriteString("| Plugin | Version | Description |\n")
		b.WriteString("| --- | --- | --- |\n")
		for _, p := range allPlugins {
			fmt.Fprintf(&b, "| `%s` | %s | %s |\n",
				p.Metadata.Name, p.Metadata.Version, escapeTableCell(p.Metadata.Description))
		}
	}

	repoSlug := githubRepoSlug(meta.Repository)
	repoURL := meta.Repository
	if repoURL == "" {
		repoURL = "https://github.com/<owner>/<repo>"
	}
	if repoSlug == "" {
		repoSlug = "<owner>/<repo>"
	}
	examplePlugin := "my-plugin"
	if len(allPlugins) > 0 {
		examplePlugin = allPlugins[0].Metadata.Name
	}

	b.WriteString("\n## Install\n")
	for _, t := range targets {
		if len(t.Plugins) == 0 {
			continue
		}
		firstPlugin := examplePlugin
		if len(t.Plugins) > 0 {
			firstPlugin = t.Plugins[0].Metadata.Name
		}
		switch t.Platform.Name {
		case "claude-code":
			b.WriteString("\n### Claude Code\n\n```sh\n")
			fmt.Fprintf(&b, "claude plugin marketplace add %s\n", repoSlug)
			fmt.Fprintf(&b, "claude plugin install %s@%s\n", firstPlugin, meta.Name)
			b.WriteString("```\n")
		case "cursor":
			b.WriteString("\n### Cursor\n\n")
			fmt.Fprintf(&b, "In Cursor, open **Settings → Plugins → Add Marketplace** and import `%s`, or run:\n\n```sh\n", repoURL)
			fmt.Fprintf(&b, "cursor-agent plugin marketplace add %s\n", repoURL)
			b.WriteString("```\n")
		case "agent-plugin":
			b.WriteString("\n### Codex (`agent-plugin`)\n\n```sh\n")
			fmt.Fprintf(&b, "codex plugin marketplace add %s\n", repoSlug)
			fmt.Fprintf(&b, "codex plugin add %s@%s\n", firstPlugin, meta.Name)
			b.WriteString("```\n")
		case "copilot":
			b.WriteString("\n### VS Code / GitHub Copilot\n\n")
			fmt.Fprintf(&b, "Add `%q` to `chat.plugins.marketplaces` in VS Code `settings.json`, or run:\n\n```sh\n", repoSlug)
			fmt.Fprintf(&b, "copilot plugin marketplace add %s\n", repoSlug)
			b.WriteString("```\n")
		case "antigravity":
			b.WriteString("\n### Antigravity\n\nInstall an individual plugin directory:\n\n```sh\n")
			fmt.Fprintf(&b, "agy plugin install %s\n", readmePluginPath(t.Platform.Name, firstPlugin, unified))
			b.WriteString("```\n")
		case "gemini-cli":
			b.WriteString("\n### Gemini CLI\n\nLink or install an individual extension directory:\n\n```sh\n")
			fmt.Fprintf(&b, "gemini extensions link %s\n", readmePluginPath(t.Platform.Name, firstPlugin, unified))
			b.WriteString("```\n")
		case "pi":
			b.WriteString("\n### Pi\n\nInstall an individual package directory:\n\n```sh\n")
			fmt.Fprintf(&b, "pi install %s\n", readmePluginPath(t.Platform.Name, firstPlugin, unified))
			b.WriteString("```\n")
		default:
			fmt.Fprintf(&b, "\n### %s\n\n", t.Platform.Name)
			if t.Platform.SupportsMarketplace() {
				fmt.Fprintf(&b, "Marketplace manifest: `%s`\n", t.Platform.MarketplaceManifest)
			} else {
				fmt.Fprintf(&b, "Plugin directories: `%s`\n", readmePluginPath(t.Platform.Name, "<plugin>", unified))
			}
		}
	}

	b.WriteString("\n---\n\nGenerated with [fanout](https://github.com/taylortyler-1/fanout).\n")
	return os.WriteFile(filepath.Join(outDir, "README.md"), []byte(b.String()), 0o644)
}

func readmePluginPath(platformName, pluginName string, unified bool) string {
	if unified {
		return "./plugins/" + platformName + "/" + pluginName
	}
	return "./" + pluginName
}

func escapeTableCell(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "|", `\|`)
	return strings.TrimSpace(s)
}

func githubRepoSlug(repoURL string) string {
	if repoURL == "" {
		return ""
	}
	u, err := url.Parse(repoURL)
	if err != nil || !strings.EqualFold(u.Hostname(), "github.com") {
		return ""
	}
	parts := strings.Split(strings.Trim(strings.TrimSuffix(u.Path, ".git"), "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return ""
	}
	return parts[0] + "/" + parts[1]
}
