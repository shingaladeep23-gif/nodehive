# NodeHive — PROJECT STATE (single source of truth)
Maintained by: Coordinator. Last updated: 2026-06-10.
Every agent MUST read this before producing anything. Do not contradict it silently — flag conflicts explicitly in your deliverable.

## What we are building (V1, LOCKED)
A decentralized GPU cloud. Customers rent SSH-accessible GPU virtual machines that run on curated third-party Linux hosts (prosumer machines, not datacenters).

Customer experience (LOCKED):
1. Customer creates a GPU instance via dashboard/API.
2. Customer receives SSH access: `ssh ubuntu@gw.nodehive.io -p <port>` with their own key.
3. Customer uses the instance like a barebones EC2 GPU box.

Supply: curated, invited, KYC'd hosts. NOT permissionless. Founder talks to every V1 host.
Honesty posture (LOCKED): no confidentiality theater. Standard tier disclosure: "a skilled host could inspect a running VM — do not run data you cannot tolerate exposed." No SLA overpromising. Interruption semantics printed on the pricing page.

## Locked technical constraints
- Linux hosts only. NVIDIA GPUs only.
- KVM/QEMU + libvirt virtualization. Ubuntu 24.04 guest VMs.
- SSH key injection via cloud-init (NoCloud seed ISO, volume label `cidata`).
- One VM per GPU. Whole-GPU VFIO passthrough (GPU + its audio function).
- No containers. No Kubernetes. No distributed storage. No live migration.
- No marketplace/auction features in V1. Billing automation OUT of V1 build scope (manual invoicing/Stripe links acceptable; leave design seams only).

## Locked architecture decisions (D1–D8)
- D1: GPU statically bound to vfio-pci at host boot; host runs headless on iGPU/second GPU. No dynamic driver rebinding.
- D2: One golden Ubuntu image with NVIDIA driver pre-installed; cloud-init injects only SSH key + hostname. Golden images versioned by filename, never mutated.
- D3: Host agent shells out to virsh/virt-install/qemu-img/cloud-localds. No libvirt API bindings in V1.
- D4: Per-VM disk = qcow2 copy-on-write overlay on golden image.
- D5: Instance operations: CREATE and DELETE only in Phase 0. Stop/start/reboot are a PM decision for V1 — default DEFERRED (customer can `sudo reboot` inside guest).
- D6: One instance shape initially (whole GPU + fixed vCPU/RAM/disk per host class).
- D7: Phase 0 auth = static bearer tokens over HTTPS. V1 needs real customer auth (design required, keep minimal).
- D8: Control plane = ONE monolith + ONE database (SQLite acceptable for Phase 0, Postgres for V1). No microservices.

## Locked system shape
- Control Plane API (monolith): entities hosts / gpus / instances / commands / events. Instance state machine: REQUESTED → SCHEDULED → PROVISIONING → RUNNING → DELETING → DESTROYED, plus FAILED (with error_message). Agent work queue = `commands` table (PENDING/ACKED/DONE/FAILED), idempotent results.
- Phase-0 API surface (7 endpoints): POST /instances, GET /instances/:id, DELETE /instances/:id, POST /agent/register, POST /agent/heartbeat, GET /agent/commands (long-poll), POST /agent/commands/:id/result. V1 may extend minimally (auth, list endpoints, host endpoints) — justify every addition.
- Host Agent: single Go binary. Outbound-only HTTPS long-poll (no inbound to hosts, ever). Idempotent CREATE/DELETE pipelines with full cleanup on failure. Reconcile-on-start (compare libvirt reality vs control-plane expectation). Readiness = SSH banner answers, NOT "domain started".
- Gateway: cheap VPS, public IP. WireGuard hub; hosts dial out as peers. Static DNAT port blocks per host (host A: 20000–20999, host B: 21000–21999...). NO runtime gateway agent, NO control-plane→gateway calls at runtime.
- Host-side networking: libvirt default NAT (virbr0, 192.168.122.0/24 DHCP). Per-VM DNAT rule on host WireGuard interface → VM:22, installed/removed by agent.
- Control plane carries metadata only; bulk bytes never transit it.

## Current ground truth (dev environment)
- Only hardware today: ASUS FX705DD laptop — Ryzen 5 3550H (4c/8t), GTX 1050 3GB, 6GB RAM, Windows 11. GPU passthrough feasibility ~65–75%, pending live-Linux IOMMU group verification (PCIe topology already verified clean from Windows; ACS behavior unknown).
- Implication: the dev host is a learning vehicle, not a production host. All designs must assume first real curated hosts are prosumer Linux desktops (e.g., 8-core, 32–64GB RAM, RTX 3000/4000-class, 50–500 Mbps residential/business uplink).
- Team reality: 1 human founder + AI agents. Limited budget (<$500k total). Designs must be buildable by this team.

## Working rules for ALL agents
1. Produce ARTIFACTS, not analysis: schemas, specs, transition tables, wireframes (ASCII), real copy, test cases, runbooks. No essays about trade-offs without a decision.
2. V1 minimalism: smallest shippable design. Mark anything deferrable as DEFERRED with one-line rationale.
3. Do NOT write application code. Config templates / API field tables / ASCII diagrams are allowed.
4. Write your deliverable to your assigned path under D:/NodeHive/design/. Markdown.
5. Declare your dependencies on other roles' outputs explicitly (role + what you need).
6. If you find a conflict with this file or another constraint, FLAG it under a "Conflicts" heading — the Program Manager resolves; you do not.

## Out of scope for V1 (LOCKED)
Billing automation, marketplace pricing/auctions, multi-GPU instances, confidential-computing tiers, distributed/durable block storage, live migration, snapshots-as-product, Windows hosts or guests, hardware attestation, multi-node networking between customer VMs.
