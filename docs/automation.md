# Configuration, shells, and stable automation

These interfaces target AskDodo CLI 1.0. Default preferences and shell completion never authorize a paid operation. Inference remains behind explicit execution, budget, and payment-confirmation gates.

## Non-sensitive preferences

```sh
askdodo config init
askdodo config set max_tokens 64
askdodo config set require_zdr true
askdodo config list --json
```

`init` creates an empty preferences document without replacing an existing file. `set KEY VALUE` updates one allowed file value atomically. An empty value removes that file setting, for example `askdodo config set voice ''`. `list` reports effective values and their sources as canonical strings; an unset value is null.

The file is `settings.json` under the platform user configuration directory's `askdodo` folder:

| Platform | Default preferences file |
| --- | --- |
| macOS | `~/Library/Application Support/askdodo/settings.json` |
| Linux | `$XDG_CONFIG_HOME/askdodo/settings.json`, or `~/.config/askdodo/settings.json` |
| Windows | `%AppData%\askdodo\settings.json` |

`ASKDODO_CONFIG_DIR` selects a different preferences directory with the same fixed filename. It does not relocate credentials, job records, batch state, or media output. On Unix, the settings file must be owned by the current user with mode `600`; its directory must be owner-controlled and not group/other writable. New directories use `700`. The settings file and selected final directory cannot be symbolic links. Windows uses account ACLs.

Supported defaults are deliberately limited:

| Key | Environment override | Accepted value |
| --- | --- | --- |
| `json` | `ASKDODO_JSON` | `true` or `false` |
| `text_model` | `ASKDODO_TEXT_MODEL` | Exact text model ID |
| `video_model` | `ASKDODO_VIDEO_MODEL` | Exact video model ID |
| `image_model` | `ASKDODO_IMAGE_MODEL` | Exact image model ID |
| `audio_model` | `ASKDODO_AUDIO_MODEL` | Exact audio model ID |
| `video_resolution` | `ASKDODO_VIDEO_RESOLUTION` | Published video resolution |
| `image_resolution` | `ASKDODO_IMAGE_RESOLUTION` | Published image resolution |
| `voice` | `ASKDODO_VOICE` | Published voice name |
| `format` | `ASKDODO_FORMAT` | `wav`, `mp3`, or `flac` |
| `max_tokens` | `ASKDODO_MAX_TOKENS` | Decimal integer from 1 to 1,000,000 |
| `require_zdr` | `ASKDODO_REQUIRE_ZDR` | `true` or `false` |
| `require_tee` | `ASKDODO_REQUIRE_TEE` | `true` or `false` |

Models, capacities, formats, and voices are still checked against the current catalog. A saved preference does not establish support. A single-model command can use its applicable configured model when the positional ID is omitted. Comparisons still require explicit candidates, and batch manifests require explicit models.

Priority is **explicit command arguments > named environment override > file preference > built-in default**. Empty environment overrides are ignored. For example, a file `max_tokens` of 64 is superseded by `ASKDODO_MAX_TOKENS=128`, then by an explicit `--max-tokens 32`. `--json=false`, `--require-zdr=false`, and `--require-tee=false` explicitly override true defaults. Model arguments also take precedence over defaults.

Only named safe variables are read for preferences. No environment scan or key-file discovery is performed. API keys, execution switches, budgets, noninteractive consent, network targets, proxies, and private-data paths are rejected as settings. Never put a secret into a preference value.

Chat privacy requirements apply when their flags are available. Batch chat inherits missing privacy requirements; explicit manifest booleans override them. The effective requirements are checked during preflight and retained in the approved parameter digest. A changed preference cannot silently loosen a resumed batch.

Malformed or unsafe preferences stop ordinary operations with a repair hint. `config`, `doctor`, `completion`, help, and version remain available for diagnostics. Anonymous commands keep built-in defaults when there is no home/config directory. `config init` does not overwrite a damaged existing document; correct it manually rather than using the CLI to discard it.

## Offline doctor

```sh
askdodo doctor --json
```

Doctor reports runtime/platform information and validates the optional preferences file and safe overrides. It does not read credential contents, call public catalogs, inspect account data, or establish that an API key works. Missing preferences are normal. Local warnings return exit 3 with structured checks; successful local checks return 0. `credential_accessed` and `network_accessed` remain false.

## Shell completion

```sh
askdodo completion bash > askdodo.bash
askdodo completion zsh > _askdodo
askdodo completion fish > askdodo.fish
```

Use your shell's normal completion directory or source the reviewed local script. Homebrew installs completion files through its formula. Scripts are generated from the actual command/flag tree and suggest static names only. They do not execute the CLI, read keys, access catalogs, or confirm payment. Configured JSON output is ignored for this command so a normal completion request remains a script; an explicit `--json` returns a structured script result.

For bash, source `askdodo.bash`. For zsh, put `_askdodo` on `fpath` and initialize completion with `compinit`. For fish, put `askdodo.fish` in the user completion directory. The script covers current names including `batch estimate`, `jobs status --queue-id`, and speech's `--text-file`/`--text-stdin` aliases.

## JSON contract

Use `--json` for result-producing commands. Help and version remain plain text, and completion's default output is a shell script. Human tables are for reading, not parsing. Progress and diagnostics never mix with JSON on stdout.

| Field | Meaning |
| --- | --- |
| `schema_version` | `1` for the stable result family; tolerate additional fields. |
| `kind` | The operation that produced the payload. |
| `complete` | The requested evaluation/read is complete, not necessarily that an asynchronous job has finished. |
| `submitted` | `false` for no new paid submission, `true` for confirmed submission, null when its outcome is unresolved. |
| `request_attempted` / `submission_attempted` | Operation-specific evidence that a paid request was attempted; inspect the field used by that `kind`. |
| `source` / `fetched_at` | The observation's provenance and time, not a price lock. |
| `estimate_source` / `estimate_fetched_at` | Separate provenance when a subsequent paid response or receipt is returned. |
| `billing_request_id` | A confirmed gateway lookup reference, never proof of a charge. |
| `billing_checked` | True only after an explicitly requested usage read. |

Money is an exact decimal string in USD; source microUSD amounts are preserved where available. Do not convert money to binary floating point for comparisons. Null or missing values mean unknown, not zero or free. Input-token estimates do not cover invisible gateway/model input. Reconcile final charges with `usage show` and settled, complete ledger evidence.

A partial result can retain successful rows and return a nonzero exit. Keep the payload and exit status together. A status read can succeed while its job remains `PROCESSING`; inspect `job_complete` and the returned state. Unknown submission outcomes, missing usage, or failed downloads do not authorize a replay.

A credential-free JSON pipeline can preserve the command's exit status with `pipefail`:

```sh
set -o pipefail
askdodo image generate chroma-u-p --resolution 1K --json \
  | jq '{complete, submitted, credential_accessed, results}'
```

## Exit codes

| Code | Meaning |
| --- | --- |
| `0` | The requested operation completed successfully. Check job and usage fields for its scope. |
| `2` | Invalid arguments, preference/credential configuration, or unavailable required confirmation. |
| `3` | Missing/ambiguous information, partial or incomplete result, pending settlement/job, bounded-wait expiry, or doctor warnings. |
| `4` | Budget, declared-privacy, or payment-confirmation rejection. |
| `5` | Service/network, local-state, media-output, or other operational failure. An attempted paid request may still have charged. |

A budget rejection is a client decision, not a server charge guarantee. Pending receipts and empty ledgers stay incomplete. A successful submission is not a completed output. Preserve recovery identifiers and private state, and use the existing-job or explicit receipt read instead of repeating uncertain paid work.

See [batch recovery](batch.md), the [full command reference](cli-reference.md), and [media pricing](media.md) for operation-specific fields and limits.
