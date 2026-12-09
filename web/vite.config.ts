/// <reference types="vitest/config" />
import { writeFileSync } from "node:fs";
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

export default defineConfig({
  plugins: [react(), keepPlaceholder],
  build: { outDir, emptyOutDir: true },
  test: {
    environment: "jsdom",
    restoreMocks: true,
    setupFiles: ["./src/test-setup.ts"],
    // Above the 5s that findBy and waitFor give a page to settle.
    testTimeout: 15000,
  },
});
