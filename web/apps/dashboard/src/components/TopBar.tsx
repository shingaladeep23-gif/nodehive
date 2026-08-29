import { Fragment, useEffect, useState } from "react";
import { Link, useLocation } from "react-router-dom";
import { ChevronRight } from "lucide-react";
import { shortID } from "../lib/format";

// Route segment -> human label. Kept in sync with the router in App.tsx.
const SEG_LABEL: Record<string, string> = {
  instances: "Instances",
  "ssh-keys": "SSH keys",
  "api-keys": "API keys",
  billing: "Billing",
  host: "Hosting",
  hosts: "Machines",
  machines: "Machines",
  earnings: "Earnings",
  payouts: "Payouts",
  admin: "Admin",
  new: "New",
  activate: "Connect device",
};

// Literal segments that sit where a dynamic id would otherwise be expected.
// Without this, /instances/new renders as the crumb "nh-new".
const LITERAL_CHILD = new Set(["new"]);

const ADMIN_LABEL: Record<string, string> = {
  hosts: "Fleet",
  billing: "Billing runs",
  payouts: "Payouts",
  roles: "Roles",
  gateways: "Gateways",
};

const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-/i;

interface Crumb {
  label: string;
  to?: string;
}

// Turn the current pathname into an ordered crumb trail. Dynamic ids collapse
// to a short "nh-xxxxxxxx" label; unknown segments pass through verbatim.
function crumbsFor(pathname: string): Crumb[] {
  const segs = pathname.split("/").filter(Boolean);
  if (segs.length === 0) return [{ label: "Instances", to: "/instances" }];

  const out: Crumb[] = [];
  let acc = "";
  segs.forEach((seg, i) => {
    acc += `/${seg}`;
    const parent = segs[i - 1];
    let label: string;
    const idParent = parent === "instances" || parent === "hosts" || parent === "machines";
    if (parent === "admin") label = ADMIN_LABEL[seg] ?? seg;
    else if (LITERAL_CHILD.has(seg)) label = SEG_LABEL[seg] ?? seg;
    else if (UUID_RE.test(seg) || idParent) label = shortID(seg);
    else label = SEG_LABEL[seg] ?? seg;
    const isLast = i === segs.length - 1;
    out.push({ label, to: isLast ? undefined : acc });
  });
  return out;
}

// Desktop top bar: breadcrumb trail on the left, a quiet environment/session
// indicator on the right. Instrument-grade, hairline only.
export function TopBar() {
  const loc = useLocation();
  const crumbs = crumbsFor(loc.pathname);
  const [host, setHost] = useState("");

  useEffect(() => {
    setHost(window.location.host);
  }, []);

  return (
    <div className="sticky top-0 z-10 hidden h-14 items-center justify-between border-b border-line bg-panel px-8 md:flex">
      <nav aria-label="Breadcrumb" className="min-w-0">
        <ol className="flex items-center gap-1.5 text-small">
          {crumbs.map((c, i) => (
            <Fragment key={i}>
              {i > 0 && (
                <ChevronRight className="size-3.5 shrink-0 text-faint" aria-hidden="true" />
              )}
              {c.to ? (
                <Link
                  to={c.to}
                  className="truncate text-muted transition-colors hover:text-ink"
                >
                  {c.label}
                </Link>
              ) : (
                <span className="truncate font-medium text-ink" aria-current="page">
                  {c.label}
                </span>
              )}
            </Fragment>
          ))}
        </ol>
      </nav>
      <div
        className="flex shrink-0 items-center gap-2 font-mono text-[11px] text-faint"
        title="Console session, connected to the same-origin API"
      >
        <span aria-hidden="true" className="size-1.5 rounded-pill bg-ok soft-pulse" />
        <span className="max-lg:hidden">{host || "console"}</span>
      </div>
    </div>
  );
}
