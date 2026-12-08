#!/usr/bin/env node
// Runs the Pullabel binary that npm installed for this platform, as an
// optional dependency, passing arguments, input and output straight through.
const { spawnSync } = require("node:child_process");
const path = require("node:path");
const { platformPackage, binaryName } = require("../lib/resolve.js");

let bin;
try {
  const pkg = platformPackage(process.platform, process.arch);
  bin = path.join(path.dirname(require.resolve(`${pkg}/package.json`)), "bin", binaryName(process.platform));
} catch (e) {
  console.error(e.code === "MODULE_NOT_FOUND" ? "Pullabel's binary for this platform wasn't installed. Reinstall without --no-optional (or --omit=optional)." : e.message);
  process.exit(1);
}

const env = { ...process.env, PULLABEL_COMMAND: process.env.PULLABEL_COMMAND || "npx pullabel-annotate" };
const r = spawnSync(bin, process.argv.slice(2), { stdio: "inherit", env });
if (r.error) {
  console.error(r.error.message);
  process.exit(1);
}
if (r.signal) process.kill(process.pid, r.signal);
process.exit(r.status ?? 1);
