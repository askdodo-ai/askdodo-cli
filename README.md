# AskDodo CLI

Find an exact model route, estimate a workload, and review its budget and declared privacy conditions. AskDodo CLI 1.0 also supports explicitly authorized chat, images, speech, video jobs, resumable batches, and current-key usage receipts.

Start with a free catalog comparison. Can ten 5-second, 720p Seedance 2.5 videos with sound fit a $10 budget?

```sh
askdodo compare video seedance-2-5-u seedance-2-5-flash-u \
  --seconds 5 --resolution 720p --aspect-ratio 16:9 --audio on \
  --clips 10 --budget-usd 10
```

The result includes the exact conditions, per-model costs, budget outcome, public source, and observation time. It submits nothing and reads no API key. Prices are live API catalog estimates, not Studio prices, locked quotes, or final bills.

**Payment is explicit.** Paid workflows require `--execute`, a budget, actual input, and either `PAY` on a real terminal or explicit `--accept-price-change` for noninteractive execution. `--json`, a manifest, and saved defaults never authorize payment. A budget check does not impose a server-enforced final-charge limit. Unknown outcomes are recovered through existing IDs, not automatically resubmitted.

## Install 1.0.0

Choose a [v1.0.0 release](https://github.com/askdodo-ai/askdodo-cli/releases/tag/v1.0.0) installation method.

### Native executable

Download the matching archive and `checksums.txt`. Filenames identify `darwin` for macOS, `linux`, or `windows`, followed by `amd64` for x86-64 or `arm64` for ARM64 and Apple silicon. macOS/Linux use `.tar.gz`; Windows uses `.zip`.

Before extracting, compute SHA-256 with `shasum -a 256 FILE` on macOS, `sha256sum FILE` on Linux, or `Get-FileHash FILE -Algorithm SHA256` in PowerShell. Replace `FILE` with the selected archive and compare its full hash with its entry in `checksums.txt`. Extract only after a match, then put `askdodo` (`askdodo.exe` on Windows) on your `PATH`.

The native executable needs no Go or Python runtime. Keep included third-party notices with redistributed copies.

### GitHub npm package

With Node 18 or later:

```sh
npm install -g https://github.com/askdodo-ai/askdodo-cli/releases/download/v1.0.0/askdodo-cli-1.0.0.tgz
```

This GitHub-hosted package wraps the same native executables. It has no npm dependencies, install scripts, or runtime executable downloads. Verify the tarball against the release checksum table when installing a downloaded local copy.

### Homebrew

```sh
brew tap askdodo-ai/cli https://github.com/askdodo-ai/askdodo-cli
brew install askdodo-ai/cli/askdodo
```

The tap installs the matching macOS/Linux archive and shell completions. [Distribution details](docs/distribution.md) cover verification and supported platforms.

Verify any installation:

```sh
askdodo --version
```

Expected output is `askdodo 1.0.0`.

## Preview chat, images, and speech

These examples read public catalogs without credentials, upload no private input, and send no paid request. Chat and speech read the supplied text locally to estimate it. A single-image preview needs no prompt.

```sh
printf '%s' 'Hello from AskDodo.' | askdodo chat deepseek-v4-1-flash-u-p \
  --prompt-stdin --max-tokens 64 --require-zdr --json

askdodo image generate chroma-u-p --resolution 1K --json

printf '%s' 'An original narration example.' | askdodo audio speech chatterbox-hd \
  --text-stdin --voice Aurora --format wav --json
```

Chat estimates local user-input tokens, not invisible gateway or model overhead. Actual usage and charges can be higher. Speech counts exact Unicode code points and applies each model's billing rule separately. Privacy flags inspect catalog declarations; they do not verify provider operation or establish end-to-end encryption.

Find and compare image or TTS routes with the [media catalog guide](docs/media.md). The [full command reference](docs/cli-reference.md) explains exact tiers, authorized quotes, generation, downloads, credentials, and receipt reconciliation.

## Preview a batch

From a repository checkout:

```sh
askdodo batch estimate examples/batch-preview.jsonl --budget-usd 0.03 --json
```

The [included preview manifest](examples/batch-preview.jsonl) estimates text and one image without private input files. It never executes by default. Batch execution additionally requires per-item allocations, a total budget, explicit consent, and private checkpoints. Concurrency and budget allocation are client checks, not a hard final-charge guarantee.

See [batch manifests and recovery](docs/batch.md) for `run`, `status`, `resume`, bounded refresh, unknown outcomes, and private output files. Do not delete recovery state to restart uncertain work.

## Safe defaults and offline diagnostics

```sh
askdodo config init
askdodo config set text_model deepseek-v4-1-flash-u-p
askdodo config set max_tokens 64
askdodo config list --json
askdodo doctor --json
```

Preferences accept only a small non-sensitive whitelist. Explicit arguments override safe environment values, then file preferences, then built-in defaults. Credentials, execution, budgets, price-change acceptance, network destinations, and private input/output paths cannot be preferences.

`doctor` stays offline and never inspects key contents. It reports local setup, not successful account access. [Automation and configuration](docs/automation.md) document settings, shell completion, stable JSON, and exit codes.

## Read an actual receipt

```sh
askdodo usage show REQUEST_UUID --estimate-usd 0.01 --budget-usd 0.02 --json
```

Replace `REQUEST_UUID` with a confirmed gateway request UUID. Usage reads are explicit, require the selected key, and never query the balance or replay inference. A request ID is a lookup pointer, not proof of a charge. Final amounts require settled, complete ledger evidence; missing amounts remain unknown.

## Build from source

Go 1.25 or later is required; the checkout selects Go 1.26.7.

```sh
mkdir -p dist
GOTOOLCHAIN=go1.26.7 go build -trimpath -o ./dist/askdodo ./cmd/askdodo
./dist/askdodo --help
```

Builds may download the selected toolchain and declared dependencies. [CONTRIBUTING.md](CONTRIBUTING.md) describes package responsibilities and local checks. [Third-party notices](THIRD_PARTY_NOTICES.md) retain licenses and source attribution for reused material.
