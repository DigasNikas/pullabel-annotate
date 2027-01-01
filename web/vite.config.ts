/// <reference types="vitest/config" />
import { rmSync, writeFileSync } from "node:fs";
import { resolve } from "node:path";
import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vite";

const outDir = resolve(import.meta.dirname, "../internal/webui/dist");

// The Go binary embeds outDir, and go:embed needs at least one file there even
// before the first build, so the committed .gitkeep is restored after each build.
const keepPlaceholder: Plugin = {
  name: "keep-gitkeep",
  closeBundle() {
    writeFileSync(resolve(outDir, ".gitkeep"), "");
  },
};

// What's in public/ for the website alone: its screenshots, and its summary for
// language models. An install doesn't serve it.
const leaveOutWebsite: Plugin = {
  name: "leave-out-website",
  writeBundle() {
    for (const name of ["home", "llms.txt"]) rmSync(resolve(outDir, name), { recursive: true });
  },
};

export default defineConfig({
  plugins: [react(), keepPlaceholder, !process.env.VITE_WEBSITE && leaveOutWebsite],
  // Small files stay files too: the server's policy for pages has no room for
  // a font inside the styles.
  build: { outDir, emptyOutDir: true, assetsInlineLimit: 0 },
  test: {
    environment: "jsdom",
    restoreMocks: true,
    setupFiles: ["./src/test-setup.ts"],
    // Above the 5s that findBy and waitFor give a page to settle.
    testTimeout: 15000,
  },
});
