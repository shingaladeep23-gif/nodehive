// Thin client for the same-origin /v1 API (session cookie auth).

export class ApiError extends Error {
  code: string;
  status: number;
  constructor(status: number, code: string, message: string) {
    super(message);
    this.code = code;
    this.status = status;
  }
}

async function req<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    credentials: "same-origin",
    headers: body !== undefined ? { "Content-Type": "application/json" } : undefined,
    body: body !== undefined ? JSON.stringify(body) : undefined,
  });
  const text = await res.text();
  let json: unknown = null;
  try {
    json = text ? JSON.parse(text) : null;
  } catch {
    /* non-JSON error page */
  }
  if (!res.ok) {
    const e = (json as { error?: { code?: string; message?: string } } | null)?.error;
    throw new ApiError(res.status, e?.code ?? "internal", e?.message ?? `request failed (${res.status})`);
  }
  return json as T;
}

export const api = {
  get: <T>(path: string) => req<T>("GET", path),
  post: <T>(path: string, body?: unknown) => req<T>("POST", path, body),
  put: <T>(path: string, body?: unknown) => req<T>("PUT", path, body),
  patch: <T>(path: string, body?: unknown) => req<T>("PATCH", path, body),
  del: <T>(path: string) => req<T>("DELETE", path),
};

// ---- resource types (mirror the /v1 handler payloads) ----

export interface Me {
  authenticated: boolean;
  account_id?: string;
  email?: string;
  is_admin?: boolean;
  role?: string;
  email_verified?: boolean;
}

export interface InstanceSummary {
  id: string;
  name: string | null;
  state: string;
  instance_type: string;
  ssh_port: number | null;
  host_reachable: boolean;
  created_at: string;
}

export interface InstanceDetail extends InstanceSummary {
  error_message: string | null;
  ssh_command: string | null;
  image_version: string | null;
  host_key_fingerprints: string[] | null;
  trusted: boolean;
  data_disk_gb: number | null;
  updated_at: string;
}

export interface InstanceType {
  id: string;
  gpu_model: string;
  vcpus: number;
  ram_mb: number;
  disk_gb: number;
  price_usd_hour: number;
  available_count: number;
}

export interface SSHKey {
  id: string;
  name: string;
  fingerprint: string;
  created_at: string;
}

export interface APIKey {
  id: string;
  name: string;
  last_used_at: string | null;
  created_at: string;
}

export interface SessionsResponse {
  instance_id: string;
  total_connected_seconds: number;
  sessions: {
    started_at: string;
    ended_at: string | null;
    duration_seconds: number;
    bytes_in: number;
    bytes_out: number;
    active: boolean;
    source: string;
  }[];
}

export interface Billing {
  credit_balance_usd: number;
  month_to_date_usd: number;
  spend_cap_usd: number | null;
  invoices: {
    period_start: string;
    period_end: string;
    gross_usd: number;
    credits_applied_usd: number;
    net_usd: number;
    status: string;
  }[];
}

export interface Payout {
  period_start: string;
  period_end: string;
  amount_usd: number;
  status: string;
  hold_reason: string | null;
  paid_at: string | null;
}

export interface HostRow {
  id: string;
  name: string;
  status: string;
  agent_version: string | null;
  last_heartbeat_at: string | null;
  host_reachable: boolean;
  active_instances: number;
  created_at: string;
}

export interface HostEarnings {
  host_id: string;
  host_share_pct: number;
  total_share_usd: number;
  weeks: {
    period_start: string;
    period_end: string;
    gpu_seconds: number;
    gross_usd: number;
    host_share_usd: number;
  }[];
}

export interface AdminHost {
  id: string;
  name: string;
  status: string;
  instance_type: string;
  port_block_start: number;
  disk_budget_gb: number;
  agent_version: string | null;
  wg_pubkey: string | null;
  last_heartbeat_at: string | null;
  wg_handshake_age_s: number | null;
  disk_free_gb: number | null;
  disk_total_gb: number | null;
  preflight_errors: string[];
  drift: { kind: string; instance_id?: string }[];
  images_ok: string[];
  gpus: { pci_address: string; model: string; status: string }[];
  active_instances: number;
  host_reachable: boolean;
  attested_ok: boolean | null;
  quarantined_at: string | null;
  payout_hold: boolean | null;
  reputation: number | null;
  owner_email?: string | null;
}

export interface AdminBilling {
  period_start: string;
  period_end: string;
  total_usd: number;
  lines: {
    account_id: string;
    email: string;
    instance_id: string;
    billable_seconds: number;
    credited_seconds: number;
    price_usd_hour: number;
    amount_usd: number;
    computed_at: string;
  }[];
}

export interface AdminPayouts {
  period_start: string;
  total_usd: number;
  payouts: {
    account_id: string;
    email: string;
    amount_usd: number;
    status: string;
    hold_reason: string | null;
    payout_method: string | null;
  }[];
}

export interface AdminRole {
  account_id: string;
  email: string;
  role: string;
}

export interface AdminGateway {
  id: string;
  name: string;
  region: string | null;
  public_host: string;
  last_seen_at: string | null;
  hosts: number;
  active_connections: number;
}
