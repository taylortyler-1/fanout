package cli

import (
	"archive/zip"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func readZipEntries(t *testing.T, zipPath string) ([]string, map[string]struct {
	mode   os.FileMode
	method uint16
	body   string
}) {
	t.Helper()
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatalf("open zip %s: %v", zipPath, err)
	}
	defer func() { _ = r.Close() }()

	names := make([]string, 0, len(r.File))
	meta := make(map[string]struct {
		mode   os.FileMode
		method uint16
		body   string
	}, len(r.File))
	for _, f := range r.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open entry %s: %v", f.Name, err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read entry %s: %v", f.Name, err)
		}
		names = append(names, f.Name)
		meta[f.Name] = struct {
			mode   os.FileMode
			method uint16
			body   string
		}{
			mode:   f.Mode(),
			method: f.Method,
			body:   string(b),
		}
	}
	return names, meta
}

func TestBuildZipArchiveContentsAndPermissions(t *testing.T) {
	repo := t.TempDir()
	put(t, filepath.Join(repo, "fanout.yaml"), "name: demo\nversion: 1.0.0\nfiles: [bin]\n")
	put(t, filepath.Join(repo, "hello", "SKILL.md"), "---\nname: hello\ndescription: Say hello.\n---\nHi.\n")
	scriptPath := filepath.Join(repo, "bin", "run.sh")
	put(t, scriptPath, "#!/bin/sh\necho ok\n")
	if err := os.Chmod(scriptPath, 0o755); err != nil {
		t.Fatal(err)
	}
	dist := filepath.Join(t.TempDir(), "dist")

	out, err := execute("build", repo, "-p", "claude-code", "--zip", "-o", dist)
	if err != nil {
		t.Fatalf("build --zip failed: %v", err)
	}
	zipPath := filepath.Join(dist, "claude-code.zip")
	if !strings.Contains(out, "(+ ") || !strings.Contains(out, "claude-code.zip)") {
		t.Fatalf("build output missing zip summary:\n%s", out)
	}

	info, err := os.Stat(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("zip mode = %o, want 0644", info.Mode().Perm())
	}

	names, entries := readZipEntries(t, zipPath)
	if !slices.IsSorted(names) {
		t.Fatalf("zip entries not sorted: %v", names)
	}
	for _, n := range names {
		if strings.HasPrefix(n, "./") || strings.HasPrefix(n, "claude-code/") || strings.Contains(n, "\\") {
			t.Fatalf("unexpected zip entry path %q", n)
		}
	}
	if _, ok := entries["skills/hello/SKILL.md"]; !ok {
		t.Fatalf("missing skills/hello/SKILL.md in %v", names)
	}
	script, ok := entries["bin/run.sh"]
	if !ok {
		t.Fatalf("missing bin/run.sh in %v", names)
	}
	if script.method != zip.Deflate {
		t.Fatalf("bin/run.sh method = %d, want Deflate (%d)", script.method, zip.Deflate)
	}
	if script.mode.Perm()&0o111 == 0 {
		t.Fatalf("bin/run.sh executable bits lost: %o", script.mode.Perm())
	}
}

func TestBuildZipForceAndSafety(t *testing.T) {
	repo := t.TempDir()
	put(t, filepath.Join(repo, "fanout.yaml"), "name: demo\nversion: 1.0.0\n")
	put(t, filepath.Join(repo, "hello", "SKILL.md"), "---\nname: hello\ndescription: v1\n---\nVersion 1.\n")
	dist := filepath.Join(t.TempDir(), "dist")

	// Pre-create an existing zip archive without building the directory.
	zipPath := filepath.Join(dist, "claude-code.zip")
	put(t, zipPath, "sentinel")

	_, err := execute("build", repo, "-p", "claude-code", "--zip", "-o", dist)
	if err == nil || !strings.Contains(err.Error(), "already exists; use --force to replace it") {
		t.Fatalf("expected existing archive error, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dist, "claude-code")); !os.IsNotExist(statErr) {
		t.Fatalf("build should not have written output dir when zip check failed")
	}
	b, err := os.ReadFile(zipPath)
	if err != nil || string(b) != "sentinel" {
		t.Fatalf("existing zip should remain untouched, got %q (%v)", b, err)
	}

	// Passing --force replaces the archive cleanly.
	if _, err := execute("build", repo, "-p", "claude-code", "-z", "--force", "-o", dist); err != nil {
		t.Fatalf("build -z --force failed: %v", err)
	}
	_, entries := readZipEntries(t, zipPath)
	if !strings.Contains(entries["skills/hello/SKILL.md"].body, "Version 1.") {
		t.Fatalf("unexpected replaced zip content: %q", entries["skills/hello/SKILL.md"].body)
	}

	// Directory at archive path fails clearly even with --force.
	dirZip := filepath.Join(t.TempDir(), "dist2")
	if err := os.MkdirAll(filepath.Join(dirZip, "claude-code.zip"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err = execute("build", repo, "-p", "claude-code", "--zip", "--force", "-o", dirZip)
	if err == nil || !strings.Contains(err.Error(), "is a directory") {
		t.Fatalf("expected directory conflict error, got %v", err)
	}
}

func TestBuildZipRejectsMarketplaceMode(t *testing.T) {
	repo := t.TempDir()
	put(t, filepath.Join(repo, "fanout.yaml"), "name: my-market\nplugins:\n  - plugins/demo\n")
	put(t, filepath.Join(repo, "plugins", "demo", "fanout.yaml"), "name: demo\nversion: 1.0.0\n")
	put(t, filepath.Join(repo, "plugins", "demo", "hello", "SKILL.md"), "---\nname: hello\ndescription: Hi.\n---\nHi.\n")
	dist := filepath.Join(t.TempDir(), "dist")

	_, err := execute("build", repo, "--zip", "-o", dist)
	if err == nil || !strings.Contains(err.Error(), "--zip is not supported in marketplace mode") {
		t.Fatalf("expected marketplace rejection error, got %v", err)
	}
}

func TestBuildWatchRegeneratesZip(t *testing.T) {
	origInterval := watchInterval
	watchInterval = 25 * time.Millisecond
	t.Cleanup(func() { watchInterval = origInterval })

	repo := t.TempDir()
	skillPath := filepath.Join(repo, "hello", "SKILL.md")
	put(t, filepath.Join(repo, "fanout.yaml"), "name: demo\nversion: 1.0.0\nplatforms: [claude-code]\n")
	put(t, skillPath, "---\nname: hello\ndescription: v1\n---\nVersion 1.\n")
	dist := filepath.Join(t.TempDir(), "dist")
	zipPath := filepath.Join(dist, "claude-code.zip")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var stdout, stderr syncBuffer
	cmd := NewRootCmd()
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs([]string{"build", repo, "-o", dist, "--watch", "--zip"})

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

	zipContains := func(want string) bool {
		r, err := zip.OpenReader(zipPath)
		if err != nil {
			return false
		}
		defer func() { _ = r.Close() }()
		for _, f := range r.File {
			if f.Name != "skills/hello/SKILL.md" {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return false
			}
			b, err := io.ReadAll(rc)
			_ = rc.Close()
			return err == nil && strings.Contains(string(b), want)
		}
		return false
	}

	waitFor("initial zip", func() bool {
		return zipContains("Version 1.") && strings.Contains(stdout.String(), "Watching ")
	})

	put(t, skillPath, "---\nname: hello\ndescription: v2\n---\nVersion 2.\n")
	waitFor("updated zip", func() bool {
		return zipContains("Version 2.")
	})

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("watch exited with error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("watch did not exit after context cancellation")
	}
}
