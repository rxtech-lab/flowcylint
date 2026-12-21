#!/usr/bin/env node
const { spawn } = require('node:child_process');
const path = require('node:path');
const { version, optionalDependencies } = require('../package.json');

function resolveBinary() {
  const name = `flowcylint-${process.platform}-${process.arch}`;
  if (optionalDependencies?.[name] !== version) {
    throw new Error(`Unsupported platform: ${process.platform}/${process.arch}`);
  }
  let manifest;
  try {
    manifest = require.resolve(`${name}/package.json`);
  } catch (error) {
    if (error.code !== 'MODULE_NOT_FOUND') throw error;
    throw new Error(`Missing ${name}@${version}. Reinstall flowcylint with optional dependencies enabled (npm --include=optional).`);
  }
  if (require(manifest).version !== version) {
    throw new Error(`Expected ${name}@${version}. Reinstall flowcylint.`);
  }
  const executable = process.platform === 'win32' ? 'flowcylint.exe' : 'flowcylint';
  return path.join(path.dirname(manifest), 'bin', executable);
}

function fail(error) {
  console.error(`flowcylint: ${error.message}`);
  process.exitCode = 1;
}

try {
  const child = spawn(resolveBinary(), process.argv.slice(2), { stdio: 'inherit' });
  const signals = ['SIGINT', 'SIGTERM', 'SIGHUP'];
  const forward = signal => child.kill(signal);
  for (const signal of signals) process.on(signal, forward);
  child.once('error', fail);
  child.once('close', (code, signal) => {
    for (const name of signals) process.removeListener(name, forward);
    if (signal) process.kill(process.pid, signal);
    else if (!process.exitCode) process.exitCode = code ?? 1;
  });
} catch (error) {
  fail(error);
}
