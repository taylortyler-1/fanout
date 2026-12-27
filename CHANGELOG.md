# Changelog

All notable changes to `fanout` are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.0.0] - 2026-12-26

- Added `fanout add skill <name> [repo]` and `fanout add agent <name> [repo]` scaffolding commands with `--description`, frontmatter validation, YAML-safe encoding, no-overwrite safety, and marketplace-root refusal.
- Fixed platform templates and manifest generation from v1.0.0 multi-client smoke testing: adapted Claude Code marketplace child `README.md` install instructions (exposing `InMarketplace` to templates), aligned Cursor `.cursor-plugin/marketplace.json` plugin entries with `marketplace.schema.json`, wrapped Antigravity plugin-relative `./` stdio MCP commands via `env` with `${PLUGIN_ROOT}/...` in `args`, renamed the reserved `claude-workflows` example plugin to `issue-triage`, and fixed a `--watch` rebuild fingerprint race.
- Updated Homebrew cask metadata, `CONTRIBUTING.md` (covering all 7 platforms and `Makefile` verification targets), `README.md`, `ARCHITECTURE.md`, and CLI `--help` text.
- Audited `fanout.yaml` single-plugin and marketplace keys against `internal/config/config.go` (`KnownFields`) and regenerated shell completions via `scripts/completions.sh`.

## [0.9.1] - 2026-12-26

- Added `--zip` (`-z`) flag to `fanout build` to emit deterministic `<out>/<platform>.zip` archives in single-plugin mode.
- Added shared subagent overrides via `fanout.all` in `agents/*.md`, merged with per-platform overrides.
- Added `curb.yaml` architecture boundary checks, standardized `Makefile` targets, and repository agent workflow documentation (`AGENTS.md`, `ARCHITECTURE.md`).

## [0.9.0] - 2026-12-17

- Added multi-plugin marketplace support (`plugins:` in `fanout.yaml`) with `unified` and `per-platform` layouts, metadata inheritance, platform intersection, `--plugin` and `--layout` flags, `fanout init --marketplace`, and marketplace catalog templates for `agent-plugin`, `claude-code`, `copilot`, and `cursor`.
- Added marketplace validation, `--watch` support, and custom marketplace template support (`marketplace/` + `marketplaceManifest`).
- Added ready-to-build example repositories under `examples/` covering single-plugin, MCP-only, marketplace, and custom-platform workflows.

## [0.8.0] - 2026-12-14

- Added the `gemini-cli` builtin platform target generating `gemini-extension.json` with skills, subagents, and inline `mcpServers`.

## [0.7.0] - 2026-12-14

- Added the `copilot` builtin platform target for VS Code and GitHub Copilot with skills, `com.github.copilot/agents/*.agent.md` subagents, and `mcp.json`.

## [0.6.0] - 2026-12-14

- Added plugin subagent support (`agents/*.md`) with frontmatter validation, per-platform `fanout:` overrides, ignored-field checks, and `--agent` / `agents:` filtering.

## [0.5.2] - 2026-12-13

- Added `fanout build --watch` (`-w`) automatic rebuild loop, smarter `fanout init` (existing-repo detection, git identity/remote prefill, `--mcp`), and try commands for all platforms.

## [0.5.1] - 2026-12-13

- Added custom collection `icon` support (square PNG, 512–2048 px, <= 2 MB) for `claude-code`, `cursor`, and `antigravity`.

## [0.5.0] - 2026-12-11

- Added bundled `files:` copying (preserving executable mode bits and exposing `.Files` to templates) with reserved-path collision checks and local `mcp.json` path validation.
- Added warnings for skipped MCP servers on unsupported targets, defaulted `fanout validate` to `claude-code`, and reserved the platform name `all`.

## [0.4.0] - 2026-12-10

- Added `antigravity` (`mcp_config.json`) and `cursor` (`.mcp.json`) builtin platform targets.
- Added flexible `mcp.json` loading and normalization, MCP-only collection support, and MCP packaging for `agent-plugin`, `claude-code`, and `pi` (via bundled `mcp.json` + `mcp.ts` extension).

## [0.3.0] - 2026-11-21

- Added the portable `agent-plugin` builtin platform target for Codex and other compatible clients.

## [0.2.0] - 2026-10-29

- Added `fanout init` (with no-overwrite safety), client trial instructions after `fanout build`, and Homebrew cask publishing with bash, zsh, and fish shell completions.
- Protected unselected skills during output replacement and centralized default generated plugin versioning.

## [0.1.0] - 2026-10-28

- Initial release with `claude-code` and `pi` builtin targets, Agent Skills (`SKILL.md`) discovery and validation, custom `--platform-dir` templates, and cross-platform GoReleaser binaries.
