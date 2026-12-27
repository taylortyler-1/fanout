# Custom platform templates

A platform is a directory with a `platform.yaml` descriptor and a `files/` tree:

```text
my-platform/
  platform.yaml
  files/
    manifest.json.tmpl
    LICENSE
```

For example, `platform.yaml` might contain:

```yaml
name: my-platform
description: Package skills for another agent client
skillsDir: skills
```

The name must be kebab-case (`all` is reserved). `skillsDir` is a relative path
inside the generated plugin and defaults to `skills`. Set `agentsDir` to a plugin-relative directory (not overlapping `skillsDir`) if
the platform packages subagents (`agents/*.md`), optionally `agentsExt` for the
output filename extension (default `.md`, e.g. `.agent.md` for `copilot`), and
optionally `agentsIgnoredFields` to reject known no-op fields in
`fanout.<platform>` overrides. Set `iconPath` to a
plugin-relative destination path (not overlapping `skillsDir` or `agentsDir`)
if the platform accepts a collection `icon` from `fanout.yaml`. To package a
collection's root `mcp.json`, set `mcpFormat` to one of:

- `agent-plugin` for portable Agent Plugins 1.0.0 `mcp.json`
- `antigravity` for Antigravity `mcp_config.json`
- `claude-code` for Claude Code `.mcp.json`
- `cursor` for Cursor `.mcp.json`
- `gemini-cli` for inline `mcpServers` in `gemini-extension.json` (exposed via `.MCPServers`)
- `pi` for `mcp.json` plus `mcp.ts`

A custom Pi template must declare `./mcp.ts` in `pi.extensions` and include both
files in the npm `files` list when `.HasMCP` is true, and should append `.Files`
to `"files"` so `npm publish` includes bundled files. Leave `mcpFormat` unset
for skills-only output (when a collection includes `mcp.json` servers, fanout
skips them with a warning on stderr). Don't put scaffold files or templates at
generated MCP asset paths.

Build with:

```sh
fanout build ./my-skills --platform-dir ./my-platform
```

Files ending in `.tmpl` are rendered using Go's `text/template`, with the suffix
removed. Other files are copied as-is. Rendered `.json` files must be valid JSON.
The output is written to `<out>/<platform-name>`.

Templates receive:

| Value | Contents |
| --- | --- |
| `.Plugin` | Plugin metadata from `fanout.yaml` and flags |
| `.Skills` | Selected skills, including `.Name`, `.Description`, `.License`, `.Metadata` |
| `.Platform` | The platform descriptor |
| `.SkillsDir` | The destination directory for skills |
| `.Agents` | Selected subagents for platforms with `agentsDir` |
| `.HasAgents` | Whether the build adds subagents for this platform |
| `.IconPath` | Destination path for a configured collection `icon` (empty when unset or unsupported) |
| `.Files` | Bundled file and directory paths from `fanout.yaml` `files` |
| `.HasMCP` | Whether the build adds MCP assets for this platform |
| `.MCPServers` | Inline JSON `mcpServers` map for platforms using inline MCP config (e.g. `gemini-cli`) |
| `.InMarketplace` | Whether the plugin is being built as part of a multi-plugin marketplace |

The `json` function serializes a value safely for JSON. `join` joins strings.
For example:

```gotemplate
{
  "name": {{ json .Plugin.Name }},
  "version": {{ json .Plugin.Version }}
}
```

Selected skill directories are copied into `<skillsDir>/<skill-name>` after the
scaffold is rendered (and any configured `icon` is copied to `iconPath`),
followed by any `files` entries from `fanout.yaml` and then generated MCP
assets. Custom templates are trusted input, not a sandbox.

For complete examples, see the
[builtin platforms](../internal/platform/platforms). To replace Claude Code's
default icon without a custom platform template, set `icon` in `fanout.yaml`.

## Marketplace templates

To let a custom platform generate a marketplace catalog during multi-plugin
marketplace builds, add a `marketplace/` tree alongside `files/` and set
`marketplaceManifest` in `platform.yaml`:

```yaml
name: my-platform
skillsDir: skills
marketplaceManifest: .my-platform/marketplace.json
# standaloneMarketplace: true   # optional: also emit a 1-plugin manifest in single-plugin builds
```

`marketplaceManifest` must be a relative `.json` path matching a file or
`.tmpl` template under `marketplace/`. Marketplace templates receive:

| Value | Contents |
| --- | --- |
| `.Marketplace` | Marketplace metadata (`Name`, `DisplayName`, `Description`, `Author`, `Homepage`, `Repository`, `License`) |
| `.Platform` | The platform descriptor |
| `.Plugins` | Slice of entries with `.Metadata`, `.Category`, and `.SourcePath` (`./plugins/<platform>/<name>` in unified mode, `./plugins/<name>` in per-platform mode, or `./` when `standaloneMarketplace` is true) |

Any `fanout.all` and `fanout.<platform>` overrides from the marketplace
`fanout.yaml` are recursively merged into the rendered `marketplaceManifest`
JSON (`fanout.all` first, with `fanout.<platform>` winning on collision, at
the root and into matching entries of the `"plugins"` array by `"name"`),
while protecting `name`, `plugins`, and `source`.
