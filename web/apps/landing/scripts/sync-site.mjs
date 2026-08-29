// Copies the landing build into /site, which is what Cloudflare Pages serves and
// what CI's gates actually read (check-copy, check-verbatim, check-links,
// check-gates all scan /site, not this app's source).
//
// This used to be a manual copy, which is precisely how /site drifts from the
// source it is built from and how a green local build turns into a red CI run.
// Runs as landing's `postbuild`.
//
// Files under KEEP are hand-maintained deploy config that does not come from the
// bundler; everything else in /site is generated and gets replaced.
import { cpSync, existsSync, readdirSync, rmSync, statSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join, resolve } from "node:path";

const HERE = dirname(fileURLToPath(import.meta.url));
const DIST = resolve(HERE, "../dist");
const SITE = resolve(HERE, "../../../../site");

const KEEP = new Set([
  "_headers",
  "robots.txt",
  "sitemap.xml",
  "GATES.md",
  "tools",
]);

if (!existsSync(DIST)) {
  console.error(`sync-site: no build output at ${DIST}; run vite build first`);
  process.exit(1);
}
if (!existsSync(join(DIST, "index.html"))) {
  console.error("sync-site: dist/index.html missing; refusing to sync a broken build");
  process.exit(1);
}

// Clear the generated half of /site, leaving the hand-maintained files in place.
let removed = 0;
for (const entry of readdirSync(SITE)) {
  if (KEEP.has(entry)) continue;
  rmSync(join(SITE, entry), { recursive: true, force: true });
  removed++;
}

let copied = 0;
for (const entry of readdirSync(DIST)) {
  if (KEEP.has(entry)) {
    console.warn(`sync-site: build produced ${entry}, which is hand-maintained; skipped`);
    continue;
  }
  cpSync(join(DIST, entry), join(SITE, entry), { recursive: true });
  copied += statSync(join(DIST, entry)).isDirectory() ? 1 : 1;
}

for (const required of KEEP) {
  if (!existsSync(join(SITE, required))) {
    console.error(`sync-site: /site/${required} is missing; deploy config was lost`);
    process.exit(1);
  }
}

console.log(`sync-site: replaced ${removed} generated entr(ies) with ${copied} from dist, kept ${[...KEEP].join(", ")}`);
