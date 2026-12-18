# Fanout Examples

Working example configurations covering every `fanout` mode and feature. Run any
example from the repository root with `fanout validate` or `fanout build`.

| Example | Configuration demonstrated | Try it |
| --- | --- | --- |
| [`basic-plugin/`](basic-plugin/) | Minimal skills-only plugin with supporting `references/` files | `fanout build examples/basic-plugin -o /tmp/out-basic` |
| [`full-plugin/`](full-plugin/) | Skills, subagents (`agents/*.md` with `fanout:` overrides), remote & local stdio `mcp.json`, bundled `files:`, and custom 512×512 `icon` | `fanout build examples/full-plugin -o /tmp/out-full` |
| [`mcp-only/`](mcp-only/) | MCP-only plugin with no skills or subagents | `fanout build examples/mcp-only -o /tmp/out-mcp` |
| [`marketplace-unified/`](marketplace-unified/) | Multi-plugin marketplace in unified layout (`layout: unified`) with metadata inheritance, `category`, and root/plugin `fanout:` overrides | `fanout build examples/marketplace-unified -o /tmp/out-unified` |
| [`marketplace-per-platform/`](marketplace-per-platform/) | Multi-plugin marketplace in per-platform layout (`layout: per-platform`) using `./plugins/*` glob discovery and child `platforms:` intersection | `fanout build examples/marketplace-per-platform -o /tmp/out-per-platform` |
| [`custom-platform/`](custom-platform/) | Custom `--platform-dir` template supporting both single-plugin (`files/`) and marketplace (`marketplace/`) builds | `fanout build examples/marketplace-unified --platform-dir examples/custom-platform -o /tmp/out-custom` |

## Validate all examples

```sh
for ex in basic-plugin full-plugin mcp-only marketplace-unified marketplace-per-platform; do
  fanout validate "examples/$ex"
done
fanout validate examples/marketplace-unified --platform-dir examples/custom-platform
```
