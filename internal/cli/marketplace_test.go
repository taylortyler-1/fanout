package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func makeMarketplaceFixture(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	put(t, filepath.Join(repo, "fanout.yaml"), `name: acme-plugins
displayName: Acme Engineering Plugins
description: Internal skills, agents, and MCP tools
author:
  name: Platform Team
  email: platform@acme.com
homepage: https://acme.com/plugins
repository: https://github.com/acme/ai-plugins
license: MIT
platforms: [claude-code, cursor, agent-plugin, copilot]
fanout:
  claude-code:
    metadata:
      version: 2.0.0
plugins:
  - ./plugins/code-review
  - path: ./plugins/db-tools
    category: database
    fanout:
      agent-plugin:
        policy:
          installation: INSTALLED_BY_DEFAULT
`)
	// Plugin 1: omits author/license/repository/homepage so inheritance is exercised.
	put(t, filepath.Join(repo, "plugins", "code-review", "fanout.yaml"), `name: code-review
version: 1.0.0
description: Review pull requests
`)
	put(t, filepath.Join(repo, "plugins", "code-review", "review-pr", "SKILL.md"), `---
name: review-pr
description: Review a pull request for bugs and clarity.
---

Review the pull request carefully.
`)
	put(t, filepath.Join(repo, "plugins", "code-review", "agents", "reviewer.md"), `---
name: reviewer
description: Reviews code changes.
---

You are a code reviewer.
`)

	// Plugin 2: overrides author explicitly and includes MCP server.
	put(t, filepath.Join(repo, "plugins", "db-tools", "fanout.yaml"), `name: db-tools
version: 0.3.0
description: Query internal databases
author:
  name: Data Team
`)
	put(t, filepath.Join(repo, "plugins", "db-tools", "query-sql", "SKILL.md"), `---
name: query-sql
description: Write safe read-only SQL queries.
---

Write safe read-only SQL.
`)
	put(t, filepath.Join(repo, "plugins", "db-tools", "mcp.json"), `{
  "mcpServers": {
    "sql": { "type": "streamable-http", "url": "https://db.acme.com/mcp" }
  }
}
`)
	return repo
}

func TestMarketplaceBuildUnified(t *testing.T) {
	repo := makeMarketplaceFixture(t)
	outDir := filepath.Join(t.TempDir(), "dist")

	stdout, stderr, err := executeSplit("build", repo, "-o", outDir)
	if err != nil {
		t.Fatalf("build unified: %v\nstdout:\n%s\nstderr:\n%s", err, stdout, stderr)
	}
	if !strings.Contains(stdout, "built marketplace acme-plugins (2 plugin(s)") {
		t.Errorf("unexpected stdout:\n%s", stdout)
	}
	if !strings.Contains(stdout, "claude plugin marketplace add") {
		t.Errorf("expected marketplace try command:\n%s", stdout)
	}

	// Verify all 4 marketplace manifests exist at outDir root.
	manifests := map[string]string{
		"claude-code":  ".claude-plugin/marketplace.json",
		"cursor":       ".cursor-plugin/marketplace.json",
		"agent-plugin": ".agents/plugins/marketplace.json",
		"copilot":      ".github/plugin/marketplace.json",
	}
	for plat, rel := range manifests {
		b, err := os.ReadFile(filepath.Join(outDir, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("missing %s manifest at %s: %v", plat, rel, err)
		}
		var doc map[string]any
		if err := json.Unmarshal(b, &doc); err != nil {
			t.Fatalf("%s invalid JSON: %v", plat, err)
		}
		if doc["name"] != "acme-plugins" {
			t.Errorf("%s name = %v", plat, doc["name"])
		}
		plugs := doc["plugins"].([]any)
		if len(plugs) != 2 {
			t.Fatalf("%s plugins len = %d, want 2", plat, len(plugs))
		}
		if plat == "claude-code" {
			md := doc["metadata"].(map[string]any)
			if md["version"] != "2.0.0" {
				t.Errorf("claude-code root override not merged: %+v", doc)
			}
			first := plugs[0].(map[string]any)
			if first["source"] != "./plugins/claude-code/code-review" {
				t.Errorf("claude-code source = %v", first["source"])
			}
		}
		if plat == "agent-plugin" {
			second := plugs[1].(map[string]any)
			pol := second["policy"].(map[string]any)
			if pol["installation"] != "INSTALLED_BY_DEFAULT" || pol["authentication"] != "ON_INSTALL" {
				t.Errorf("codex policy override failed: %+v", pol)
			}
			if second["category"] != "database" {
				t.Errorf("codex category = %v", second["category"])
			}
		}
	}

	// Inner claude-code plugin must NOT have its own nested marketplace.json.
	if _, err := os.Stat(filepath.Join(outDir, "plugins", "claude-code", "code-review", ".claude-plugin", "marketplace.json")); !os.IsNotExist(err) {
		t.Fatalf("unexpected inner marketplace.json inside marketplace plugin")
	}

	// Verify metadata inheritance on code-review vs explicit override on db-tools.
	b, err := os.ReadFile(filepath.Join(outDir, "plugins", "claude-code", "code-review", ".claude-plugin", "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var crPlugin map[string]any
	if err := json.Unmarshal(b, &crPlugin); err != nil {
		t.Fatal(err)
	}
	if crPlugin["license"] != "MIT" || crPlugin["repository"] != "https://github.com/acme/ai-plugins" {
		t.Errorf("code-review did not inherit metadata: %+v", crPlugin)
	}
	if author := crPlugin["author"].(map[string]any); author["name"] != "Platform Team" {
		t.Errorf("code-review did not inherit author: %+v", author)
	}

	b, err = os.ReadFile(filepath.Join(outDir, "plugins", "claude-code", "db-tools", ".claude-plugin", "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var dbPlugin map[string]any
	if err := json.Unmarshal(b, &dbPlugin); err != nil {
		t.Fatal(err)
	}
	if author := dbPlugin["author"].(map[string]any); author["name"] != "Data Team" {
		t.Errorf("db-tools explicit author overwritten: %+v", author)
	}

	// Unified README exists.
	readme, err := os.ReadFile(filepath.Join(outDir, "README.md"))
	if err != nil || !strings.Contains(string(readme), "# Acme Engineering Plugins") {
		t.Fatalf("missing or unexpected README: %v\n%s", err, readme)
	}

	// Non-empty output requires --force.
	if _, _, err := executeSplit("build", repo, "-o", outDir); err == nil {
		t.Fatal("expected error rebuilding into non-empty dir without --force")
	}
	if _, _, err := executeSplit("build", repo, "-o", outDir, "--force"); err != nil {
		t.Fatalf("rebuild with --force failed: %v", err)
	}
}

func TestMarketplaceBuildPerPlatformAndNonMarketplaceTargets(t *testing.T) {
	repo := makeMarketplaceFixture(t)
	outDir := filepath.Join(t.TempDir(), "dist")

	stdout, stderr, err := executeSplit("build", repo, "-p", "all", "--layout", "per-platform", "-o", outDir)
	if err != nil {
		t.Fatalf("per-platform build: %v\nstdout:\n%s\nstderr:\n%s", err, stdout, stderr)
	}

	// Non-marketplace platforms warn AND still build plugin dirs.
	for _, plat := range []string{"antigravity", "gemini-cli", "pi"} {
		if !strings.Contains(stderr, "warning: "+plat+": no marketplace manifest format") {
			t.Errorf("expected warning for %s in stderr:\n%s", plat, stderr)
		}
		if _, err := os.Stat(filepath.Join(outDir, plat, "code-review")); err != nil {
			t.Errorf("missing %s/code-review: %v", plat, err)
		}
		if _, err := os.Stat(filepath.Join(outDir, plat, "README.md")); err != nil {
			t.Errorf("missing %s/README.md: %v", plat, err)
		}
	}

	// Claude Code per-platform marketplace has ./plugins/<name> sources.
	b, err := os.ReadFile(filepath.Join(outDir, "claude-code", ".claude-plugin", "marketplace.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"source": "./plugins/code-review"`) {
		t.Errorf("unexpected per-platform source:\n%s", b)
	}
	if _, err := os.Stat(filepath.Join(outDir, "claude-code", "plugins", "code-review", ".claude-plugin", "plugin.json")); err != nil {
		t.Fatalf("missing per-platform plugin output: %v", err)
	}
}

func TestMarketplaceGlobAndPlatformIntersectionAndPluginFilter(t *testing.T) {
	repo := t.TempDir()
	put(t, filepath.Join(repo, "fanout.yaml"), `name: glob-market
platforms: [claude-code, cursor]
plugins:
  - ./plugins/*
`)
	// Plugin A supports both platforms (omits platforms:).
	put(t, filepath.Join(repo, "plugins", "alpha", "fanout.yaml"), "name: alpha\nversion: 1.0.0\n")
	put(t, filepath.Join(repo, "plugins", "alpha", "s1", "SKILL.md"), "---\nname: s1\ndescription: Skill one.\n---\nBody.\n")
	// Plugin B opts out of cursor (only claude-code).
	put(t, filepath.Join(repo, "plugins", "beta", "fanout.yaml"), "name: beta\nversion: 1.0.0\nplatforms: [claude-code]\n")
	put(t, filepath.Join(repo, "plugins", "beta", "s2", "SKILL.md"), "---\nname: s2\ndescription: Skill two.\n---\nBody.\n")
	// Non-directory file and hidden dir under plugins/ must be ignored by glob.
	put(t, filepath.Join(repo, "plugins", "README.md"), "ignored")
	put(t, filepath.Join(repo, "plugins", ".hidden", "x"), "ignored")

	outDir := filepath.Join(t.TempDir(), "dist")
	_, stderr, err := executeSplit("build", repo, "-o", outDir)
	if err != nil {
		t.Fatalf("build glob: %v\nstderr:\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "warning: beta: skipping cursor (not in plugin platforms)") {
		t.Errorf("expected intersection skip warning:\n%s", stderr)
	}

	// Cursor manifest should only contain alpha, while claude-code contains alpha and beta.
	cb, err := os.ReadFile(filepath.Join(outDir, ".cursor-plugin", "marketplace.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(cb), "beta") || !strings.Contains(string(cb), "alpha") {
		t.Errorf("cursor manifest should only have alpha:\n%s", cb)
	}
	clb, err := os.ReadFile(filepath.Join(outDir, ".claude-plugin", "marketplace.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(clb), "alpha") || !strings.Contains(string(clb), "beta") {
		t.Errorf("claude-code manifest should have alpha and beta:\n%s", clb)
	}

	// --plugin beta leaves cursor with 0 plugins (skipped with warning) and builds claude-code.
	outFiltered := filepath.Join(t.TempDir(), "dist-filtered")
	_, stderr, err = executeSplit("build", repo, "--plugin", "beta", "-o", outFiltered)
	if err != nil {
		t.Fatalf("build --plugin beta: %v\nstderr:\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "warning: cursor: no plugins to package; skipping") {
		t.Errorf("expected empty-target warning for cursor:\n%s", stderr)
	}
	if _, err := os.Stat(filepath.Join(outFiltered, ".cursor-plugin", "marketplace.json")); !os.IsNotExist(err) {
		t.Errorf("expected cursor manifest skipped when 0 plugins matched")
	}
	if _, err := os.Stat(filepath.Join(outFiltered, ".claude-plugin", "marketplace.json")); err != nil {
		t.Errorf("expected claude-code manifest: %v", err)
	}
}

func TestMarketplaceValidateAndFlagGuards(t *testing.T) {
	repo := makeMarketplaceFixture(t)
	stdout, stderr, err := executeSplit("validate", repo)
	if err != nil {
		t.Fatalf("validate: %v\nstdout:\n%s\nstderr:\n%s", err, stdout, stderr)
	}
	if !strings.Contains(stdout, "✓ marketplace acme-plugins (2 plugin(s), layout: unified)") {
		t.Errorf("unexpected validate output:\n%s", stdout)
	}
	if !strings.Contains(stdout, "✓ code-review@1.0.0") || !strings.Contains(stdout, "✓ db-tools@0.3.0") {
		t.Errorf("missing per-plugin validate lines:\n%s", stdout)
	}

	// Single-plugin-only flags rejected in marketplace mode.
	for _, flag := range [][]string{
		{"--skill", "review-pr"},
		{"--agent", "reviewer"},
		{"--plugin-version", "1.0.0"},
	} {
		args := append([]string{"build", repo, "-o", filepath.Join(t.TempDir(), "out")}, flag...)
		if _, _, err := executeSplit(args...); err == nil {
			t.Errorf("expected error for %v in marketplace mode", flag)
		}
	}

	// Marketplace-only flags rejected in single-plugin mode.
	single := t.TempDir()
	put(t, filepath.Join(single, "fanout.yaml"), "name: single\nversion: 1.0.0\n")
	put(t, filepath.Join(single, "s1", "SKILL.md"), "---\nname: s1\ndescription: Skill.\n---\nBody.\n")
	for _, flag := range [][]string{
		{"--layout", "per-platform"},
		{"--plugin", "single"},
	} {
		args := append([]string{"build", single, "-o", filepath.Join(t.TempDir(), "out")}, flag...)
		if _, _, err := executeSplit(args...); err == nil {
			t.Errorf("expected error for %v in single-plugin mode", flag)
		}
	}
}

func TestMarketplaceValidationErrors(t *testing.T) {
	t.Run("path traversal", func(t *testing.T) {
		repo := t.TempDir()
		put(t, filepath.Join(repo, "fanout.yaml"), "name: m\nplugins:\n  - ../outside\n")
		if _, _, err := executeSplit("validate", repo); err == nil {
			t.Fatal("expected error for path traversal")
		}
	})

	t.Run("glob on object entry", func(t *testing.T) {
		repo := t.TempDir()
		put(t, filepath.Join(repo, "fanout.yaml"), "name: m\nplugins:\n  - path: ./plugins/*\n    category: dev\n")
		if _, _, err := executeSplit("validate", repo); err == nil {
			t.Fatal("expected error for glob on object entry")
		}
	})

	t.Run("nested marketplace", func(t *testing.T) {
		repo := t.TempDir()
		put(t, filepath.Join(repo, "fanout.yaml"), "name: m\nplugins: [./plugins/sub]\n")
		put(t, filepath.Join(repo, "plugins", "sub", "fanout.yaml"), "name: sub\nplugins: [./inner]\n")
		if _, _, err := executeSplit("validate", repo); err == nil {
			t.Fatal("expected error for nested marketplace")
		}
	})

	t.Run("duplicate plugin names", func(t *testing.T) {
		repo := t.TempDir()
		put(t, filepath.Join(repo, "fanout.yaml"), "name: m\nplugins: [./a, ./b]\n")
		put(t, filepath.Join(repo, "a", "fanout.yaml"), "name: same\nversion: 1.0.0\n")
		put(t, filepath.Join(repo, "a", "s1", "SKILL.md"), "---\nname: s1\ndescription: One.\n---\nBody.\n")
		put(t, filepath.Join(repo, "b", "fanout.yaml"), "name: same\nversion: 1.0.0\n")
		put(t, filepath.Join(repo, "b", "s2", "SKILL.md"), "---\nname: s2\ndescription: Two.\n---\nBody.\n")
		if _, _, err := executeSplit("validate", repo); err == nil {
			t.Fatal("expected error for duplicate plugin names")
		}
	})

	t.Run("disjoint platforms", func(t *testing.T) {
		repo := t.TempDir()
		put(t, filepath.Join(repo, "fanout.yaml"), "name: m\nplatforms: [cursor]\nplugins: [./a]\n")
		put(t, filepath.Join(repo, "a", "fanout.yaml"), "name: a\nversion: 1.0.0\nplatforms: [claude-code]\n")
		put(t, filepath.Join(repo, "a", "s1", "SKILL.md"), "---\nname: s1\ndescription: One.\n---\nBody.\n")
		if _, _, err := executeSplit("validate", repo); err == nil {
			t.Fatal("expected error for disjoint plugin platforms")
		}
	})

	t.Run("unified manifest collision with custom platforms", func(t *testing.T) {
		p1 := t.TempDir()
		put(t, filepath.Join(p1, "platform.yaml"), "name: custom-one\nmarketplaceManifest: shared/marketplace.json\n")
		put(t, filepath.Join(p1, "files", "README.md"), "p1")
		put(t, filepath.Join(p1, "marketplace", "shared", "marketplace.json.tmpl"), `{"name": {{ json .Marketplace.Name }}, "plugins": []}`)

		p2 := t.TempDir()
		put(t, filepath.Join(p2, "platform.yaml"), "name: custom-two\nmarketplaceManifest: shared/marketplace.json\n")
		put(t, filepath.Join(p2, "files", "README.md"), "p2")
		put(t, filepath.Join(p2, "marketplace", "shared", "marketplace.json.tmpl"), `{"name": {{ json .Marketplace.Name }}, "plugins": []}`)

		repo2 := t.TempDir()
		put(t, filepath.Join(repo2, "fanout.yaml"), "name: m\nplugins: [./a]\n")
		put(t, filepath.Join(repo2, "a", "s1", "SKILL.md"), "---\nname: s1\ndescription: One.\n---\nBody.\n")
		if _, _, err := executeSplit("validate", repo2, "--platform-dir", p1, "--platform-dir", p2); err == nil {
			t.Fatal("expected collision error for two platforms with same marketplaceManifest")
		}
	})
}

func TestInitMarketplace(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my-market")
	stdout, stderr, err := executeSplit("init", dir, "--marketplace", "--mcp")
	if err != nil {
		t.Fatalf("init --marketplace: %v\nstdout:\n%s\nstderr:\n%s", err, stdout, stderr)
	}
	if !strings.Contains(stdout, "Created marketplace") {
		t.Errorf("unexpected init stdout:\n%s", stdout)
	}

	// Must immediately validate and build cleanly.
	if _, _, err := executeSplit("validate", dir); err != nil {
		t.Fatalf("validate scaffolded marketplace: %v", err)
	}
	dist := filepath.Join(t.TempDir(), "dist")
	if _, _, err := executeSplit("build", dir, "-o", dist); err != nil {
		t.Fatalf("build scaffolded marketplace: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dist, ".claude-plugin", "marketplace.json")); err != nil {
		t.Fatalf("expected built marketplace manifest: %v", err)
	}

	// Re-running init refuses to overwrite.
	if _, _, err := executeSplit("init", dir, "--marketplace"); err == nil {
		t.Fatal("expected init to refuse overwriting existing fanout.yaml")
	}

	// Existing plugins/ directory prevents creating example-plugin.
	existing := filepath.Join(t.TempDir(), "existing-market")
	put(t, filepath.Join(existing, "plugins", "my-plugin", "s1", "SKILL.md"), "---\nname: s1\ndescription: Existing.\n---\nBody.\n")
	stdout, _, err = executeSplit("init", existing, "--marketplace")
	if err != nil {
		t.Fatalf("init existing marketplace: %v", err)
	}
	if !strings.Contains(stdout, "found 1 existing plugin dir(s)") {
		t.Errorf("unexpected stdout for existing plugins dir:\n%s", stdout)
	}
	if _, err := os.Stat(filepath.Join(existing, "plugins", "example-plugin")); !os.IsNotExist(err) {
		t.Fatal("init should not create example-plugin when plugins/ already has plugins")
	}
}

func TestMarketplaceBuildWatch(t *testing.T) {
	origInterval := watchInterval
	watchInterval = 25 * time.Millisecond
	t.Cleanup(func() { watchInterval = origInterval })

	repo := makeMarketplaceFixture(t)
	skillPath := filepath.Join(repo, "plugins", "code-review", "review-pr", "SKILL.md")
	dist := filepath.Join(t.TempDir(), "dist")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var stdout, stderr syncBuffer
	cmd := NewRootCmd()
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs([]string{"build", repo, "-p", "claude-code", "-o", dist, "--watch"})

	done := make(chan error, 1)
	go func() {
		done <- cmd.ExecuteContext(ctx)
	}()

	waitFor := func(desc string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if cond() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s\nstdout:\n%s\nstderr:\n%s", desc, stdout.String(), stderr.String())
	}

	outSkill := filepath.Join(dist, "plugins", "claude-code", "code-review", "skills", "review-pr", "SKILL.md")
	waitFor("initial marketplace build", func() bool {
		b, err := os.ReadFile(outSkill)
		return err == nil && strings.Contains(string(b), "Review the pull request carefully.") && strings.Contains(stdout.String(), "Watching ")
	})

	put(t, skillPath, "---\nname: review-pr\ndescription: Updated.\n---\nUpdated instructions.\n")
	waitFor("marketplace rebuild", func() bool {
		b, err := os.ReadFile(outSkill)
		return err == nil && strings.Contains(string(b), "Updated instructions.")
	})

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("watch exited with error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("watch did not exit after cancel")
	}
}

func TestMarketplaceFanoutAllOverrides(t *testing.T) {
	repo := t.TempDir()
	put(t, filepath.Join(repo, "fanout.yaml"), `name: acme-plugins
description: Shared catalog
author:
  name: Platform Team
platforms: [claude-code, copilot, agent-plugin, pi]
fanout:
  all:
    metadata:
      version: 1.0.0
      team: platform
  claude-code:
    metadata:
      version: 2.0.0
plugins:
  - path: ./plugins/code-review
    fanout:
      all:
        tags: [review]
  - path: ./plugins/db-tools
    fanout:
      all:
        tags: [database]
        policy:
          installation: AVAILABLE
          authentication: ON_USE
      agent-plugin:
        policy:
          installation: INSTALLED_BY_DEFAULT
`)
	put(t, filepath.Join(repo, "plugins", "code-review", "fanout.yaml"), "name: code-review\nversion: 1.0.0\n")
	put(t, filepath.Join(repo, "plugins", "code-review", "s1", "SKILL.md"), "---\nname: s1\ndescription: Skill one.\n---\nBody.\n")
	put(t, filepath.Join(repo, "plugins", "db-tools", "fanout.yaml"), "name: db-tools\nversion: 0.2.0\n")
	put(t, filepath.Join(repo, "plugins", "db-tools", "s2", "SKILL.md"), "---\nname: s2\ndescription: Skill two.\n---\nBody.\n")

	// Validate must succeed without unknown-platform warnings for fanout.all.
	_, stderr, err := executeSplit("validate", repo)
	if err != nil {
		t.Fatalf("validate failed: %v\nstderr:\n%s", err, stderr)
	}
	if strings.Contains(stderr, `unknown platform "all"`) {
		t.Errorf("unexpected unknown platform warning for fanout.all:\n%s", stderr)
	}

	readJSON := func(t *testing.T, p string) map[string]any {
		t.Helper()
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := json.Unmarshal(b, &doc); err != nil {
			t.Fatal(err)
		}
		return doc
	}

	verifyManifests := func(t *testing.T, claudePath, copilotPath, codexPath string) {
		t.Helper()
		claudeDoc := readJSON(t, claudePath)
		claudeMD := claudeDoc["metadata"].(map[string]any)
		if claudeMD["version"] != "2.0.0" || claudeMD["team"] != "platform" || claudeDoc["description"] != "Shared catalog" {
			t.Errorf("claude-code doc = %+v", claudeDoc)
		}
		claudePlugs := claudeDoc["plugins"].([]any)
		crTags := claudePlugs[0].(map[string]any)["tags"].([]any)
		if len(crTags) != 1 || crTags[0] != "review" {
			t.Errorf("claude-code code-review tags = %+v", crTags)
		}
		claudeDBPol := claudePlugs[1].(map[string]any)["policy"].(map[string]any)
		if claudeDBPol["installation"] != "AVAILABLE" || claudeDBPol["authentication"] != "ON_USE" {
			t.Errorf("claude-code db-tools policy = %+v", claudeDBPol)
		}

		copilotDoc := readJSON(t, copilotPath)
		copilotMD := copilotDoc["metadata"].(map[string]any)
		if copilotMD["version"] != "1.0.0" || copilotMD["team"] != "platform" {
			t.Errorf("copilot metadata = %+v", copilotMD)
		}

		codexDoc := readJSON(t, codexPath)
		codexMD := codexDoc["metadata"].(map[string]any)
		if codexMD["version"] != "1.0.0" || codexMD["team"] != "platform" {
			t.Errorf("agent-plugin metadata = %+v", codexMD)
		}
		codexPlugs := codexDoc["plugins"].([]any)
		codexDBPol := codexPlugs[1].(map[string]any)["policy"].(map[string]any)
		if codexDBPol["installation"] != "INSTALLED_BY_DEFAULT" || codexDBPol["authentication"] != "ON_USE" {
			t.Errorf("agent-plugin db-tools policy = %+v", codexDBPol)
		}
	}

	// Unified layout.
	unifiedOut := filepath.Join(t.TempDir(), "dist-unified")
	if _, stderr, err := executeSplit("build", repo, "-o", unifiedOut); err != nil {
		t.Fatalf("unified build failed: %v\nstderr:\n%s", err, stderr)
	}
	verifyManifests(t,
		filepath.Join(unifiedOut, ".claude-plugin", "marketplace.json"),
		filepath.Join(unifiedOut, ".github", "plugin", "marketplace.json"),
		filepath.Join(unifiedOut, ".agents", "plugins", "marketplace.json"),
	)

	// Per-platform layout.
	perPlatOut := filepath.Join(t.TempDir(), "dist-per-platform")
	if _, stderr, err := executeSplit("build", repo, "--layout", "per-platform", "-o", perPlatOut); err != nil {
		t.Fatalf("per-platform build failed: %v\nstderr:\n%s", err, stderr)
	}
	verifyManifests(t,
		filepath.Join(perPlatOut, "claude-code", ".claude-plugin", "marketplace.json"),
		filepath.Join(perPlatOut, "copilot", ".github", "plugin", "marketplace.json"),
		filepath.Join(perPlatOut, "agent-plugin", ".agents", "plugins", "marketplace.json"),
	)

	// Protected keys in fanout.all must fail validate for both root and plugin entries.
	for _, tc := range []struct {
		name    string
		yaml    string
		wantErr string
	}{
		{
			name:    "root fanout.all protected name",
			yaml:    "name: m\nfanout:\n  all:\n    name: bad\nplugins: [./plugins/code-review]\n",
			wantErr: `fanout.all cannot override protected key "name"`,
		},
		{
			name:    "root fanout.all protected plugins",
			yaml:    "name: m\nfanout:\n  all:\n    plugins: []\nplugins: [./plugins/code-review]\n",
			wantErr: `fanout.all cannot override protected key "plugins"`,
		},
		{
			name:    "plugin fanout.all protected name",
			yaml:    "name: m\nplugins:\n  - path: ./plugins/code-review\n    fanout:\n      all:\n        name: bad\n",
			wantErr: `fanout.all cannot override protected key "name"`,
		},
		{
			name:    "plugin fanout.all protected source",
			yaml:    "name: m\nplugins:\n  - path: ./plugins/code-review\n    fanout:\n      all:\n        source: ./bad\n",
			wantErr: `fanout.all cannot override protected key "source"`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			badRepo := t.TempDir()
			put(t, filepath.Join(badRepo, "fanout.yaml"), tc.yaml)
			put(t, filepath.Join(badRepo, "plugins", "code-review", "fanout.yaml"), "name: code-review\nversion: 1.0.0\n")
			put(t, filepath.Join(badRepo, "plugins", "code-review", "s1", "SKILL.md"), "---\nname: s1\ndescription: Skill.\n---\nBody.\n")
			_, _, err := executeSplit("validate", badRepo)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}
