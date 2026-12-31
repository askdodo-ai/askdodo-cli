#!/usr/bin/env node
'use strict';

// The package contains every supported executable. No install hook, network
// request, dependency resolution or runtime download is needed.
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const platforms = { darwin: 'darwin', linux: 'linux', win32: 'windows' };
const architectures = { x64: 'amd64', arm64: 'arm64' };
const platform = platforms[process.platform];
const architecture = architectures[process.arch];
if (!platform || !architecture) {
  process.stderr.write('AskDodo CLI supports macOS, Linux and Windows on x64 or arm64.\n');
  process.exit(1);
}
const executable = process.platform === 'win32' ? 'askdodo.exe' : 'askdodo';
const binary = path.join(__dirname, '..', 'vendor', `${platform}-${architecture}`, executable);
const result = spawnSync(binary, process.argv.slice(2), { stdio: 'inherit', windowsHide: true });
if (result.error) {
  process.stderr.write('The packaged AskDodo executable could not be started. Reinstall the verified package for this platform.\n');
  process.exit(1);
}
if (result.signal) {
  try { process.kill(process.pid, result.signal); } catch (_) { process.exit(1); }
}
process.exit(Number.isInteger(result.status) ? result.status : 1);
