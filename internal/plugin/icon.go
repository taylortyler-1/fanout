package plugin

import (
	"fmt"
	"image/png"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	iconMaxBytes = 2 << 20 // 2 MB
	iconMinDim   = 512
	iconMaxDim   = 2048
)

// Icon is a validated collection icon ready to copy into supporting platforms.
type Icon struct {
	// Rel is the clean slash-separated path relative to the collection root.
	Rel string
	// Source is the absolute path on disk.
	Source string
	Width  int
	Height int
}

// LoadIcon validates an optional icon path relative to repo.
// An empty raw path returns (nil, nil).
func LoadIcon(repo, raw string) (*Icon, error) {
	if raw == "" {
		return nil, nil
	}
	clean, err := cleanIconPath(raw)
	if err != nil {
		return nil, err
	}
	src := filepath.Join(repo, filepath.FromSlash(clean))
	info, err := os.Stat(src)
	if err != nil {
		return nil, fmt.Errorf("icon %q: %w", raw, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("icon %q must be a regular file", raw)
	}
	if info.Size() > iconMaxBytes {
		return nil, fmt.Errorf("icon %q is %d bytes; must be at most 2 MB", raw, info.Size())
	}
	f, err := os.Open(src)
	if err != nil {
		return nil, fmt.Errorf("icon %q: %w", raw, err)
	}
	defer func() { _ = f.Close() }()

	img, err := png.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("icon %q must be a valid PNG: %w", raw, err)
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w != h {
		return nil, fmt.Errorf("icon %q is %dx%d; must be square", raw, w, h)
	}
	if w < iconMinDim || w > iconMaxDim {
		return nil, fmt.Errorf("icon %q is %dx%d; dimensions must be between %d and %d px", raw, w, h, iconMinDim, iconMaxDim)
	}
	return &Icon{
		Rel:    clean,
		Source: src,
		Width:  w,
		Height: h,
	}, nil
}

func cleanIconPath(raw string) (string, error) {
	if strings.HasPrefix(raw, "/") || strings.ContainsAny(raw, `\:`) {
		return "", fmt.Errorf("icon %q must be a relative slash-separated path inside the repo", raw)
	}
	for seg := range strings.SplitSeq(raw, "/") {
		if seg == ".." {
			return "", fmt.Errorf("icon %q must stay inside the repo", raw)
		}
	}
	clean := path.Clean(raw)
	if clean == "." || !fs.ValidPath(clean) {
		return "", fmt.Errorf("icon %q must be a relative slash-separated path inside the repo", raw)
	}
	return clean, nil
}

func copyIcon(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return writeFile(dst, f, 0o644)
}
