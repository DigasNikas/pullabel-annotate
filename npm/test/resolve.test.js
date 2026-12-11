const { test } = require("node:test");
const assert = require("node:assert/strict");
const { platformPackage, binaryName } = require("../pullabel-annotate/lib/resolve.js");

test("each supported platform has its own package", () => {
  assert.equal(platformPackage("darwin", "arm64"), "pullabel-annotate-darwin-arm64");
  assert.equal(platformPackage("linux", "x64"), "pullabel-annotate-linux-x64");
  assert.equal(platformPackage("win32", "arm64"), "pullabel-annotate-win32-arm64");
  assert.equal(binaryName("win32"), "pullabel-annotate.exe");
  assert.equal(binaryName("linux"), "pullabel-annotate");
});

test("an unsupported platform is named in the error", () => {
  assert.throws(() => platformPackage("freebsd", "x64"), /freebsd x64/);
  assert.throws(() => platformPackage("linux", "ia32"), /linux ia32/);
});
