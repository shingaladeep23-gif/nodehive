import { test, expect, type Page } from "@playwright/test";
import { launchApp, orchState } from "./electron";
import { approveDevice, createHost, newVerifiedAccount, type Account } from "./cp";

// The whole suite runs against a REAL nodehive-api + postgres (see global-setup)
// and the REAL built Electron app + Go engine. Nothing here is mocked.

/** Flip the app to the dashboard by running the (real) compatibility check. */
async function gotoDashboard(page: Page): Promise<void> {
  await page.getByRole("button", { name: "Run compatibility check" }).click();
  await expect(page.getByText("Thermal guard")).toBeVisible({ timeout: 25_000 });
}

/** Full, real device-auth sign-in through the app UI + control-plane approval. */
async function signIn(page: Page): Promise<Account> {
  const { cpUrl, mailFile } = orchState();
  const acct = await newVerifiedAccount(cpUrl, mailFile);
  await page.getByRole("button", { name: "Sign in" }).click();
  const code = (await page.getByTestId("device-user-code").textContent({ timeout: 15_000 }))?.trim();
  expect(code, "app should show a device user_code").toMatch(/^[A-Z0-9]{4}-[A-Z0-9]{4}$/);
  await approveDevice(cpUrl, acct, code!);
  return acct;
}

test("boots to onboarding and runs a REAL compatibility check on this machine", async () => {
  const { app, page } = await launchApp();
  try {
    await expect(page.getByRole("heading", { name: /Can this PC/ })).toBeVisible();
    await page.getByRole("button", { name: "Run compatibility check" }).click();
    // A real verdict from the bundled Go hostcheck engine (one of the three).
    await expect(
      page.getByText(/Your PC can host|A little setup needed|This PC can't host yet/),
    ).toBeVisible({ timeout: 25_000 });
    // Real hardware detail is surfaced (this box has a discrete GPU).
    await expect(page.getByText(/VRAM/)).toBeVisible();
  } finally {
    await app.close();
  }
});

test("device-auth sign-in is real end-to-end (no simulation)", async () => {
  const { app, page } = await launchApp({ forceReady: true });
  try {
    await gotoDashboard(page);
    await expect(page.getByText("Sign in to see your real earnings and payouts.")).toBeVisible();
    await signIn(page);
    // The app polled /device/token, minted a real nh_live_ key, and refreshed the
    // account — now it offers enrollment (signed in, machine not yet a host).
    await expect(page.getByText("Enroll this machine to start earning")).toBeVisible({ timeout: 20_000 });
  } finally {
    await app.close();
  }
});

test("earnings come from the real control plane (zeros, no billed usage yet)", async () => {
  const { app, page } = await launchApp({ forceReady: true });
  try {
    await gotoDashboard(page);
    await signIn(page);
    await expect(page.getByText("Enroll this machine to start earning")).toBeVisible({ timeout: 20_000 });
    // Earnings panel reflects the real GET /v1/hosts/{id}/earnings (empty => $0).
    await expect(page.getByText("This week")).toBeVisible();
    await expect(page.getByText("All-time")).toBeVisible();
    await expect(page.getByText(/you keep 65%/)).toBeVisible();
    await expect(page.getByText("$0.00").first()).toBeVisible();
  } finally {
    await app.close();
  }
});

test("enroll creates a REAL host and the app reflects it", async () => {
  const { app, page } = await launchApp({ forceReady: true });
  try {
    await gotoDashboard(page);
    await signIn(page);
    await page.getByRole("button", { name: "Enroll this machine" }).click();
    // createHost hit POST /v1/hosts for real; refreshAccount now shows the host.
    await expect(page.getByText(/Signed in ·/)).toBeVisible({ timeout: 20_000 });
  } finally {
    await app.close();
  }
});

test("thermal settings persist across a restart (real on-disk store)", async () => {
  // Same user-data dir across two launches to prove persistence, not a mock.
  const first = await launchApp({ forceReady: true });
  const ud = first.userDataDir;
  try {
    await gotoDashboard(first.page);
    const box = first.page.locator('input[type="checkbox"]').first();
    await expect(box).toBeChecked(); // auto-resume defaults on
    await box.uncheck();
    await first.page.waitForTimeout(500); // let setThermal flush to settings.json
  } finally {
    await first.app.close();
  }

  const second = await launchApp({ forceReady: true, userDataDir: ud });
  try {
    await gotoDashboard(second.page);
    await expect(second.page.locator('input[type="checkbox"]').first()).not.toBeChecked();
  } finally {
    await second.app.close();
  }
});

test("a host created out-of-band appears in the app (backend is the source of truth)", async () => {
  const { app, page } = await launchApp({ forceReady: true });
  try {
    await gotoDashboard(page);
    const acct = await signIn(page);
    // Create a host via the API (as if from another device), then the app's
    // periodic refresh must surface it — proving the UI mirrors real backend state.
    await createHost(orchState().cpUrl, acct, `oob-${Date.now().toString().slice(-6)}`);
    await expect(page.getByText(/Signed in ·/)).toBeVisible({ timeout: 90_000 });
  } finally {
    await app.close();
  }
});
