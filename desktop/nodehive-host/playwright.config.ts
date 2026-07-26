import { defineConfig } from "@playwright/test";

// Electron E2E against a real orchestrator. Serial (workers: 1) because the
// suite shares one control plane + mail-capture file, and multiple Electron
// instances contending for the single GPU's nvidia-smi is needless.
export default defineConfig({
  testDir: "./tests/e2e",
  testMatch: "**/*.spec.ts",
  fullyParallel: false,
  workers: 1,
  retries: 0,
  timeout: 120_000,
  expect: { timeout: 15_000 },
  globalSetup: "./tests/e2e/global-setup.ts",
  reporter: [["list"]],
});
