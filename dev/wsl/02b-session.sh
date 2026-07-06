#!/usr/bin/env bash
# Per-SESSION runtime setup (DEV/TEST ONLY). wg0 + the libvirt default network
# are runtime state that does NOT survive a WSL2 distro restart, so run this once
# each session after the distro is up (and after pinning the VM), before the
# control plane/agent. Idempotent. Root. The libvirt network starts reliably
# only once libvirtd is WARM (settled) — cold-boot races its autostart — so we
# wait for it first.
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"
[ "$(id -u)" -eq 0 ] || die "run as root"

log "Waiting for libvirtd to be active + settled..."
systemctl start libvirtd >/dev/null 2>&1 || true
for _ in $(seq 1 15); do systemctl is-active libvirtd >/dev/null 2>&1 && break; sleep 1; done
systemctl is-active libvirtd >/dev/null 2>&1 || die "libvirtd not active"
sleep 5   # let libvirtd settle its boot-time autostart attempt before we restart the net
ok "libvirtd active"

# WSL2: the modular libvirt daemons idle-exit (~120s), which drops the default
# network's running state mid-session ("network is not running" on a later
# CREATE). Override ExecStart to run them with no idle timeout. DEV stability.
log "Disabling modular libvirt daemon idle-exit..."
for d in virtnetworkd virtqemud; do
  if [ -x "/usr/sbin/$d" ]; then
    mkdir -p "/etc/systemd/system/$d.service.d"
    printf '[Service]\nExecStart=\nExecStart=/usr/sbin/%s\n' "$d" > "/etc/systemd/system/$d.service.d/no-idle.conf"
  fi
done
systemctl daemon-reload
systemctl restart virtnetworkd virtqemud >/dev/null 2>&1 || true
sleep 2

log "Bringing up dummy wg0..."
ip link show wg0 >/dev/null 2>&1 || ip link add wg0 type dummy
ip addr replace 10.77.0.10/24 dev wg0
ip link set wg0 up
ok "wg0 up ($(ip -o -4 addr show wg0 | awk '{print $4}'))"

log "Starting the libvirt default network (warm destroy+start)..."
# Once libvirtd is warm a clean destroy+start is reliable. Do NOT hand-delete
# virbr0 or fight the boot-time autostart with a loop — that caused state where
# libvirt thinks the net is active but the bridge is gone.
virsh net-destroy default >/dev/null 2>&1 || true
sleep 2
virsh net-start default >/dev/null 2>&1 || true
sleep 2
virsh net-info default | grep -q "Active: *yes" || die "libvirt default network would not start (try: virsh net-start default)"
ok "libvirt default network active (virbr0 192.168.122.0/24)"

echo
ok "Session runtime ready (wg0 + virbr0). Next: 03-run-controlplane.sh"
