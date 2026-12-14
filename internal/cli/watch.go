package cli

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/taylortyler-1/fanout/internal/config"
)

var watchInterval = 400 * time.Millisecond

func watchBuild(cmd *cobra.Command, repo string, o buildOptions) error {
	absRepo, err := filepath.Abs(repo)
	if err != nil {
		return err
	}
	outDir, err := filepath.Abs(o.outDir)
	if err != nil {
		return err
	}
	var configAbs string
	if o.configPath != "" {
		configAbs, err = filepath.Abs(o.configPath)
		if err != nil {
			return err
		}
	}

	parentCtx := cmd.Context()
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	ctx, stop := signal.NotifyContext(parentCtx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	skipDirs := watchSkipDirs(absRepo, o.configPath, outDir)
	last := watchFingerprint(absRepo, configAbs, skipDirs)

	if _, err := fmt.Fprintf(cmd.OutOrStdout(), "\nWatching %s for changes (Ctrl+C to stop)...\n", relPath(absRepo)); err != nil {
		return err
	}

	rebuildOpts := o
	rebuildOpts.force = true
	rebuildOpts.watch = false
	rebuildOpts.quietTry = true

	ticker := time.NewTicker(watchInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			skipDirs = watchSkipDirs(absRepo, o.configPath, outDir)
			cur := watchFingerprint(absRepo, configAbs, skipDirs)
			if cur == last {
				continue
			}
			now := time.Now().Format("15:04:05")
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "\n[%s] Change detected, rebuilding...\n", now); err != nil {
				return err
			}
			if err := runBuildOnce(cmd, repo, rebuildOpts); err != nil {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "build failed: %v\n", err)
			}
			// Re-fingerprint after rebuild so any ignored/output churn settles.
			skipDirs = watchSkipDirs(absRepo, o.configPath, outDir)
			last = watchFingerprint(absRepo, configAbs, skipDirs)
		}
	}
}

func watchSkipDirs(repo, configPath, outDir string) []string {
	skip := []string{outDir}
	if cfg, err := config.Load(repo, configPath); err == nil {
		skip = append(skip, cfg.ExcludeDirs(repo)...)
	} else {
		for _, ex := range config.DefaultExclude {
			skip = append(skip, filepath.Join(repo, filepath.FromSlash(ex)))
		}
	}
	return skip
}

// watchFingerprint hashes the sorted paths, sizes, modes, and modification
// times of files under repo (and an optional external config file), skipping
// VCS metadata, node_modules, excluded directories, and outDir.
func watchFingerprint(repo, configAbs string, skipDirs []string) [sha256.Size]byte {
	type entry struct {
		path    string
		size    int64
		modNano int64
		mode    fs.FileMode
	}
	var entries []entry
	_ = filepath.WalkDir(repo, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if p != repo {
			name := d.Name()
			if d.IsDir() {
				if name == ".git" || name == "node_modules" || isSkippedWatchDir(p, skipDirs) {
					return filepath.SkipDir
				}
			}
			if name == ".DS_Store" {
				return nil
			}
		}
		info, err := os.Stat(p)
		if err != nil {
			return nil
		}
		if info.IsDir() {
			return nil
		}
		entries = append(entries, entry{
			path:    p,
			size:    info.Size(),
			modNano: info.ModTime().UnixNano(),
			mode:    info.Mode(),
		})
		return nil
	})
	if configAbs != "" && !containsPath(repo, configAbs) {
		if info, err := os.Stat(configAbs); err == nil && !info.IsDir() {
			entries = append(entries, entry{
				path:    configAbs,
				size:    info.Size(),
				modNano: info.ModTime().UnixNano(),
				mode:    info.Mode(),
			})
		}
	}
	slices.SortFunc(entries, func(a, b entry) int {
		if a.path < b.path {
			return -1
		}
		if a.path > b.path {
			return 1
		}
		return 0
	})
	h := sha256.New()
	var buf [20]byte
	for _, e := range entries {
		_, _ = h.Write([]byte(e.path))
		_, _ = h.Write([]byte{0})
		binary.LittleEndian.PutUint64(buf[0:8], uint64(e.size))
		binary.LittleEndian.PutUint64(buf[8:16], uint64(e.modNano))
		binary.LittleEndian.PutUint32(buf[16:20], uint32(e.mode))
		_, _ = h.Write(buf[:])
	}
	var sum [sha256.Size]byte
	h.Sum(sum[:0])
	return sum
}

func isSkippedWatchDir(p string, skipDirs []string) bool {
	for _, s := range skipDirs {
		if containsPath(s, p) {
			return true
		}
	}
	return false
}
