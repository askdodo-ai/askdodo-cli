# Working on AskDodo CLI

The module supports Go 1.25 or later and selects the Go 1.26.7 build toolchain. The package layout follows the entry-point and internal
package separation used by the [official OpenAI CLI](https://github.com/openai/openai-cli).
AskDodo implements its own catalog, quoting, and explicitly authorized video-job workflow.

| Location | Responsibility |
| --- | --- |
| `cmd/askdodo` | Process entry point and build version. |
| `internal/app` | Process orchestration, exit codes, and JSON output. |
| `internal/commands` | Command definitions and argument validation. |
| `internal/catalog` | HTTPS reads, snapshots, model discovery, exact pricing, and privacy conditions. |
| `internal/output` | Human-readable rendering of the same structured results. |
| `internal/config` | Separate credential loading and validated non-sensitive preference storage. |
| `internal/video` | Authorized video quote, submission, retrieval, and media-download boundaries. |
| `internal/jobs` | Minimal private, atomic local recovery records. |
| `internal/chat` | Text-route estimates and one non-streaming authorized completion. |
| `internal/image` | Exact-row image estimates, explicit submission, and recovery. |
| `internal/speech` | Code-point TTS estimates and verified private audio-file delivery. |
| `internal/requestid` | One strict, shared parser for safe gateway response UUIDs. |
| `internal/billing` | Explicit current-key usage reads and exact ledger reconciliation. |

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

## Authorized video quotes

Release `v1.0.0` includes `video quote`. Keep the four anonymous catalog commands
(`models`, `privacy`, `price`, and `compare`) independent of credential loading.

The quote boundary is a free authorized `POST /api/v1/video/quote`, with only
`model`, `resolution`, `duration`, and `input` in its request. It must not call a
generation endpoint, follow redirects, retry automatically, or expose API keys
and upstream response text in diagnostics. Keep API quotes distinct from catalog
estimates, including any conditions that cannot be compared. Catalog-default amounts are
references, not verified like-for-like prices. Budget rejection preserves a valid
quote and exits 4. No quote locks a future price or authorizes generation.

Manual checks can cover help, invalid options, credential-source conflicts,
missing or insecure key files, and blocked-network behavior without real keys.
Use explicit nonexistent paths or disposable dummy files and prevent outbound
network access when a dummy key passes validation. Do not read a developer's
normal key file as part of a credential-free check. Successful service quotes
require a separately authorized live check with an API key.

## Video jobs

Release `v1.0.0` includes generation and recovery. Generation must remain a quote
preview unless
`--execute`, a budget, a prompt source, and the payment confirmation are present.
Noninteractive execution also requires `--accept-price-change` and cannot promise
a hard final-charge ceiling. A quote over budget must stop before prompt access.
The minimum generation contract submits one text-to-video output without
references, audio overrides, or aspect-ratio overrides.

Persist a private local identity before the paid request. If persistence fails,
do not submit. Record a returned service model and queue UUID rather than assuming
they match the requested model or Idempotency-Key. Preserve uncertainty after
network or local-save failures. Status, download, and recovery must never create
a new job or retry submission automatically. Keep submission-attempt evidence
and quote timestamps distinct. An unresolved response must preserve a nullable
`submitted` value and recovery identity, rather than suggesting a safe retry.

The jobs store uses `os.Root` to anchor file access, exact UUID filenames, and
atomic publication. It stores only IDs, model, state, and timestamps. Unix records
require owner-only `600` permissions in a `700` directory. Directory and record
symlinks are rejected. Do not persist prompts, credentials, signed URLs, quotes,
or upstream bodies. Windows access follows ACLs. Record operations are serialized
within one Store instance; they are not a cross-process transaction protocol.

Credential-free manual checks can use `jobs list`, invalid job IDs, disposable
private record directories, and blocked networking. Verify that anonymous catalog
commands and local listing do not load credentials. Paid execution requires its
own explicit authorization and must not be used as a routine build check.

## Chat, image, and speech commands

Release `v1.0.0` includes chat, image, and speech previews using current public
catalogs. Private text is
read locally when needed for estimation. No credentials or text are uploaded in
preview mode. Image estimates must not read prompts. Keep the three execution
paths behind the shared budget, real-terminal PAY, or explicit noninteractive
price-change acceptance gate. No estimate establishes a hard charge ceiling.

Chat's byte-based allowance estimates local user input, not exact tokenization
or an upper bound. The client cannot see model or gateway input overhead, so
reported usage and actual charges may be substantially higher. An explicit larger
input-token reserve still is not a hard cap. Preserve finish reasons and usage
uncertainty. Images require a unique reference-free single-image
configuration. Save recovery identity before submission and resume existing image
tasks with `image status` or `image download`; never replace an uncertain job.
Speech is synchronous TTS only. Preserve the exact UTF-8 input and Unicode code
points, apply each row's billing step/minimum/rounding, then ceil the microUSD
charge. Do not introduce a universal 1K-character rounding rule or automatic
chunking. Verify the output location before payment and save supported audio
atomically without overwriting existing files. Media structural checks do not
replace listening or verify expected duration.

Use the README's credential-free preview examples for manual checks. Invalid
voice/format, mixed input sources, budget rejection, existing output files, and
malformed IDs must produce safe diagnostics without input or key echoes. Paid
network execution is separate from these checks and needs explicit authorization.

## Usage and receipt reads

Release `v1.0.0` includes explicit `usage list`, `usage show`, and `usage summary`. Keep their authenticated read path separate
from previews and inference. A request result may suggest a `usage show` command
but must not run it or claim billing has been checked automatically.

Gateway references come only from an unambiguous valid UUID in `x-request-id`.
Use `internal/requestid` for chat and speech so duplicates, merged values,
whitespace, and header injection cannot cause the parsers to drift. Preserve a
safe reference through decoding failures without recording raw responses or
private input. Keep a provider's JSON `id` separate from the gateway UUID.

Freeze UTC bounds once, preserve exact selectors across cursor pages, and fetch
one list page per command. Billing state is independent from request state.
Reconcile charged and refunded ledger entries with exact integer microUSD and
show held values separately. Missing values remain unknown. Empty or incomplete
ledgers must not establish a free request or a complete receipt. Budget and
estimate comparisons are retrospective references, never spending limits.

Credential-free checks can cover argument validation, pure header parsing, and
local response inspection without a network transport. Read real usage only with
separate authorization. Do not expose key IDs, response bodies, prompts, generated
content, cursors in human diagnostics, or account data unrelated to the query.

## Defaults, diagnostics, and shells

Safe preferences use a fixed allowlist. Read only their specifically named
variables, never scan the environment or load credential contents to discover
settings. Preserve explicit arguments over safe environment overrides, file
values, and built-ins. No stored setting may imply execution, a budget,
noninteractive consent, a network target, or a private-data path. A missing home
or optional preference file must not break anonymous commands or help.

Damaged preferences block ordinary actions but leave maintenance commands and
help available. `doctor` is read-only and offline. It reports unperformed
credential/network checks rather than guessing account readiness. Shell scripts
come from command-tree metadata and static built-ins. They never invoke the CLI
or send user input to a server for suggestions.

Use isolated preferences for local acceptance:

```sh
configuration_dir="$(mktemp -d)"
ASKDODO_CONFIG_DIR="$configuration_dir" ./dist/askdodo config init --json
ASKDODO_CONFIG_DIR="$configuration_dir" ./dist/askdodo doctor --json
ASKDODO_CONFIG_DIR="$configuration_dir" ./dist/askdodo completion bash > "$configuration_dir/askdodo.bash"
bash -n "$configuration_dir/askdodo.bash"
```

Check generated zsh and fish scripts with their installed shell syntax checkers
as available. The source [automation contract](docs/automation.md) documents
stable JSON and exits; [batch documentation](docs/batch.md) owns manifest and
checkpoint semantics. Preserve null/unknown values and partial evidence. Never
change a failure into a successful empty or zero-valued result to simplify a
consumer.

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

The [distribution guide](docs/distribution.md) describes the GitHub-hosted npm
wrapper and same-repository Homebrew tap. Package from reviewed release-tag
archives, verify checksums and embedded versions, and keep all license notices.
A local packaging rehearsal is separate from publishing.
