# Publish gates (T16 — publish-gated, building is not)

`tools/check-gates.sh --env production` exits 1 while any row below is OPEN.
Gated copy in the HTML carries an adjacent `<!-- gated: <id> -->` marker so the
gate-to-copy mapping is greppable. Preview deploys always pass.

| Gate | What it blocks | Status |
|---|---|---|
| B1 pricing sign-off | $0.60/hr (Rs 50/hr) price, 65% host split, $0.39 (Rs 32.50) per billed-GPU-hour | SIGNED 2026-08-27 — Deep (founder) |
| B5 ToS/AUP | final legal text at /terms (stub carries the must-say items) | OPEN |
