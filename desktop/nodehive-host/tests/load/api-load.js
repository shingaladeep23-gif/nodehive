// k6 load test for the control-plane endpoints the NodeHive Host app depends on.
// Two scenarios model the app's two real traffic patterns:
//   onboarding — the device-auth entry the app hits on sign-in (unauthenticated):
//                POST /v1/auth/device/start then a POST /v1/auth/device/token poll.
//   refresh    — the app's steady-state 60s account refresh (authenticated):
//                GET /v1/hosts + GET /v1/hosts/{id}/earnings, using a real minted
//                nh_live_ key. Only runs when NODEHIVE_API_KEY + HOST_ID are set
//                (tests/load/run.mjs mints them for you).
//
// The control plane must be started with a raised auth rate limit
// (NH_AUTH_RATE_PER_MIN); run.mjs does that.

import http from "k6/http";
import { check, sleep } from "k6";

const CP = __ENV.NODEHIVE_CP_URL || "http://localhost:8099";
const API_KEY = __ENV.NODEHIVE_API_KEY || "";
const HOST_ID = __ENV.NODEHIVE_HOST_ID || "";
const authed = API_KEY !== "" && HOST_ID !== "";

export const options = {
  scenarios: {
    onboarding: {
      executor: "ramping-vus",
      exec: "onboarding",
      startVUs: 0,
      stages: [
        { duration: "10s", target: 25 },
        { duration: "20s", target: 25 },
        { duration: "5s", target: 0 },
      ],
    },
    ...(authed
      ? {
          refresh: {
            executor: "constant-vus",
            exec: "refresh",
            vus: 15,
            duration: "35s",
            startTime: "0s",
          },
        }
      : {}),
  },
  thresholds: {
    // The whole point of a load test: keep it fast and correct under concurrency.
    http_req_failed: ["rate<0.01"],
    http_req_duration: ["p(95)<800"],
    "http_req_duration{ep:device_start}": ["p(95)<500"],
    "http_req_duration{ep:hosts}": ["p(95)<500"],
    "http_req_duration{ep:earnings}": ["p(95)<600"],
    checks: ["rate>0.99"],
  },
};

const JSON_HDR = { "Content-Type": "application/json" };

export function onboarding() {
  const health = http.get(`${CP}/healthz`, { tags: { ep: "healthz" } });
  check(health, { "healthz 200": (r) => r.status === 200 });

  const start = http.post(`${CP}/v1/auth/device/start`, null, { tags: { ep: "device_start" } });
  const ok = check(start, { "device/start 201": (r) => r.status === 201 });
  if (!ok) return;

  const deviceCode = start.json("device_code");
  const token = http.post(`${CP}/v1/auth/device/token`, JSON.stringify({ device_code: deviceCode }), {
    headers: JSON_HDR,
    tags: { ep: "device_token" },
  });
  // Unapproved code stays pending -> 202 (this is the app's poll before approval).
  check(token, { "device/token 202 pending": (r) => r.status === 202 });
  sleep(1);
}

export function refresh() {
  const params = { headers: { Authorization: `Bearer ${API_KEY}` } };
  const hosts = http.get(`${CP}/v1/hosts`, { ...params, tags: { ep: "hosts" } });
  check(hosts, { "hosts 200": (r) => r.status === 200 });

  const earnings = http.get(`${CP}/v1/hosts/${HOST_ID}/earnings`, { ...params, tags: { ep: "earnings" } });
  check(earnings, { "earnings 200": (r) => r.status === 200 });
  sleep(1);
}
