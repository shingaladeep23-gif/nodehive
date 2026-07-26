// Provisioning the agent config — the job the Linux installer does, done by the
// desktop app on Windows. The agent itself NEVER writes this file (config.go's
// rule); we (the "installer") write it, then start the agent, which reads it,
// sees no stored identity, and registers with the enrollment token.

import { mkdirSync, writeFileSync } from "node:fs";
import { hostname, userInfo } from "node:os";
import { join } from "node:path";

/** Mirror of config.DefaultStateDir()/DefaultConfigPath() for win32. */
export function stateDir(): string {
  if (process.platform === "win32") {
    return join(process.env.ProgramData || "C:\\ProgramData", "NodeHive");
  }
  return "/var/lib/nodehive";
}

export function configPath(): string {
  return process.platform === "win32" ? join(stateDir(), "agent.yaml") : "/etc/nodehive/agent.yaml";
}

/**
 * Derive a control-plane-valid host name ([a-z0-9-], 1-63) from the machine name.
 * e.g. "Deep's Laptop!" -> "deep-s-laptop".
 */
export function suggestHostName(): string {
  const raw = hostname() || userInfo().username || "nodehive-host";
  const slug = raw
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 63)
    .replace(/-+$/g, "");
  return slug || "my-nodehive-host";
}

/**
 * Write the minimal agent.yaml. GPUs are intentionally omitted — the agent's
 * runWindows fills them from live gpudetect at startup (the self-serve posture).
 * Throws (e.g. EACCES) when the target dir isn't writable without elevation; the
 * caller surfaces that as "run as administrator / reinstall".
 */
export function writeAgentConfig(controlPlaneUrl: string, enrollmentToken: string): string {
  const dir = stateDir();
  mkdirSync(dir, { recursive: true });
  const path = configPath();
  // Single-quote the Windows path so backslashes stay literal in YAML.
  const yaml =
    `# Written by NodeHive Host at enrollment. Do not edit by hand.\n` +
    `control_plane_url: ${controlPlaneUrl}\n` +
    `enrollment_token: ${enrollmentToken}\n` +
    `state_dir: '${dir}'\n`;
  writeFileSync(path, yaml, { mode: 0o600 });
  return path;
}
