# Image and speech discovery and estimates

These catalog commands require no account or API key. They never submit a job. Image estimates cover one text-to-image output per request, with no reference images or optional services. Audio estimates cover text-to-speech with the same local UTF-8 text for every candidate.

## Find an exact configuration

```sh
askdodo models --type image --search chroma
askdodo models show chroma-u-p --type image
askdodo models --type audio --search chatterbox
askdodo models show chatterbox-hd --type audio
```

A model ID can have several configurations. Image details show the operation, input kind, exact size and output count. Audio details show capabilities, voices, formats, language declarations, character limits and billing rules. Audio discovery includes capabilities beyond speech; `price audio` and `compare audio` support TTS only.

The existing default `models` request still reads text and video. Select `--type image` or `--type audio` explicitly for these additional catalogs. If an ID occurs under multiple types, select the intended type for `models show`.

## Estimate one image workload

```sh
askdodo price image chroma-u-p --resolution 1K --requests 1
askdodo price image chroma-u-p --resolution 1K --requests 10 --budget-usd 1 --json
```

`--resolution` must match the catalog's image `size` exactly. The CLI checks one unique `t2i`/text configuration, one output, no included or required input image, and an explicit per-image microUSD price. It does not substitute a lower size or use a model-wide starting price.

Compare two exact current candidates at the same 1K workload:

```sh
askdodo compare image chroma-u-p flux-1-schnell --resolution 1K --requests 10 --budget-usd 1
```

This exact pair was checked anonymously on December 31, 2026. Rerun it for the current catalog; the example does not freeze prices.

Each row is an independent alternative for the same number of requests. The CLI does not add competing alternatives together. The paid `image generate` operation remains a separate command that requires explicit execution, authorization and a budget.

## Estimate speech from the same private text

```sh
printf '%s' 'An original narration example.' \
  | askdodo price audio chatterbox-hd --text-stdin --requests 2
printf '%s' 'An original narration example.' \
  | askdodo compare audio chatterbox-hd kokoro-english --text-stdin --format wav --requests 10 --budget-usd 1
```

The speech comparison above was checked anonymously on December 31, 2026 with 30 code points per request and WAV output. The two models use different declared voices and minimum billed character counts, which the table exposes.

Choose exactly one `--text-file` or `--text-stdin`. The text is read once and stays local; only the public audio catalog is fetched. `--prompt-file` and `--prompt-stdin` are aliases. Input must be nonblank UTF-8 and at most 1 MiB, and each candidate must satisfy its own published language and character constraints.

Speech counts Unicode code points, not bytes, words or tokens. Each model applies its own billing step, minimum number of steps, rounding and microUSD ceiling to **one request**. Only then does the CLI multiply by `--requests`. Multiplying a rounded aggregate character count can produce a different answer and is not used.

Use `--voice` or `--format` only for values declared by every candidate you want to compare. Without these flags, each model's own declared defaults are used and shown on its row. Equal workloads do not establish equal voice quality, sound, speed or output duration. Missing defaults, unsupported controls and ambiguous price rows never trigger a cheaper fallback.

## Results and offline use

The same structured result generates the terminal table and `--json` output. Dollar amounts are exact decimal strings. Results echo the workload, per-request amounts, totals, credits, budget assessment and the public source and observation time. Speech results include each candidate's actual voice, format and billed character count. Private text is never included.

An explicit `--catalog-file` retains its original source and timestamp. The image and audio paths use the same snapshot formats as the existing catalog commands. Missing source/time metadata must be supplied explicitly; a network failure never selects an old snapshot automatically.

Exit `0` means at least one complete estimate satisfies the selected budget. Exit `3` means some candidate information is missing, ambiguous or cannot be priced; successful rows remain available. Exit `4` means complete estimates confirm no candidate is within budget. Parameters use exit `2`; malformed catalogs and failed reads use exit `5`.

These are API catalog estimates, not Studio prices, locked quotes, billing receipts or quality rankings. They exclude retries and extra services. Use `usage show` with a confirmed server request UUID to inspect an actual charge after a separately authorized request. Model names and suffixes do not establish retention, TEE or end-to-end encryption guarantees.
