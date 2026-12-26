# Contributing to fanout

## Development

Use the Go version in `go.mod`, golangci-lint v2.15 (matching CI), and
GoReleaser v2.

```sh
make build        # go build -o ./bin/fanout ./cmd/fanout
make check-fast   # curb, go vet, golangci-lint, fmt --diff, go test -race -cover
make check        # full CI-equivalent suite (adds govulncheck)
```

Run `make help` to list all targets (including `make completions`, `make curb`,
and `make clean`). Tests cover skill and subagent discovery, validation,
copying, MCP packaging, manifests, marketplaces, `fanout add`, `--zip`,
`--watch`, output safety, and the bundled Claude icon's format and dimensions.
No Python tooling is required. CI runs tests, `curb`, `govulncheck`, lint/fmt,
and a GoReleaser snapshot build on Linux (`ubuntu-latest`).

Builtin platform scaffolds live in `internal/platform/platforms/` and are embedded
in the binary. See [custom platforms](docs/custom-platforms.md) for the template
format.

## Client smoke tests

Build a small trusted collection (or use `examples/full-plugin`) across all 7
builtin targets:

```sh
./bin/fanout build /path/to/test-skills -p all -o ./dist
```

Check discovery and loading in each client:

- **Codex (`agent-plugin`):** point a Codex marketplace entry at
  `./dist/agent-plugin`.
- **Antigravity (`antigravity`):**
  ```sh
  agy plugin install ./dist/antigravity
  ```
- **Claude Code (`claude-code`):**
  ```sh
  claude plugin validate --strict ./dist/claude-code
  claude --plugin-dir "$(pwd)/dist/claude-code"
  ```
- **VS Code / GitHub Copilot (`copilot`):** point VS Code's
  `chat.plugins.paths` setting at `./dist/copilot` (or run **Chat: Install
  Plugin from Source**). For GitHub Copilot CLI, publish `./dist/copilot` to a
  Git repository and run `copilot plugin install <owner>/<repo>`.
- **Cursor (`cursor`):**
  ```sh
  cp -R ./dist/cursor ~/.cursor/plugins/local/<plugin-name>
  ```
- **Gemini CLI (`gemini-cli`):**
  ```sh
  gemini extensions link ./dist/gemini-cli
  ```
- **Pi (`pi`):**
  ```sh
  pi -e "$(pwd)/dist/pi"
  ```

For marketplace smoke tests, build `examples/marketplace-unified` (or your own
marketplace repo) and confirm the generated catalogs under
`.agents/plugins/marketplace.json`, `.claude-plugin/marketplace.json`,
`.cursor-plugin/marketplace.json`, and `.github/plugin/marketplace.json`:

```sh
./bin/fanout build examples/marketplace-unified -o ./dist-marketplace
```

Confirm skills (and any subagents or MCP servers) are discoverable in each
client. For installation testing, use temporary client configuration
directories rather than your personal settings. Claude Code 2.1.310 and Pi
(1.4.0 for skills; 1.8.0 for native MCP extension registration) have been
checked previously; full v1.0.0 multi-client smoke tests are tracked in
[issue #3](https://github.com/taylortyler-1/fanout/issues/3). The default icon
passes Claude's listing checks; publishing to its directory involves additional
review.

## Releases

```sh
make completions
goreleaser check
goreleaser release --snapshot --clean
```

Snapshot archives are written to `dist/` without publishing. GoReleaser runs
`scripts/completions.sh` via `before.hooks` and builds with CGO disabled for
Linux, macOS, and Windows on amd64 and arm64. Archives include `README.md`,
`LICENSE*`, and generated `completions/*` files, plus SHA-256 checksums.
Windows binaries are cross-compiled but have not yet been runtime-tested in
Windows CI. macOS binaries are not currently signed or notarized.

Before tagging, ensure the source is committed and pushed, CI passes, and
snapshot archives have been smoke-tested on the target systems. Check
installation and skill discovery in the supported agent clients.

```sh
git tag vX.Y.Z
git push origin vX.Y.Z
```

Use the next appropriate semantic version (for example, `v1.0.0`).
`.github/workflows/release.yml` reruns CI before GoReleaser publishes the
GitHub release and its assets, then commits the updated cask to
[taylortyler-1/homebrew-tap](https://github.com/taylortyler-1/homebrew-tap).
That push needs a `HOMEBREW_TAP_TOKEN` repository secret: a fine-grained token
with Contents read/write access to the tap repository only. Snapshot builds
write the cask to `dist/homebrew/Casks/fanout.rb` without publishing it.
Creating the GitHub repository alone does not publish binaries; the release
workflow runs when a version tag is pushed.
