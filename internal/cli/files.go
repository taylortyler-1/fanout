package cli

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/taylortyler-1/fanout/internal/platform"
	"github.com/taylortyler-1/fanout/internal/plugin"
	"github.com/taylortyler-1/fanout/internal/skill"
)

func cleanBundledPath(raw string) (string, error) {
	if raw == "" || strings.HasPrefix(raw, "/") || strings.ContainsAny(raw, `\:`) {
		return "", fmt.Errorf("files entry %q must be a relative slash-separated path inside the repo", raw)
	}
	for seg := range strings.SplitSeq(raw, "/") {
		if seg == ".." {
			return "", fmt.Errorf("files entry %q must stay inside the repo", raw)
		}
	}
	clean := path.Clean(raw)
	if clean == "." || !fs.ValidPath(clean) {
		return "", fmt.Errorf("files entry %q must be a relative slash-separated path inside the repo", raw)
	}
	return clean, nil
}

func relPathContains(parent, child string) bool {
	return parent == child || strings.HasPrefix(child, parent+"/")
}

func relPathsOverlap(a, b string) bool {
	return relPathContains(a, b) || relPathContains(b, a)
}

// prepareFiles validates all configured bundled file entries against repo
// containment, duplicates/overlaps, per-platform reserved paths, discovered
// skills, excluded directories, and (when non-empty) outDir.
func prepareFiles(repo string, entries []string, platforms []*platform.Platform, allSkills []*skill.Skill, excludeDirs []string, outDir string) ([]plugin.BundledFile, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	reserved := make(map[string][]string, len(platforms))
	for _, p := range platforms {
		paths, err := p.ReservedPaths()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p.Name, err)
		}
		reserved[p.Name] = paths
	}
	realSkills := make([]string, len(allSkills))
	for i, s := range allSkills {
		real, err := canonicalPath(s.Dir)
		if err != nil {
			return nil, err
		}
		realSkills[i] = real
	}
	realExcludes := make([]string, len(excludeDirs))
	for i, d := range excludeDirs {
		real, err := canonicalPath(d)
		if err != nil {
			return nil, err
		}
		realExcludes[i] = real
	}
	var realOut string
	if outDir != "" {
		var err error
		realOut, err = canonicalPath(outDir)
		if err != nil {
			return nil, err
		}
	}

	files := make([]plugin.BundledFile, 0, len(entries))
	for _, raw := range entries {
		rel, err := cleanBundledPath(raw)
		if err != nil {
			return nil, err
		}
		for _, prev := range files {
			if prev.Rel == rel {
				return nil, fmt.Errorf("files entry %q is listed more than once", rel)
			}
			if relPathsOverlap(prev.Rel, rel) {
				return nil, fmt.Errorf("files entries %q and %q overlap", prev.Rel, rel)
			}
		}
		src := filepath.Join(repo, filepath.FromSlash(rel))
		info, err := os.Stat(src)
		if err != nil {
			return nil, fmt.Errorf("files entry %q: %w", raw, err)
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return nil, fmt.Errorf("files entry %q must be a regular file or directory", raw)
		}
		for _, p := range platforms {
			for _, r := range reserved[p.Name] {
				if relPathsOverlap(rel, r) {
					return nil, fmt.Errorf("files entry %q conflicts with reserved path %q for platform %s", rel, r, p.Name)
				}
			}
		}
		realFile, err := canonicalPath(src)
		if err != nil {
			return nil, err
		}
		for i, s := range allSkills {
			if containsPath(realFile, realSkills[i]) || containsPath(realSkills[i], realFile) {
				return nil, fmt.Errorf("files entry %q overlaps skill %q (%s); remove it from files or add it to exclude in fanout.yaml if it is not a skill", rel, s.Name, relPath(s.Dir))
			}
		}
		for i, exDir := range excludeDirs {
			if containsPath(realExcludes[i], realFile) {
				return nil, fmt.Errorf("files entry %q is inside excluded directory %s", rel, relPath(exDir))
			}
		}
		if realOut != "" && (containsPath(realFile, realOut) || containsPath(realOut, realFile)) {
			return nil, fmt.Errorf("files entry %q overlaps output directory %s", rel, relPath(outDir))
		}
		files = append(files, plugin.BundledFile{Rel: rel, Source: src})
	}
	return files, nil
}

// checkMCPPaths verifies that every local plugin path referenced by mcp.json
// will exist in each MCP-supporting platform's output, either via a bundled
// files entry (present in the repo) or inside <skillsDir>/<selected-skill>/.
func checkMCPPaths(repo string, mcp *plugin.MCP, platforms []*platform.Platform, selectedSkills []*skill.Skill, files []plugin.BundledFile) error {
	refs := mcp.LocalRefs()
	if len(refs) == 0 {
		return nil
	}
	for _, p := range platforms {
		if p.MCPFormat == "" {
			continue
		}
		for _, ref := range refs {
			if coveredByFiles(repo, files, ref.Rel) {
				if _, err := os.Stat(filepath.Join(repo, filepath.FromSlash(ref.Rel))); err != nil {
					return fmt.Errorf("%s: MCP server %q references %s, which does not exist in %s", plugin.MCPFileName, ref.Server, ref.Raw, relPath(repo))
				}
				continue
			}
			if coveredBySkills(p.SkillsDir, selectedSkills, ref.Rel) {
				continue
			}
			return fmt.Errorf("%s: MCP server %q references %s; add it to \"files\" in fanout.yaml", plugin.MCPFileName, ref.Server, ref.Raw)
		}
	}
	return nil
}

func coveredByFiles(_ string, files []plugin.BundledFile, rel string) bool {
	for _, f := range files {
		if relPathContains(f.Rel, rel) {
			return true
		}
	}
	return false
}

func coveredBySkills(skillsDir string, skills []*skill.Skill, rel string) bool {
	for _, s := range skills {
		if relPathContains(path.Join(skillsDir, s.Name), rel) {
			return true
		}
	}
	return false
}
