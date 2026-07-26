import { writeFileSync, rmSync } from "node:fs";
import { boot } from "./orchestrator";
import { statePath } from "./state";

// Boot a real orchestrator once for the whole suite; return the teardown.
export default async function globalSetup() {
  const orch = await boot();
  writeFileSync(statePath, JSON.stringify({ cpUrl: orch.cpUrl, mailFile: orch.mailFile }));
  process.env.NODEHIVE_CP_URL = orch.cpUrl;
  process.env.NODEHIVE_MAIL_FILE = orch.mailFile;
  return async () => {
    orch.stop();
    rmSync(statePath, { force: true });
  };
}
