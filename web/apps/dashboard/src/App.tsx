import { BrowserRouter, Navigate, Outlet, Route, Routes, useParams } from "react-router-dom";
import { Spinner } from "@nodehive/ui";
import { AuthProvider, useAuth } from "./lib/auth";
import { Shell } from "./components/Shell";
import { Activate, SignIn, SignUp, VerifyEmail } from "./pages/auth";
import { InstancesPage } from "./pages/instances";
import { InstanceNewPage } from "./pages/instanceNew";
import { InstanceDetailPage } from "./pages/instanceDetail";
import { SSHKeysPage, APIKeysPage } from "./pages/keys";
import { BillingPage } from "./pages/billing";
import { HostsPage, HostDetailPage } from "./pages/hosts";
import { HostOverviewPage } from "./pages/hostOverview";
import { HostEarningsPage } from "./pages/hostEarnings";
import { HostPayoutsPage } from "./pages/hostPayouts";
import {
  AdminBillingPage,
  AdminGatewaysPage,
  AdminHostsPage,
  AdminPayoutsPage,
  AdminRolesPage,
} from "./pages/admin";

/** Carries the host id across the /hosts/:id -> /host/machines/:id move. */
function LegacyHostRedirect() {
  const { id } = useParams();
  return <Navigate to={`/host/machines/${id}`} replace />;
}

/** Admin surface is not advertised: non-admins get the redirect. */
function RequireAdmin() {
  const { me } = useAuth();
  if (me === null) {
    return (
      <div className="grid min-h-screen place-items-center text-muted">
        <Spinner size={22} label="Loading" />
      </div>
    );
  }
  if (!me.is_admin) return <Navigate to="/instances" replace />;
  return <Outlet />;
}

export function App() {
  return (
    <AuthProvider>
      <BrowserRouter>
        <Routes>
          <Route path="/signin" element={<SignIn />} />
          <Route path="/signup" element={<SignUp />} />
          <Route path="/verify-email" element={<VerifyEmail />} />

          <Route element={<Shell />}>
            <Route path="/" element={<Navigate to="/instances" replace />} />
            <Route path="/instances" element={<InstancesPage />} />
            <Route path="/instances/new" element={<InstanceNewPage />} />
            <Route path="/instances/:id" element={<InstanceDetailPage />} />
            <Route path="/ssh-keys" element={<SSHKeysPage />} />
            <Route path="/api-keys" element={<APIKeysPage />} />
            <Route path="/billing" element={<BillingPage />} />
            {/* Hosting has its own front door: a host and a renter are
                different jobs, even when they are the same person. */}
            <Route path="/host" element={<HostOverviewPage />} />
            <Route path="/host/machines" element={<HostsPage />} />
            <Route path="/host/machines/:id" element={<HostDetailPage />} />
            <Route path="/host/earnings" element={<HostEarningsPage />} />
            <Route path="/host/payouts" element={<HostPayoutsPage />} />
            {/* Pre-/host/* links stay working. */}
            <Route path="/hosts" element={<Navigate to="/host/machines" replace />} />
            <Route path="/hosts/:id" element={<LegacyHostRedirect />} />
            <Route path="/activate" element={<Activate />} />
            <Route element={<RequireAdmin />}>
              <Route path="/admin/hosts" element={<AdminHostsPage />} />
              <Route path="/admin/billing" element={<AdminBillingPage />} />
              <Route path="/admin/payouts" element={<AdminPayoutsPage />} />
              <Route path="/admin/roles" element={<AdminRolesPage />} />
              <Route path="/admin/gateways" element={<AdminGatewaysPage />} />
            </Route>
            <Route path="*" element={<Navigate to="/instances" replace />} />
          </Route>
        </Routes>
      </BrowserRouter>
    </AuthProvider>
  );
}
