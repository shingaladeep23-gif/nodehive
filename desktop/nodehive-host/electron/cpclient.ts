// Control-plane client. This is how the desktop app "talks to a real engine" for
// account-level data: earnings and host status come from the SAME REST API the
// dashboard uses (contracts are frozen; we add no host-facing endpoints).
//
// Auth is the RFC-8628-style device flow (`/v1/auth/device/*`): the host approves
// a short code on nodehive.io and we receive a per-device, revocable `nh_live_`
// API key — the password never enters this app. That key then authorizes
// `GET /v1/hosts` and `GET /v1/hosts/{id}/earnings`.

import type { Account, Earnings, LoginChallenge } from "../shared/ipc.js";

interface HostRow {
  id: string;
  name: string;
  status: string;
  agent_version: string | null;
  host_reachable: boolean;
  active_instances: number;
}

interface EarningsResp {
  host_id: string;
  host_share_pct: number;
  total_share_usd: number;
  weeks: { period_start: string; gpu_seconds: number; gross_usd: number; host_share_usd: number }[];
}

export type PollOutcome = "pending" | "approved" | "denied" | "expired";

export const EMPTY_EARNINGS: Earnings = { thisWeekUsd: 0, totalUsd: 0, gpuHoursThisWeek: 0, sharePct: 65 };
export const SIGNED_OUT: Account = { signedIn: false, hostId: null, hostName: null, online: null };

export class ControlPlane {
  constructor(
    private baseUrl: string,
    private getKey: () => string | null,
    private onKey: (key: string | null) => void,
  ) {}

  private async req<T>(path: string, init?: RequestInit): Promise<{ status: number; body: T | null }> {
    const key = this.getKey();
    const res = await fetch(this.baseUrl + path, {
      ...init,
      headers: {
        "Content-Type": "application/json",
        ...(key ? { Authorization: `Bearer ${key}` } : {}),
        ...(init?.headers ?? {}),
      },
    });
    let body: T | null = null;
    try {
      body = (await res.json()) as T;
    } catch {
      /* empty/no body */
    }
    // A revoked/invalid key: drop it so the UI falls back to signed-out.
    if (res.status === 401) this.onKey(null);
    return { status: res.status, body };
  }

  // ---- device login -------------------------------------------------------

  private pendingDeviceCode: string | null = null;

  async startLogin(): Promise<LoginChallenge> {
    const { body } = await this.req<{
      device_code: string;
      user_code: string;
      verification_uri: string;
      expires_in: number;
    }>("/v1/auth/device/start", { method: "POST" });
    if (!body) throw new Error("could not start sign-in");
    this.pendingDeviceCode = body.device_code;
    return {
      userCode: body.user_code,
      verificationUri: body.verification_uri,
      expiresIn: body.expires_in,
    };
  }

  /** One poll of the device-token endpoint. On approval, stores the API key. */
  async pollLogin(): Promise<PollOutcome> {
    if (!this.pendingDeviceCode) return "expired";
    const { status, body } = await this.req<{ token?: string }>("/v1/auth/device/token", {
      method: "POST",
      body: JSON.stringify({ device_code: this.pendingDeviceCode }),
    });
    if (status === 200 && body?.token) {
      this.onKey(body.token);
      this.pendingDeviceCode = null;
      return "approved";
    }
    if (status === 202) return "pending";
    if (status === 403) {
      this.pendingDeviceCode = null;
      return "denied";
    }
    // 410 / 404 / anything else: treat as expired.
    this.pendingDeviceCode = null;
    return "expired";
  }

  cancelLogin(): void {
    this.pendingDeviceCode = null;
  }

  logout(): void {
    this.onKey(null);
    this.pendingDeviceCode = null;
  }

  // ---- enrollment ---------------------------------------------------------

  /**
   * Self-serve host creation. Mints the enrollment token the agent then uses to
   * register. `name` must match [a-z0-9-] (1-63). Throws with a host-friendly
   * message on the known 4xx cases (email unverified, quota, name conflict).
   */
  async createHost(name: string, gpuModel: string): Promise<{ hostId: string; enrollmentToken: string }> {
    const { status, body } = await this.req<{
      host_id?: string;
      enrollment_token?: string;
      message?: string;
    }>("/v1/hosts", { method: "POST", body: JSON.stringify({ name, gpu_model: gpuModel }) });

    if (status === 201 && body?.host_id && body.enrollment_token) {
      return { hostId: body.host_id, enrollmentToken: body.enrollment_token };
    }
    if (status === 401) throw new Error("Please sign in again.");
    if (status === 403) {
      throw new Error(
        body?.message ?? "Verify your email, or your host quota is reached — email hello@nodehive.io.",
      );
    }
    if (status === 409) throw new Error("That host name is already in use — try another.");
    throw new Error(body?.message ?? "Could not create the host. Try again in a moment.");
  }

  // ---- account data -------------------------------------------------------

  /** Resolve the host + its earnings for this signed-in account. */
  async fetchAccount(): Promise<{ account: Account; earnings: Earnings }> {
    if (!this.getKey()) return { account: SIGNED_OUT, earnings: EMPTY_EARNINGS };

    const hostsRes = await this.req<HostRow[]>("/v1/hosts");
    if (hostsRes.status === 401 || !hostsRes.body) {
      return { account: SIGNED_OUT, earnings: EMPTY_EARNINGS };
    }
    const hosts = hostsRes.body;
    if (hosts.length === 0) {
      // Signed in, but this machine isn't enrolled as a host yet.
      return {
        account: { signedIn: true, hostId: null, hostName: null, online: null },
        earnings: EMPTY_EARNINGS,
      };
    }
    // v1: one machine == one host. Pick the first (most recently created last).
    const host = hosts[0];
    const account: Account = {
      signedIn: true,
      hostId: host.id,
      hostName: host.name,
      online: host.host_reachable,
    };

    const earnRes = await this.req<EarningsResp>(`/v1/hosts/${host.id}/earnings`);
    if (!earnRes.body) return { account, earnings: { ...EMPTY_EARNINGS } };
    const e = earnRes.body;
    const week = e.weeks?.[0]; // weeks are DESC by period_start => [0] is current
    const pct = e.host_share_pct <= 1 ? e.host_share_pct * 100 : e.host_share_pct;
    return {
      account,
      earnings: {
        thisWeekUsd: week?.host_share_usd ?? 0,
        totalUsd: e.total_share_usd ?? 0,
        gpuHoursThisWeek: week ? week.gpu_seconds / 3600 : 0,
        sharePct: Math.round(pct),
      },
    };
  }
}
