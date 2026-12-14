package cli

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeCLITestPNG(t *testing.T, dst string, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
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

func TestValidateAndBuildWithIcon(t *testing.T) {
	repo := t.TempDir()
	put(t, filepath.Join(repo, "fanout.yaml"), "name: demo\nversion: 1.0.0\nicon: ./icon.png\n")
	put(t, filepath.Join(repo, "hello", "SKILL.md"), "---\nname: hello\ndescription: Say hello.\n---\nHi.\n")
	wantBytes := writeCLITestPNG(t, filepath.Join(repo, "icon.png"), 512, 512)

	out, _, err := executeSplit("validate", repo, "-p", "all")
	if err != nil {
		t.Fatalf("validate failed: %v", err)
	}
	if !strings.Contains(out, "(512x512 PNG)") {
		t.Fatalf("validate output missing icon report:\n%s", out)
	}

	dist := filepath.Join(t.TempDir(), "dist")
	if _, _, err := executeSplit("build", repo, "-p", "all", "-o", dist); err != nil {
		t.Fatalf("build failed: %v", err)
	}
	for _, rel := range []string{
		filepath.Join("claude-code", ".claude-plugin", "icon.png"),
		filepath.Join("cursor", "assets", "logo.png"),
		filepath.Join("antigravity", "assets", "logo.png"),
	} {
		got, err := os.ReadFile(filepath.Join(dist, rel))
		if err != nil {
			t.Fatalf("missing %s: %v", rel, err)
		}
		if !bytes.Equal(got, wantBytes) {
			t.Fatalf("%s content mismatch", rel)
		}
	}
}

func TestValidateAndBuildIconErrors(t *testing.T) {
	t.Run("invalid dimensions", func(t *testing.T) {
		repo := t.TempDir()
		put(t, filepath.Join(repo, "fanout.yaml"), "name: demo\nversion: 1.0.0\nicon: ./icon.png\n")
		put(t, filepath.Join(repo, "hello", "SKILL.md"), "---\nname: hello\ndescription: Say hello.\n---\nHi.\n")
		writeCLITestPNG(t, filepath.Join(repo, "icon.png"), 256, 256)

		if _, _, err := executeSplit("validate", repo); err == nil || !strings.Contains(err.Error(), "between 512 and 2048") {
			t.Fatalf("expected dimension error on validate, got: %v", err)
		}
		if _, _, err := executeSplit("build", repo, "-o", t.TempDir()); err == nil || !strings.Contains(err.Error(), "between 512 and 2048") {
			t.Fatalf("expected dimension error on build, got: %v", err)
		}
	})

	t.Run("bundled file conflicts with iconPath", func(t *testing.T) {
		repo := t.TempDir()
		put(t, filepath.Join(repo, "fanout.yaml"), "name: demo\nversion: 1.0.0\nfiles:\n  - assets/logo.png\n")
		put(t, filepath.Join(repo, "hello", "SKILL.md"), "---\nname: hello\ndescription: Say hello.\n---\nHi.\n")
		writeCLITestPNG(t, filepath.Join(repo, "assets", "logo.png"), 512, 512)

		if _, _, err := executeSplit("validate", repo, "-p", "cursor"); err == nil || !strings.Contains(err.Error(), `conflicts with reserved path "assets/logo.png"`) {
			t.Fatalf("expected reserved path conflict on cursor, got: %v", err)
		}
		// Non-conflicting file in assets/ is still allowed.
		put(t, filepath.Join(repo, "fanout.yaml"), "name: demo\nversion: 1.0.0\nfiles:\n  - assets/other.txt\n")
		put(t, filepath.Join(repo, "assets", "other.txt"), "ok\n")
		if _, _, err := executeSplit("validate", repo, "-p", "cursor"); err != nil {
			t.Fatalf("expected assets/other.txt to be allowed on cursor, got: %v", err)
		}
	})
}
