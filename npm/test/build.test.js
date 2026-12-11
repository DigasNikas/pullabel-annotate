const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { build } = require("../build.js");

// A GoReleaser dist with two built binaries.
function fakeDist() {
  const dist = fs.mkdtempSync(path.join(os.tmpdir(), "dist-"));
  const artifacts = [];
  for (const [goos, goarch, dir] of [
    ["linux", "amd64", "pullabel-annotate_linux_amd64_v1"],
    ["windows", "arm64", "pullabel-annotate_windows_arm64_v8.0"],
  ]) {
    const name = goos === "windows" ? "pullabel-annotate.exe" : "pullabel-annotate";
    fs.mkdirSync(path.join(dist, dir));
    fs.writeFileSync(path.join(dist, dir, name), "binary");
    artifacts.push({ type: "Binary", goos, goarch, path: path.join("dist", dir, name), name });
  }
  artifacts.push({ type: "Archive", goos: "linux", goarch: "amd64", path: "dist/x.tar.gz" });
  fs.writeFileSync(path.join(dist, "artifacts.json"), JSON.stringify(artifacts));
  return dist;
}

test("build makes one package per binary and a wrapper that depends on them", () => {
  const dist = fakeDist();
  const out = fs.mkdtempSync(path.join(os.tmpdir(), "npm-"));
  const pkgs = build({ version: "1.2.3", dist, out });
  assert.deepEqual(pkgs, ["pullabel-annotate-linux-x64", "pullabel-annotate-win32-arm64", "pullabel-annotate"]);

  const linux = JSON.parse(fs.readFileSync(path.join(out, "pullabel-annotate-linux-x64", "package.json")));
  assert.equal(linux.version, "1.2.3");
  assert.deepEqual(linux.os, ["linux"]);
  assert.deepEqual(linux.cpu, ["x64"]);
  const bin = path.join(out, "pullabel-annotate-linux-x64", "bin", "pullabel-annotate");
  assert.equal(fs.readFileSync(bin, "utf8"), "binary");
  assert.equal(fs.statSync(bin).mode & 0o111, 0o111);
  assert.ok(fs.existsSync(path.join(out, "pullabel-annotate-win32-arm64", "bin", "pullabel-annotate.exe")));

  const wrapper = JSON.parse(fs.readFileSync(path.join(out, "pullabel-annotate", "package.json")));
  assert.equal(wrapper.version, "1.2.3");
  assert.deepEqual(wrapper.optionalDependencies, { "pullabel-annotate-linux-x64": "1.2.3", "pullabel-annotate-win32-arm64": "1.2.3" });
  assert.ok(fs.existsSync(path.join(out, "pullabel-annotate", "bin", "pullabel-annotate.js")));
  // One command, named like the package.
  assert.deepEqual(wrapper.bin, { "pullabel-annotate": "bin/pullabel-annotate.js" });
  assert.ok(fs.existsSync(path.join(out, "pullabel-annotate", "README.md")));
});

test("build refuses a version that isn't one", () => {
  assert.throws(() => build({ version: "v1.2", dist: fakeDist(), out: os.tmpdir() }), /version/);
});
