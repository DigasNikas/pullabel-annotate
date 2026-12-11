#!/usr/bin/env node
// Builds the npm packages from a GoReleaser dist: one package per platform
// holding its binary, and the pullabel-annotate wrapper that depends on all
// of them as optional dependencies, so npm installs only the one that fits.
//
//   node npm/build.js <version> <dist dir> <out dir>
const fs = require("node:fs");
const path = require("node:path");

const goos = { darwin: "darwin", linux: "linux", windows: "win32" };
const goarch = { amd64: "x64", arm64: "arm64" };

function build({ version, dist, out }) {
  if (!/^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$/.test(version)) throw new Error(`not a version: ${version}`);
  const wrapperSrc = path.join(__dirname, "pullabel-annotate");
  const wrapperPkg = JSON.parse(fs.readFileSync(path.join(wrapperSrc, "package.json")));
  const artifacts = JSON.parse(fs.readFileSync(path.join(dist, "artifacts.json")));
  const names = [];
  for (const a of artifacts) {
    if (a.type !== "Binary" || !goos[a.goos] || !goarch[a.goarch]) continue;
    const os = goos[a.goos];
    const cpu = goarch[a.goarch];
    const name = `pullabel-annotate-${os}-${cpu}`;
    const dir = path.join(out, name);
    fs.mkdirSync(path.join(dir, "bin"), { recursive: true });
    const binName = os === "win32" ? "pullabel-annotate.exe" : "pullabel-annotate";
    // artifacts.json paths start with the dist directory as GoReleaser
    // was configured ("dist/…"), relative to where it ran.
    const src = path.join(dist, ...a.path.split(/[\\/]/).slice(1));
    fs.copyFileSync(src, path.join(dir, "bin", binName));
    fs.chmodSync(path.join(dir, "bin", binName), 0o755);
    fs.writeFileSync(
      path.join(dir, "package.json"),
      JSON.stringify(
        {
          name,
          version,
          description: `The Pullabel Annotate binary for ${os} ${cpu}. Install pullabel-annotate instead.`,
          license: wrapperPkg.license,
          homepage: wrapperPkg.homepage,
          repository: wrapperPkg.repository,
          os: [os],
          cpu: [cpu],
          files: ["bin"],
        },
        null,
        2,
      ) + "\n",
    );
    names.push(name);
  }
  if (names.length === 0) throw new Error(`no binaries in ${dist}/artifacts.json`);
  names.sort();

  const wrapper = path.join(out, "pullabel-annotate");
  fs.cpSync(wrapperSrc, wrapper, { recursive: true });
  const pkg = { ...wrapperPkg, version, optionalDependencies: Object.fromEntries(names.map((n) => [n, version])) };
  fs.writeFileSync(path.join(wrapper, "package.json"), JSON.stringify(pkg, null, 2) + "\n");
  return [...names, "pullabel-annotate"];
}

module.exports = { build };

if (require.main === module) {
  const [version, dist, out] = process.argv.slice(2);
  if (!out) {
    console.error("usage: node npm/build.js <version> <dist dir> <out dir>");
    process.exit(2);
  }
  for (const name of build({ version, dist: path.resolve(dist), out: path.resolve(out) })) console.log(name);
}
