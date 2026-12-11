// Which npm package holds the Pullabel binary for this machine.
const supported = {
  darwin: ["arm64", "x64"],
  linux: ["arm64", "x64"],
  win32: ["arm64", "x64"],
};

function platformPackage(platform, arch) {
  if (!(supported[platform] || []).includes(arch)) {
    throw new Error(
      `Pullabel has no build for ${platform} ${arch}. Use the container image instead: https://github.com/DigasNikas/pullabel-annotate/blob/main/docs/install.md`,
    );
  }
  return `pullabel-annotate-${platform}-${arch}`;
}

function binaryName(platform) {
  return platform === "win32" ? "pullabel-annotate.exe" : "pullabel-annotate";
}

module.exports = { platformPackage, binaryName, supported };
