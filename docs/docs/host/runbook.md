# Host runbook

You're reading this because you were accepted as a NodeHive host and the
acceptance email linked here. This page is not in the docs navigation on
purpose — it's for you.

## What happens next

1. **Fresh install.** Ubuntu 24.04 Server, headless, on the machine you
   qualified with. The dedicated GPU must have nothing plugged into it; your
   display runs off the iGPU or a different card.
2. **Enrollment token.** We send you a single-use token (`nh_enroll_…`),
   valid 72 h. Don't share it; if it expires, ask for a new one.
3. **Run the installer.** It checks your hardware end to end — virtualization,
   IOMMU isolation, GPU reset behavior, disk, network — and refuses politely
   if anything isn't clean. It then registers your machine with the token and
   brings up the outbound tunnel. Your machine accepts no inbound connections.
4. **Verification call.** We compare the tunnel key your installer printed
   with what arrived on our side — a person checks, every time.
5. **Burn-in.** We run a 24-hour test load on your GPU plus our go-live
   checks. You don't need to do anything.
6. **Go live.** We flip your host to accept customer instances and confirm by
   email.

## Day-to-day expectations

- Keep the machine on 24/7 with no other heavy workloads.
- **Planned maintenance:** 24 hours' notice by email to <hello@nodehive.io>;
  we drain customer instances first.
- **Leaving:** 14 days' notice; customers get 7-day notice before their
  instances are destroyed.
- Never touch the VMs. You physically can — that's disclosed to customers —
  but the Host Agreement forbids it, and inspection-resistant honesty is the
  product.

## If something breaks

Power cut, ISP outage, hardware failure: our side notices within a minute,
customers see UNREACHABLE and get credited, and you'll get an email from us.
When the machine is back, the agent reconnects and recovers on its own —
if a VM can't be recovered, we handle the customer side.

Anything else: <hello@nodehive.io>.
