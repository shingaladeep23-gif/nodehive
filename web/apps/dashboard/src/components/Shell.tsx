import type { ComponentType, ReactNode } from "react";
import { Link, NavLink, Outlet, Navigate, useLocation } from "react-router-dom";
import {
  Activity,
  Banknote,
  Coins,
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
  end,
}: {
  to: string;
  icon: IconType;
  children?: ReactNode;
  compact?: boolean;
  /** Match this path exactly — needed for section roots like `/host`, which
   *  would otherwise stay active across every child route. */
  end?: boolean;
}) {
  return (
    <NavLink
      to={to}
      end={end}
      aria-label={compact && typeof children === "string" ? children : undefined}
      className={({ isActive }) =>
        cn(
          "group relative flex items-center rounded-control transition-colors duration-[var(--dur-fast)] ease-[var(--ease-expo)]",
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
                "absolute inset-y-1.5 left-0 w-0.5 rounded-pill bg-amber transition-opacity duration-[var(--dur-fast)]",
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

/**
 * The console serves two different people who are often the same person: the
 * one renting a GPU and the one lending one out. Rather than interleave both
 * jobs in a single nav, each gets its own front door and this switch moves
 * between them. Mode is derived from the URL, so a deep link lands in the
 * right console without any stored state.
 */
function ModeSwitch({ hosting }: { hosting: boolean }) {
  const seg = (active: boolean) =>
    cn(
      "flex items-center justify-center gap-1.5 rounded-control px-2 py-1.5 text-[12px] transition-colors duration-[var(--dur-fast)]",
      active ? "bg-panel font-medium text-ink" : "text-muted hover:text-ink",
    );
  return (
    <div
      className="mx-3 mb-5 grid grid-cols-2 gap-1 rounded-control bg-panel-2 p-1"
      role="group"
      aria-label="Console mode"
    >
      <Link to="/instances" aria-current={!hosting ? "page" : undefined} className={seg(!hosting)}>
        <Server className={cn("size-3.5", !hosting ? "text-amber-ink" : "text-faint")} />
        Renting
      </Link>
      <Link to="/host" aria-current={hosting ? "page" : undefined} className={seg(hosting)}>
        <HardDrive className={cn("size-3.5", hosting ? "text-amber-ink" : "text-faint")} />
        Hosting
      </Link>
    </div>
  );
}

export function Shell() {
  const { me, signout } = useAuth();
  const loc = useLocation();
  const hosting = loc.pathname.startsWith("/host");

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
          <ModeSwitch hosting={hosting} />
          {hosting ? (
            <NavGroup label="Hosting">
              <NavItem to="/host" icon={Activity} end>Overview</NavItem>
              <NavItem to="/host/machines" icon={HardDrive}>Machines</NavItem>
              <NavItem to="/host/earnings" icon={Coins}>Earnings</NavItem>
              <NavItem to="/host/payouts" icon={Banknote}>Payouts</NavItem>
            </NavGroup>
          ) : (
            <>
              <NavGroup label="Compute">
                <NavItem to="/instances" icon={Server}>Instances</NavItem>
              </NavGroup>
              <NavGroup label="Access">
                <NavItem to="/ssh-keys" icon={Terminal}>SSH keys</NavItem>
                <NavItem to="/api-keys" icon={KeyRound}>API keys</NavItem>
              </NavGroup>
              <NavGroup label="Account">
                <NavItem to="/billing" icon={CreditCard}>Billing</NavItem>
              </NavGroup>
            </>
          )}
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
            {hosting ? (
              <>
                <NavItem to="/host" icon={Activity} compact end>Overview</NavItem>
                <NavItem to="/host/machines" icon={HardDrive} compact>Machines</NavItem>
                <NavItem to="/host/earnings" icon={Coins} compact>Earnings</NavItem>
                <NavItem to="/instances" icon={Server} compact>Switch to renting</NavItem>
              </>
            ) : (
              <>
                <NavItem to="/instances" icon={Server} compact>Instances</NavItem>
                <NavItem to="/billing" icon={CreditCard} compact>Billing</NavItem>
                <NavItem to="/ssh-keys" icon={Terminal} compact>SSH keys</NavItem>
                <NavItem to="/host" icon={HardDrive} compact end>Switch to hosting</NavItem>
              </>
            )}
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
