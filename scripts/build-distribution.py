#!/usr/bin/env python3
"""Build a deterministic GitHub npm archive and a Homebrew formula locally.

Only previously reviewed GoReleaser archives are inputs. The tool checks all six
SHA-256 values and Go build metadata without running an executable or accessing
the network. Outputs are new files in an explicitly selected separate directory.
"""
import argparse
import gzip
import hashlib
import io
import json
import os
from pathlib import Path
import re
import subprocess
import tarfile
import tempfile
import zipfile

PLATFORMS = (("darwin", "amd64"), ("darwin", "arm64"),
             ("linux", "amd64"), ("linux", "arm64"),
             ("windows", "amd64"), ("windows", "arm64"))
MODULE = "github.com/askdodo-ai/askdodo-cli"
MAX_ARCHIVE = 64 * 1024 * 1024
MAX_BINARY = 128 * 1024 * 1024


def checksum(data):
    return hashlib.sha256(data).hexdigest()


def read_checksums(path):
    entries = {}
    for line in path.read_text(encoding="utf-8").splitlines():
        match = re.fullmatch(r"([a-fA-F0-9]{64})  (\*?[^/\\\s]+)", line)
        if not match:
            raise ValueError("Invalid checksum table")
        name = match.group(2).lstrip("*")
        if name in entries:
            raise ValueError("Duplicate checksum entry")
        entries[name] = match.group(1).lower()
    return entries


def archive_binary(data, extension, binary_name):
    if extension == "zip":
        with zipfile.ZipFile(io.BytesIO(data)) as archive:
            matches = [entry for entry in archive.infolist() if entry.filename == binary_name]
            if len(matches) != 1 or matches[0].file_size > MAX_BINARY:
                raise ValueError("No unique bounded executable in ZIP archive")
            entry = matches[0]
            if entry.is_dir() or (entry.external_attr >> 16) & 0o170000 == 0o120000:
                raise ValueError("Archive executable must be a regular file")
            return archive.read(entry)
    with tarfile.open(fileobj=io.BytesIO(data), mode="r:gz") as archive:
        matches = [entry for entry in archive.getmembers() if entry.name == binary_name]
        if len(matches) != 1 or not matches[0].isreg() or matches[0].size > MAX_BINARY:
            raise ValueError("No unique bounded executable in tar archive")
        source = archive.extractfile(matches[0])
        if source is None:
            raise ValueError("Archive executable is unavailable")
        with source:
            return source.read(MAX_BINARY + 1)


def verify_build(data, version, platform, architecture):
    # `go version -m` reads embedded build information; it never starts the binary.
    with tempfile.TemporaryDirectory(prefix="askdodo-buildinfo-") as directory:
        binary = Path(directory) / "askdodo"
        binary.write_bytes(data)
        result = subprocess.run(["go", "version", "-m", str(binary)],
                                capture_output=True, text=True, check=False,
                                env={"PATH": os.environ.get("PATH", ""), "GOTOOLCHAIN": "local",
                                     "GOPROXY": "off", "GOSUMDB": "off"})
    if result.returncode:
        raise ValueError("Cannot inspect Go build metadata")
    lines = [line.strip().split("\t") for line in result.stdout.splitlines()[1:]]
    modules = [line for line in lines if len(line) >= 3 and line[0] == "mod" and line[1] == MODULE]
    settings = {}
    for line in lines:
        if len(line) >= 2 and line[0] == "build" and "=" in line[1]:
            key, value = line[1].split("=", 1)
            settings[key] = value
    if len(modules) != 1 or modules[0][2] != "v" + version:
        raise ValueError("Archive module version does not match the selected release")
    if settings.get("GOOS") != platform or settings.get("GOARCH") != architecture:
        raise ValueError("Archive platform does not match its filename")


def package_archive(files):
    buffer = io.BytesIO()
    with gzip.GzipFile(filename="", fileobj=buffer, mode="wb", mtime=0, compresslevel=9) as compressed:
        with tarfile.open(fileobj=compressed, mode="w", format=tarfile.USTAR_FORMAT) as archive:
            for name, (data, mode) in sorted(files.items()):
                info = tarfile.TarInfo("package/" + name)
                info.mode, info.size, info.mtime = mode, len(data), 0
                info.uid = info.gid = 0
                info.uname = info.gname = ""
                archive.addfile(info, io.BytesIO(data))
    return buffer.getvalue()


def formula(version, hashes, completions):
    lines = ['class Askdodo < Formula',
             '  desc "AskDodo model discovery, cost estimates, and explicit AI requests"',
             '  homepage "https://github.com/askdodo-ai/askdodo-cli"',
             '  version "' + version + '"', '']
    for platform, brew_platform in (("darwin", "macos"), ("linux", "linux")):
        lines.append("  on_" + brew_platform + " do")
        for architecture, brew_arch in (("arm64", "arm"), ("amd64", "intel")):
            name = "askdodo_{}_{}_{}.tar.gz".format(version, platform, architecture)
            lines += ["    on_" + brew_arch + " do",
                      '      url "https://github.com/askdodo-ai/askdodo-cli/releases/download/v{}/{}"'.format(version, name),
                      '      sha256 "' + hashes[name] + '"', "    end"]
        lines += ["  end", ""]
    lines += ["  def install", '    bin.install "askdodo"']
    if completions:
        lines += ['    generate_completions_from_executable(bin/"askdodo", "completion",',
                  '                                         shells: [:bash, :zsh, :fish])']
    lines += ["  end", "end", ""]
    return "\n".join(lines).encode()


def build(args):
    if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", args.version):
        raise ValueError("Version must be an exact stable major.minor.patch release")
    if args.without_completions and int(args.version.split(".")[0]) >= 1:
        raise ValueError("Stable v1 formulas must install completions")
    source = args.archives.resolve(strict=True)
    output = args.output.resolve()
    if source == output or source in output.parents:
        raise ValueError("Output must be separate from the reviewed archive directory")
    if output.exists() and any(output.iterdir()):
        raise ValueError("Output directory must be new or empty")
    hashes = read_checksums(source / "checksums.txt")
    files = {}
    originals = {}
    for platform, architecture in PLATFORMS:
        extension = "zip" if platform == "windows" else "tar.gz"
        name = "askdodo_{}_{}_{}.{}".format(args.version, platform, architecture, extension)
        path = source / name
        if not path.is_file() or path.is_symlink() or path.stat().st_size > MAX_ARCHIVE:
            raise ValueError("A reviewed platform archive is missing or invalid")
        data = path.read_bytes()
        if checksum(data) != hashes.get(name):
            raise ValueError("Reviewed archive SHA-256 does not match its checksum table")
        binary_name = "askdodo.exe" if platform == "windows" else "askdodo"
        binary = archive_binary(data, extension, binary_name)
        if not binary or len(binary) > MAX_BINARY:
            raise ValueError("Executable exceeds the supported size")
        verify_build(binary, args.version, platform, architecture)
        files["vendor/{}-{}/{}".format(platform, architecture, binary_name)] = (binary, 0o755)
        originals[name] = checksum(data)
    root = Path(__file__).resolve().parent.parent
    files["bin/askdodo.cjs"] = ((root / "scripts/npm/askdodo.cjs").read_bytes(), 0o755)
    metadata = {"name": "askdodo-cli", "version": args.version, "private": True,
                "description": "AskDodo CLI native executables, distributed through GitHub Releases",
                "license": "UNLICENSED", "engines": {"node": ">=18"},
                "bin": {"askdodo": "bin/askdodo.cjs"},
                "repository": {"type": "git", "url": "https://github.com/askdodo-ai/askdodo-cli.git"}}
    files["package.json"] = ((json.dumps(metadata, indent=2, sort_keys=True) + "\n").encode(), 0o644)
    readme = ("# AskDodo CLI {}\n\nThis GitHub package includes all six native executables. "
              "It has no dependencies, install hooks or runtime downloads.\n\n"
              "Run `askdodo --version` or `askdodo --help`. Paid operations remain explicit.\n\n"
              "See https://github.com/askdodo-ai/askdodo-cli/blob/v{}/README.md for this version.\n\n"
              "The included third-party notices do not grant an open-source license to the entire CLI.\n").format(args.version, args.version)
    files["README.md"] = (readme.encode(), 0o644)
    files["THIRD_PARTY_NOTICES.md"] = ((root / "THIRD_PARTY_NOTICES.md").read_bytes(), 0o644)
    npm_name = "askdodo-cli-" + args.version + ".tgz"
    npm_data = package_archive(files)
    combined = dict(originals)
    combined[npm_name] = checksum(npm_data)
    table = "".join("{}  {}\n".format(digest, name) for name, digest in sorted(combined.items()))
    output.mkdir(mode=0o700, parents=True, exist_ok=True)
    (output / "Formula").mkdir(mode=0o755)
    for name, data in ((npm_name, npm_data), ("checksums.txt", table.encode()),
                       ("Formula/askdodo.rb", formula(args.version, hashes, not args.without_completions))):
        with (output / name).open("xb") as target:
            target.write(data)
    manifest = {"version": args.version, "verified_go_archives": 6,
                "npm_asset": npm_name, "npm_sha256": checksum(npm_data),
                "checksums_entries": len(combined), "completions": not args.without_completions,
                "network_requests": 0, "executables_run_during_build": 0}
    (output / "distribution-manifest.json").write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(dict(manifest, output=str(output)), sort_keys=True))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--version", required=True)
    parser.add_argument("--archives", required=True, type=Path)
    parser.add_argument("--output", required=True, type=Path)
    parser.add_argument("--without-completions", action="store_true",
                        help="Legacy packaging rehearsal only; stable v1 formulas should include completions")
    args = parser.parse_args()
    try:
        build(args)
    except (OSError, ValueError, subprocess.SubprocessError, tarfile.TarError, zipfile.BadZipFile):
        parser.exit(1, "Distribution build failed: verify the stable version, six reviewed archives, checksums and Go build metadata. No release files were modified.\n")


if __name__ == "__main__":
    main()
