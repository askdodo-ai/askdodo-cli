# AskDodo CLI

Check whether an API workload fits your budget and which text routes meet your stated privacy requirements. Version 0.4.0 supports anonymous catalog estimates, chat, images, speech, and explicitly authorized video generation with recovery. Generation defaults to a free preview and submits nothing unless you explicitly execute it.

The `models`, `privacy`, `price`, and `compare` commands need no API key and do not read credentials. `video quote` requires an API key and returns a current API quote without locking a future price.

The published release is **v0.4.0**. Chat, image, and speech commands default to public-catalog previews without credentials or private-input uploads. Video generation defaults to a free authorized quote. Paid execution always requires explicit authorization.

Source development **v0.5.0-dev** adds explicit usage and receipt reads. Those commands are not included in the v0.4.0 downloads and are never run automatically after inference.

For example, can $10 cover ten 5-second, 720p Seedance 2.5 videos with sound and no reference media?

```sh
askdodo compare video seedance-2-5-u seedance-2-5-flash-u \
  --seconds 5 --resolution 720p --aspect-ratio 16:9 --audio on \
  --clips 10 --budget-usd 10
```

A catalog snapshot observed on **December 30, 2026 at 11:34:27 UTC** gives $14.10 for the standard route and $9.30 for Flash. Only Flash fits that budget. These are alternative workloads, not a combined purchase. Run the command for current catalog estimates and check the [official video price table](https://askdodo.com/askdodo-api/pricing/video/). This historical example does not compare quality, speed, or success rates.

## Install v0.4.0

Download the archive for your computer and `checksums.txt` from the
[v0.4.0 release](https://github.com/askdodo-ai/askdodo-cli/releases/tag/v0.4.0).
Use the platform and architecture in the archive filename to choose a build.

| Computer | Filename contains | Archive format |
| --- | --- | --- |
| macOS, Apple silicon | `darwin_arm64` | `.tar.gz` |
| macOS, Intel | `darwin_amd64` | `.tar.gz` |
| Linux, ARM64 | `linux_arm64` | `.tar.gz` |
| Linux, x86-64 | `linux_amd64` | `.tar.gz` |
| Windows, ARM64 | `windows_arm64` | `.zip` |
| Windows, x86-64 | `windows_amd64` | `.zip` |

Before extracting, compute the archive's SHA-256 hash with `shasum -a 256 FILE`
on macOS, `sha256sum FILE` on Linux, or `Get-FileHash FILE -Algorithm SHA256`
in PowerShell. Replace `FILE` with the downloaded archive's filename. Compare
the full hash with that file's entry in `checksums.txt` and continue only if they
match.

Extract the archive and put `askdodo` (`askdodo.exe` on Windows) in a directory
on your `PATH`. Keep the included third-party notices with redistributed copies.
Verify the installed version.

```sh
askdodo --version
```

The output should be `askdodo 0.4.0`. The executable needs no Python or Go runtime.

## Install from a local checkout

Requires Go 1.25 or later, with the Go 1.26.7 toolchain recommended for builds. Run from the root of this checkout.

```sh
mkdir -p dist
GOTOOLCHAIN=go1.26.7 go build -trimpath -o ./dist/askdodo ./cmd/askdodo
./dist/askdodo --help
```

Put the executable in a directory on your `PATH` to use `askdodo` directly. You can also install this local checkout into Go's configured binary directory.

```sh
GOTOOLCHAIN=go1.26.7 go install ./cmd/askdodo
```

The built executable needs no Python or Go runtime. Building downloads the selected Go toolchain and dependencies declared in `go.mod` when they are not already cached. These commands build the local checkout.

## Find an exact model route

```sh
askdodo models --type video --search seedance
askdodo models --type text --search deepseek
askdodo models show seedance-2-5-u
askdodo models show deepseek-v4-1-flash-tee-p
```

Discovery covers text and video APIs. `models show` detects the type automatically. `--type text` or `--type video` can narrow it. A video ID can have multiple configurations. Inspect its capability, input kind, resolution, supported durations, audio, and reference requirements before estimating it.

## Estimate one workload or compare alternatives

```sh
askdodo price video seedance-2-5-flash-u --seconds 10
askdodo compare video seedance-2-5-u seedance-2-5-flash-u \
  --seconds 5 --seconds 10 --clips 10 --budget-usd 10

askdodo price text deepseek-v4-1-flash-u-p \
  --input-tokens 1000 --output-tokens 500 --requests 20
askdodo compare text deepseek-v4-1-flash deepseek-v4-1-flash-u-p \
  deepseek-v4-1-flash-tee-p --input-tokens 1000 --output-tokens 500 \
  --requests 20 --require-zdr --require-tee
```

Video defaults are 5 seconds, 720p, 16:9, sound on, and one clip. This version always estimates text-to-video (`t2v`) with text input, no references, and no extras. Each repeated `--seconds` value is an independent workload. Budget checks apply within each duration group. Every group needs a qualifying candidate for exit code 0. Groups and alternative models are not added together.

Video estimates use an exact catalog duration and configuration. The CLI does not interpolate prices or multiply a shorter tier to invent a longer one. Ambiguous configurations, missing prices, unknown reference requirements, or conditions requiring an authorized quote produce `quote_required` with no invented amount. Explicitly unsupported conditions produce `unsupported`. Nondefault settings may need an authorized quote even when the model supports them. The CLI reports that requirement without requesting the quote.

Text estimates require explicit input and output token counts **per request**. `--requests` defaults to one. Input and output prices are calculated separately using exact decimal arithmetic. Missing context-window or output-capacity declarations prevent a complete estimate, even when prices are present. Estimates assume uncached tokens and exclude external tool charges. Models can differ in version and content policy. A lower estimate alone does not make them interchangeable.

All amounts are API catalog estimates in USD, not Studio prices, locked quotes, final bills, or spending limits. Retries and additional generations increase the workload. Output identifies the source, observation time, conditions, and any available catalog or price revision.

## Check declared privacy conditions

```sh
askdodo privacy deepseek-v4-1-flash-u-p --require-zdr --json
askdodo privacy deepseek-v4-1-flash-tee-p --require-zdr --require-tee
```

Privacy checks inspect the **exact text API route's catalog declarations**. Zero data retention (ZDR) and trusted execution environment (TEE) are separate fields. Missing fields remain unknown. Route suffixes are not evidence. A route must explicitly satisfy each requested condition to qualify. Comparisons retain excluded routes and their reasons.

These declarations do not verify an inference provider's operation or prove end-to-end encryption. Inference input/output, uploaded files, external tools, and account records can have different retention conditions. Consult the [AskDodo privacy explanation](https://askdodo.com/private-ai-api/) for the relevant service and scope.

The `models`, `privacy`, `price`, and `compare` commands perform anonymous HTTPS GET requests to the fixed public [text](https://gateway.askdodo.com/v1/api-models?type=text) and [video](https://gateway.askdodo.com/v1/api-models?type=video) catalog endpoints. These commands do not read API keys, upload prompts or media, request authorized quotes, or submit paid generation jobs. The catalog server still receives normal connection metadata. There is no automatic fallback to cached prices.

## Get an authorized video quote

A quote is free but requires your AskDodo API key. The command
sends an authorized `POST` to
`https://gateway.askdodo.com/api/v1/video/quote`. It does not submit a generation
job, reserve a price, or spend generation credits.

```sh
askdodo video quote seedance-2-5-flash-u \
  --seconds 5 --resolution 720p --budget-usd 1 \
  --api-key-file /path/to/api-key --json
```

The command supports text input only, with `--input text`, 5 seconds, and 720p
as defaults. `--seconds` accepts one integer from 1 to 60. The request contains
only `model`, `resolution`, `duration`, and `input`. Prompt text, audio settings,
aspect ratio, reference-media URLs, clip batches, and generation are not accepted by this CLI command.
A public catalog estimate and an authorized quote answer different questions.
The quote is the API's current response for those four fields and cannot establish
a price for options absent from the quote request. A budget checks that quote
only. It is not a spending authorization or a server-enforced spending limit.

Offline catalog options cannot be combined with `video quote`. The CLI does not
retry the authorized request automatically or follow redirects. A network or
authorization failure produces an error, never a substitute catalog quote.

### Choose a credential source

Credentials are used by video quotes and video-generation previews, paid
submissions, status retrieval, download retrieval, and explicitly invoked usage
reads in source development. Chat, image, and speech previews do not read credentials. `jobs list` and the four anonymous catalog
commands do not read credentials. Set a nonempty `ASKDODO_API_KEY` in your process
environment, or keep a raw API key in a private file. File contents
must be the key itself, not JSON or a shell assignment. Avoid putting a key
literal in command arguments or shell history.

A nonempty environment key takes precedence over the default key file. Giving
both `ASKDODO_API_KEY` and an explicit `--api-key-file` is an error. With no
environment key, the explicit file is used if supplied. Otherwise the CLI reads
the platform's default file.

| Platform | Default API key file |
| --- | --- |
| macOS | `~/Library/Application Support/askdodo/api-key` |
| Linux | `$XDG_CONFIG_HOME/askdodo/api-key`, or `~/.config/askdodo/api-key` when unset |
| Windows | `%AppData%\askdodo\api-key` |

Key files must be regular files no larger than 16 KiB. Symbolic links in the
file or any parent directory are rejected. On Unix, the file must belong to the
current user and have no group or other permissions, such as mode `600`. Windows
file access follows the account's ACLs rather than Unix permission bits.
The CLI does not print the key or include it in JSON output.

Successful quotes exit 0. A quote above `--budget-usd` is retained in output and
exits 4. Invalid arguments or credential configuration exit 2. A quote service response
identifying a missing model or specification exits 3. Network, authorization,
and invalid quote responses exit 5. A successful quote remains
usable when the catalog cannot provide a like-for-like comparison. That
comparison is explicitly marked `not_comparable` rather than treating a catalog
estimate as an authorized quote. JSON uses `kind: "video_quote"`, a `quoted`
result, `submitted: false`, and `price_locked: false`. The separate
`comparison.status` remains `not_comparable` because the quote response does
not identify its route or default settings. It may include
`catalog_default_estimate_usd` and `diagnostic_quote_minus_default_usd` for
review, with the catalog defaults stated separately. Equal amounts do not
prove equal conditions, and `quote_minus_catalog_usd` remains null. A difference
does not authorize generation.

## Generate and resume video jobs

`video generate` defaults to a free authorized quote preview. It does not read a
prompt or submit a job until you add `--execute`. A quote above the budget is
rejected before reading the prompt, even when execution was requested.

```sh
askdodo video generate seedance-2-5-flash-u --seconds 5 --budget-usd 1
```

The next example can spend credits after confirmation. A paid submission requires
an explicit budget and exactly one prompt source of at most 1 MiB.
The interactive path displays a fresh quote and requires typing `PAY` on a real
terminal. Standard input is reserved for the prompt when `--prompt-stdin` is used.
`--json` does not waive payment confirmation. Quotes expire locally after 60
seconds, including time spent reading input and confirming payment.

```sh
askdodo video generate seedance-2-5-flash-u --seconds 5 \
  --budget-usd 1 --prompt-file /path/to/prompt.txt --execute
```

For noninteractive execution, `--accept-price-change` must accompany `--execute`
and `--budget-usd`. This explicitly accepts that the quote check is not a
server-enforced spending cap. A price may change between quotation and submission.
Do not use this path when a strict final-charge ceiling is required. This command
supports one text-to-video output without reference media. It does not accept
prompt literals, reference URLs, audio overrides, or aspect-ratio overrides.

### Find and recover a submission

Before submitting, the CLI persists a random UUIDv4 and the model in a private
local record. If that save fails, it does not submit. The local UUID is sent as an
Idempotency-Key, but the server can return a different queue UUID. Keep the local
job ID printed by the CLI and the actual model and queue ID when available.

```sh
askdodo jobs list --json
askdodo jobs status LOCAL_JOB_ID
askdodo jobs status LOCAL_JOB_ID --wait 60
askdodo jobs download LOCAL_JOB_ID --wait 60 --output ./video.mp4
```

`jobs list` reads local records without credentials or network access. Status and
download operations retrieve an existing job and never submit it again.
`--wait` defaults to a single query and accepts at most 300 seconds. An explicit
server identity also works with `jobs status QUEUE_UUID --model MODEL` or
`jobs status --model MODEL --queue-id QUEUE_UUID`. Use the same forms with
`jobs download` and an explicit `--output` path. Existing files are not overwritten.

A timeout after submission can leave the outcome unknown. Its local record keeps
the attempted identity and state. An Idempotency-Key does not prove the server
created or charged exactly once. The CLI never resubmits an unknown attempt.
For an unresolved submission, status may try the saved UUID as a read-only
lookup candidate. A not-found response does not prove that nothing was created
or charged. If no queue ID was received, use the actual server model and queue
UUID when you recover them. Do not start another generation merely to retry a
failed status query or download.

Local records contain only the local UUID, model, known queue UUID, state, and UTC
timestamps. They exclude prompts, API keys, signed output URLs, quotes, and raw
responses. The prompt file you supplied and the downloaded video remain separate
files under your control. The default record directory is platform-specific.

| Platform | Local job directory |
| --- | --- |
| macOS | `~/Library/Application Support/askdodo/jobs` |
| Linux | `$XDG_CONFIG_HOME/askdodo/jobs`, or `~/.config/askdodo/jobs` when unset |
| Windows | `%AppData%\askdodo\jobs` |

Select another location with `--jobs-dir`. Unix directories and records must be
owned by the current user with modes `700` and `600`. Symbolic-link paths are
rejected. Windows uses the account's ACLs. Back up records if you need recovery
after removing the CLI's configuration directory.

Downloads accept only the current job's unexpired HTTPS delivery URL on the exact
`gateway.askdodo.com` host. Other delivery hosts and redirects are rejected.
Downloads send no API key to the media request, publish the file atomically, and
are limited to 1 GiB and ten minutes per transfer. A failed download keeps the
job identity available for another retrieval attempt.

Workflow exits are `0` for a successful query or submission, `2` for
invalid arguments, configuration, or unavailable confirmation, `3` when work is
not ready, a wait expires, or a quote/specification cannot be verified, `4` when
the budget or payment confirmation rejects execution, and `5` for upstream,
local-record, or download failures. A successful submission is not a completed
video. Check the returned status and local job ID before continuing.

For scripts, `kind: "video_generation"` distinguishes preview or submission
output. Inspect `generation_state`, `submission_attempted`, `submitted`,
`recovery_saved`, and `recovery` together. `submitted: null` or
`billing_outcome: "unknown"` means the outcome is unresolved, not safe to retry.
If saving a returned identity failed, retain the displayed server model and queue
UUID. Local states include `prepared`, `submitting`, `submitted`,
`submission_unknown`, `completed`, and `failed`. A quote preview remains
`generation_state: "preview"`, with `submission_attempted: false` and
`prompt_read: false`. Neither `price_locked` nor `strict_spending_cap` becomes
true during generation.

## Chat, images, and speech

These previews use current public catalogs. They do not read an API key, upload
text, or submit paid work.

```sh
printf '%s' 'Hello from AskDodo.' | askdodo chat deepseek-v4-1-flash-u-p \
  --prompt-stdin --max-tokens 64 --require-zdr --json

askdodo image generate chroma-u-p --resolution 1K --json

printf '%s' 'Hello from AskDodo.' | askdodo audio speech chatterbox-hd \
  --prompt-stdin --voice Aurora --format wav --json
```

Use `--prompt-file` instead of `--prompt-stdin` to read a local UTF-8 file.
Speech also accepts `--text-file` and `--text-stdin` aliases. Chat and speech read
text locally to estimate it. Image preview does not need or read a prompt.
These live operations reject offline catalog overrides rather than silently
executing against historical prices. The existing offline `price` and `compare`
workflow remains available.

### Estimate boundaries

`chat` prepares one non-streaming user message without tools or saved history.
`--max-tokens` is an output-token allowance, defaulting to 256. It is not a total
spending cap. With text input, the estimate uses UTF-8 byte length plus a fixed
32-token message allowance, or the larger explicitly supplied `--input-tokens`
value. This estimates the local user input only. It is not exact tokenization or an
upper bound: model or gateway overhead is not visible to the client, so actual
input tokens and charges can be substantially higher. Set `--input-tokens` to a
larger allowance when you need more reserve, but it is not a hard cap. A preview
can use `--input-tokens` without text. Execution requires the actual text. An
executed response reports its finish reason and actual usage when available.
Executed JSON can include `response.input_usage_comparison` to compare the local
allowance with reported input usage and flag excess usage. Missing usage, refusal,
truncation, or a tool handoff produces an incomplete result rather than automatic
continuation. Privacy requirements are checked against the exact route's declared fields.

`image generate` estimates one reference-free text-to-image result at the exact
published resolution, defaulting to `1K`. Missing or ambiguous configurations
require verification rather than a fallback price. Image preview reads no prompt,
and a rejected budget prevents prompt access during execution.

`audio speech` supports TTS only. It selects one exact row's voice, output format,
and input limit. Empty `--voice` and `--format` use that row's declared defaults.
Supported self-describing output formats are WAV, MP3, and FLAC when the row
supports them. Raw PCM, music, custom voices, extra controls, and automatic text
splitting are outside this command.

Speech preserves the input's Unicode code points, including both characters in
CRLF and each combining character. It first applies the row's `step`, `min_steps`,
and `rounding` rule to the character count. It then rounds
`billed_characters × price_microusd / 1000` upward to whole microUSD. Each request
is billed separately. Not every model rounds up to a thousand-character block.
The local catalog calculation is an estimate, not an audio quote endpoint,
account charge, or duration guarantee.

### Explicit execution and recovery

These commands stay in preview mode unless `--execute` is present.
Both execution paths require `--execute`, `--budget-usd`, and actual input.
Choose one confirmation path: type `PAY` on a real terminal, or explicitly
provide `--accept-price-change` for noninteractive execution. `--json` does not
waive confirmation. Estimates expire locally after 60 seconds. No estimate locks a price or provides a
server-enforced spending cap. Paid requests are never automatically replayed.

Speech execution also requires a new `--output` path. Its destination is checked
before the paid request. One synchronous `POST /api/v1/audio/speech` returns
binary audio, which is checked for type and supported structure before a private
atomic, non-overwriting save. Requests are bounded to 180 seconds and 64 MiB.
Existing files and final-target symbolic links are rejected. WAV streaming headers
with unknown lengths are supported. Structural checks do not establish expected
duration, pronunciation, or perceptual quality. If a request, stream, or save
fails after submission, billing may have occurred. Check account Usage before
another attempt. Synchronous speech has no job-recovery or deduplication promise.

Image submission saves a private local recovery ID before sending one paid
request. Retain the actual server image-job ID when returned. Resume it with the
image commands and the same `--jobs-dir` if you selected a custom record location.

```sh
askdodo image status LOCAL_OR_SERVER_JOB_ID --wait 60
askdodo image download LOCAL_OR_SERVER_JOB_ID --wait 60 --output ./image.png
```

The default image records live in `askdodo/image-jobs` under the platform's user
configuration directory. `--wait` is bounded to 300 seconds. Downloads require a
new output path. Unknown submission outcomes and failed downloads do not submit
another image. A not-found response does not prove that no image was created or
charged. Use the returned IDs and account Usage to resolve uncertainty.

Preview JSON uses `kind: "chat"`, `"image_generation"`, or `"audio_speech"`, with
`phase: "preview"`. It reports source/time, conditions, and decimal-string USD
amounts. `submitted`, `request_attempted`, `input_uploaded`, and
`credential_accessed` remain false. `input_read` distinguishes local text access
from uploading. On an uncertain paid outcome, preserve a nullable `submitted`
value and recovery metadata rather than treating an error as safe to retry.
Exits are `0` for successful work, `2` for invalid options or configuration, `3`
for unavailable estimates, incomplete results, or pending recovery, `4` for a
budget/privacy/confirmation rejection, and `5` for service or local-output
failures. A successful image submission does not mean the image has completed.

## Script the result

Add `--json` to any command for machine-readable output. Global options may appear before or after the subcommand.

```sh
askdodo compare video seedance-2-5-u seedance-2-5-flash-u \
  --seconds 5 --clips 10 --budget-usd 10 --json > comparison.json
```

JSON output uses `schema_version: 1`. USD amounts are decimal strings, never binary floating-point values. Inspect `complete`, each result's `status`, and the exit code before acting on the data. Estimates report `submitted: false`.

A partial comparison preserves successful rows, explains unsuccessful rows, sets `complete: false`, and exits with code 3. It does not claim to find the cheapest qualifying route when some candidates are unknown. When no result can be produced, stdout is empty and stderr contains one JSON error with `code`, `message`, and `hint`. Argument errors also use stderr. Diagnostics do not mix with JSON on stdout.

| Exit code | Meaning |
| --- | --- |
| `0` | Successful operation. Inspect job-completion and usage fields. |
| `2` | Invalid arguments, credential configuration, or unavailable confirmation. |
| `3` | Unknown estimate, incomplete result, pending job, or bounded-wait expiry. |
| `4` | Budget, privacy, or payment-confirmation rejection. |
| `5` | Service, network, local-record, download, or output failure. |

Unknown information takes precedence over a definitive rejection. A partial comparison exits 3 even if none of its known rows qualifies. A price over budget is still shown. The budget does not authorize a purchase.

## Development version only — usage and receipts

This section requires a local **v0.5.0-dev** build. `usage list`, `usage show`,
and `usage summary` read existing records for the calling API key. They require
a configured credential source but do not submit inference, change account
limits, or fetch your balance. Catalog previews and completed inference requests
do not trigger these reads automatically.

```sh
./dist/askdodo usage list --from 2026-12-01T00:00:00Z --to 2026-12-02T00:00:00Z \
  --model chatterbox-hd --type AUDIO --limit 20 --json
./dist/askdodo usage show REQUEST_UUID --estimate-usd 0.01 --budget-usd 0.02 --json
./dist/askdodo usage summary --from 2026-12-01T00:00:00Z --to 2026-12-02T00:00:00Z \
  --type AUDIO --json
```

Replace the example dates with your intended window and `REQUEST_UUID` with the
gateway's request UUID. All three commands accept `--api-key-file` and `--json`,
and reject offline catalog options. Results cover this key's records, not every
request on the account or records associated with another key.

### Fixed windows and one-page listing

`--from` and `--to` accept ISO 8601 timestamps with a timezone. Bounds are
normalized to UTC, with `from` inclusive and `to` exclusive. If omitted, `to` is
frozen to the command's current UTC time and `from` defaults to seven days before
that upper bound. A window must be positive and no longer than 90 days. Output
includes the exact frozen bounds so you can reuse them.

Optional selectors are an exact `--model`, `--type` (`TEXT`, `IMAGE`, `VIDEO`,
`AUDIO`, `EMBEDDING`, or `DECISION`), and `--status` (`RUNNING`, `COMPLETED`,
`FAILED`, or `STOPPED`). `usage list` fetches one page, with `--limit` from 1 to
100, defaulting to 20. It does not traverse every page automatically.

JSON includes an opaque `next_cursor` when more records exist. To continue,
pass it with `--cursor` and repeat the original explicit `--from`, `--to`, and
selectors. Treat cursors as opaque private metadata. The human-readable renderer
does not print them or request URLs. One page cannot establish the total spend
for the window. `usage summary` provides the service's window aggregates and
retains UTC daily, monthly, and model breakdowns in JSON.

### Read a settlement, not an estimate

`usage show` separates request status from billing status. A `COMPLETED` request
can still have pending settlement. A failed request does not by itself establish
that nothing was charged or that a refund is complete. Charged, refunded, net,
and still-held amounts are separate observations. Money remains in decimal USD
strings with the source microUSD amounts preserved where available. Missing
amounts stay unknown rather than becoming zero.

A confirmed receipt requires `SETTLED` plus a complete, nonempty ledger with
known amounts. Pending settlement, an empty ledger, or missing monetary fields
produce an incomplete result and exit 3. They do not prove the request was free.
A settled, complete receipt exits 0, or 4 when its known net amount exceeds an
explicit `--budget-usd`. `--estimate-usd` and `--budget-usd` are optional reference
amounts for separate comparisons with the observed net amount. They neither
change the bill nor impose a spending limit. Network, authorization, or malformed
service responses exit 5. Invalid options exit 2.

### Gateway references and privacy

Chat and speech results can include `billing_request_id` and a suggested
`billing_show_command`. These come only from one valid UUID in the gateway's
`x-request-id` response header. The provider's JSON chat `id` remains separate. For images and videos, use the confirmed server image-job or video-queue UUID for `usage show`; a local recovery ID cannot establish a charge.
Missing, repeated, merged, or malformed header values do not produce a guessed
billing ID. A safe gateway reference can survive a response-parsing or output
failure, but it is only a lookup pointer, not proof of a charge or settlement.
`billing_checked: false` means the CLI has not queried the bill.

Usage output excludes prompts, generated content, credentials, raw upstream
bodies, and key identifiers. Request UUIDs, usage counts, amounts, and pagination
cursors are still private operational metadata. Keep receipt output local or
share only the fields you intend. A missing record may reflect the selected key,
time window, or reporting state. It is not a reason to replay a paid request.

## Use an explicit offline snapshot

```sh
askdodo price video seedance-2-5-flash-u --seconds 5 \
  --catalog-file /path/to/video-catalog.json --json
```

A snapshot records its provenance and original observation time.

```json
{
  "source": "https://gateway.askdodo.com/v1/api-models?type=video",
  "fetched_at": "2026-12-30T11:34:27Z",
  "data": []
}
```

Populate `data` with unmodified catalog row objects. The empty array above only illustrates the envelope. Keep rows from one catalog type in each file. The CLI also accepts a bare array of rows or an object with `data` but no provenance when both provenance options are supplied.

```sh
askdodo models --type video --catalog-file /path/to/raw-video.json \
  --catalog-source 'https://gateway.askdodo.com/v1/api-models?type=video' \
  --catalog-fetched-at '2026-12-30T11:34:27Z'
```

The dated research excerpt format with `source`, `observed_utc`, and `selected` is also supported. Text `selected` entries are rows. Video `selected` entries contain a `matched` array of rows. An excerpt only covers the included configurations, regardless of its original `rows` count. It cannot establish catalog-wide availability or the cheapest route overall.

Offline mode does not fetch a replacement catalog. Output preserves the snapshot's original time, so an old snapshot remains historical. A missing file, absent provenance, or malformed data produces an explicit error.

## Scope and attribution

Version 0.4.0 supports catalog discovery and estimates, declared text-route privacy checks, chat, reference-free image generation, TTS, video quotes and generation, and image/video job recovery and downloads. Other audio operations remain outside this version.

See [CONTRIBUTING.md](CONTRIBUTING.md) for the Go package layout, local checks, and offline packaging.

Calculation and catalog interpretation adapt material from [Askdodo Skills](https://github.com/askdodo-ai/askdodo-skills/tree/314dcbc491d15cd8caf3cddf0aa007f18a7ad3db). See [third-party notices](THIRD_PARTY_NOTICES.md) for the source paths and retained MIT notice. That notice applies to the reused material and does not grant an open-source license to the whole CLI project.
