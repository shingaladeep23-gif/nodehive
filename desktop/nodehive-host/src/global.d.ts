import type { HostBridge } from "../shared/ipc";

declare global {
  interface Window {
    nodehive: HostBridge;
  }
}

export {};
