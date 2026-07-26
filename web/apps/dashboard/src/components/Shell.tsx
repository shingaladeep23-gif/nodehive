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
import { Banner, HiveBackdrop, Logo, Spinner, cn } from "@nodehive/ui";
import { useAuth } from "../lib/auth";

type IconType = ComponentType<{ className?: string }>;

/** Sidebar / mobile nav entry: gradient active rail + accent icon. */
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
          "group relative flex items-center rounded-lg transition-colors duration-150",
          compact ? "size-9 justify-center" : "gap-2.5 px-3 py-2 text-sm",
          isActive
            ? "bg-panel-2 font-medium text-fg"
            : "text-muted hover:bg-panel-2/60 hover:text-fg",
        )
      }
    >
      {({ isActive }) => (
        <>
          {!compact && (
            <span
              aria-hidden
              className={cn(
                "nh-gradient-bg-3 absolute inset-y-1.5 left-0 w-0.5 rounded-full transition-opacity duration-150",
                isActive ? "opacity-100" : "opacity-0",
              )}
            />
          )}
          <Icon
            className={cn(
              "size-4 shrink-0 transition-colors",
              isActive ? "text-accent" : "text-faint group-hover:text-muted",
            )}
          />
          {!compact && children}
        </>
      )}
    </NavLink>
  );
}

export function Shell() {
  const { me, signout } = useAuth();
  const loc = useLocation();

  if (me === null) {
    return <Spinner label="loading console…" className="min-h-screen" />;
  }
  if (!me.authenticated) {
    return <Navigate to="/signin" state={{ from: loc.pathname }} replace />;
  }

  return (
    <div className="flex min-h-screen">
      <HiveBackdrop />

      <aside className="fixed inset-y-0 z-20 flex w-60 flex-col border-r border-line bg-panel/55 backdrop-blur-xl max-md:hidden">
        <div className="flex h-16 items-center border-b border-line px-5">
          <Logo />
        </div>
        <nav className="flex-1 space-y-0.5 overflow-y-auto p-3" aria-label="Console">
          <NavItem to="/instances" icon={Server}>Instances</NavItem>
          <NavItem to="/ssh-keys" icon={Terminal}>SSH keys</NavItem>
          <NavItem to="/api-keys" icon={KeyRound}>API keys</NavItem>
          <NavItem to="/billing" icon={CreditCard}>Billing</NavItem>
          <NavItem to="/hosts" icon={HardDrive}>My hosts</NavItem>
          {me.is_admin && (
            <>
              <div className="px-3 pb-1 pt-6 font-mono text-[10px] font-medium uppercase tracking-widest text-faint">
                Admin
              </div>
              <NavItem to="/admin/hosts" icon={ShieldCheck}>Fleet</NavItem>
              <NavItem to="/admin/billing" icon={ShieldCheck}>Billing runs</NavItem>
              <NavItem to="/admin/payouts" icon={ShieldCheck}>Payouts</NavItem>
              <NavItem to="/admin/roles" icon={ShieldCheck}>Roles</NavItem>
              <NavItem to="/admin/gateways" icon={ShieldCheck}>Gateways</NavItem>
            </>
          )}
        </nav>
        <div className="border-t border-line p-3">
          <div className="mb-2 flex items-center gap-2.5 px-3">
            <span
              aria-hidden
              className="nh-gradient-bg-3 grid size-7 shrink-0 place-items-center rounded-full font-mono text-[11px] font-semibold text-accent-fg"
            >
              {(me.email?.[0] ?? "?").toUpperCase()}
            </span>
            <span className="min-w-0 truncate font-mono text-[11px] text-muted" title={me.email}>
              {me.email}
            </span>
          </div>
          <button
            type="button"
            onClick={() => void signout().then(() => (window.location.href = "/signin"))}
            className="flex w-full cursor-pointer items-center gap-2.5 rounded-lg px-3 py-2 text-sm text-muted transition-colors hover:bg-panel-2/60 hover:text-fg"
          >
            <LogOut className="size-4 text-faint" /> Sign out
          </button>
        </div>
      </aside>

      <div className="min-w-0 flex-1 md:ml-60">
        {/* Mobile top bar */}
        <div className="sticky top-0 z-20 flex h-14 items-center justify-between border-b border-line bg-panel/70 px-4 backdrop-blur-xl md:hidden">
          <Logo />
          <nav className="flex items-center gap-1" aria-label="Console">
            <NavItem to="/instances" icon={Server} compact>Instances</NavItem>
            <NavItem to="/billing" icon={CreditCard} compact>Billing</NavItem>
            <NavItem to="/hosts" icon={HardDrive} compact>My hosts</NavItem>
            <NavItem to="/ssh-keys" icon={Terminal} compact>SSH keys</NavItem>
            <button
              type="button"
              aria-label="Sign out"
              onClick={() => void signout().then(() => (window.location.href = "/signin"))}
              className="grid size-9 cursor-pointer place-items-center rounded-lg text-muted transition-colors hover:bg-panel-2/60 hover:text-fg"
            >
              <LogOut className="size-4" />
            </button>
          </nav>
        </div>

        <main className="mx-auto max-w-5xl px-6 py-8 max-md:px-4">
          {!me.email_verified && (
            <Banner tone="warn" className="mb-6">
              Verify your email address to create instances — check your inbox for the link.
            </Banner>
          )}
          <Outlet />
        </main>
      </div>
    </div>
  );
}
