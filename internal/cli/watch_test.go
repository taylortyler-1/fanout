package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

func TestBuildWatchRebuildsAndRecovers(t *testing.T) {
	origInterval := watchInterval
	watchInterval = 25 * time.Millisecond
	t.Cleanup(func() { watchInterval = origInterval })

	repo := t.TempDir()
	skillPath := filepath.Join(repo, "hello", "SKILL.md")
	put(t, filepath.Join(repo, "fanout.yaml"), "name: demo\nversion: 1.0.0\nplatforms: [claude-code]\n")
	put(t, skillPath, "---\nname: hello\ndescription: v1\n---\nVersion 1.\n")
	dist := filepath.Join(t.TempDir(), "dist")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var stdout, stderr syncBuffer
	cmd := NewRootCmd()
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs([]string{"build", repo, "-o", dist, "--watch"})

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

	outSkill := filepath.Join(dist, "claude-code", "skills", "hello", "SKILL.md")
	waitFor("initial build", func() bool {
		b, err := os.ReadFile(outSkill)
		return err == nil && strings.Contains(string(b), "Version 1.") && strings.Contains(stdout.String(), "Watching ")
	})

	// Break the skill temporarily and confirm watch reports the error without exiting.
	put(t, skillPath, "---\nname: wrong-name\ndescription: broken\n---\nBroken.\n")
	waitFor("validation failure", func() bool {
		return strings.Contains(stderr.String(), "build failed:")
	})

	// Fix the skill and confirm watch recovers and updates the output.
	put(t, skillPath, "---\nname: hello\ndescription: v2\n---\nVersion 2.\n")
	waitFor("recovered rebuild", func() bool {
		b, err := os.ReadFile(outSkill)
		return err == nil && strings.Contains(string(b), "Version 2.")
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

func TestBuildPrintTryCommandsAllPlatforms(t *testing.T) {
	repo := t.TempDir()
	put(t, filepath.Join(repo, "fanout.yaml"), "name: demo\nversion: 1.0.0\n")
	put(t, filepath.Join(repo, "hello", "SKILL.md"), "---\nname: hello\ndescription: Say hello.\n---\nHi.\n")
	dist := filepath.Join(t.TempDir(), "dist")

	out, err := execute("build", repo, "-p", "all", "-o", dist)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"agy plugin install",
		"claude --plugin-dir",
		"~/.cursor/plugins/local/demo",
		"gemini extensions link",
		"pi -e",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("build output missing %q:\n%s", want, out)
		}
	}
}
