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

const navItem = ({ isActive }: { isActive: boolean }) =>
  cn(
    "flex items-center gap-2.5 rounded-lg px-3 py-2 text-sm transition-colors duration-100",
    isActive ? "bg-panel-2 font-medium text-fg" : "text-muted hover:bg-panel-2/60 hover:text-fg",
  );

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
      <aside className="fixed inset-y-0 flex w-56 flex-col border-r border-line bg-panel/50 max-md:hidden">
        <div className="flex h-14 items-center border-b border-line px-4">
          <Logo />
        </div>
        <nav className="flex-1 space-y-0.5 overflow-y-auto p-3" aria-label="Console">
          <NavLink to="/instances" className={navItem}>
            <Server className="size-4" /> Instances
          </NavLink>
          <NavLink to="/ssh-keys" className={navItem}>
            <Terminal className="size-4" /> SSH keys
          </NavLink>
          <NavLink to="/api-keys" className={navItem}>
            <KeyRound className="size-4" /> API keys
          </NavLink>
          <NavLink to="/billing" className={navItem}>
            <CreditCard className="size-4" /> Billing
          </NavLink>
          <NavLink to="/hosts" className={navItem}>
            <HardDrive className="size-4" /> My hosts
          </NavLink>
          {me.is_admin && (
            <>
              <div className="px-3 pb-1 pt-5 font-mono text-[10px] font-medium uppercase tracking-widest text-faint">
                Admin
              </div>
              <NavLink to="/admin/hosts" className={navItem}>
                <ShieldCheck className="size-4" /> Fleet
              </NavLink>
              <NavLink to="/admin/billing" className={navItem}>
                <ShieldCheck className="size-4" /> Billing runs
              </NavLink>
              <NavLink to="/admin/payouts" className={navItem}>
                <ShieldCheck className="size-4" /> Payouts
              </NavLink>
              <NavLink to="/admin/roles" className={navItem}>
                <ShieldCheck className="size-4" /> Roles
              </NavLink>
              <NavLink to="/admin/gateways" className={navItem}>
                <ShieldCheck className="size-4" /> Gateways
              </NavLink>
            </>
          )}
        </nav>
        <div className="border-t border-line p-3">
          <div className="truncate px-3 pb-2 font-mono text-[11px] text-faint" title={me.email}>
            {me.email}
          </div>
          <button
            type="button"
            onClick={() => void signout().then(() => (window.location.href = "/signin"))}
            className="flex w-full cursor-pointer items-center gap-2.5 rounded-lg px-3 py-2 text-sm text-muted transition-colors hover:bg-panel-2/60 hover:text-fg"
          >
            <LogOut className="size-4" /> Sign out
          </button>
        </div>
      </aside>

      <div className="min-w-0 flex-1 md:ml-56">
        {/* Mobile top bar */}
        <div className="flex h-14 items-center justify-between border-b border-line px-4 md:hidden">
          <Logo />
          <nav className="flex gap-1 font-mono text-[12px]">
            <NavLink to="/instances" className={navItem}>VMs</NavLink>
            <NavLink to="/billing" className={navItem}>$$</NavLink>
            <NavLink to="/ssh-keys" className={navItem}>keys</NavLink>
          </nav>
        </div>

        <main className="mx-auto max-w-5xl px-6 py-8">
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
