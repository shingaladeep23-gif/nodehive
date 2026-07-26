// The only bridge between the isolated renderer and the main process. No Node
// APIs are exposed to the page — just this typed, allow-listed surface.

import { contextBridge, ipcRenderer } from "electron";
import { IPC, type HostBridge, type HostStatus, type ThermalSettings } from "../shared/ipc.js";

const bridge: HostBridge = {
  getStatus: () => ipcRenderer.invoke(IPC.getStatus),
  start: () => ipcRenderer.invoke(IPC.startHosting),
  pause: () => ipcRenderer.invoke(IPC.pauseHosting),
  resume: () => ipcRenderer.invoke(IPC.resumeHosting),
  runCompatCheck: () => ipcRenderer.invoke(IPC.runCompatCheck),
  setThermal: (next: Partial<ThermalSettings>) => ipcRenderer.invoke(IPC.setThermal, next),
  enroll: () => ipcRenderer.invoke(IPC.enrollMachine),
  startLogin: () => ipcRenderer.invoke(IPC.startLogin),
  logout: () => ipcRenderer.invoke(IPC.logout),
  openExternal: (url: string) => ipcRenderer.invoke(IPC.openExternal, url),
  quit: () => ipcRenderer.invoke(IPC.quit),
  onStatus: (cb: (s: HostStatus) => void) => {
    const handler = (_e: unknown, s: HostStatus) => cb(s);
    ipcRenderer.on(IPC.statusChanged, handler);
    return () => ipcRenderer.removeListener(IPC.statusChanged, handler);
  },
};

contextBridge.exposeInMainWorld("nodehive", bridge);
