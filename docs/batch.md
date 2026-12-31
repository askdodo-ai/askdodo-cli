# Private JSONL batches

A manifest describes individual requests. It never contains executable commands, API keys, URLs, or inline private text. `estimate` and the default `run` read local input files and current public catalogs only: no credential lookup, prompt upload, or paid request occurs.

```sh
askdodo batch estimate examples/batch-preview.jsonl --budget-usd 0.03 --json
askdodo batch run examples/batch-preview.jsonl --budget-usd 0.03 --json
```

The included preview contains a text workload allowance and one image. It needs no input files. Its model names and budgets are examples; every invocation checks current availability and prices. A preview does not mean a previous execution has not occurred. Use `status` to inspect saved execution state.

## Manifest format

Use one JSON object per nonempty line in a regular UTF-8 `.jsonl` file. Field names are exact and case-sensitive. Duplicate keys, unknown fields, null values, irrelevant parameters, duplicate IDs, and case-insensitive output collisions are rejected before payment. IDs are ASCII letters/digits followed by letters, digits, dots, underscores, or hyphens; maximum 64 characters. `A` and `a` cannot coexist. There are at most 1,000 items, 64 KiB per line, and 8 MiB per manifest.

| Field | Meaning |
| --- | --- |
| `id` | Required stable local item identifier |
| `kind` | Required `chat`, `image`, `speech`, or `video` |
| `model` | Required exact public model ID; batch manifests select models explicitly |
| `prompt_file` | Private UTF-8 input file; required for every executed item |
| `budget_usd` | Nonnegative decimal **string**; required per executed item |
| `output` | New destination file. Required for executed speech; optional for other kinds |

Input and output paths resolve relative to the manifest's directory. Private text must be nonempty valid UTF-8 within the local 1 MiB bound and the model's declared limit. Create output parent directories in advance. Existing destinations are never overwritten. An explicit output must not overlap the private checkpoint directory.

Each kind accepts only these additional fields:

| Kind | Parameters and scope |
| --- | --- |
| `chat` | `max_tokens`, `input_tokens`, `require_zdr`, `require_tee`; one non-streaming user message, no tools |
| `image` | `resolution` (default `1K`); one image without references |
| `speech` | `voice`, `format`; one text segment. Omitted values come from one unambiguous catalog row |
| `video` | `resolution` (default `720p`), `seconds` (default `5`, range 1–60); one reference-free text-to-video request |

An explicitly supplied zero duration or output-token count is invalid. Chat's `input_tokens` is a local estimate, not an actual provider token count. With text, the larger of that allowance and the local byte heuristic is used. Gateway/model-added input can make actual usage and charges higher. Omitted chat privacy preferences and output-token defaults follow the safe local configuration; explicit manifest values take precedence. Both private input digests and effective parameters—including resolved speech voice/format—are checked again before dispatch and on resume.

Image/video requests use the minimal supported request fields. Their catalog defaults must be unambiguous; video prompt limits and exact duration tiers are verified before the batch can be approved. No reference material or optional paid service can be introduced through a manifest.

## Preparing four kinds

Copy `examples/batch-four-items.jsonl` into a private working directory, then create its `inputs` and `outputs` subdirectories. Provide your own text files. For example, use one short original English instruction for chat, an original description for an image, a narration for speech, and an original landscape description for video. Do not put private working inputs or execution state into Git.

```sh
askdodo batch estimate /YOUR/PRIVATE/manifest.jsonl --budget-usd 1.04 --json
askdodo batch run /YOUR/PRIVATE/manifest.jsonl --budget-usd 1.04 --json
```

These commands remain free previews. The four-item template is not executable until its input files and output directories exist. The two-item preview is estimate-only: it deliberately has no private input files.

## Paid execution requires explicit authorization

Execution requires `--execute`, an explicit total `--budget-usd`, and an explicit budget on every item. **The sum of all allocated item budget caps must fit within the total budget.** All items must first pass price, privacy, capacity, input, ID, and destination checks. Unknown prices or over-budget estimates stop the full preflight. Known prices remain in the displayed total even when an item exceeds its budget; an unknown price is never reported as zero.

Only after successful public preflight is one credential source selected. Free authenticated video quotes are checked for all video items before any paid item is dispatched. A real controlling terminal then requires one `PAY` confirmation showing the whole batch. Piped prompt text and `--json` cannot serve as confirmation.

For explicitly approved noninteractive payment, the additional `--accept-price-change` flag is required:

```sh
# PAID: run only after reviewing every item and the full preview.
askdodo batch run /YOUR/PRIVATE/manifest.jsonl \
  --execute --accept-price-change --budget-usd 1.04 \
  --concurrency 2 --state-dir /YOUR/PRIVATE/batch-state --json
```

Concurrency defaults to 1 and is limited to 4. Every item gets a fresh price/condition check before its single submission. Price changes can block later items, even after another approved item has completed. A failure stops new dispatches; already in-flight requests may still finish. Successful asynchronous image/video submission does not prevent the other approved items from being dispatched.

**A catalog estimate or free quote is not a server-enforced spending cap.** The upstream price or final charge can change. The per-item allocations prevent the client from knowingly allocating more than the approved total; they do not guarantee final settlement. No request is automatically replayed after a timeout, transport failure, or uncertain response.

## Private checkpoints and outputs

The default root is `os.UserConfigDir()/askdodo/batch`; `--state-dir` selects another private root. Unix directories require owner-only mode 700 and files mode 600. An OS exclusive lock protects the entire execution and is automatically released if the process exits or crashes. Another process cannot run that batch concurrently through the same state root.

The coordination identity is the canonical manifest path within that state root. **Moving/copying a manifest or selecting a different state root does not provide cross-path deduplication.** The service is not promised to deduplicate repeated inference. Keep the original manifest and state root; do not create another run to recover uncertain work.

The checkpoint stores safe identities, budgets, private input/parameter digests, state transitions, and private result-file locations. It does not store API keys, original input text, or signed download URLs. Chat response bodies are saved only to the selected new output file, or an automatically named owner-private per-item `.output.txt` file. Result metadata and state logs contain no chat text or refusal body. Speech/media are saved to their selected new destinations. Result metadata is synchronized before the worker reports its outcome.

A second paid `run` for an existing checkpoint is refused before credential use. A default, non-paid `run` can still estimate the manifest again; it never repeats paid work.

## Status, refresh, and conservative resume

```sh
askdodo batch status /YOUR/PRIVATE/manifest.jsonl --state-dir /YOUR/PRIVATE/batch-state --json
askdodo batch status /YOUR/PRIVATE/manifest.jsonl --state-dir /YOUR/PRIVATE/batch-state --refresh --wait 240 --json
askdodo batch resume /YOUR/PRIVATE/manifest.jsonl --state-dir /YOUR/PRIVATE/batch-state --budget-usd 1.04 --json
```

`status` is local by default and does not read credentials. It can reconcile already-saved result metadata into its checkpoint. `--refresh` explicitly reads existing image/video jobs and, when a new output was selected in the manifest, retrieves their completed media. It never submits generation. The optional wait is globally bounded to 300 seconds and respects service retry delays. A failed download or conflicting destination remains an error; retrying refresh only repeats status/download reads. Already completed jobs can still have a pending artifact delivery.

Top-level `request_attempted` and `submitted` describe the **current invocation**. `submission_summary` describes recorded history, including confirmed, uncertain, and clearly unsubmitted item counts. A read-only `status` can therefore report `submitted: false` alongside four recorded submissions. Missing result metadata does not reset an attempted checkpoint to unsubmitted. Item IDs, private result paths, billing references, and confirmed server UUIDs remain findable without printing request bodies or private links.

`resume` is also a preview unless explicitly executed with the original total budget and renewed confirmation. Only `pending` or `not_submitted` items **without an already-saved result file** are eligible. Input contents, effective parameters, and manifest identity must match. It never replays `submitting`, `unknown`, `submitted`, `completed`, or `failed` work, or replaces a previous result to force another request. A saved no-submission result may need manual inspection and an intentionally separate manifest containing only verified-unsubmitted work.

Image/video recovery uses their existing private job identities. A local idempotency UUID is only a recovery candidate until the service confirms it, and is never fabricated into a billing receipt. Chat/speech have no asynchronous replay-based recovery: known outputs and gateway references are retained; an uncertain response remains uncertain. Use an explicitly selected `usage show` or narrow usage listing to investigate settlement. Batch execution never automatically calls billing or reads account balance.

## Exit codes

| Code | Meaning |
| --- | --- |
| `0` | Requested preview/read completed, or known completed outputs |
| `2` | Manifest, parameters, input, configuration, or destination invalid |
| `3` | Price/condition unknown, asynchronous work pending, or recovery requires inspection |
| `4` | Item or total allocation exceeded, or payment confirmation declined |
| `5` | Service, persistence, download, or uncertain outcome error |

Errors and unknown outcomes take precedence over budget-only failures. Always inspect each item and its retained result. An exit code 3 while image/video jobs are processing is not permission to run generation again.
