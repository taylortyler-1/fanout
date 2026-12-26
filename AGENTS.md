# AGENTS.md

## Project Overview

`fanout` is a Go CLI (`go 1.26.2` in `go.mod`) that packages a single repository of [Agent Skills](https://agentskills.io), subagents (`agents/*.md`), MCP servers (`mcp.json`), custom icons, and bundled files into platform-specific plugins, Pi packages, and multi-plugin marketplaces across 7 builtin targets (`agent-plugin`, `antigravity`, `claude-code`, `copilot`, `cursor`, `gemini-cli`, `pi`) plus custom `--platform-dir` templates.

## Source of Truth & Multi-Surface Workflow

- **GitHub is the single source of truth** for roadmap planning and tracking: all planned features live in GitHub Issues, SemVer Milestones, and the [Fanout Roadmap](https://github.com/users/taylortyler-1/projects/3) GitHub Project board (`#3`). Do not create ad-hoc local roadmap or proposal markdown files.
- **Starting a session:** Inspect active milestones, open issues, and the project board before selecting work:
  ```sh
  gh api repos/taylortyler-1/fanout/milestones --jq '.[] | "\(.title): \(.open_issues) open — \(.description)"'
  gh issue list --state open --limit 100
  gh issue list --milestone v1.0.0
  gh project item-list 3 --owner taylortyler-1 --limit 100
  ```
- **Branch & PR discipline:** Work on focused branches scoped to a single issue or tightly coupled pair of issues. Include `Closes #<number>` in the PR description so merges automatically close issues, update milestone progress, move project board items, and populate release notes.
- **Keep living docs in sync:** Update [ARCHITECTURE.md](ARCHITECTURE.md), [README.md](README.md), and [docs/custom-platforms.md](docs/custom-platforms.md) in the same PR whenever CLI commands/flags, the `fanout.yaml` schema, builtin platform templates, or package boundaries change.

## Architecture & Package Boundaries

`fanout` enforces its own package boundaries via [`curb.yaml`](curb.yaml) (see [ARCHITECTURE.md](ARCHITECTURE.md) for the full dependency diagram and schema details):

- **`cmd/fanout`** — Thin binary entrypoint (`main`) that only delegates to `internal/cli.NewRootCmd()`. Imports only `internal/cli` and `os`.
- **`internal/cli`** — Cobra subcommands (`init`, `add`, `build`, `validate`, `platforms`), `--watch` loop, `--zip` archive packaging, marketplace orchestration, and terminal output formatting. Never imports `cmd/fanout`.
- **`internal/config`** — `fanout.yaml` parsing (`gopkg.in/yaml.v3` with `KnownFields(true)`) and single-plugin vs. marketplace validation. Imports only approved stdlib packages, `gopkg.in/yaml.v3`, and `internal/plugin` (for `plugin.Metadata`); forbids `internal/cli`, discovery packages, `cobra`, and `os/exec`.
- **`internal/plugin`** — Scaffold template rendering, skill/agent/file/icon copying, `mcp.json` conversion, and marketplace catalog generation. Orchestrates `internal/agent`, `internal/fsutil`, `internal/platform`, and `internal/skill`; forbids `internal/cli`, `internal/config`, `cobra`, `yaml.v3`, and `os/exec`.
- **`internal/agent`** — Subagent (`agents/*.md`) discovery, validation, and `fanout.all` + platform override merging/rendering. May import `internal/platform`; forbids `internal/cli`, `internal/config`, `internal/fsutil`, `internal/plugin`, `internal/skill`, `cobra`, and `os/exec`.
- **`internal/skill`** — Agent Skills (`SKILL.md`) discovery, frontmatter parsing, and spec validation. May import `internal/fsutil`; forbids `internal/agent`, `internal/cli`, `internal/config`, `internal/platform`, `internal/plugin`, `cobra`, and `os/exec`.
- **`internal/platform`** — Builtin embedded (`//go:embed`) and custom `platform.yaml` descriptors and template trees. Leaf package: forbids all other `internal/*` packages, `cobra`, and `os/exec`.
- **`internal/fsutil`** — Symlink-following lexical directory walker with cycle detection. Pure stdlib leaf package: forbids all internal and third-party packages.
- **Tests required everywhere under `internal/`:** Every package under `internal/*` must contain `*_test.go` unit tests.

## Non-Negotiable Invariants

- **Output safety & no silent overwrites:** `fanout init` and `fanout add` never overwrite existing files; `fanout build` refuses to overwrite non-empty output directories or existing `.zip` archives unless `--force` is passed. Staging and rendering must finish before replacing previous platform output.
- **Strict schema decoding:** `fanout.yaml` uses `yaml.Decoder.KnownFields(true)` and rejects unknown keys or invalid mixing of single-plugin and marketplace fields.
- **Deterministic, self-contained artifacts:** Follow symlinks into regular files (rejecting cycles and broken links), preserve POSIX executable mode bits (`0755` for scripts and bundled stdio servers), and walk files in sorted lexical order for deterministic builds and `.zip` archives.
- **Minimal static binary:** Keep `CGO_ENABLED=0` compatibility, embed all builtin platform templates in `internal/platform/platforms/`, and avoid unnecessary third-party dependencies beyond `cobra` and `yaml.v3`.
- **Clean code & race-free tests:** Stay clean under `.golangci.yml` (including `golangci-lint fmt --diff`) and ensure all tests pass under `go test -race ./...` without relying on ambient host state.

## Verification

Run the standard `Makefile` targets before opening or merging a PR:

- **Fast local check loop** (`curb` boundary check, `go vet`, `golangci-lint` + `fmt`, `go test -race`):
  ```sh
  make check-fast
  ```
- **Full CI-equivalent suite** (adds `govulncheck`):
  ```sh
  make check
  ```

## Releases

Pushing a SemVer tag (`vX.Y.Z`) triggers [`.github/workflows/release.yml`](.github/workflows/release.yml):

1. Re-runs [`.github/workflows/ci.yml`](.github/workflows/ci.yml) (`go vet`, `go test -race`, `curb validate/check`, `govulncheck`, `golangci-lint` + `fmt`, and GoReleaser snapshot verification).
2. Runs GoReleaser ([`.goreleaser.yaml`](.goreleaser.yaml)) to generate shell completions (`scripts/completions.sh`), cross-compile `CGO_ENABLED=0` binaries for `linux`, `darwin`, and `windows` (`amd64` and `arm64`), package `.tar.gz`/`.zip` archives with SHA-256 `checksums.txt`, publish the GitHub Release, and update the Homebrew cask in `taylortyler-1/homebrew-tap`.
