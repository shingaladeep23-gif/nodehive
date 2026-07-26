// Control-plane test helpers: create a REAL verified account and approve the
// device-login code the app displays. This is exactly what a host does in the
// dashboard browser — done here over the real REST API so the Electron app's
// device-auth poll completes for real.

import { readFileSync } from "node:fs";

async function j(res: Response): Promise<any> {
  try {
    return await res.json();
  } catch {
    return null;
  }
}

/** Extract the newest email verification token the API logged to the mail file. */
function lastVerifyToken(mailFile: string): string | null {
  const body = readFileSync(mailFile, "utf8");
  const matches = [...body.matchAll(/token=([A-Za-z0-9._-]+)/g)];
  return matches.length ? matches[matches.length - 1][1] : null;
}

export interface Account {
  email: string;
  cookie: string; // nh_session=...
}

/** Sign up + verify email + log in; returns the session cookie for approvals. */
export async function newVerifiedAccount(cpUrl: string, mailFile: string): Promise<Account> {
  const email = `e2e_${Date.now()}_${Math.floor(Math.random() * 1e6)}@test.local`;
  const password = "a-very-long-password";

  const su = await fetch(`${cpUrl}/v1/auth/signup`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ email, password }),
  });
  if (su.status !== 201) throw new Error(`signup failed: ${su.status}`);

  // Give the LogMailer a beat to flush, then verify.
  let token: string | null = null;
  for (let i = 0; i < 20 && !token; i++) {
    await new Promise((r) => setTimeout(r, 150));
    try {
      token = lastVerifyToken(mailFile);
    } catch {
      /* file not written yet */
    }
  }
  if (!token) throw new Error("no verification token captured in mail file");
  const v = await fetch(`${cpUrl}/v1/auth/verify-email?token=${token}`);
  if (!v.ok) throw new Error(`verify-email failed: ${v.status}`);

  const li = await fetch(`${cpUrl}/v1/auth/login`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ email, password }),
  });
  if (!li.ok) throw new Error(`login failed: ${li.status}`);
  const setCookies = li.headers.getSetCookie?.() ?? [];
  const session = setCookies.map((c) => c.split(";")[0]).find((c) => c.startsWith("nh_session="));
  if (!session) throw new Error("no nh_session cookie from login");
  return { email, cookie: session };
}

/** Approve a device user_code (the dashboard "approve" action). */
export async function approveDevice(cpUrl: string, acct: Account, userCode: string): Promise<void> {
  const r = await fetch(`${cpUrl}/v1/auth/device/approve`, {
    method: "POST",
    headers: { "Content-Type": "application/json", Cookie: acct.cookie },
    body: JSON.stringify({ user_code: userCode }),
  });
  if (!r.ok) throw new Error(`device approve failed: ${r.status} ${JSON.stringify(await j(r))}`);
}

/** Create a host via API (used to assert the app reflects backend host state). */
export async function createHost(cpUrl: string, acct: Account, name: string): Promise<string> {
  // Mint a session-scoped API key path is unnecessary; hosts create accepts the
  // session cookie too (requireCustomer).
  const r = await fetch(`${cpUrl}/v1/hosts`, {
    method: "POST",
    headers: { "Content-Type": "application/json", Cookie: acct.cookie },
    body: JSON.stringify({ name, gpu_model: "RTX 4090" }),
  });
  if (r.status !== 201) throw new Error(`createHost failed: ${r.status}`);
  return (await j(r)).host_id;
}
