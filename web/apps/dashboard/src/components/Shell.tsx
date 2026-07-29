import type { ComponentType, ReactNode } from "react";
import { NavLink, Outlet, Navigate, useLocation } from "react-router-dom";
import {
  CreditCard,
  KeyRound,
  LogOut,
  Server,
  ShieldCheck,
  Terminal,
  HardDrive,
} from "lucide-react";
import { Banner, Logo, Spinner, cn } from "@nodehive/ui";
import { useAuth } from "../lib/auth";
import { TopBar } from "./TopBar";

type IconType = ComponentType<{ className?: string }>;

// Sidebar / mobile nav entry: amber active rail + accent icon, hairline only.
function NavItem({
  to,
  icon: Icon,
  children,
  compact,
}: {
  to: string;
  icon: IconType;
  children?: ReactNode;
  compact?: boolean;
}) {
  return (
    <NavLink
      to={to}
      aria-label={compact && typeof children === "string" ? children : undefined}
      className={({ isActive }) =>
        cn(
          "group relative flex items-center rounded-control transition-colors duration-[var(--dur-base)] ease-[var(--ease-expo)]",
          compact ? "size-9 justify-center" : "gap-2.5 px-3 py-2 text-small",
          isActive
            ? "bg-panel-2 font-medium text-ink"
            : "text-muted hover:bg-panel-2 hover:text-ink",
        )
      }
    >
      {({ isActive }) => (
        <>
          {!compact && (
            <span
              aria-hidden="true"
              className={cn(
                "absolute inset-y-1.5 left-0 w-0.5 rounded-pill bg-amber transition-opacity duration-[var(--dur-base)]",
                isActive ? "opacity-100" : "opacity-0",
              )}
            />
          )}
          <Icon
            className={cn(
              "size-4 shrink-0 transition-colors",
              isActive ? "text-amber-ink" : "text-faint group-hover:text-muted",
            )}
          />
          {!compact && children}
        </>
      )}
    </NavLink>
  );
}

// A labelled cluster of nav items. The label is a quiet mono eyebrow so the
// sidebar reads as grouped sections, not a flat list.
function NavGroup({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="space-y-0.5">
      <div className="eyebrow px-3 pb-1.5 text-faint">{label}</div>
      {children}
    </div>
  );
}

export function Shell() {
  const { me, signout } = useAuth();
  const loc = useLocation();

  if (me === null) {
    return (
      <div className="grid min-h-screen place-items-center text-muted">
        <Spinner size={22} label="Loading console" />
      </div>
    );
  }
  if (!me.authenticated) {
    return <Navigate to="/signin" state={{ from: loc.pathname }} replace />;
  }

  const signOut = () => void signout().then(() => (window.location.href = "/signin"));

  return (
    <div className="flex min-h-screen bg-canvas">
      <aside className="fixed inset-y-0 z-20 flex w-64 flex-col border-r border-line bg-panel max-md:hidden">
        <div className="flex h-14 items-center border-b border-line px-5">
          <Logo />
        </div>
        <nav className="flex-1 space-y-6 overflow-y-auto px-3 py-5" aria-label="Console">
          <NavGroup label="Compute">
            <NavItem to="/instances" icon={Server}>Instances</NavItem>
          </NavGroup>
          <NavGroup label="Access">
            <NavItem to="/ssh-keys" icon={Terminal}>SSH keys</NavItem>
            <NavItem to="/api-keys" icon={KeyRound}>API keys</NavItem>
          </NavGroup>
          <NavGroup label="Account">
            <NavItem to="/billing" icon={CreditCard}>Billing</NavItem>
            <NavItem to="/hosts" icon={HardDrive}>My hosts</NavItem>
          </NavGroup>
          {me.is_admin && (
            <NavGroup label="Admin">
              <NavItem to="/admin/hosts" icon={ShieldCheck}>Fleet</NavItem>
              <NavItem to="/admin/billing" icon={ShieldCheck}>Billing runs</NavItem>
              <NavItem to="/admin/payouts" icon={ShieldCheck}>Payouts</NavItem>
              <NavItem to="/admin/roles" icon={ShieldCheck}>Roles</NavItem>
              <NavItem to="/admin/gateways" icon={ShieldCheck}>Gateways</NavItem>
            </NavGroup>
          )}
        </nav>
        <div className="border-t border-line p-3">
          <div className="mb-2 flex items-center gap-2.5 px-3">
            <span
              aria-hidden="true"
              className="grid size-7 shrink-0 place-items-center rounded-pill bg-amber font-mono text-[11px] font-semibold text-on-amber"
            >
              {(me.email?.[0] ?? "?").toUpperCase()}
            </span>
            <span className="min-w-0 truncate font-mono text-[11px] text-muted" title={me.email}>
              {me.email}
            </span>
          </div>
          <button
            type="button"
            onClick={signOut}
            className="flex w-full cursor-pointer items-center gap-2.5 rounded-control px-3 py-2 text-small text-muted transition-colors hover:bg-panel-2 hover:text-ink"
          >
            <LogOut className="size-4 text-faint" /> Sign out
          </button>
        </div>
      </aside>

      <div className="min-w-0 flex-1 md:ml-64">
        {/* Desktop breadcrumb + session indicator. */}
        <TopBar />

        {/* Mobile top bar */}
        <div className="sticky top-0 z-20 flex h-14 items-center justify-between border-b border-line bg-panel px-4 md:hidden">
          <Logo />
          <nav className="flex items-center gap-1" aria-label="Console">
            <NavItem to="/instances" icon={Server} compact>Instances</NavItem>
            <NavItem to="/billing" icon={CreditCard} compact>Billing</NavItem>
            <NavItem to="/hosts" icon={HardDrive} compact>My hosts</NavItem>
            <NavItem to="/ssh-keys" icon={Terminal} compact>SSH keys</NavItem>
            <button
              type="button"
              aria-label="Sign out"
              onClick={signOut}
              className="grid size-9 cursor-pointer place-items-center rounded-control text-muted transition-colors hover:bg-panel-2 hover:text-ink"
            >
              <LogOut className="size-4" />
            </button>
          </nav>
        </div>

        <main className="mx-auto max-w-6xl px-8 py-10 max-md:px-4">
          {!me.email_verified && (
            <Banner tone="warn" className="mb-6">
              Verify your email address to create instances. Check your inbox for the link.
            </Banner>
          )}
          <Outlet />
        </main>
      </div>
    </div>
  );
}
