# D15 — Golden-image release

Build → publish → canary → promote → (rollback). The image registry has exactly **one CURRENT row
fleet-wide** (enforced by the `images_one_current` partial unique). A row is never flipped to CURRENT
until it has passed a canary; the scheduler must never stamp an image a host does not yet have.

## Build (vm-infra)

1. `agent/image/build-golden.sh <version-N>` on a Linux build host (libguestfs + /dev/kvm).
   - Pins + sha256-verifies the base cloud image; bakes the NVIDIA guest driver (held, DKMS, nouveau
     blacklisted, build-time `modinfo nvidia` gate); sshd drop-in; headless smoke-boot SSH gate;
     sysprep → sparsify → `.sha256` sidecar; uploads to R2 (`--immutable`, refuses to clobber).
2. The script **prints** (never runs) the founder `psql INSERT` that lands the row **`TESTING`**
   (HA-Q2). Run it yourself against the control-plane DB.

Evidence: image + `.sha256` in R2; registry row `status='TESTING'`.

## Publish & canary

| # | Step | Action | Pass |
|---|------|--------|------|
| 1 | Distribute | ensure the TESTING image's filename+sha are in target hosts' `agent.yaml` `images:`; agents sync + verify (R-37) | `images_ok` lists the file on the canary host |
| 2 | Canary | admin-pin a test instance to one host on the TESTING image (R-13); take it create→RUNNING→SSH | gate rows green ([host-onboarding.md](host-onboarding.md) step 9); for GPU, the in-guest `nvidia-smi` release gate (B3/TE-2) |
| 3 | Promote | single tx: set the TESTING row `CURRENT` (the old CURRENT auto-demotes; the partial unique guarantees one) | one `CURRENT` row; new instances stamp it (R-10) |

## Rollback

- Flip CURRENT back to the previous known-good row in one tx (additive; the partial unique keeps it
  to one). Running instances are **untouched** — they keep their stamped `image_version`.
- Never delete an R2 image object — images are immutable forever (auditability + running guests).

## Guardrails

- One CURRENT image fleet-wide (`images_one_current`); a second CURRENT INSERT is a constraint error.
- A host must already have an image synced before it can be CURRENT-eligible for placement, or CREATE
  preconditions fail — distribute before promoting.
