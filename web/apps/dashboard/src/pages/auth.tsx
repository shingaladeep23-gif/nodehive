import { type FormEvent, type ReactNode, useEffect, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { Banner, Button, Field, GLField, Input, Logo, SwarmField } from "@nodehive/ui";
import { api, ApiError } from "../lib/api";
import { useAuth } from "../lib/auth";

// Quiet flowfield backdrop on the auth screens, per DESIGN-SYSTEM B.3. This is
// deliberately the zero-dependency WebGL2 field, not the landing page's three.js
// hive map: the app is an Operate surface, and a sign-in screen has not earned
// 460 kB of scene library.
function AuthFrame({ title, subtitle, children }: { title: string; subtitle?: string; children: ReactNode }) {
  return (
    <div className="relative flex min-h-screen items-center justify-center overflow-hidden bg-canvas px-4 py-16">
      {/* Falls back to the Canvas-2D swarm when WebGL2 is unavailable, so it is
          never a blank box. The card sits on an opaque panel, so copy stays
          WCAG AA regardless. */}
      <div aria-hidden="true" className="pointer-events-none absolute inset-0">
        <GLField
          kind="flowfield"
          intensity={0.5}
          aria-hidden
          fallback={<SwarmField liveFraction={0.08} />}
        />
      </div>
      <div className="relative w-full max-w-sm">
        <div className="mb-8 flex flex-col items-center text-center">
          <Logo size={30} />
          <p className="mt-4 text-small text-muted">Raw GPU boxes. SSH in minutes.</p>
        </div>
        <div className="rounded-panel border border-line bg-panel p-7">
          <h1 className="mb-1 text-center text-h2 font-medium tracking-[-0.015em] text-ink">{title}</h1>
          {subtitle ? (
            <p className="mb-6 text-center text-small text-muted">{subtitle}</p>
          ) : (
            <div className="mb-6" />
          )}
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
        <Field label="Email" htmlFor="email">
          <Input
            id="email"
            type="email"
            required
            autoComplete="email"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
          />
        </Field>
        <Field label="Password" htmlFor="password">
          <Input
            id="password"
            type="password"
            required
            autoComplete="current-password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </Field>
        <Button type="submit" variant="primary" size="lg" loading={busy} className="w-full">
          Sign in
        </Button>
      </form>
      <p className="mt-6 text-center text-small text-muted">
        New here?{" "}
        <Link className="text-amber-ink hover:underline" to="/signup">
          Create an account
        </Link>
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
        <Field label="Email" htmlFor="email">
          <Input
            id="email"
            type="email"
            required
            autoComplete="email"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
          />
        </Field>
        <Field label="Password" htmlFor="password" helper="At least 10 characters.">
          <Input
            id="password"
            type="password"
            required
            autoComplete="new-password"
            minLength={10}
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </Field>
        <Button type="submit" variant="primary" size="lg" loading={busy} className="w-full">
          Sign up
        </Button>
      </form>
      <p className="mt-6 text-center text-small text-muted">
        Already have an account?{" "}
        <Link className="text-amber-ink hover:underline" to="/signin">
          Sign in
        </Link>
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
      {state === "working" && <p className="text-center text-small text-muted">Verifying...</p>}
      {state === "ok" && (
        <>
          <Banner tone="ok">Your email is verified. You can create instances now.</Banner>
          <Link to="/instances" className="mt-4 block text-center text-small text-amber-ink hover:underline">
            Go to your instances
          </Link>
        </>
      )}
      {state === "bad" && (
        <Banner tone="danger">That link is invalid or expired. Sign in and request a new one.</Banner>
      )}
    </AuthFrame>
  );
}

/** /activate: device-authorization approval (M4A-3). Type the pairing code the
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
      <h1 className="mb-2 text-h1 font-medium tracking-[-0.02em] text-ink">Connect a device</h1>
      <p className="mb-6 text-small text-muted">
        Enter the pairing code shown by the NodeHive app on your machine.
      </p>
      {done ? (
        <Banner tone="ok">Device approved. You can return to the app. It will continue on its own.</Banner>
      ) : (
        <form onSubmit={submit} className="space-y-4 rounded-card border border-line bg-panel p-6">
          {error && <Banner tone="danger">{error}</Banner>}
          <Field label="Pairing code" htmlFor="code">
            <Input
              id="code"
              required
              placeholder="XXXX-XXXX"
              autoComplete="off"
              className="font-mono"
              value={code}
              onChange={(e) => setCode(e.target.value.toUpperCase())}
            />
          </Field>
          <Button type="submit" variant="primary" loading={busy}>
            Approve device
          </Button>
        </form>
      )}
    </div>
  );
}
