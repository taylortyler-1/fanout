package platform

import (
	"slices"
	"testing"
	"testing/fstest"
)

func TestValidPluginPath(t *testing.T) {
	for _, p := range []string{"skills", "a/b", ".claude-plugin/icon.png"} {
		if !validPluginPath(p) {
			t.Errorf("validPluginPath(%q) = false, want true", p)
		}
	}
	for _, p := range []string{"../x", "/abs", `a\b`, "C:x", ".", "", "./skills", "a/./b", "a/"} {
		if validPluginPath(p) {
			t.Errorf("validPluginPath(%q) = true, want false", p)
		}
	}
}

func TestLoadPaths(t *testing.T) {
	for _, name := range []string{"../escape", "..", "/absolute", `a\b`, "C:drive", "", "Not-Kebab", "all"} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(fstest.MapFS{"platform.yaml": {Data: []byte("name: '" + name + "'\n")}})
			if err == nil {
				t.Fatalf("accepted unsafe name %q", name)
			}
		})
	}
	for _, dir := range []string{"../escape", "/absolute", `a\..\escape`, "C:/escape", "."} {
		t.Run("skillsDir/"+dir, func(t *testing.T) {
			_, err := Load(fstest.MapFS{"platform.yaml": {Data: []byte("name: safe\nskillsDir: '" + dir + "'\n")}})
			if err == nil {
				t.Fatalf("accepted unsafe skillsDir %q", dir)
			}
		})
	}
	for _, icon := range []string{"../escape.png", "/absolute.png", `a\b.png`, "C:/icon.png", ".", "./icon.png"} {
		t.Run("iconPath/"+icon, func(t *testing.T) {
			_, err := Load(fstest.MapFS{"platform.yaml": {Data: []byte("name: safe\niconPath: '" + icon + "'\n")}})
			if err == nil {
				t.Fatalf("accepted unsafe iconPath %q", icon)
			}
		})
	}
	for _, icon := range []string{"skills", "skills/logo.png"} {
		t.Run("iconPath-overlap/"+icon, func(t *testing.T) {
			_, err := Load(fstest.MapFS{"platform.yaml": {Data: []byte("name: safe\nskillsDir: skills\niconPath: '" + icon + "'\n")}})
			if err == nil {
				t.Fatalf("accepted overlapping iconPath %q", icon)
			}
		})
	}
}

func TestBuiltin(t *testing.T) {
	ps, err := Builtin()
	if err != nil || len(ps) != 6 {
		t.Fatalf("builtin platforms: %v, %v", ps, err)
	}
	want := []string{"agent-plugin", "antigravity", "claude-code", "copilot", "cursor", "pi"}
	for i, name := range want {
		if ps[i].Name != name {
			t.Fatalf("platform[%d] = %s, want %s", i, ps[i].Name, name)
		}
	}
	if _, err := Lookup("gemini-cli"); err == nil {
		t.Fatal("Gemini should no longer be a builtin platform")
	}
	if _, err := Lookup("missing"); err == nil {
		t.Fatal("expected unknown platform error")
	}
}

func TestReservedPathsCustomPlatform(t *testing.T) {
	p, err := Load(fstest.MapFS{
		"platform.yaml":            {Data: []byte("name: custom\nskillsDir: custom-skills\niconPath: assets/logo.png\nmcpFormat: claude-code\n")},
		"files/manifest.json.tmpl": {Data: []byte(`{}`)},
		"files/extra/notice.txt":   {Data: []byte("hi")},
		"files/README.md.tmpl":     {Data: []byte("# hi\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.ReservedPaths()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{".mcp.json", "README.md", "assets/logo.png", "custom-skills", "extra", "extra/notice.txt", "manifest.json"}
	if !slices.Equal(got, want) {
		t.Fatalf("ReservedPaths() = %v, want %v", got, want)
	}
}
