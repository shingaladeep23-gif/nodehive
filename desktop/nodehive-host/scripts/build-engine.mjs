// Builds the two Go engine binaries the installer bundles (extraResources ->
// resources/engine/) and drops them in resources/. Run automatically before
// `npm run dist` / `npm run publish`, so a packaged installer is always complete.
//
// Cross-builds for Windows regardless of the build host's OS (Go needs no cgo
// here). Fails loudly with guidance if the Go toolchain isn't available.

import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const appDir = resolve(here, "..");
const repoRoot = resolve(appDir, "..", ".."); // desktop/nodehive-host -> repo root
const outDir = join(appDir, "resources");

const version = JSON.parse(readFileSync(join(appDir, "package.json"), "utf8")).version;

// pkg -> output exe, and the ldflags var to stamp with the app version.
const targets = [
  { pkg: "./agent/cmd/nodehived", exe: "nodehived.exe", verVar: "main.agentVersion" },
  { pkg: "./agent/cmd/nodehive-hostcheck", exe: "nodehive-hostcheck.exe", verVar: "main.version" },
];

function ensureGo() {
  try {
    execFileSync("go", ["version"], { stdio: "ignore" });
  } catch {
    console.error(
      "\n[build-engine] Go toolchain not found on PATH.\n" +
        "Install Go (https://go.dev/dl/) so the installer can bundle the agent, or\n" +
        "build the binaries manually into desktop/nodehive-host/resources/ (see resources/README.md).\n",
    );
    process.exit(1);
  }
}

function build({ pkg, exe, verVar }) {
  const out = join(outDir, exe);
  process.stdout.write(`[build-engine] ${pkg} -> resources/${exe} … `);
  execFileSync(
    "go",
    ["build", "-trimpath", "-ldflags", `-s -w -X ${verVar}=${version}`, "-o", out, pkg],
    { cwd: repoRoot, env: { ...process.env, GOOS: "windows", GOARCH: "amd64", CGO_ENABLED: "0" }, stdio: ["ignore", "ignore", "inherit"] },
  );
  if (!existsSync(out)) {
    console.error(`\n[build-engine] expected ${out} was not produced.`);
    process.exit(1);
  }
  console.log("ok");
}

ensureGo();
mkdirSync(outDir, { recursive: true });
for (const t of targets) build(t);
console.log(`[build-engine] engine v${version} ready in resources/`);
