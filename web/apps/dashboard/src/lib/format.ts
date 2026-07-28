// Mirrors the Go helpers: shortID + AGE strings (R-27: age, never "uptime").

export function shortID(id: string): string {
  const clean = id.replaceAll("-", "");
  return "nh-" + clean.slice(0, 8);
}

export function ageStr(from: string | Date): string {
  const ms = Date.now() - new Date(from).getTime();
  const min = ms / 60000;
  if (min < 1) return "moments";
  if (min < 60) return `${Math.floor(min)}m`;
  const h = min / 60;
  if (h < 48) return `${Math.floor(h)}h ${Math.floor(min) % 60}m`;
  return `${Math.floor(h / 24)}d`;
}

export function usd(n: number): string {
  return n.toLocaleString("en-US", { style: "currency", currency: "USD" });
}

export function dateRange(start: string, end: string): string {
  const f = (s: string) => new Date(s).toLocaleDateString("en-US", { month: "short", day: "numeric" });
  return `${f(start)} to ${f(end)}`;
}

export function duration(totalSeconds: number): string {
  const h = Math.floor(totalSeconds / 3600);
  const m = Math.floor((totalSeconds % 3600) / 60);
  if (h > 0) return `${h}h ${m}m`;
  if (m > 0) return `${m}m`;
  return `${totalSeconds}s`;
}

export function bytes(n: number): string {
  if (n >= 1 << 30) return (n / (1 << 30)).toFixed(1) + " GiB";
  if (n >= 1 << 20) return (n / (1 << 20)).toFixed(1) + " MiB";
  if (n >= 1 << 10) return (n / (1 << 10)).toFixed(1) + " KiB";
  return n + " B";
}
