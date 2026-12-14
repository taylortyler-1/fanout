package plugin

import (
	"bytes"
	"encoding/json"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/taylortyler-1/fanout/internal/agent"
	"github.com/taylortyler-1/fanout/internal/platform"
	"github.com/taylortyler-1/fanout/internal/skill"
)

func testSkill(t *testing.T) *skill.Skill {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "my-skill")
	writeTestFile(t, filepath.Join(dir, skill.FileName), "---\nname: my-skill\ndescription: Says \"hi\".\n---\n", 0o644)
	writeTestFile(t, filepath.Join(dir, "scripts", "run.sh"), "#!/bin/sh\n", 0o755)
	writeTestFile(t, filepath.Join(dir, ".DS_Store"), "", 0o644)
	s, err := skill.Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestBuildBuiltinPlatforms(t *testing.T) {
	s := testSkill(t)
	ps, err := platform.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	metas := map[string]Metadata{
		"minimal": {Name: "demo", Version: "1.0.0"},
		"full": {
			Name: "demo", Version: "1.0.0", Description: `A "quoted" plugin`,
			Author:   Author{Name: "Ann", Email: "a@example.com", URL: "https://example.com"},
			Homepage: "https://example.com", Repository: "https://github.com/x/y",
			License: "MIT", Keywords: []string{"a", "b"},
		},
	}
	for _, p := range ps {
		for mname, meta := range metas {
			t.Run(p.Name+"/"+mname, func(t *testing.T) {
				out := t.TempDir()
				if err := Build(p, meta, []*skill.Skill{s}, out); err != nil {
					t.Fatal(err)
				}
				info, err := os.Stat(filepath.Join(out, p.SkillsDir, "my-skill", "scripts", "run.sh"))
				if err != nil {
					t.Fatal(err)
				}
				if info.Mode().Perm()&0o100 == 0 {
					t.Error("script lost its executable bit")
				}
				if _, err := os.Stat(filepath.Join(out, p.SkillsDir, "my-skill", ".DS_Store")); err == nil {
					t.Error(".DS_Store was copied")
				}
			})
		}
	}
}

func TestAntigravityManifest(t *testing.T) {
	p, err := platform.Lookup("antigravity")
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{
		"name": true, "version": true, "description": true,
		"author": true, "homepage": true, "repository": true,
	}

	t.Run("full", func(t *testing.T) {
		out := t.TempDir()
		meta := Metadata{
			Name: "demo", Version: "2.0.0", Description: "d",
			Author:   Author{Name: "Ann", Email: "a@example.com", URL: "https://example.com"},
			Homepage: "https://example.com", Repository: "https://github.com/x/y",
			License: "MIT", Keywords: []string{"k"},
		}
		if err := Build(p, meta, []*skill.Skill{testSkill(t)}, out); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(out, "plugin.json"))
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		for k := range got {
			if !allowed[k] {
				t.Errorf("unsupported top-level field %q in %s", k, b)
			}
		}
		author, _ := got["author"].(map[string]any)
		if got["name"] != "demo" || got["version"] != "2.0.0" || got["description"] != "d" ||
			author["name"] != "Ann" || author["url"] != "https://example.com" ||
			got["homepage"] != meta.Homepage || got["repository"] != meta.Repository {
			t.Errorf("plugin.json = %s", b)
		}
		if _, ok := author["email"]; ok {
			t.Errorf("author.email should be omitted in Antigravity plugin.json: %s", b)
		}
	})

	t.Run("nameless author omitted", func(t *testing.T) {
		out := t.TempDir()
		meta := Metadata{Name: "demo", Version: "1.0.0", Author: Author{Email: "a@example.com", URL: "https://example.com"}}
		if err := Build(p, meta, nil, out); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(out, "plugin.json"))
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		if _, ok := got["author"]; ok {
			t.Errorf("author without a name must be omitted: %s", b)
		}
	})
}

func TestCursorManifest(t *testing.T) {
	p, err := platform.Lookup("cursor")
	if err != nil {
		t.Fatal(err)
	}
	t.Run("full", func(t *testing.T) {
		out := t.TempDir()
		meta := Metadata{
			Name: "demo", Version: "2.0.0", Description: "d",
			Author:   Author{Name: "Ann", Email: "a@example.com", URL: "https://example.com"},
			Homepage: "https://example.com", Repository: "https://github.com/x/y",
			License: "MIT", Keywords: []string{"k"},
		}
		if err := Build(p, meta, []*skill.Skill{testSkill(t)}, out); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(out, ".cursor-plugin", "plugin.json"))
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		author, _ := got["author"].(map[string]any)
		if got["name"] != "demo" || got["version"] != "2.0.0" || got["description"] != "d" ||
			author["name"] != "Ann" || author["email"] != "a@example.com" || author["url"] != "https://example.com" ||
			got["homepage"] != meta.Homepage || got["repository"] != meta.Repository || got["license"] != "MIT" {
			t.Errorf("plugin.json = %s", b)
		}
	})

	t.Run("nameless author omitted", func(t *testing.T) {
		out := t.TempDir()
		meta := Metadata{Name: "demo", Version: "1.0.0", Author: Author{Email: "a@example.com", URL: "https://example.com"}}
		if err := Build(p, meta, nil, out); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(out, ".cursor-plugin", "plugin.json"))
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		if _, ok := got["author"]; ok {
			t.Errorf("author without a name must be omitted: %s", b)
		}
	})
}

func TestClaudeCodeManifest(t *testing.T) {
	p, err := platform.Lookup("claude-code")
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	meta := Metadata{Name: "demo", Version: "2.0.0", Description: "d", Author: Author{Name: "Ann"}, Keywords: []string{"k"}}
	if err := Build(p, meta, []*skill.Skill{testSkill(t)}, out); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(out, ".claude-plugin", "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got["name"] != "demo" || got["version"] != "2.0.0" || got["author"].(map[string]any)["name"] != "Ann" {
		t.Errorf("plugin.json = %s", b)
	}
	if _, ok := got["homepage"]; ok {
		t.Error("empty homepage should be omitted")
	}
	b, err = os.ReadFile(filepath.Join(out, ".claude-plugin", "marketplace.json"))
	if err != nil {
		t.Fatal(err)
	}
	var marketplace struct {
		Name, Description string
		Plugins           []struct{ Name, Source string }
	}
	if err := json.Unmarshal(b, &marketplace); err != nil {
		t.Fatal(err)
	}
	if marketplace.Name != meta.Name || marketplace.Description != meta.Description ||
		len(marketplace.Plugins) != 1 || marketplace.Plugins[0].Source != "./" ||
		marketplace.Plugins[0].Name != meta.Name {
		t.Errorf("marketplace.json = %s", b)
	}
}

// Claude Code requires author.name (`claude plugin validate` fails with
// "author.name: expected string" otherwise), so a nameless author is dropped.
func TestClaudeCodeAuthorRequiresName(t *testing.T) {
	p, err := platform.Lookup("claude-code")
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	meta := Metadata{Name: "demo", Version: "1.0.0", Author: Author{Email: "a@example.com", URL: "https://example.com"}}
	if err := Build(p, meta, nil, out); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(out, ".claude-plugin", "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if _, ok := got["author"]; ok {
		t.Errorf("author without a name must be omitted: %s", b)
	}
}

// package.json's author follows npm convention, where name is expected, so a
// nameless author is dropped (as for Claude Code).
func TestPiAuthorRequiresName(t *testing.T) {
	p, err := platform.Lookup("pi")
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	meta := Metadata{Name: "demo", Version: "1.0.0", Author: Author{Email: "a@example.com", URL: "https://example.com"}}
	if err := Build(p, meta, nil, out); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(out, "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if _, ok := got["author"]; ok {
		t.Errorf("author without a name must be omitted: %s", b)
	}
}

func TestAgentPluginManifest(t *testing.T) {
	p, err := platform.Lookup("agent-plugin")
	if err != nil {
		t.Fatal(err)
	}
	build := func(t *testing.T, meta Metadata) (string, map[string]any) {
		t.Helper()
		out := t.TempDir()
		if err := Build(p, meta, []*skill.Skill{testSkill(t)}, out); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(out, "plugin.json"))
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		return string(b), got
	}
	const schemaURL = "https://agent-plugins.org/schemas/1.0.0/plugin.schema.json"
	// The manifest schema is closed: any other top-level key is a violation.
	allowed := map[string]bool{
		"$schema": true, "name": true, "version": true, "description": true, "author": true,
		"homepage": true, "repository": true, "license": true, "keywords": true, "extensions": true,
	}

	t.Run("minimal", func(t *testing.T) {
		raw, got := build(t, Metadata{Name: "demo", Version: "1.0.0"})
		if len(got) != 3 || got["$schema"] != schemaURL || got["name"] != "demo" || got["version"] != "1.0.0" {
			t.Errorf("plugin.json = %s", raw)
		}
	})

	t.Run("full", func(t *testing.T) {
		meta := Metadata{
			Name: "demo", Version: "1.0.0", Description: `A "quoted" plugin`,
			Author:   Author{Name: "Ann", Email: "a@example.com", URL: "https://example.com"},
			Homepage: "https://example.com", Repository: "https://github.com/x/y",
			License: "MIT", Keywords: []string{"a", "b"},
		}
		raw, got := build(t, meta)
		for k := range got {
			if !allowed[k] {
				t.Errorf("unknown top-level field %q in %s", k, raw)
			}
		}
		author, _ := got["author"].(map[string]any)
		if got["$schema"] != schemaURL || got["description"] != meta.Description ||
			author["name"] != "Ann" || author["email"] != "a@example.com" || author["url"] != "https://example.com" ||
			got["homepage"] != meta.Homepage || got["repository"] != meta.Repository || got["license"] != "MIT" {
			t.Errorf("plugin.json = %s", raw)
		}
		if kw, _ := got["keywords"].([]any); len(kw) != 2 || kw[0] != "a" || kw[1] != "b" {
			t.Errorf("keywords = %v", got["keywords"])
		}
	})

	t.Run("omits empty fields", func(t *testing.T) {
		_, got := build(t, Metadata{Name: "demo", Version: "1.0.0"})
		for _, k := range []string{"description", "author", "homepage", "repository", "license", "keywords"} {
			if _, ok := got[k]; ok {
				t.Errorf("empty %s should be omitted", k)
			}
		}
	})

	t.Run("partial author", func(t *testing.T) {
		const name, email, url = "Ann", "a@example.com", "https://example.com"
		for _, a := range []Author{
			{Name: name}, {Email: email}, {URL: url},
			{Name: name, Email: email}, {Name: name, URL: url}, {Email: email, URL: url},
			{Name: name, Email: email, URL: url},
		} {
			raw, got := build(t, Metadata{Name: "demo", Version: "1.0.0", Author: a})
			author, ok := got["author"].(map[string]any)
			if !ok {
				t.Errorf("author %+v dropped: %s", a, raw)
				continue
			}
			want := map[string]any{}
			for k, v := range map[string]string{"name": a.Name, "email": a.Email, "url": a.URL} {
				if v != "" {
					want[k] = v
				}
			}
			if len(author) != len(want) {
				t.Errorf("author %+v rendered as %v", a, author)
			}
			for k, v := range want {
				if author[k] != v {
					t.Errorf("author %+v: %s = %v, want %v", a, k, author[k], v)
				}
			}
		}
	})

	t.Run("skills location", func(t *testing.T) {
		out := t.TempDir()
		if err := Build(p, Metadata{Name: "demo", Version: "1.0.0"}, []*skill.Skill{testSkill(t)}, out); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(out, "skills", "my-skill", skill.FileName)); err != nil {
			t.Errorf("skill must be an immediate child of skills/: %v", err)
		}
		if _, err := os.Stat(filepath.Join(out, "mcp.json")); err == nil {
			t.Error("mcp.json is not supported yet")
		}
	})
}

func TestClaudeCodeIcon(t *testing.T) {
	p, err := platform.Lookup("claude-code")
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if err := Build(p, Metadata{Name: "demo", Version: "1.0.0"}, nil, out); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(out, ".claude-plugin", "icon.png"))
	if err != nil {
		t.Fatal(err)
	}
	if len(b) >= 2*1024*1024 {
		t.Fatal("Claude listing icon must be under 2 MB")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != cfg.Height || cfg.Width < 512 || cfg.Width > 2048 {
		t.Fatalf("Claude listing icon must be square, 512–2048 px: %dx%d", cfg.Width, cfg.Height)
	}
	original, err := fs.ReadFile(p.Files, ".claude-plugin/icon.png")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b, original) {
		t.Fatal("icon changed during scaffold copying")
	}
}

func TestPiManifest(t *testing.T) {
	p, err := platform.Lookup("pi")
	if err != nil {
		t.Fatal(err)
	}
	for _, full := range []bool{false, true} {
		meta := Metadata{Name: "demo", Version: "2.0.0"}
		if full {
			meta.Description = `A "quoted" package`
			meta.Author = Author{Name: "Ann", Email: "a@example.com", URL: "https://example.com"}
			meta.Homepage = "https://example.com"
			meta.Repository = "https://github.com/x/y"
			meta.License = "MIT"
			meta.Keywords = []string{"docs", "pi-package"}
		}
		out := t.TempDir()
		if err := Build(p, meta, []*skill.Skill{testSkill(t)}, out); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(out, "package.json"))
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Name, Version, Description, License, Homepage, Repository string
			Author                                                    Author
			Keywords, Files                                           []string
			Pi                                                        struct{ Skills []string }
		}
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		if got.Name != meta.Name || got.Version != meta.Version || got.Description != meta.Description ||
			got.License != meta.License || got.Author != meta.Author ||
			got.Homepage != meta.Homepage || got.Repository != meta.Repository {
			t.Errorf("metadata mismatch: %s", b)
		}
		if len(got.Pi.Skills) != 1 || got.Pi.Skills[0] != "./skills" {
			t.Errorf("invalid Pi skills manifest: %s", b)
		}
		if len(got.Files) != 2 || got.Files[0] != "skills" || got.Files[1] != "README.md" {
			t.Errorf("invalid npm files allowlist: %s", b)
		}
		wantKeywords := 1
		if full {
			wantKeywords = 2
		}
		if len(got.Keywords) != wantKeywords || got.Keywords[0] != "pi-package" {
			t.Errorf("missing or duplicate pi-package keyword: %s", b)
		}
	}
}

func TestCopyDirFollowsSymlinks(t *testing.T) {
	shared := t.TempDir()
	writeTestFile(t, filepath.Join(shared, "refs", "guide.md"), "guide", 0o644)
	writeTestFile(t, filepath.Join(shared, "common.sh"), "#!/bin/sh\n", 0o755)

	src := filepath.Join(t.TempDir(), "s")
	symlink(t, filepath.Join(shared, "refs"), filepath.Join(src, "references"))
	symlink(t, filepath.Join(shared, "common.sh"), filepath.Join(src, "common.sh"))

	dst := filepath.Join(t.TempDir(), "out")
	if err := copyDir(src, dst); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"references", "references/guide.md", "common.sh"} {
		info, err := os.Lstat(filepath.Join(dst, rel))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			t.Errorf("%s was copied as a symlink", rel)
		}
	}
	info, err := os.Stat(filepath.Join(dst, "common.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o100 == 0 {
		t.Error("linked script lost its executable bit")
	}

	symlink(t, filepath.Join(shared, "missing"), filepath.Join(src, "broken"))
	if err := copyDir(src, filepath.Join(t.TempDir(), "out")); err == nil {
		t.Error("expected error for broken symlink")
	}
}

func TestBuildRejectsInvalidJSON(t *testing.T) {
	p := &platform.Platform{
		Name:      "broken",
		SkillsDir: "skills",
		Files:     fstest.MapFS{"x.json.tmpl": {Data: []byte(`{"name": {{ .Plugin.Name }}}`)}},
	}
	err := Build(p, Metadata{Name: "demo", Version: "1"}, nil, t.TempDir())
	if err == nil {
		t.Fatal("expected invalid JSON error")
	}
}

func TestMetadataValidate(t *testing.T) {
	if err := (Metadata{Name: "Not Kebab", Version: "1"}).Validate(); err == nil {
		t.Error("expected name error")
	}
	if err := (Metadata{Name: "ok"}).Validate(); err == nil {
		t.Error("expected version error")
	}
}

func TestReservedPathsMatchBuildOutput(t *testing.T) {
	ps, err := platform.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	writeTestFile(t, filepath.Join(repo, MCPFileName), `{"mcpServers":{"docs":{"url":"https://example.com/mcp"}}}`, 0o644)
	mcp, err := LoadMCP(repo)
	if err != nil {
		t.Fatal(err)
	}
	s := testSkill(t)
	iconRepo := t.TempDir()
	writeTestPNG(t, filepath.Join(iconRepo, "icon.png"), 512, 512)
	icon, err := LoadIcon(iconRepo, "icon.png")
	if err != nil {
		t.Fatal(err)
	}
	testAgent := &agent.Agent{Name: "reviewer", Description: "Reviews code.", Body: "Review.\n"}
	meta := Metadata{Name: "demo", Version: "1.0.0", Icon: "icon.png"}

	for _, p := range ps {
		t.Run(p.Name, func(t *testing.T) {
			mcpFiles, err := mcp.FilesFor(p.MCPFormat)
			if err != nil {
				t.Fatal(err)
			}
			out := t.TempDir()
			if err := BuildWithAssets(p, meta, []*skill.Skill{s}, Assets{MCP: mcpFiles, Icon: icon, Agents: []*agent.Agent{testAgent}}, out); err != nil {
				t.Fatal(err)
			}
			got, err := p.ReservedPaths()
			if err != nil {
				t.Fatal(err)
			}
			var actual []string
			err = filepath.WalkDir(out, func(pPath string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if pPath == out {
					return nil
				}
				rel, err := filepath.Rel(out, pPath)
				if err != nil {
					return err
				}
				rel = filepath.ToSlash(rel)
				// Intermediate directories created solely for iconPath or agentsDir are not reserved
				// so bundled files can share the same parent directory (e.g. assets/, com.github.copilot/).
				if d.IsDir() && !slices.Contains(got, rel) &&
					((p.IconPath != "" && strings.HasPrefix(p.IconPath, rel+"/")) ||
						(p.AgentsDir != "" && strings.HasPrefix(p.AgentsDir, rel+"/"))) {
					return nil
				}
				actual = append(actual, rel)
				if d.IsDir() && (rel == p.SkillsDir || (p.AgentsDir != "" && rel == p.AgentsDir)) {
					return fs.SkipDir
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			slices.Sort(actual)

			if !slices.Equal(got, actual) {
				t.Fatalf("ReservedPaths() = %v, build output = %v", got, actual)
			}
		})
	}
}
