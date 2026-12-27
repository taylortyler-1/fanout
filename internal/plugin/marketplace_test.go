package plugin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/taylortyler-1/fanout/internal/platform"
	"github.com/taylortyler-1/fanout/internal/skill"
)

func TestBuildMarketplaceManifestAllBuiltinPlatforms(t *testing.T) {
	meta := MarketplaceMetadata{
		Name:        "acme-plugins",
		DisplayName: "Acme Engineering Plugins",
		Description: "Internal tools",
		Author:      Author{Name: "Platform Team", Email: "platform@acme.com"},
		Repository:  "https://github.com/acme/ai-plugins",
		License:     "MIT",
	}
	plugins := []MarketplacePlugin{
		{
			Metadata:   Metadata{Name: "code-review", Version: "1.0.0", Description: "Review PRs"},
			Category:   "development",
			SourcePath: "./plugins/p/code-review",
		},
		{
			Metadata:   Metadata{Name: "db-tools", Version: "0.2.0", Description: "Query DBs"},
			SourcePath: "./plugins/p/db-tools",
		},
	}

	for _, platName := range []string{"claude-code", "cursor", "agent-plugin", "copilot"} {
		t.Run(platName, func(t *testing.T) {
			p, err := platform.Lookup(platName)
			if err != nil {
				t.Fatal(err)
			}
			out := t.TempDir()
			if err := BuildMarketplaceManifest(p, meta, plugins, nil, out); err != nil {
				t.Fatalf("BuildMarketplaceManifest(%s): %v", platName, err)
			}
			raw, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(p.MarketplaceManifest)))
			if err != nil {
				t.Fatal(err)
			}
			var doc map[string]any
			if err := json.Unmarshal(raw, &doc); err != nil {
				t.Fatalf("invalid JSON: %v\n%s", err, raw)
			}
			if doc["name"] != "acme-plugins" {
				t.Errorf("name = %v, want acme-plugins", doc["name"])
			}
			list, ok := doc["plugins"].([]any)
			if !ok || len(list) != 2 {
				t.Fatalf("plugins = %v, want 2 entries", doc["plugins"])
			}
			first := list[0].(map[string]any)
			if first["name"] != "code-review" {
				t.Errorf("first plugin = %+v", first)
			}
			if platName != "cursor" && first["category"] != "development" {
				t.Errorf("first plugin category = %+v", first)
			}
			switch platName {
			case "agent-plugin":
				iface := doc["interface"].(map[string]any)
				if iface["displayName"] != "Acme Engineering Plugins" {
					t.Errorf("displayName = %v", iface["displayName"])
				}
				src := first["source"].(map[string]any)
				if src["source"] != "local" || src["path"] != "./plugins/p/code-review" {
					t.Errorf("codex source = %+v", src)
				}
				pol := first["policy"].(map[string]any)
				if pol["installation"] != "AVAILABLE" || pol["authentication"] != "ON_INSTALL" {
					t.Errorf("codex policy = %+v", pol)
				}
			case "cursor":
				md := doc["metadata"].(map[string]any)
				if md["description"] != "Internal tools" {
					t.Errorf("cursor metadata = %+v", md)
				}
				if first["source"] != "./plugins/p/code-review" {
					t.Errorf("cursor source = %v", first["source"])
				}
				// cursor/plugins schemas/marketplace.schema.json sets additionalProperties: false
				// and permits only name, source, description, and minClientVersions.
				for _, disallowed := range []string{"version", "category"} {
					if _, exists := first[disallowed]; exists {
						t.Errorf("cursor marketplace plugin entry must not include %q: %+v", disallowed, first)
					}
				}
			case "claude-code", "copilot":
				owner := doc["owner"].(map[string]any)
				if owner["name"] != "Platform Team" || owner["email"] != "platform@acme.com" {
					t.Errorf("owner = %+v", owner)
				}
				if first["source"] != "./plugins/p/code-review" {
					t.Errorf("source = %v", first["source"])
				}
			}
		})
	}
}

func TestBuildMarketplaceManifestOverridesMerge(t *testing.T) {
	p, err := platform.Lookup("agent-plugin")
	if err != nil {
		t.Fatal(err)
	}
	meta := MarketplaceMetadata{Name: "acme-plugins"}
	plugins := []MarketplacePlugin{
		{
			Metadata:   Metadata{Name: "db-tools", Version: "1.0.0"},
			SourcePath: "./plugins/agent-plugin/db-tools",
			Overrides: map[string]any{
				"policy": map[string]any{
					"installation": "INSTALLED_BY_DEFAULT",
				},
			},
		},
	}
	rootOverrides := map[string]any{
		"interface": map[string]any{
			"displayName": "Custom Codex Catalog",
		},
	}
	out := t.TempDir()
	if err := BuildMarketplaceManifest(p, meta, plugins, rootOverrides, out); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(p.MarketplaceManifest)))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	iface := doc["interface"].(map[string]any)
	if iface["displayName"] != "Custom Codex Catalog" {
		t.Errorf("displayName = %v", iface["displayName"])
	}
	entry := doc["plugins"].([]any)[0].(map[string]any)
	pol := entry["policy"].(map[string]any)
	if pol["installation"] != "INSTALLED_BY_DEFAULT" {
		t.Errorf("installation = %v, want INSTALLED_BY_DEFAULT", pol["installation"])
	}
	if pol["authentication"] != "ON_INSTALL" {
		t.Errorf("authentication = %v, want preserved ON_INSTALL", pol["authentication"])
	}
}

func TestBuildClaudeCodeSuppressesInnerMarketplaceInMarketplaceMode(t *testing.T) {
	p, err := platform.Lookup("claude-code")
	if err != nil {
		t.Fatal(err)
	}
	meta := Metadata{Name: "code-review", Version: "1.0.0"}
	skillDir := filepath.Join(t.TempDir(), "hello")
	writeTestFile(t, filepath.Join(skillDir, "SKILL.md"), "---\nname: hello\ndescription: Hello.\n---\nHi.\n", 0o644)
	skills := []*skill.Skill{{Name: "hello", Description: "Hello.", Dir: skillDir}}

	outInMarket := t.TempDir()
	if err := BuildWithAssets(p, meta, skills, Assets{InMarketplace: true}, outInMarket); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(outInMarket, ".claude-plugin", "marketplace.json")); !os.IsNotExist(err) {
		t.Fatalf("expected no inner marketplace.json when InMarketplace=true, got err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(outInMarket, ".claude-plugin", "plugin.json")); err != nil {
		t.Fatalf("expected plugin.json: %v", err)
	}
	inMarketREADME, err := os.ReadFile(filepath.Join(outInMarket, "README.md"))
	if err != nil {
		t.Fatalf("expected README.md: %v", err)
	}
	if strings.Contains(string(inMarketREADME), "single-plugin marketplace") || strings.Contains(string(inMarketREADME), "/plugin marketplace add") {
		t.Errorf("marketplace child README should not advertise standalone marketplace install:\n%s", inMarketREADME)
	}
	if !strings.Contains(string(inMarketREADME), "/plugin install code-review --marketplace") {
		t.Errorf("marketplace child README should show marketplace install command:\n%s", inMarketREADME)
	}
	if !strings.Contains(string(inMarketREADME), "claude --plugin-dir") {
		t.Errorf("marketplace child README should mention --plugin-dir:\n%s", inMarketREADME)
	}

	outStandalone := t.TempDir()
	if err := BuildWithAssets(p, meta, skills, Assets{InMarketplace: false}, outStandalone); err != nil {
		t.Fatal(err)
	}
	standaloneREADME, err := os.ReadFile(filepath.Join(outStandalone, "README.md"))
	if err != nil {
		t.Fatalf("expected standalone README.md: %v", err)
	}
	if !strings.Contains(string(standaloneREADME), "single-plugin marketplace") || !strings.Contains(string(standaloneREADME), "/plugin marketplace add") {
		t.Errorf("standalone README should advertise single-plugin marketplace install:\n%s", standaloneREADME)
	}
}

func TestValidateMarketplaceOverrides(t *testing.T) {
	builtins, err := platform.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	known := make(map[string]*platform.Platform, len(builtins))
	for _, p := range builtins {
		known[p.Name] = p
	}

	// Unknown platform -> warning, no error.
	warnings, err := ValidateMarketplaceOverrides(map[string]map[string]any{
		"future-client": {"foo": "bar"},
	}, known, MarketplaceProtectedRootKeys, "marketplace")
	if err != nil || len(warnings) != 1 || !strings.Contains(warnings[0], "future-client") {
		t.Fatalf("unknown platform: warnings=%v err=%v", warnings, err)
	}

	// Errors: all, non-marketplace platform, protected key, non-kebab key.
	for _, tc := range []struct {
		name string
		ov   map[string]map[string]any
		prot []string
	}{
		{"reserved all", map[string]map[string]any{"all": {"x": 1}}, MarketplaceProtectedRootKeys},
		{"non-marketplace builtin", map[string]map[string]any{"pi": {"x": 1}}, MarketplaceProtectedRootKeys},
		{"protected root key", map[string]map[string]any{"claude-code": {"plugins": []any{}}}, MarketplaceProtectedRootKeys},
		{"protected plugin key", map[string]map[string]any{"claude-code": {"source": "./hack"}}, MarketplaceProtectedPluginKeys},
		{"bad key casing", map[string]map[string]any{"NotKebab": {"x": 1}}, MarketplaceProtectedRootKeys},
		{"non-string nested map key", map[string]map[string]any{"claude-code": {"nested": map[any]any{1: "a"}}}, MarketplaceProtectedRootKeys},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ValidateMarketplaceOverrides(tc.ov, known, tc.prot, "scope"); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestWriteMarketplaceREADME(t *testing.T) {
	claude, _ := platform.Lookup("claude-code")
	pi, _ := platform.Lookup("pi")
	meta := MarketplaceMetadata{
		Name:        "acme-plugins",
		DisplayName: "Acme Plugins",
		Description: "Internal tools",
		Repository:  "https://github.com/acme/ai-plugins",
	}
	all := []MarketplacePlugin{
		{Metadata: Metadata{Name: "code-review", Version: "1.0.0", Description: "Review PRs"}, Category: "dev"},
	}
	out := t.TempDir()
	err := WriteMarketplaceREADME(out, meta, all, []MarketplaceREADMEPlatform{
		{Platform: claude, Plugins: all},
		{Platform: pi, Plugins: all},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(out, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{
		"# Acme Plugins",
		"| Plugin | Version | Category | Description |",
		"`code-review`",
		"claude plugin marketplace add acme/ai-plugins",
		"claude plugin install code-review@acme-plugins",
		"pi install ./plugins/pi/code-review",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("README missing %q:\n%s", want, s)
		}
	}
}
