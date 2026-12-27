package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad(t *testing.T) {
	repo := t.TempDir()
	cfg, err := Load(repo, "")
	if err != nil || len(cfg.ExcludeDirs(repo)) != 1 {
		t.Fatalf("missing optional config: %+v, %v", cfg, err)
	}
	path := filepath.Join(repo, FileName)
	if _, err := Load(repo, path); err == nil {
		t.Fatal("explicit missing config must fail")
	}
	for _, tc := range []struct {
		name, yaml string
		wantErr    bool
	}{
		{"valid", "name: demo\nversion: 1.2.3\nexclude: []\nfiles: [bin, servers/docs]\n", false},
		{"unknown field", "naem: demo\n", true},
		{"invalid YAML", "name: [\n", true},
		{"empty", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.yaml), 0o644); err != nil {
				t.Fatal(err)
			}
			cfg, err := Load(repo, "")
			if (err != nil) != tc.wantErr {
				t.Fatalf("Load: %+v, %v", cfg, err)
			}
			if tc.name == "valid" && (cfg.Name != "demo" || len(cfg.ExcludeDirs(repo)) != 0 || len(cfg.Files) != 2 || cfg.Files[0] != "bin" || cfg.Files[1] != "servers/docs") {
				t.Fatalf("unexpected config: %+v", cfg)
			}
		})
	}
}

func TestLoadMarketplace(t *testing.T) {
	repo := t.TempDir()
	path := filepath.Join(repo, FileName)

	validYAML := `name: acme-plugins
displayName: Acme Plugins
description: Team catalog
author:
  name: Platform Team
  email: platform@acme.com
layout: per-platform
platforms: [claude-code, cursor, agent-plugin, copilot]
fanout:
  all:
    metadata:
      version: 1.0.0
  claude-code:
    metadata:
      version: 2.0.0
plugins:
  - ./plugins/code-review
  - path: ./plugins/db-tools
    category: database
    fanout:
      all:
        tags: [database]
      agent-plugin:
        policy:
          installation: INSTALLED_BY_DEFAULT
`
	if err := os.WriteFile(path, []byte(validYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(repo, "")
	if err != nil {
		t.Fatalf("Load valid marketplace: %v", err)
	}
	if !cfg.IsMarketplace() {
		t.Fatal("expected IsMarketplace() == true")
	}
	if cfg.DisplayName != "Acme Plugins" || cfg.Layout != LayoutPerPlatform {
		t.Fatalf("unexpected marketplace fields: %+v", cfg)
	}
	if cfg.Fanout["all"] == nil || cfg.Fanout["claude-code"] == nil {
		t.Fatalf("expected root all and claude-code overrides: %+v", cfg.Fanout)
	}
	if len(cfg.Plugins) != 2 {
		t.Fatalf("len(Plugins) = %d, want 2", len(cfg.Plugins))
	}
	if cfg.Plugins[0].Path != "./plugins/code-review" || cfg.Plugins[0].IsObject {
		t.Fatalf("unexpected first plugin entry: %+v", cfg.Plugins[0])
	}
	if cfg.Plugins[1].Path != "./plugins/db-tools" || !cfg.Plugins[1].IsObject || cfg.Plugins[1].Category != "database" {
		t.Fatalf("unexpected second plugin entry: %+v", cfg.Plugins[1])
	}
	if cfg.Plugins[1].Fanout["all"] == nil || cfg.Plugins[1].Fanout["agent-plugin"] == nil {
		t.Fatalf("expected all and agent-plugin overrides: %+v", cfg.Plugins[1].Fanout)
	}

	// Empty mapping for fanout.all is valid at both root and plugin level.
	emptyAllYAML := `name: acme-plugins
fanout:
  all: {}
plugins:
  - path: ./plugins/code-review
    fanout:
      all: {}
`
	if err := os.WriteFile(path, []byte(emptyAllYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(repo, ""); err != nil {
		t.Fatalf("Load empty fanout.all mapping: %v", err)
	}

	for _, tc := range []struct {
		name string
		yaml string
	}{
		{"empty plugins", "name: m\nplugins: []\n"},
		{"mix version", "name: m\nversion: 1.0.0\nplugins: [./a]\n"},
		{"mix skills", "name: m\nskills: [a]\nplugins: [./a]\n"},
		{"mix agents", "name: m\nagents: [a]\nplugins: [./a]\n"},
		{"mix files", "name: m\nfiles: [bin]\nplugins: [./a]\n"},
		{"mix icon", "name: m\nicon: ./icon.png\nplugins: [./a]\n"},
		{"mix keywords", "name: m\nkeywords: [k]\nplugins: [./a]\n"},
		{"bad layout", "name: m\nlayout: bogus\nplugins: [./a]\n"},
		{"marketplace layout without plugins", "name: p\nlayout: unified\n"},
		{"displayName without plugins", "name: p\ndisplayName: P\n"},
		{"fanout without plugins", "name: p\nfanout:\n  claude-code:\n    foo: bar\n"},
		{"empty string plugin entry", "name: m\nplugins: [\"\"]\n"},
		{"number plugin entry", "name: m\nplugins: [123]\n"},
		{"object missing path", "name: m\nplugins:\n  - category: dev\n"},
		{"object unknown field", "name: m\nplugins:\n  - path: ./a\n    extra: 1\n"},
		{"object fanout not map", "name: m\nplugins:\n  - path: ./a\n    fanout: [a]\n"},
		{"object fanout platform not map", "name: m\nplugins:\n  - path: ./a\n    fanout:\n      claude-code: nope\n"},
		{"object fanout all not map", "name: m\nplugins:\n  - path: ./a\n    fanout:\n      all: nope\n"},
		{"object fanout all null", "name: m\nplugins:\n  - path: ./a\n    fanout:\n      all:\n"},
		{"root fanout platform not map", "name: m\nfanout:\n  claude-code: nope\nplugins: [./a]\n"},
		{"root fanout all not map", "name: m\nfanout:\n  all: nope\nplugins: [./a]\n"},
		{"root fanout all null", "name: m\nfanout:\n  all:\nplugins: [./a]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.yaml), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(repo, ""); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}
