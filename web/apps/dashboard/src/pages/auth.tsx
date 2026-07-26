import { type FormEvent, type ReactNode, useEffect, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { Banner, Button, Field, HiveBackdrop, Logo } from "@nodehive/ui";
import { api, ApiError } from "../lib/api";
import { useAuth } from "../lib/auth";

function AuthFrame({ title, subtitle, children }: { title: string; subtitle?: string; children: ReactNode }) {
  return (
    <div className="relative flex min-h-screen items-center justify-center px-4 py-12">
      <HiveBackdrop />
      <div className="w-full max-w-sm">
        <div className="mb-7 flex flex-col items-center text-center">
          <Logo className="[&_svg]:size-9" />
          <p className="mt-4 text-[13px] text-muted">Raw GPU boxes. SSH in minutes.</p>
        </div>
        <div className="relative rounded-2xl border border-line bg-panel/70 p-7 shadow-pop backdrop-blur-xl">
          <div
            aria-hidden
            className="nh-gradient-bg-3 absolute inset-x-8 -top-px h-px opacity-70"
          />
          <h1 className="mb-1 text-center text-lg font-semibold tracking-tight text-fg">{title}</h1>
          {subtitle && <p className="mb-5 text-center text-[13px] text-muted">{subtitle}</p>}
          {!subtitle && <div className="mb-5" />}
          {children}
        </div>
      </div>
    </div>
  );
}

export function SignIn() {
  const nav = useNavigate();
  const { refresh } = useAuth();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await api.post("/v1/auth/login", { email, password });
      await refresh();
      nav("/instances", { replace: true });
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "sign-in failed");
    } finally {
      setBusy(false);
    }
  }

  return (
    <AuthFrame title="Sign in" subtitle="Welcome back to your console.">
      <form onSubmit={submit} className="space-y-4">
        {error && <Banner tone="danger">{error}</Banner>}
        <Field label="Email" type="email" required autoComplete="email" value={email} onChange={(e) => setEmail(e.target.value)} />
        <Field label="Password" type="password" required autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
        <Button type="submit" variant="primary" size="lg" loading={busy} className="w-full">
          Sign in
        </Button>
      </form>
      <p className="mt-5 text-center text-[13px] text-muted">
        New here? <Link className="text-accent hover:underline" to="/signup">Create an account</Link>
      </p>
    </AuthFrame>
  );
}

export function SignUp() {
  const nav = useNavigate();
  const { refresh } = useAuth();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (password.length < 10) {
      setError("password must be at least 10 characters");
      return;
    }
    setBusy(true);
    setError("");
    try {
      await api.post("/v1/auth/signup", { email, password });
      await refresh();
      nav("/instances", { replace: true });
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "sign-up failed");
    } finally {
      setBusy(false);
    }
  }

  return (
    <AuthFrame title="Create your account" subtitle="Spin up a whole-GPU box in minutes. No card to start.">
      <form onSubmit={submit} className="space-y-4">
        {error && <Banner tone="danger">{error}</Banner>}
        <Field label="Email" type="email" required autoComplete="email" value={email} onChange={(e) => setEmail(e.target.value)} />
        <Field
          label="Password"
          type="password"
          required
          autoComplete="new-password"
          minLength={10}
          hint="At least 10 characters."
          value={password}
          onChange={(e) => setPassword(e.target.value)}
        />
        <Button type="submit" variant="primary" size="lg" loading={busy} className="w-full">
          Sign up
        </Button>
      </form>
      <p className="mt-5 text-center text-[13px] text-muted">
        Already have an account? <Link className="text-accent hover:underline" to="/signin">Sign in</Link>
      </p>
    </AuthFrame>
  );
}

export function VerifyEmail() {
  const [params] = useSearchParams();
  const token = params.get("token") ?? "";
  const { refresh } = useAuth();
  const [state, setState] = useState<"working" | "ok" | "bad">("working");

  useEffect(() => {
    if (!token) {
      setState("bad");
      return;
    }
    api
      .get(`/v1/auth/verify-email?token=${encodeURIComponent(token)}`)
      .then(() => {
        setState("ok");
        void refresh();
      })
      .catch(() => setState("bad"));
  }, [token, refresh]);

  return (
    <AuthFrame title="Email verification">
      {state === "working" && <p className="text-center text-sm text-muted">Verifying…</p>}
      {state === "ok" && (
        <>
          <Banner tone="ok">Your email is verified. You can create instances now.</Banner>
          <Link to="/instances" className="mt-4 block text-center text-sm text-accent hover:underline">
            Go to your instances →
          </Link>
        </>
      )}
      {state === "bad" && (
        <Banner tone="danger">That link is invalid or expired. Sign in and request a new one.</Banner>
      )}
    </AuthFrame>
  );
}

/** /activate — device-authorization approval (M4A-3): type the pairing code the
 *  host app displayed. */
export function Activate() {
  const [code, setCode] = useState("");
  const [done, setDone] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await api.post("/v1/auth/device/approve", { user_code: code });
      setDone(true);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "approval failed");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="mx-auto max-w-md">
      <h1 className="mb-2 text-xl font-semibold tracking-tight">Connect a device</h1>
      <p className="mb-6 text-sm text-muted">
        Enter the pairing code shown by the NodeHive app on your machine.
      </p>
      {done ? (
        <Banner tone="ok">Device approved. You can return to the app — it will continue on its own.</Banner>
      ) : (
        <form onSubmit={submit} className="space-y-4 rounded-2xl border border-line bg-panel p-6">
          {error && <Banner tone="danger">{error}</Banner>}
          <Field
            label="Pairing code"
            mono
            required
            placeholder="XXXX-XXXX"
            autoComplete="off"
            value={code}
            onChange={(e) => setCode(e.target.value.toUpperCase())}
          />
          <Button type="submit" variant="primary" loading={busy}>
            Approve device
          </Button>
        </form>
      )}
    </div>
  );
}
