# Working on AskDodo CLI

The module supports Go 1.22 or later and selects the Go 1.26.7 build toolchain. The package layout follows the entry-point and internal
package separation used by the [official OpenAI CLI](https://github.com/openai/openai-cli).
AskDodo implements its own read-only command set and catalog rules.

| Location | Responsibility |
| --- | --- |
| `cmd/askdodo` | Process entry point and build version. |
| `internal/app` | Process orchestration, exit codes, and JSON output. |
| `internal/commands` | Command definitions and argument validation. |
| `internal/catalog` | HTTPS reads, snapshots, model discovery, exact pricing, and privacy conditions. |
| `internal/output` | Human-readable rendering of the same structured results. |

Keep network access separate from calculations and presentation. Preserve missing
values as unknown. Use exact decimal calculations for money and decimal strings
in JSON. Changes must preserve the documented commands, provenance, partial
results, and exit codes. Keep external terminal text free of control characters.

## Local checks

```sh
mkdir -p dist
GOTOOLCHAIN=go1.26.7 go build -trimpath -o ./dist/askdodo ./cmd/askdodo
GOTOOLCHAIN=go1.26.7 go vet ./...
./dist/askdodo --help
```

Keep generated binaries, snapshots, and command output out of source packages.
Use an explicit timestamped catalog snapshot to compare estimates across changes.
Manual command checks should cover video and text estimates, privacy exclusions,
partial results, invalid input, unavailable catalogs, and the rendered tables.

## Local archives

The [GoReleaser v2 configuration](.goreleaser.yml) builds macOS, Linux, and
Windows executables for amd64 and arm64. Archives include the README and retained
third-party licenses. SHA-256 checksums accompany the archives. The configuration
disables release publication and adds no CI, signing, or package-manager upload.
It uses the same basic build, archive, and checksum organization as the
[OpenAI CLI release configuration](https://github.com/openai/openai-cli/blob/main/.goreleaser.yml).

With GoReleaser v2 installed, validate and package locally.

```sh
goreleaser check
GOTOOLCHAIN=go1.26.7 goreleaser release --snapshot --skip=publish
```

Generated archives are written to `dist/`. Use a clean local checkout when packaging.
A successful cross-build does not verify execution on another operating system.
Keep the license notices in every redistributed archive. The notices do not
assign an open-source license to the entire AskDodo CLI project.
