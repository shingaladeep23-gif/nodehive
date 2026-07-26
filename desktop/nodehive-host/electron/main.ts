import { join } from "node:path";
import { app, BrowserWindow, ipcMain, Menu, nativeImage, shell, Tray } from "electron";
import electronUpdater from "electron-updater";
import { AgentSupervisor } from "./agent.js";
import { ServiceController } from "./service.js";
import { ThermalGuard } from "./thermal.js";
import { ControlPlane, EMPTY_EARNINGS, SIGNED_OUT } from "./cpclient.js";
import { Store } from "./store.js";
import { suggestHostName, writeAgentConfig } from "./enroll.js";
import {
  IPC,
  type HostStatus,
  type HostingState,
  type LoginChallenge,
  type PauseReason,
  type ThermalSettings,
} from "../shared/ipc.js";

const { autoUpdater } = electronUpdater;

// Single-instance: focus the existing window instead of opening a second app.
if (!app.requestSingleInstanceLock()) app.quit();

const isDev = !app.isPackaged;

// Test-only hooks (E2E). These do NOT change product behavior or any button —
// they only inject the two things a CI/test box can't provide: a running Vite
// server and an Hyper-V-capable GPU. Everything else (auth, enroll, earnings,
// hosting) stays fully real against the live control plane.
//   NODEHIVE_LOAD_DIST=1  -> load the built renderer (dist/) instead of Vite.
//   NODEHIVE_E2E_READY=1  -> treat the compat verdict as READY so the dashboard
//                            renders (the real check still runs and is shown).
const e2eLoadDist = process.env.NODEHIVE_LOAD_DIST === "1";
const e2eForceReady = process.env.NODEHIVE_E2E_READY === "1";

// ---- host state ----------------------------------------------------------

const DEFAULT_THERMAL: ThermalSettings = { pauseAtC: 83, resumeAtC: 72, autoResume: true };

const status: HostStatus = {
  state: "stopped",
  pauseReason: null,
  thermal: null,
  settings: DEFAULT_THERMAL,
  earnings: EMPTY_EARNINGS,
  account: SIGNED_OUT,
  ready: false,
  agentVersion: null,
  appVersion: app.getVersion(),
};

// Two hosting engines with the same event surface: a console child (dev, no
// admin) and the LocalSystem service (production). `lifecycle` is whichever one
// is active; `agent` is always used for the unelevated compat check + version.
const agent = new AgentSupervisor();
const service = new ServiceController();
let lifecycle: AgentSupervisor | ServiceController = agent;
const guard = new ThermalGuard(status.settings);

// Initialized on app-ready (Store needs app.getPath).
let store: Store;
let cp: ControlPlane;
let loginTimer: NodeJS.Timeout | null = null;

let win: BrowserWindow | null = null;
let tray: Tray | null = null;
let quitting = false;
// Remembered from the last compatibility check so enrollment can advertise the
// GPU (descriptive only; the agent reports authoritative inventory at register).
let lastGpuModel = "";

function setState(state: HostingState, reason: PauseReason | null = null): void {
  status.state = state;
  status.pauseReason = reason;
  broadcast();
  updateTray();
}

function send(channel: string, payload: unknown): void {
  // Async ticks (thermal poll, account refresh) can fire during quit, after the
  // window is torn down — guard against "Object has been destroyed".
  if (win && !win.isDestroyed() && !win.webContents.isDestroyed()) {
    win.webContents.send(channel, payload);
  }
}

function broadcast(): void {
  send(IPC.statusChanged, status);
}

// ---- hosting control (the state machine) ---------------------------------

function startHosting(): void {
  if (!status.ready) return;
  // Refuse to run while the machine is already hot.
  if (guard.isHot) {
    setState("paused", "thermal");
    return;
  }
  setState("starting");
  void lifecycle.start();
}

function pauseHosting(reason: PauseReason): void {
  if (status.state === "stopped") return;
  setState("pausing", reason);
  void lifecycle.stop();
  setState("paused", reason);
}

function resumeHosting(): void {
  if (status.state !== "paused") return;
  startHosting();
}

// Thermal guard -> hosting policy.
guard.on("sample", (s) => {
  status.thermal = s;
  broadcast();
});
guard.on("overheat", () => {
  if (status.state === "running" || status.state === "starting") {
    pauseHosting("thermal");
  }
});
guard.on("cooled", () => {
  if (status.state === "paused" && status.pauseReason === "thermal" && status.settings.autoResume) {
    resumeHosting();
  }
});

// Both engines emit the same events; only the active one fires. Wire identical
// handlers to each so the state machine is engine-agnostic.
const onStarted = () => {
  if (status.state === "starting") setState("running");
};
const onStopped = () => {
  if (status.state === "pausing") return; // pause handles its own transition
  setState("stopped");
};
const onLog = (line: string) => send(IPC.log, line);
for (const engine of [agent, service]) {
  engine.on("started", onStarted);
  engine.on("stopped", onStopped);
  engine.on("log", onLog);
}

// ---- account + earnings (real control-plane data) ------------------------

async function refreshAccount(): Promise<void> {
  if (!cp) return;
  try {
    const { account, earnings } = await cp.fetchAccount();
    status.account = account;
    status.earnings = earnings;
    broadcast();
  } catch {
    /* offline — keep last known values rather than zeroing them */
  }
}

/** Begin the device-auth flow; poll in the background until approved/expired. */
async function startLogin(): Promise<LoginChallenge> {
  const challenge = await cp.startLogin();
  if (loginTimer) clearInterval(loginTimer);
  loginTimer = setInterval(async () => {
    const outcome = await cp.pollLogin().catch(() => "pending" as const);
    if (outcome === "approved") {
      stopLoginPolling();
      await refreshAccount();
    } else if (outcome === "denied" || outcome === "expired") {
      stopLoginPolling();
    }
  }, 10_000);
  loginTimer.unref?.();
  return challenge;
}

function stopLoginPolling(): void {
  if (loginTimer) clearInterval(loginTimer);
  loginTimer = null;
}

/**
 * Enroll THIS machine as a host: create the host record (mints the enrollment
 * token), write the agent config the token lives in, then start the agent —
 * which reads the config, registers with the token, and begins heartbeating.
 */
async function enrollMachine(): Promise<{ ok: boolean; hostId?: string; error?: string }> {
  if (!status.account.signedIn) return { ok: false, error: "Sign in first." };
  if (!status.ready) return { ok: false, error: "Run the compatibility check first." };
  try {
    const name = suggestHostName();
    const { hostId, enrollmentToken } = await cp.createHost(name, lastGpuModel || "NVIDIA GPU");
    try {
      writeAgentConfig(store.get("controlPlaneUrl"), enrollmentToken);
    } catch {
      return {
        ok: false,
        error:
          "Couldn't write the agent config — reinstall, or run NodeHive Host as administrator once to enroll.",
      };
    }
    // Start the agent: it registers with the token and heartbeats. Reusing the
    // hosting state machine also arms the thermal guard.
    startHosting();
    // Reflect the new host as soon as the control plane records it.
    setTimeout(() => void refreshAccount(), 3000);
    void refreshAccount();
    return { ok: true, hostId };
  } catch (e) {
    return { ok: false, error: e instanceof Error ? e.message : "Enrollment failed." };
  }
}

// ---- window + tray -------------------------------------------------------

function createWindow(): void {
  win = new BrowserWindow({
    width: 1040,
    height: 760,
    minWidth: 880,
    minHeight: 620,
    show: false,
    backgroundColor: "#0a0a0f",
    title: "NodeHive Host",
    icon: join(app.getAppPath(), "build", "icon.ico"),
    webPreferences: {
      preload: join(import.meta.dirname, "preload.mjs"),
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: false, // preload needs Node to require the bridge; renderer stays isolated
    },
  });

  win.once("ready-to-show", () => win?.show());

  if (isDev && !e2eLoadDist) {
    void win.loadURL("http://localhost:5199");
  } else {
    void win.loadFile(join(app.getAppPath(), "dist", "index.html"));
  }

  // Close-to-tray: keep hosting alive when the window is closed.
  win.on("close", (e) => {
    if (!quitting) {
      e.preventDefault();
      win?.hide();
    }
  });
}

function updateTray(): void {
  if (!tray) return;
  const label =
    status.state === "running"
      ? "Hosting — active"
      : status.state === "paused"
        ? `Paused (${status.pauseReason ?? ""})`
        : "Not hosting";
  tray.setToolTip(`NodeHive Host · ${label}`);
  tray.setContextMenu(
    Menu.buildFromTemplate([
      { label, enabled: false },
      { type: "separator" },
      {
        label: "Open NodeHive Host",
        click: () => {
          win?.show();
          win?.focus();
        },
      },
      status.state === "running"
        ? { label: "Pause hosting", click: () => pauseHosting("user") }
        : { label: "Start hosting", enabled: status.ready, click: () => startHosting() },
      { type: "separator" },
      {
        label: app.isPackaged ? "Quit (hosting keeps running)" : "Quit (stops hosting)",
        click: () => {
          quitting = true;
          app.quit();
        },
      },
    ]),
  );
}

function createTray(): void {
  const icon = nativeImage.createFromPath(join(app.getAppPath(), "build", "icon.ico"));
  tray = new Tray(icon.isEmpty() ? nativeImage.createEmpty() : icon);
  tray.on("click", () => {
    win?.show();
    win?.focus();
  });
  updateTray();
}

// ---- IPC ------------------------------------------------------------------

function registerIpc(): void {
  ipcMain.handle(IPC.getStatus, () => status);
  ipcMain.handle(IPC.startHosting, () => {
    startHosting();
    return status;
  });
  ipcMain.handle(IPC.pauseHosting, () => {
    pauseHosting("user");
    return status;
  });
  ipcMain.handle(IPC.resumeHosting, () => {
    resumeHosting();
    return status;
  });
  ipcMain.handle(IPC.runCompatCheck, async () => {
    const result = await agent.runCompatCheck();
    status.ready = result.verdict === "READY" || e2eForceReady;
    status.agentVersion = await agent.version();
    lastGpuModel = result.gpu?.model ?? "";
    broadcast();
    updateTray();
    return result;
  });
  ipcMain.handle(IPC.enrollMachine, () => enrollMachine());
  ipcMain.handle(IPC.setThermal, (_e, next: Partial<ThermalSettings>) => {
    status.settings = { ...status.settings, ...next };
    guard.update(status.settings);
    store.set("thermal", status.settings);
    broadcast();
    return status;
  });
  ipcMain.handle(IPC.startLogin, () => startLogin());
  ipcMain.handle(IPC.logout, () => {
    cp.logout();
    stopLoginPolling();
    status.account = SIGNED_OUT;
    status.earnings = EMPTY_EARNINGS;
    broadcast();
    return status;
  });
  ipcMain.handle(IPC.openExternal, (_e, url: string) => {
    // Only allow https + the app's own scheme.
    if (/^https:\/\//i.test(url)) void shell.openExternal(url);
  });
  ipcMain.handle(IPC.quit, () => {
    quitting = true;
    app.quit();
  });
}

// ---- lifecycle ------------------------------------------------------------

app.on("second-instance", () => {
  win?.show();
  win?.focus();
});

app.whenReady().then(() => {
  store = new Store();
  status.settings = store.get("thermal");
  guard.update(status.settings);
  cp = new ControlPlane(
    store.get("controlPlaneUrl"),
    () => store.get("apiKey"),
    (key) => store.set("apiKey", key),
  );

  // Production: drive the LocalSystem service. Dev: console child (no admin).
  lifecycle = app.isPackaged ? service : agent;
  if (app.isPackaged) service.watch();

  registerIpc();
  createWindow();
  createTray();
  guard.start();

  // Real earnings/host status: fetch now and refresh periodically.
  void refreshAccount();
  const acctTimer = setInterval(() => void refreshAccount(), 60_000);
  acctTimer.unref?.();

  if (!isDev) {
    autoUpdater.autoDownload = true;
    autoUpdater.on("update-downloaded", () => autoUpdater.quitAndInstall(true, false));
    void autoUpdater.checkForUpdatesAndNotify();
  }

  app.on("activate", () => {
    if (BrowserWindow.getAllWindows().length === 0) createWindow();
  });
});

app.on("before-quit", () => {
  quitting = true;
  guard.stop();
  service.stopWatching();
  // Only the dev console child is tied to the app's lifetime. The production
  // service is a background service by design — quitting the app (or closing to
  // tray) must NOT trigger a UAC prompt or stop hosting. Use Pause for that.
  if (!app.isPackaged) agent.stop();
});

// Keep running in the tray when all windows are closed.
app.on("window-all-closed", () => {
  /* intentionally do not quit — tray keeps hosting alive */
});
