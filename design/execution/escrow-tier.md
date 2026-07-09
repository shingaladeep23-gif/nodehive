# Escrow key tier — design for unattended resume (Q1/R-41, deferred build)

Date: 2026-07-09. Owner: CTO. Status: DESIGN ONLY (the 2.5 deliverable is this doc; build is
Phase 4+ or on customer pull). Sits under `marketplace-security-resilience.md` §3/§8-Q1.

## Problem

The default tier is zero-knowledge: the renter's LUKS passphrase and age identity never leave
their custody, so after a resume the renter must SSH in, `nodehive-datavol init`, and
`nodehive-checkpoint restore` by hand. R-41 answered Q1 with a **tiered** model: an opt-in
escrow tier trades "platform can decrypt at rest" for seamless unattended resume.

## Hard constraint carried over from the §3 correction

No provision-time channel can deliver key material the host can't read (H8 stays frozen: three
seed variables, all host-visible). Therefore escrow enrollment MUST happen from **inside an
already-unlocked SSH session**, renter-initiated:

1. Renter unlocks the volume as today.
2. Renter runs `nodehive-datavol escrow-enroll`: the tool generates a fresh random LUKS keyslot
   key + a fresh age identity, adds them (keyslot 2 / recipients file), and POSTs both to a new
   customer endpoint `POST /v1/instances/:id/escrow` **over the renter's own authenticated
   HTTPS session** (their API key, from inside the guest, egress via the gateway) — never via
   the host agent, never via cloud-init.
3. The control plane stores the material in a dedicated `escrow_keys` table, encrypted at the
   application layer with a platform KMS key kept OFF the CP host (the offline-keystore drill
   of 1B.1 is the interim; a cloud KMS when accounts exist). `payload` is never logged.

## Unattended resume flow (when built)

Host loss → resume orchestration (built, 2.2) places the new VM → CREATE payload carries
`restore_checkpoint` (built) **plus** `escrow: true` → a guest-side systemd unit
(`nodehive-escrow-restore`) fetches the wrapped key material from the CP over HTTPS using a
short-lived, instance-scoped restore token minted into the seed — **which is host-visible**,
so the token alone must grant nothing but "fetch material that this tier already accepts the
platform can read." It unlocks vdb, pulls the latest checkpoint, restores, and marks ready.
The renter reconnects to a warm instance.

## Honest copy (locked when shipped)

> "Escrow tier: we hold a recovery key so your instance resumes without you. That means
> NodeHive *can* technically decrypt your data volume at rest — choose zero-knowledge if that
> is unacceptable."

## Non-goals

- No escrow of renter-chosen passphrases (only generated secondary keyslots — revocable
  without touching the renter's own key).
- No host-agent involvement in key handling, ever.
- No claim of confidential-compute; the §2.1 runtime ceiling is unchanged.

## Build checklist (when scheduled)

`escrow_keys` table + KMS wrap · `POST/DELETE /v1/instances/:id/escrow` + docs-sync ·
`nodehive-datavol escrow-enroll` · restore token mint in scheduler payload (4th seed var —
needs an explicit H8 amendment through the truth chain) · guest restore unit ·
dashboard tier toggle + billing row · abuse review (platform insider threat, T4 regression).
