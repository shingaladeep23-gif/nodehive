// Electron loads ESM preload scripts only when they have the .mjs extension
// (a .js preload is treated as CommonJS and would fail on `import`). tsc can't
// choose the output extension, so we rename the compiled preload here.
import { renameSync, existsSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

const here = dirname(fileURLToPath(import.meta.url));
const js = join(here, "..", "dist-electron", "electron", "preload.js");
const mjs = join(here, "..", "dist-electron", "electron", "preload.mjs");

if (existsSync(js)) {
  renameSync(js, mjs);
  const map = js + ".map";
  if (existsSync(map)) renameSync(map, mjs + ".map");
  console.log("renamed preload.js -> preload.mjs");
}
