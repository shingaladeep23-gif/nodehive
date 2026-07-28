import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

// Host compatibility-checker UI. Built output is embedded in nodehive-hostapp.exe
// via go:embed (agent/cmd/nodehive-hostapp/ui/dist). Strict CSP: no inline scripts.
// Fixed asset names so the Go server can inject the session token via header, not markup.
export default defineConfig({
  plugins: [react(), tailwindcss()],
  base: "./",
  build: {
    // Emit straight into the Go embed dir. From web/apps/hostapp the repo root
    // is `../../../`; main.go go:embeds all:ui/dist from there.
    outDir: "../../../agent/cmd/nodehive-hostapp/ui/dist",
    emptyOutDir: true,
    modulePreload: { polyfill: false },
    rollupOptions: {
      output: {
        entryFileNames: "assets/app.js",
        chunkFileNames: "assets/[name].js",
        assetFileNames: "assets/[name][extname]",
      },
    },
  },
  server: {
    proxy: {
      "/api": "http://127.0.0.1:8793",
    },
  },
});
