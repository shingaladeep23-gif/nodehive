import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

// Customer dashboard SPA. Built output is embedded in nodehive-api via go:embed
// (controlplane/internal/server/webdist). Strict CSP (script-src 'self'): no inline scripts.
export default defineConfig({
  plugins: [react(), tailwindcss()],
  build: {
    outDir: "../../../controlplane/internal/server/webdist",
    emptyOutDir: true,
    modulePreload: { polyfill: false },
  },
  server: {
    // Local dev: proxy API to a locally running nodehive-api.
    proxy: {
      "/v1": "http://127.0.0.1:8080",
      "/healthz": "http://127.0.0.1:8080",
    },
  },
});
