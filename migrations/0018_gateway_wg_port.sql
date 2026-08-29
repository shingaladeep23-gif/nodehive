-- 0018_gateway_wg_port.sql — WIN-1 (wire-contract-spec.md §1.3).
--
-- The control plane is about to serve each host its tunnel parameters at
-- register (and refresh them on heartbeat) instead of assigning a gateway +
-- WG IP and never telling the agent. One value it needs is the gateway's
-- WireGuard endpoint, host:port.
--
-- gateways already holds public_host (the DNS renters SSH to) but has NO
-- listen port: 51820 existed only as a hardcoded literal inside
-- agent/installer/wg0.conf.tmpl. Composing public_host || ':51820' in Go would
-- move that hardcode rather than remove it, and would silently break the first
-- gateway that ever listens elsewhere.
--
-- Additive with a default, so it is safe on a live table and every existing
-- gateway row keeps working with no backfill.

ALTER TABLE gateways
    ADD COLUMN wg_listen_port integer NOT NULL DEFAULT 51820;
