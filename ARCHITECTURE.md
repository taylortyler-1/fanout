# Architecture

## System Overview

`fanout` is a Go CLI that packages a single repository of [Agent Skills](https://agentskills.io), subagents (`agents/*.md`), MCP server definitions (`mcp.json`), custom icons, and bundled files into platform-specific plugins, Pi packages, and multi-plugin marketplaces. Builtin platform templates live under `internal/platform/platforms/` and are embedded directly into the binary via `//go:embed`.

At runtime, `fanout build` follows a deterministic, staged pipeline:

1. **CLI dispatch (`cmd/fanout`, `internal/cli`)**: Parses subcommands (`init`, `add`, `build`, `validate`, `platforms`) and flags via Cobra, resolves target platforms (`--platform`, `--platform-dir`, or `fanout.yaml`), and handles optional `--watch` and `--zip` orchestration.
2. **Config loading & validation (`internal/config`)**: Loads `fanout.yaml` with strict YAML decoding (`KnownFields(true)`), validates single-plugin vs. marketplace field exclusivity, and resolves exclude directories and marketplace `plugins:` entries.
3. **Component discovery & validation (`internal/skill`, `internal/agent`, `internal/plugin`, `internal/fsutil`)**:
   - Walks the repo (following symlinks safely with cycle detection in `internal/fsutil`) to discover and validate `SKILL.md` directories.
   - Discovers, validates, and merges `agents/*.md` subagent frontmatter (`fanout.all` + `fanout.<platform>` overrides) against target platform capabilities.
   - Validates optional `mcp.json`, custom PNG `icon`, and bundled `files:` entries against target constraints and scaffold path collisions.
4. **Platform loading (`internal/platform`)**: Loads builtin embedded platform descriptors (`platform.yaml`, `files/`, and optional `marketplace/`) or custom `--platform-dir` directories.
5. **Rendering & atomic output (`internal/plugin`, `internal/cli`)**: Renders Go `text/template` scaffold files, copies skills/agents/bundled files/icons, writes platform-native MCP manifests (and marketplace catalogs in marketplace mode), atomically replaces each target output directory, and optionally packages deterministic `.zip` archives (`--zip`).

## Package Layout & Boundaries

`fanout` enforces its own package boundaries via [`curb.yaml`](curb.yaml).

| Package | Responsibility | Allowed Internal Imports | Forbidden Dependencies |
| --- | --- | --- | --- |
| `cmd/fanout` | Thin binary entrypoint (`main`) delegating to `cli.NewRootCmd()` | `internal/cli` | All other `internal/*`, `os/exec` |
| `internal/cli` | Cobra subcommands (`init`, `add`, `build`, `validate`, `platforms`), `--watch`, `--zip`, marketplace orchestration, output formatting | `internal/agent`, `internal/config`, `internal/platform`, `internal/plugin`, `internal/skill` | `cmd/fanout` |
| `internal/config` | `fanout.yaml` schema, strict YAML decoding (`KnownFields`), single-plugin & marketplace validation | `internal/plugin` *(for `Metadata`)* | `internal/agent`, `internal/cli`, `internal/fsutil`, `internal/platform`, `internal/skill`, `cobra`, `os/exec` |
| `internal/plugin` | Scaffold rendering, skill/file/icon copying, `mcp.json` conversion, marketplace catalog generation | `internal/agent`, `internal/fsutil`, `internal/platform`, `internal/skill` | `internal/cli`, `internal/config`, `cobra`, `yaml.v3`, `os/exec` |
| `internal/agent` | Subagent discovery (`agents/*.md`), validation, `fanout.all` + platform override merging and rendering | `internal/platform` | `internal/cli`, `internal/config`, `internal/fsutil`, `internal/plugin`, `internal/skill`, `cobra`, `os/exec` |
| `internal/skill` | Agent Skills (`SKILL.md`) discovery, frontmatter parsing, and spec validation | `internal/fsutil` | `internal/agent`, `internal/cli`, `internal/config`, `internal/platform`, `internal/plugin`, `cobra`, `os/exec` |
| `internal/platform` | Builtin (`//go:embed`) and custom `platform.yaml` loading, capability metadata, and template trees | *(none — leaf)* | All other `internal/*`, `cobra`, `os/exec` |
| `internal/fsutil` | Symlink-following lexical directory walker with cycle detection | *(none — leaf)* | All other `internal/*`, `cobra`, `yaml.v3`, `os/exec` |

Every package under `internal/*` is required by `curb.yaml` to contain unit tests (`*_test.go`).

```mermaid
flowchart TD
    main["cmd/fanout (main)"]
    cli["internal/cli"]
    config["internal/config"]
    plugin["internal/plugin"]
    agent["internal/agent"]
    skill["internal/skill"]
    platform["internal/platform"]
    fsutil["internal/fsutil"]

    main --> cli
    cli --> config
    cli --> plugin
    cli --> agent
    cli --> skill
    cli --> platform
    config --> plugin
    plugin --> agent
    plugin --> skill
    plugin --> platform
    plugin --> fsutil
    agent --> platform
    skill --> fsutil
```

## CLI Surface, Config Schema & Output Safety

### Commands & Flags

| Command | Description | Key Flags |
| --- | --- | --- |
| `fanout init [dir]` | Scaffold `fanout.yaml` (and example skill for empty repos) without overwriting existing files | `--mcp`, `--marketplace` |
| `fanout add skill <name> [repo]` | Scaffold `<repo>/<name>/SKILL.md` with valid frontmatter without overwriting existing files (refuses marketplace roots) | `--description` |
| `fanout add agent <name> [repo]` | Scaffold `<repo>/agents/<name>.md` with valid frontmatter and commented `fanout:` override example without overwriting existing files (refuses marketplace roots) | `--description` |
| `fanout build [repo]` | Validate and build platform plugins or marketplaces to `<out>` | `-c/--config`, `-p/--platform` (`all` or list), `--platform-dir`, `-o/--out` (`dist`), `-f/--force`, `-w/--watch`, `-z/--zip`, `-s/--skill`, `-a/--agent`, `--plugin`, `--layout` (`unified` \| `per-platform`), `--name`, `--plugin-version`, `--description` |
| `fanout validate [repo]` | Validate `fanout.yaml`, skills, subagents, `mcp.json`, icons, and bundled files against selected targets | `-c/--config`, `-p/--platform`, `--platform-dir` |
| `fanout platforms` | List builtin target platforms and descriptions | *(none)* |
| `fanout completion <shell>` | Generate shell completions (Cobra builtin; packaged via `scripts/completions.sh`) | `bash`, `zsh`, `fish`, `powershell` |

### Builtin Platforms

Builtin definitions live in `internal/platform/platforms/<name>/` (`platform.yaml`, `files/`, optional `marketplace/`):

- `agent-plugin` (Codex / portable Agent Plugin)
- `antigravity`
- `claude-code` (default when no platforms are specified)
- `copilot` (VS Code / GitHub Copilot)
- `cursor`
- `gemini-cli`
- `pi`

Custom platforms follow the same directory layout via `--platform-dir` (documented in [docs/custom-platforms.md](docs/custom-platforms.md)).

### `fanout.yaml` Modes

Strict YAML decoding (`KnownFields(true)`) rejects unknown keys.

- **Single-plugin mode** (no `plugins:` key): supports `name`, `version`, `description`, `author` (`name`, `email`, `url`), `homepage`, `repository`, `license`, `keywords`, `icon`, `platforms`, `skills`, `agents`, `exclude`, and `files`.
- **Marketplace mode** (`plugins:` key present): supports `name`, `displayName`, `description`, `author` (`name`, `email`, `url`), `homepage`, `repository`, `license`, `layout` (`unified` or `per-platform`), `platforms`, `exclude`, `fanout` (shared `fanout.all` and per-platform `fanout.<platform>` root overrides merged recursively with platform keys winning on collision, while protecting `name` and `plugins`), and `plugins` (string paths/globs or objects with `path`, `category`, and `fanout` overrides supporting `all` and per-platform keys while protecting `name` and `source`). Child plugins inherit omitted `author`, `license`, `homepage`, and `repository`. Single-plugin-only keys (`version`, `skills`, `agents`, `files`, `icon`, `keywords`) are rejected in marketplace mode; marketplace-only keys (`displayName`, `layout`, `fanout`) are rejected in single-plugin mode.

### Exit Codes & Streams

| Exit Code | Meaning | Stream |
| --- | --- | --- |
| `0` | Command succeeded | Normal output and install hints to `stdout`; non-fatal warnings (e.g., unsupported marketplace catalog target) to `stderr` |
| `1` | Validation error, config/filesystem error, or CLI usage error | Error details to `stderr` |

## Explicit Non-Goals

- **No runtime execution of skills or MCP servers:** `fanout` is a static packager and validator; it does not execute MCP servers, invoke LLMs, or manage agent client installations.
- **No silent overwrites:** `init` and `add` never overwrite existing files, and `build` refuses to replace non-empty output directories or existing `.zip` archives unless `--force` is passed.
- **No heavy runtime dependencies:** `fanout` ships as a single static `CGO_ENABLED=0` binary with all builtin platform templates embedded and only two direct Go module dependencies (`cobra` and `yaml.v3`).
- **No implicit symlinks in build artifacts:** Symlinks inside skills or bundled directories are followed and materialized as regular files (with cycle detection) so built plugins are self-contained.
