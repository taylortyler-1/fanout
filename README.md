<p align="center">
  <img src="internal/platform/platforms/claude-code/files/.claude-plugin/icon.png" alt="fanout paper fan" width="160">
</p>

# fanout

Build Codex, Antigravity, Claude Code, VS Code / GitHub Copilot, Cursor, and
Gemini CLI plugins, multi-plugin marketplaces, and Pi packages from the same
collection of [Agent Skills](https://agentskills.io), subagents, and MCP
servers. Fanout validates your skills, agents, and `mcp.json`, copies their
files, and adds the plugin and marketplace manifests each client needs.

```sh
brew install taylortyler-1/tap/fanout
fanout init my-skills
fanout build my-skills
```

## Install

### Homebrew (macOS and Linux)

```sh
brew install taylortyler-1/tap/fanout
```

This installs the binary and bash, zsh, and fish completions. Upgrade with
`brew upgrade fanout`.

### Prebuilt binaries — no Go required

Download the archive for your system and `checksums.txt` from
[GitHub Releases](https://github.com/taylortyler-1/fanout/releases).

| System | Archive platform | Architecture |
| --- | --- | --- |
| macOS, Apple Silicon | `darwin` | `arm64` |
| macOS, Intel | `darwin` | `amd64` |
| Linux | `linux` | `amd64` or `arm64` |
| Windows | `windows` | `amd64` or `arm64` |

1. Verify the archive's SHA-256 against `checksums.txt` (`shasum -a 256` on
   macOS, `sha256sum` on Linux, or `Get-FileHash` in PowerShell).
2. Extract the `.tar.gz` (macOS/Linux) or `.zip` (Windows).
3. Put `fanout` or `fanout.exe` in a directory on your `PATH`.
4. Run `fanout --version` to check the installation.

All platform templates are included in the binary. macOS binaries are not yet
signed or notarized; if macOS blocks a downloaded binary, run
`xattr -d com.apple.quarantine fanout` (Homebrew does this for you).

### From source

Requires the Go version specified in [go.mod](go.mod). From a source checkout:

```sh
go build -o ./bin/fanout ./cmd/fanout
./bin/fanout --help
```

Put the built binary on your `PATH` to use the commands below.

## Quick start

Create a starter collection (or run `fanout init` inside an existing skills
repo to generate `fanout.yaml` without overwriting or adding an example skill;
pass `--mcp` to include a starter `mcp.json`):

```sh
fanout init my-skills
```

This writes `fanout.yaml` (prefilled from your git identity and remote when
available) and an example `explain-code` skill for empty repos. It never
overwrites existing files. Scaffold additional skills or subagents anytime:

```sh
fanout add skill review-pr my-skills
fanout add agent code-reviewer my-skills
```

Edit them, then validate and build:

```sh
fanout validate my-skills
fanout build my-skills
```

`build` prints the command to try or install each output in its client. Pass
`--watch` (`-w`) to rebuild automatically as you edit files in the repo (such
as skills, agents, `mcp.json`, or `fanout.yaml`):

```sh
fanout build my-skills --watch
```

### Supported platforms

| Platform | Skills | Subagents | MCP servers | Bundled files | Custom icon | Marketplace catalog |
| --- | --- | --- | --- | --- | --- | --- |
| `agent-plugin` (Codex) | Yes | — | Yes (`mcp.json`) | Yes | — | Yes (`.agents/plugins/marketplace.json`) |
| `antigravity` | Yes | Yes (`agents/`) | Yes (`mcp_config.json`, no SSE) | Yes | Yes (`assets/logo.png`) | — |
| `claude-code` | Yes | Yes (`agents/`) | Yes (`.mcp.json`, no `cwd`) | Yes | Yes (`.claude-plugin/icon.png`) | Yes (`.claude-plugin/marketplace.json`) |
| `copilot` (VS Code / Copilot) | Yes | Yes (`com.github.copilot/agents/*.agent.md`) | Yes (`mcp.json`) | Yes | — | Yes (`.github/plugin/marketplace.json`) |
| `cursor` | Yes | Yes (`agents/`) | Yes (`.mcp.json`, no `${PLUGIN_DATA}`) | Yes | Yes (`assets/logo.png`) | Yes (`.cursor-plugin/marketplace.json`) |
| `gemini-cli` | Yes | Yes (`agents/`) | Yes (`gemini-extension.json`, no `${PLUGIN_DATA}`) | Yes | — | — |
| `pi` | Yes | — | Yes (`mcp.json` + `mcp.ts`, no SSE) | Yes | — | — |

### Collection layout

To start from existing skills instead, put them in a directory like this:

```text
my-skills/
  fanout.yaml
  explain-code/
    SKILL.md
    references/       # optional supporting files
```

Each skill needs YAML frontmatter in its `SKILL.md`:

```markdown
---
name: explain-code
description: Explain how code works. Use when walking through unfamiliar code.
---

Explain the code step by step, including important assumptions and edge cases.
```

The name must match its directory. Add `fanout.yaml` at the collection root:

```yaml
name: my-skills
version: 0.1.0
description: Example skills
author:
  name: Your Name
license: MIT
```

Use your own author details and the appropriate license for your skills.

Then validate and build:

```sh
fanout validate ./my-skills
fanout build ./my-skills -p all
```

Output is written relative to your current directory:

```text
dist/
  agent-plugin/       # portable plugin for Codex and other compatible clients
  antigravity/        # plugin.json + skills + optional mcp_config.json
  claude-code/        # plugin + single-plugin marketplace + default fan icon
  copilot/            # Agent Plugins 1.0.0 + com.github.copilot/agents/*.agent.md
  cursor/             # .cursor-plugin/plugin.json + skills + optional .mcp.json
  gemini-cli/         # gemini-extension.json (with inline mcpServers) + skills + agents
  pi/                 # package.json + explicit Pi skills manifest
```

Your skill files are copied unchanged into each output's `skills/` directory.
Without `-p all`, fanout uses the platforms in `fanout.yaml`, or `claude-code`
if none are configured.

## Bundle subagents

Place custom subagents in a root `agents/` directory as `agents/<name>.md`
files (or scaffold one with `fanout add agent <name> [repo]`). Each file needs
`name` (kebab-case, matching the filename), `description`, and a Markdown
system prompt body. Put client-specific frontmatter fields under a `fanout:`
platform override block:

```markdown
---
name: code-reviewer
description: Reviews pull requests for correctness and edge cases.
fanout:
  all:
    model: inherit
  claude-code:
    model: opus
    tools: Read, Grep, Glob
  cursor:
    readonly: true
---

You are a thorough code reviewer...
```

- **Shared overrides (`fanout.all`):** Apply to every platform that supports
  subagents, with per-platform keys replacing matching fields in place (one level
  deep) and appending any additional keys. Ignored-field checks run on the
  merged result, so setting a field ignored by a supporting client under
  `fanout.all` fails validation. Note that values like `model` can differ per
  client, so `all` works best for shared semantics (such as `model: inherit`) or
  paired with per-platform overrides.
- **Claude Code**, **Cursor**, **Antigravity**, **Gemini CLI**, and **VS Code /
  GitHub Copilot** receive subagent files (`agents/<name>.md`, or
  `com.github.copilot/agents/<name>.agent.md` for `copilot`) with the portable
  core (`name`, `description`, body) plus the merged override fields (the
  `fanout:` block is stripped). Known no-op fields (such as `hooks`,
  `mcpServers`, and `permissionMode` on `claude-code`) are rejected early.
- **Codex (`agent-plugin`)** and **Pi** skip subagents with a warning on stderr
  (failing only if a target would receive no skills, MCP servers, or agents).
- Filter subagents with `agents: [code-reviewer]` in `fanout.yaml` or `--agent`
  (`-a`) on `fanout build`.

## Bundle MCP servers

Add an optional `mcp.json` at the collection root in [Agent Plugins 1.0.0
format](https://agent-plugins.org/specification#72-mcp-servers) or standard
`mcp.json` format (`$schema` is optional, `type` is inferred from `command` or
`url` when omitted, and `"type": "http"` is accepted as `streamable-http`):

```json
{
  "$schema": "https://agent-plugins.org/schemas/1.0.0/mcp.schema.json",
  "mcpServers": {
    "docs": { "type": "streamable-http", "url": "https://example.com/mcp" }
  }
}
```

```sh
fanout validate ./my-skills
fanout build ./my-skills -p all
```

- **Codex (`agent-plugin`)** keeps canonical Agent Plugins 1.0.0 `mcp.json`
  files unchanged, and normalizes standard `mcp.json` files by adding `$schema`
  and canonical `type` values.
- **Antigravity** gets a root `mcp_config.json` without `type` fields. Because
  Antigravity expands `${PLUGIN_ROOT}` and `${PLUGIN_DATA}` in `args`, `env`,
  and `cwd` (not `command`), fanout runs `./` commands via `env` with
  `${PLUGIN_ROOT}/...` as the first argument, anchors relative `cwd` paths to
  `${PLUGIN_ROOT}`, and preserves `${PLUGIN_ROOT}` and `${PLUGIN_DATA}` in
  arguments, environment values, and `cwd`. Antigravity does not support legacy
  `sse`.
- **Claude Code** gets a root `.mcp.json`. Fanout maps `streamable-http` to
  `http`, keeps `sse` and `stdio`, and translates `${PLUGIN_ROOT}` and
  `${PLUGIN_DATA}` in stdio arguments and environment values to Claude's
  equivalents. A `./` command path is anchored to the installed plugin root.
  Claude does not support an explicit stdio `cwd`; remove it or omit
  `claude-code` from that build. Client-specific extensions are not translated.
- **Cursor** gets a root `.mcp.json`. Fanout maps `streamable-http` to `http`,
  keeps `sse` and `stdio`, anchors `./` commands and relative `cwd` paths to
  `${CURSOR_PLUGIN_ROOT}`, and translates `${PLUGIN_ROOT}` to
  `${CURSOR_PLUGIN_ROOT}` in arguments, environment values, and `cwd`. Cursor
  does not support `${PLUGIN_DATA}`; omit `cursor` from builds that use it.
- **Gemini CLI** embeds `mcpServers` inline in `gemini-extension.json`. Fanout
  maps `streamable-http` to `httpUrl`, keeps `sse` as `url`, anchors `./`
  commands and relative `cwd` paths to `${extensionPath}`, and translates
  `${PLUGIN_ROOT}` to `${extensionPath}` in arguments, environment values, and
  `cwd`. Gemini CLI does not support `${PLUGIN_DATA}`; omit `gemini-cli` from
  builds that use it.
- **Pi** bundles a normalized `mcp.json` and an extension that registers its
  stdio and Streamable HTTP servers for the current session. It requires a Pi
  version with native MCP extension registration (tested with Pi 1.8.0).
  Relative stdio commands and the default working directory resolve to the
  package root. `${PLUGIN_DATA}` is stored under the Pi agent directory at
  `fanout/plugin-data/<package-name>`. Pi does not support legacy `sse`;
  switch to a Streamable HTTP endpoint or leave `pi` out of that build.

An MCP-only collection needs at least one server and must select only targets
that support MCP. When a selected target does not package MCP servers (such as a
custom platform without `mcpFormat`), `fanout` skips `mcp.json` for that target
with a warning on stderr (and fails if the target would receive no skills,
subagents, or MCP servers).
If a stdio server references a local `./` command or `cwd`, or any
`${PLUGIN_ROOT}/<path>` in `cwd`, `args`, or `env`, that path must exist in the
output—either via `files` in `fanout.yaml` or inside a selected skill—otherwise
`validate` and `build` fail (`${PLUGIN_DATA}` paths are not checked).
`fanout validate` checks both skills and `mcp.json` against the selected targets
(`-p` / `--platform-dir`, `platforms` in `fanout.yaml`, or `claude-code` by
default), matching `fanout build`. Fanout never starts or connects to these
servers. Don't put credentials in the packaged file.

## Use your skills

### Codex

Build with `-p agent-plugin` and point a Codex marketplace entry at the
resulting `dist/agent-plugin` directory. See the
[Codex plugin packaging guide](https://developers.openai.com/codex/plugins/build)
for local setup.

### Antigravity

Build with `-p antigravity` and install globally, into a workspace
(`.agents/plugins/my-skills`), or with the Antigravity CLI:

```sh
agy plugin install ./dist/antigravity
```

### VS Code / GitHub Copilot

Build with `-p copilot` and point VS Code's `chat.plugins.paths` setting at
`./dist/copilot` (or run **Chat: Install Plugin from Source** in the Command
Palette). For GitHub Copilot CLI, publish the generated directory to a Git repo
and run `copilot plugin install <owner>/<repo>`.

### Cursor

Build with `-p cursor` and copy the generated plugin into Cursor's local plugins
directory:

```sh
cp -R ./dist/cursor ~/.cursor/plugins/local/my-skills
```

### Claude Code

Try the plugin for one session:

```sh
claude --plugin-dir "$(pwd)/dist/claude-code"
```

Or install it through its bundled marketplace:

```sh
claude plugin marketplace add "$(pwd)/dist/claude-code"
claude plugin install my-skills@my-skills
```

Replace `my-skills` with the `name` in your config. Invoke the example skill as
`/my-skills:explain-code`.

**Icon:** fanout includes a 512×512 fan icon in every Claude Code build at
`.claude-plugin/icon.png` by default. Set `icon: ./icon.png` in `fanout.yaml`
(a square PNG, 512–2048 px, under 2 MB) to replace Claude Code's default icon
and wire the same logo into Cursor and Antigravity automatically on every build.

Validate the generated plugin with Claude Code:

```sh
claude plugin validate --strict ./dist/claude-code
```

### Gemini CLI

Build with `-p gemini-cli` and link the generated extension for live testing:

```sh
gemini extensions link ./dist/gemini-cli
```

Or install from a local path or Git repository with `gemini extensions install`.

### Pi

Try the package for one session:

```sh
pi -e "$(pwd)/dist/pi"
```

Or install it:

```sh
pi install "$(pwd)/dist/pi"
```

Local Pi packages are loaded in place, not copied: keep the output directory
after installation. Restart Pi or run `/reload`, then use `/skill:explain-code`.
The generated package can also be published to npm or a standalone Git repository;
its README includes distribution instructions. For packages with MCP servers,
use `/mcp` inside a Pi session. `pi mcp list` only sees user and project config,
not servers registered by package extensions.

## Plugin marketplaces

Build a multi-plugin marketplace from a repository containing multiple `fanout`
plugin directories. Start from a scaffolded marketplace:

```sh
fanout init my-marketplace --marketplace
fanout validate my-marketplace
fanout build my-marketplace
```

Or add a `plugins:` list to a root `fanout.yaml` (`fanout validate` and `fanout
build` auto-detect marketplace mode). Each plugin entry points to a normal
`fanout` plugin directory:

```text
my-marketplace/
  fanout.yaml
  plugins/
    code-review/
      fanout.yaml
      review-pr/
        SKILL.md
    db-tools/
      fanout.yaml
      mcp.json
      query-sql/
        SKILL.md
```

```yaml
name: acme-plugins
displayName: Acme Engineering Plugins   # optional; defaults to name (used by Codex)
description: Internal skills, agents, and MCP tools
author:
  name: Platform Team
  email: platform@acme.com
  url: https://acme.com                 # optional
homepage: https://acme.com/plugins      # optional
repository: https://github.com/acme/ai-plugins
license: MIT
platforms: [agent-plugin, claude-code, copilot, cursor]
# layout: unified                        # unified (default) or per-platform
# exclude: [dist]                        # default: [dist]
# fanout:                                # optional root manifest overrides
#   all:                                 # shared across marketplace targets
#     metadata:
#       version: 1.0.0
#   claude-code:                         # platform-specific keys win on collision
#     metadata:
#       description: Internal Claude Code plugins
plugins:
  - ./plugins/code-review
  - path: ./plugins/db-tools
    category: database
    fanout:
      agent-plugin:
        policy:
          installation: INSTALLED_BY_DEFAULT
  # Globs are also supported:
  # - ./plugins/*
```

- **Unified layout (default):** `--out` (default `dist/`) is the marketplace
  root, containing non-colliding catalogs at `.claude-plugin/marketplace.json`,
  `.cursor-plugin/marketplace.json`, `.agents/plugins/marketplace.json`, and
  `.github/plugin/marketplace.json`, a unified `README.md`, and built plugins
  under `plugins/<platform>/<plugin>/`. Publish `dist/` to a Git repository so
  every supported client can install from the same `owner/repo` URL:

  ```text
  dist/
    .agents/plugins/marketplace.json     # path:   "./plugins/agent-plugin/<name>"
    .claude-plugin/marketplace.json      # source: "./plugins/claude-code/<name>"
    .cursor-plugin/marketplace.json      # source: "./plugins/cursor/<name>"
    .github/plugin/marketplace.json      # source: "./plugins/copilot/<name>"
    README.md
    plugins/
      agent-plugin/
        code-review/
        db-tools/
      claude-code/
        code-review/
        db-tools/
      copilot/
        code-review/
        db-tools/
      cursor/
        code-review/
        db-tools/
  ```

- **Per-platform layout (`--layout per-platform`):** writes each platform's
  marketplace into `<out>/<platform>/` with `plugins/<plugin>/` and a
  platform-specific `README.md` (useful if you publish separate repos or
  branches per client):

  ```text
  dist/
    agent-plugin/
      .agents/plugins/marketplace.json   # path:   "./plugins/<name>"
      README.md
      plugins/
        code-review/
        db-tools/
    claude-code/
      .claude-plugin/marketplace.json    # source: "./plugins/<name>"
      README.md
      plugins/
        code-review/
        db-tools/
    copilot/
      .github/plugin/marketplace.json    # source: "./plugins/<name>"
      README.md
      plugins/
        code-review/
        db-tools/
    cursor/
      .cursor-plugin/marketplace.json    # source: "./plugins/<name>"
      README.md
      plugins/
        code-review/
        db-tools/
  ```
- **Inheritance & platform intersection:** child plugins inherit omitted
  `author`, `license`, `homepage`, and `repository` from the marketplace. When
  a child plugin sets its own `platforms:`, `fanout` builds it only for the
  intersection with the marketplace's target platforms.
- **Non-marketplace targets (`antigravity`, `gemini-cli`, `pi`):** warn on
  stderr that no `marketplace.json` format exists and still build their plugin
  directories under `plugins/<platform>/<plugin>/` (or `<out>/<platform>/<plugin>/`
  in per-platform mode).
- **Overrides & filtering:** use `fanout:` blocks at the marketplace root or on
  mapping entries in `plugins:` to merge JSON fields into generated marketplace
  manifests (`fanout.all` merges into every marketplace-capable target first,
  and `fanout.<platform>` merges recursively on top with platform keys winning
  on collision; protected keys `name`, `plugins`, and `source` cannot be
  overridden). Because clients differ in manifest schemas (for example, Cursor
  enforces strict fields on plugin entries), `fanout.all` works best for fields
  shared across your target platforms or paired with per-platform overrides. Use
  `--plugin <name>` on `fanout build` to build a subset of plugins.

## Configure your build

`fanout.yaml` is optional. Flags override its values.

```yaml
name: my-skills
version: 1.0.0
description: Skills for working with documents
author:
  name: Your Name
  email: you@example.com
  url: https://example.com
homepage: https://example.com
repository: https://github.com/you/my-skills
license: MIT
keywords: [docs]
icon: ./icon.png                   # optional square PNG (512-2048 px, <= 2 MB)
platforms: [agent-plugin, antigravity, claude-code, copilot, cursor, gemini-cli, pi]   # default: [claude-code]
skills: [explain-code]         # default: all discovered skills
agents: [code-reviewer]        # default: all discovered agents
exclude: [dist, examples]      # default: [dist]
files: [servers/docs, bin/my-mcp]  # optional paths copied into every plugin root
```

`files` entries are slash-separated paths relative to the collection root and
are copied to the same relative path in every built plugin (preserving file
modes such as `0755`, and listed in Pi's `package.json` `"files"`). Entries
cannot overlap skills, excluded or output directories, or a target's generated
scaffold and MCP paths.

Without a config, the plugin name comes from the repository directory and its
version defaults to `0.1.0`. Set a description and author to avoid Claude's
missing-metadata warnings. Claude's directory also requires a license.
`license` describes your packaged skills, not fanout itself.

### Common commands

```sh
fanout platforms                               # list builtin targets
fanout add skill review-pr ./my-skills         # scaffold <repo>/<name>/SKILL.md
fanout add agent code-reviewer ./my-skills --description "Review pull requests."
fanout build ./my-skills -p pi                  # Pi only
fanout build ./my-skills -p all -o packages      # choose output directory
fanout build ./my-skills -p all --force          # replace existing output
fanout build ./my-skills -p all --zip            # also write <out>/<platform>.zip
fanout build ./my-skills -p all --watch          # rebuild automatically on edits
fanout build ./my-skills --skill explain-code   # include one skill
fanout build ./my-marketplace --layout per-platform
fanout build ./my-marketplace --plugin code-review
fanout build ./my-skills --name team-skills --plugin-version 1.2.0
fanout build ./my-skills --config ./other.yaml
```

Use `fanout build --help` for all options. For another agent client, see
[custom platform templates](docs/custom-platforms.md).

## Examples

Working, ready-to-build configurations for every `fanout` mode live in
[examples/](examples/):

- [`examples/basic-plugin`](examples/basic-plugin/) — minimal skills-only plugin with `references/` files
- [`examples/full-plugin`](examples/full-plugin/) — skills, subagents with `fanout:` overrides, remote & local stdio `mcp.json`, bundled `files:`, and custom `icon`
- [`examples/mcp-only`](examples/mcp-only/) — MCP-only plugin with no skills or subagents
- [`examples/marketplace-unified`](examples/marketplace-unified/) — unified multi-plugin marketplace with metadata inheritance, `category`, and `fanout:` overrides
- [`examples/marketplace-per-platform`](examples/marketplace-per-platform/) — per-platform marketplace with `./plugins/*` glob discovery and child `platforms:` intersection
- [`examples/custom-platform`](examples/custom-platform/) — custom `--platform-dir` template for both single-plugin and marketplace builds

See [examples/README.md](examples/README.md) for commands to validate and build
each example.

## Files and safety

- Hidden directories, `node_modules`, and excluded directories are skipped when
  discovering skills. Skills cannot be nested inside another skill.
- Symlinks are followed and copied as real files, making output self-contained.
  Broken links inside a skill or bundled directory fail the build. Only build
  trusted repositories: symlinks can include files from outside the collection.
  Because symlinks are flattened into real files, avoid bundling a symlinked
  `node_modules` directory (e.g. `node_modules/.bin` or pnpm layouts); bundle a
  built single-file server or binary instead.
- Non-empty output directories require `--force`. Do not store source skills or
  files you want to keep in generated output.
- Rendering and copying complete before replacing each platform's previous
  output. A multi-platform build is not an all-or-nothing transaction.

## Development & Roadmap

- **Architecture & Package Boundaries:** See [ARCHITECTURE.md](ARCHITECTURE.md) and [`curb.yaml`](curb.yaml).
- **Contributor & Agent Workflow:** See [AGENTS.md](AGENTS.md) and [CONTRIBUTING.md](CONTRIBUTING.md).
- **Changelog:** See [CHANGELOG.md](CHANGELOG.md).
- **Roadmap & Issue Tracking:** Planned work is tracked in [GitHub Milestones](https://github.com/taylortyler-1/fanout/milestones), [GitHub Issues](https://github.com/taylortyler-1/fanout/issues), and the [Fanout Roadmap](https://github.com/users/taylortyler-1/projects/3) project board.

### Local Verification

Run the standardized `Makefile` targets (`make help` lists all targets):

```sh
# Fast local loop (curb boundary check, go vet, golangci-lint, fmt, go test -race)
make check-fast

# Full CI-equivalent suite (adds govulncheck)
make check
```

## License

[MIT](LICENSE). Packaging skills with fanout does not change their licenses.
