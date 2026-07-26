import { resolve } from "node:path";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

// Renderer build. Electron loads the built files from ./dist via a file:// URL,
// so the base must be relative (not "/").
export default defineConfig({
  root: "src",
  base: "./",
  plugins: [react(), tailwindcss()],
  build: {
    outDir: resolve(__dirname, "dist"),
    emptyOutDir: true,
  },
  server: {
    port: 5199,
    strictPort: true,
  },
});
