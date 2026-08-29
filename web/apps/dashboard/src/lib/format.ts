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

// Named month, never a numeric locale format: "04/07/2026" is 4 July to a host
// in Pune and 7 April to one in Austin, and the date we paid someone is not a
// thing to leave them guessing about.
export function dateStr(d: string | Date): string {
  return new Date(d).toLocaleDateString("en-US", {
    month: "short",
    day: "numeric",
    year: "numeric",
  });
}

export function dateTimeStr(d: string | Date): string {
  return new Date(d).toLocaleString("en-US", {
    month: "short",
    day: "numeric",
    year: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}

export function duration(totalSeconds: number): string {
  const h = Math.floor(totalSeconds / 3600);
  const m = Math.floor((totalSeconds % 3600) / 60);
  // A whole-hour total reads as "41h", not "41h 0m" — the trailing zero is
  // noise in a column of billed time.
  if (h > 0) return m > 0 ? `${h}h ${m}m` : `${h}h`;
  if (m > 0) return `${m}m`;
  return `${totalSeconds}s`;
}

export function bytes(n: number): string {
  if (n >= 1 << 30) return (n / (1 << 30)).toFixed(1) + " GiB";
  if (n >= 1 << 20) return (n / (1 << 20)).toFixed(1) + " MiB";
  if (n >= 1 << 10) return (n / (1 << 10)).toFixed(1) + " KiB";
  return n + " B";
}
