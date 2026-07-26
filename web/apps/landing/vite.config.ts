import { resolve } from "node:path";
import { defineConfig } from "vite";
import tailwindcss from "@tailwindcss/vite";

// Static multi-page marketing site. Output is synced into /site for Cloudflare Pages.
export default defineConfig({
  plugins: [tailwindcss()],
  build: {
    // No inline modulepreload polyfill — the production CSP is `script-src 'self'`
    // (no unsafe-inline), so an injected inline <script> would be blocked.
    modulePreload: { polyfill: false },
    rollupOptions: {
      input: {
        index: resolve(__dirname, "index.html"),
        pricing: resolve(__dirname, "pricing/index.html"),
        hosts: resolve(__dirname, "hosts/index.html"),
        "start-hosting": resolve(__dirname, "start-hosting/index.html"),
        terms: resolve(__dirname, "terms/index.html"),
      },
    },
  },
});
