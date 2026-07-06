# NodeHive — Resume Project Brief

## Recommended entry (matches your resume format)

**NodeHive — Decentralized GPU Cloud Platform** | *Go, PostgreSQL, KVM/QEMU, libvirt, WireGuard, Linux, REST APIs*

- Architected and built a two-sided GPU rental platform (~13,000 lines of Go) where hosts contribute idle NVIDIA GPUs and customers rent SSH-accessible Ubuntu VMs with whole-GPU VFIO passthrough.
- Developed a control-plane monolith with 25 REST endpoints covering Argon2-based auth, API/SSH key management, an instance lifecycle state machine (REQUESTED → RUNNING → DESTROYED), a GPU scheduler with deterministic port allocation, and failure-recovery sweepers over PostgreSQL 16.
- Built a single-binary host agent using outbound-only HTTPS long-polling with idempotent VM create/delete pipelines — qcow2 copy-on-write overlays, cloud-init SSH key injection, crash-safe journaling, and reconcile-on-start against live libvirt state.
- Designed a WireGuard hub-and-spoke gateway with static per-host DNAT port blocks, enabling customers to SSH into VMs behind residential NATs with zero inbound connections to hosts.
- Enforced a frozen wire protocol via a mock-host fixture and 25 test files, including end-to-end and chaos suites gating every merge (signup → VM RUNNING → delete, retry paths, no-capacity handling, token revocation).

## Shorter 4-bullet version (if space is tight)

**NodeHive — Decentralized GPU Cloud Platform** | *Go, PostgreSQL, KVM/QEMU, libvirt, WireGuard, Linux*

- Built a GPU rental marketplace (~13K lines of Go): customers rent SSH-accessible Ubuntu VMs backed by whole-GPU VFIO passthrough on distributed consumer Linux hosts.
- Developed the control-plane API (25 endpoints) with Argon2 auth, instance state machine, GPU scheduler, and failure-recovery sweepers on PostgreSQL 16.
- Built the Go host agent with outbound-only long-polling, idempotent libvirt VM provisioning pipelines (qcow2 overlays, cloud-init), and crash-recovery reconciliation.
- Validated the system with end-to-end and chaos test suites against a mock host protocol fixture, covering retries, capacity exhaustion, and token revocation.

## Honesty notes (read before an interview)

- Safe to say: designed, implemented, and tested end-to-end against a protocol fixture (mockhived); the full control-plane path is exercised by automated e2e tests.
- Do NOT claim: production customers, live GPU delivery on real hardware, or revenue. The physical GPU → VM → SSH path is code-complete but has not yet been executed on real hardware (TE-1a pending).
- If asked "is it live?": "The control plane is fully built and e2e-tested; hardware validation of GPU passthrough is the current milestone."

## Interview talking points

- Why outbound-only agents: hosts sit behind residential NATs/firewalls; long-polling a commands queue avoids any inbound exposure.
- Why shell-outs to virsh instead of libvirt bindings: smallest working solution, easier to debug, matches D3 design decision.
- Idempotency: every agent command is retryable; CREATE cleans up fully on failure; reconciler compares libvirt reality vs control-plane expectation on restart.
- State machine + commands-table work queue (PENDING/ACKED/DONE/FAILED) instead of a message broker — one Postgres, no extra infra.
- Frozen wire contract: any protocol change requires same-PR updates to contracts, mock fixture, e2e suite, and docs.
