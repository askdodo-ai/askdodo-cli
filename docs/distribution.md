# GitHub, npm and Homebrew distribution

The release remains a Go CLI. npm is a GitHub-hosted wrapper around the same six verified native executables. Homebrew installs the matching macOS or Linux archive. Neither channel grants permission to execute paid commands, stores an API key, or downloads another executable when the CLI starts.

## Prepare artifacts from reviewed Go archives

Run the distribution tool from the release source checkout after the six GoReleaser archives and their checksum table have been built and reviewed:

```sh
python3 scripts/build-distribution.py \
  --version 1.0.0 \
  --archives /absolute/path/to/dist/v1.0.0 \
  --output "$TMPDIR/askdodo-v1-distribution"
```

The output directory must be new or empty and separate from the input archive directory. The tool:

1. Requires the exact stable version in all six archive filenames.
2. Verifies each SHA-256 against the reviewed `checksums.txt`.
3. Uses `go version -m` to read, without executing, each binary's embedded module version, GOOS and GOARCH. Build the Go archives from their matching release tag so the module version is `v1.0.0`.
4. Produces deterministic `askdodo-cli-1.0.0.tgz`, containing all six binaries, a dependency-free Node wrapper, package metadata and third-party notices.
5. Writes a new `checksums.txt` with the six unchanged Go archive hashes **and the npm asset hash**.
6. Generates `Formula/askdodo.rb` with fixed GitHub Release URLs and the four original macOS/Linux archive hashes.

The original six archives and their original checksum file are never modified. Tar members have stable ordering, ownership, modes and timestamps; the gzip header has no filename or current time. Identical reviewed inputs and packaging sources produce an identical npm artifact. The builder performs no network requests and runs none of the packaged executables.

The six supported native targets are Darwin, Linux and Windows on amd64 and arm64. The npm wrapper maps Node `x64` to `amd64` and `win32` to `windows`; unsupported platforms fail explicitly. There are no npm dependencies, install scripts or runtime downloads. `private: true` prevents accidental registry publishing. The package does not assign an open-source license to the whole project; retain the existing third-party notices.

## Publish without a tag/hash cycle

The maintainer publishes the six reviewed Go archives, the npm archive and the generated seven-entry checksum table as assets of the same `v1.0.0` GitHub Release. `distribution-manifest.json` is local build evidence.

Do not add the generated formula to the release tag: its archive hashes exist only after that tag's binaries are built. After the release is verified, put the generated `Formula/askdodo.rb` in a separate ordinary worktree/commit on the same repository's main branch. This creates the user-selected tap without another repository. The formula pins the released artifact URLs and SHA-256 values; its installation also generates bash, zsh and fish completion files from the installed executable.

The builder's `--without-completions` option is only for rehearsing versions older than 1.0. Stable v1 formulas cannot disable completion installation.

## Install the GitHub npm asset

After that asset is published:

```sh
npm install -g https://github.com/askdodo-ai/askdodo-cli/releases/download/v1.0.0/askdodo-cli-1.0.0.tgz
askdodo --version
```

Node 18 or newer is required for this wrapper. The package is distributed through GitHub, so an npm account or registry publication is unnecessary. For manual verification, download the asset and published checksum table, run `shasum -a 256 askdodo-cli-1.0.0.tgz`, compare the matching checksum line, then install the verified local file.

npm supports [tarball URLs and local tarballs](https://docs.npmjs.com/cli/using-npm/package-spec/) and an explicit [installation prefix](https://docs.npmjs.com/using-npm/config/).

## Install the Homebrew tap

After the formula commit and release assets are available:

```sh
brew tap askdodo-ai/cli https://github.com/askdodo-ai/askdodo-cli
brew install askdodo-ai/cli/askdodo
askdodo --version
```

The formula downloads the matching Darwin/Linux architecture's Go archive directly, verifies its original SHA-256 and installs `askdodo`. Homebrew's [completion generation helper](https://docs.brew.sh/rubydoc/Formula.html#generate_completions_from_executable-instance_method) installs the three supported shell completion files. The Windows executables remain available through GitHub or the npm package.

## Isolated acceptance before publication

Use a fresh temporary directory, isolated user/global npm configuration files and cache, and a dedicated prefix. With the reviewed local npm archive, no registry access or install script is needed:

```sh
npm install --global --prefix "$TMPDIR/askdodo-npm-prefix" \
  --offline --ignore-scripts --no-audit --no-fund \
  "$TMPDIR/askdodo-v1-distribution/askdodo-cli-1.0.0.tgz"
"$TMPDIR/askdodo-npm-prefix/bin/askdodo" --version
```

For a clean-environment rehearsal, keep npm's user and global config files distinct. A local `-g --prefix` acceptance does not modify the system installation.

Check the generated formula with `ruby -c`. For installation acceptance, use a temporary local clone of the existing Homebrew repository with auto-update/analytics disabled, temporary cache/logs and a separate ordinary installation prefix; do not install into the user's existing Cellar. Homebrew itself must live outside `TMPDIR` and cache directories (for example, a new private directory under `~/.local/share`): its inherited-sandbox preflight correctly refuses a Homebrew executable inside a location the sandbox permits writing. Keep scripts, caches and evidence in `TMPDIR`, retain every sandbox and trust check, and remove only the independent prefix created for this rehearsal afterward. A trusted already-installed portable Ruby can be reused read-only. Verify the installed binary version and the bash, zsh and fish completion files with the actual v1 archive. Formula source loading in recent Homebrew uses `Formulary.from_path` for a parent-selected local file.

Use the actual public commands, not only an internal formula loader, for the final channel acceptance. Homebrew 7 records trust for the explicitly selected fully qualified `askdodo-ai/cli/askdodo` formula; do not disable trust or broaden it to unrelated taps. A prepublication rehearsal may add the generated formula only to its private cloned tap, but must be reported as a rehearsal. After the formula commit is published, repeat `brew tap` and `brew install` against a clean independent prefix and the real GitHub assets.

Rehearsals are not publication. Do not run `npm publish`, create another repository, modify global package configuration, or replace a public release asset as part of local acceptance. No paid API call is necessary for either distribution channel.
