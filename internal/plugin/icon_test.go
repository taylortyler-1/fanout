package plugin

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/taylortyler-1/fanout/internal/platform"
	"github.com/taylortyler-1/fanout/internal/skill"
)

func writeTestPNG(t *testing.T, dst string, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 0x12, G: 0x34, B: 0x56, A: 0xff})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestLoadIconEmpty(t *testing.T) {
	icon, err := LoadIcon(t.TempDir(), "")
	if err != nil || icon != nil {
		t.Fatalf("LoadIcon empty = (%v, %v), want (nil, nil)", icon, err)
	}
}

func TestLoadIconValid(t *testing.T) {
	repo := t.TempDir()
	writeTestPNG(t, filepath.Join(repo, "icon.png"), 512, 512)
	writeTestPNG(t, filepath.Join(repo, "assets", "big.png"), 2048, 2048)

	icon, err := LoadIcon(repo, "./icon.png")
	if err != nil {
		t.Fatal(err)
	}
	if icon.Rel != "icon.png" || icon.Width != 512 || icon.Height != 512 {
		t.Fatalf("unexpected icon: %+v", icon)
	}

	big, err := LoadIcon(repo, "assets/big.png")
	if err != nil {
		t.Fatal(err)
	}
	if big.Rel != "assets/big.png" || big.Width != 2048 || big.Height != 2048 {
		t.Fatalf("unexpected big icon: %+v", big)
	}

	// Symlink to a valid PNG is followed.
	link := filepath.Join(repo, "linked.png")
	if err := os.Symlink(filepath.Join(repo, "icon.png"), link); err != nil {
		t.Fatal(err)
	}
	linked, err := LoadIcon(repo, "linked.png")
	if err != nil || linked.Width != 512 {
		t.Fatalf("symlink icon = (%v, %v)", linked, err)
	}
}

func TestLoadIconInvalid(t *testing.T) {
	repo := t.TempDir()
	writeTestPNG(t, filepath.Join(repo, "small.png"), 511, 511)
	writeTestPNG(t, filepath.Join(repo, "huge.png"), 2049, 2049)
	writeTestPNG(t, filepath.Join(repo, "rect.png"), 512, 600)
	if err := os.WriteFile(filepath.Join(repo, "not.png"), []byte("not a png"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "oversize.png"), make([]byte, iconMaxBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "dir.png"), 0o755); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		raw  string
		want string
	}{
		{"../icon.png", "stay inside the repo"},
		{"/abs/icon.png", "relative slash-separated"},
		{`a\b.png`, "relative slash-separated"},
		{"C:icon.png", "relative slash-separated"},
		{".", "relative slash-separated"},
		{"missing.png", "no such file"},
		{"dir.png", "regular file"},
		{"oversize.png", "at most 2 MB"},
		{"not.png", "valid PNG"},
		{"rect.png", "must be square"},
		{"small.png", "between 512 and 2048"},
		{"huge.png", "between 512 and 2048"},
	}
	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			_, err := LoadIcon(repo, tc.raw)
			if err == nil {
				t.Fatalf("expected error for %q", tc.raw)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err, tc.want)
			}
		})
	}
}

func TestBuildWithIcon(t *testing.T) {
	repo := t.TempDir()
	wantBytes := writeTestPNG(t, filepath.Join(repo, "icon.png"), 512, 512)
	icon, err := LoadIcon(repo, "./icon.png")
	if err != nil {
		t.Fatal(err)
	}
	s := testSkill(t)
	meta := Metadata{Name: "demo", Version: "1.0.0", Icon: "./icon.png"}

	// Claude Code: replaces default icon and omits Default icon README section.
	claude, err := platform.Lookup("claude-code")
	if err != nil {
		t.Fatal(err)
	}
	claudeOut := t.TempDir()
	if err := BuildWithAssets(claude, meta, []*skill.Skill{s}, Assets{Icon: icon}, claudeOut); err != nil {
		t.Fatal(err)
	}
	gotClaudeIcon, err := os.ReadFile(filepath.Join(claudeOut, ".claude-plugin", "icon.png"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotClaudeIcon, wantBytes) {
		t.Fatal("claude-code icon was not replaced with configured icon")
	}
	claudeReadme, err := os.ReadFile(filepath.Join(claudeOut, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(claudeReadme), "## Default icon") {
		t.Fatal("claude-code README should omit Default icon section when custom icon is configured")
	}

	// Cursor and Antigravity: copy to assets/logo.png and emit "logo" field.
	for _, tc := range []struct {
		platform string
		manifest string
	}{
		{"cursor", filepath.Join(".cursor-plugin", "plugin.json")},
		{"antigravity", "plugin.json"},
	} {
		t.Run(tc.platform, func(t *testing.T) {
			p, err := platform.Lookup(tc.platform)
			if err != nil {
				t.Fatal(err)
			}
			out := t.TempDir()
			if err := BuildWithAssets(p, meta, []*skill.Skill{s}, Assets{Icon: icon}, out); err != nil {
				t.Fatal(err)
			}
			gotLogo, err := os.ReadFile(filepath.Join(out, "assets", "logo.png"))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(gotLogo, wantBytes) {
				t.Fatalf("%s logo bytes mismatch", tc.platform)
			}
			var doc map[string]any
			b, err := os.ReadFile(filepath.Join(out, tc.manifest))
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(b, &doc); err != nil {
				t.Fatal(err)
			}
			if doc["logo"] != "assets/logo.png" {
				t.Fatalf("%s manifest logo = %v, want assets/logo.png", tc.platform, doc["logo"])
			}

			// Without icon: no assets/logo.png and no logo field.
			noIconOut := t.TempDir()
			if err := Build(p, Metadata{Name: "demo", Version: "1.0.0"}, []*skill.Skill{s}, noIconOut); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(noIconOut, "assets", "logo.png")); !os.IsNotExist(err) {
				t.Fatalf("%s unexpectedly wrote assets/logo.png without icon", tc.platform)
			}
			var noIconDoc map[string]any
			b, err = os.ReadFile(filepath.Join(noIconOut, tc.manifest))
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(b, &noIconDoc); err != nil {
				t.Fatal(err)
			}
			if _, ok := noIconDoc["logo"]; ok {
				t.Fatalf("%s manifest unexpectedly included logo field without icon", tc.platform)
			}
		})
	}

	// Platforms without iconPath ignore the icon cleanly.
	for _, name := range []string{"agent-plugin", "pi"} {
		t.Run(name, func(t *testing.T) {
			p, err := platform.Lookup(name)
			if err != nil {
				t.Fatal(err)
			}
			out := t.TempDir()
			if err := BuildWithAssets(p, meta, []*skill.Skill{s}, Assets{Icon: icon}, out); err != nil {
				t.Fatal(err)
			}
		})
	}
}
