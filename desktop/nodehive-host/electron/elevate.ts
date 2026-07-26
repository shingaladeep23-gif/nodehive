// Run a command elevated with a single UAC prompt. The app itself stays
// asInvoker (no UAC on launch); only privileged one-shots — installing/starting
// the LocalSystem agent service — elevate, on demand.
//
// We shell out to PowerShell's Start-Process -Verb RunAs, which raises the UAC
// consent dialog. If the host declines, Start-Process throws and we map it to
// ERROR_CANCELLED (1223) so the UI can say "you declined the prompt".

import { execFile } from "node:child_process";

export interface ElevateResult {
  ok: boolean;
  canceled: boolean;
  code: number | null;
}

/** psQuote wraps a value as a PowerShell single-quoted literal (doubling '). */
function psQuote(s: string): string {
  return `'${s.replace(/'/g, "''")}'`;
}

export function runElevated(exe: string, args: string[]): Promise<ElevateResult> {
  return new Promise((resolve) => {
    const fileArg = psQuote(exe);
    const argList = args.map(psQuote).join(",");
    const startArgs = argList ? `-ArgumentList ${argList} ` : "";
    // -PassThru returns the process so we can propagate its real exit code.
    const cmd =
      `$ErrorActionPreference='Stop'; try { ` +
      `$p = Start-Process -FilePath ${fileArg} ${startArgs}-Verb RunAs -Wait -PassThru; ` +
      `exit $p.ExitCode } catch { exit 1223 }`;
    execFile(
      "powershell.exe",
      ["-NoProfile", "-NonInteractive", "-Command", cmd],
      { windowsHide: true },
      (err) => {
        const code =
          err && typeof (err as NodeJS.ErrnoException & { code?: number }).code === "number"
            ? ((err as unknown as { code: number }).code)
            : err
              ? 1
              : 0;
        resolve({ ok: code === 0, canceled: code === 1223, code });
      },
    );
  });
}
