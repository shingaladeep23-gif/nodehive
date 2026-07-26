import { tmpdir } from "node:os";
import { join } from "node:path";

// Where global-setup stashes the booted orchestrator's URL + mail file so the
// per-test launcher (a separate worker process) can read them.
export const statePath = join(tmpdir(), "nodehive-e2e-state.json");
