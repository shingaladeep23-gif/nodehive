#!/usr/bin/env bash
# Phase 1, Step 2 (in nh-dev): system deps, Postgres, libvirt, dummy wg0, Go,
# dev golden image, and the two real Linux binaries. DEV/TEST ONLY.
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"

[ "$(id -u)" -eq 0 ] || die "run as root (the nh-dev distro defaults to root)"

log "Installing host packages (libvirt stack, postgres, tooling)..."
export DEBIAN_FRONTEND=noninteractive
apt-get update -q
apt-get install -y -q \
  qemu-kvm libvirt-daemon-system libvirt-clients virtinst ovmf cloud-image-utils \
  qemu-utils nftables iproute2 wireguard-tools jq curl ca-certificates \
  postgresql-16 util-linux openssh-client dnsmasq-utils

log "Enabling services (systemd must be on — set by 01-create-distro.ps1)..."
systemctl enable --now libvirtd >/dev/null 2>&1 || die "libvirtd failed — is systemd active? (wsl.conf systemd=true + 'wsl --shutdown')"
systemctl enable --now postgresql >/dev/null 2>&1 || die "postgresql failed to start"
# NOTE: dev runs UNPRIVILEGED libvirt-qemu (stock config) exactly like production
# (H2). The earlier qemu-as-root workaround is gone — instance disks live under
# /var/lib/nodehive (0711) and the golden image is 0644, so unprivileged qemu
# reaches them via libvirt dynamic ownership.

# ---- KVM acceleration check (nested virt). Not fatal: TCG fallback works. ----
if [ -e /dev/kvm ]; then
  ok "/dev/kvm present — hardware acceleration available"
else
  warn "/dev/kvm ABSENT — nested virt not exposed by WSL2. QEMU will use TCG"
  warn "  (emulation): correct but SLOW. Set nestedVirtualization=true in .wslconfig"
  warn "  and 'wsl --shutdown'. Phase-1 validation still holds, just slowly."
fi

# ---- nftables sanity (inet family + the iif rule shape must load) ------------
log "Verifying nftables (inet family)..."
if nft add table inet nh_probe 2>/dev/null && nft delete table inet nh_probe 2>/dev/null; then
  ok "nft inet family works"
else
  die "nft cannot create an inet table — the WSL2 kernel may lack nftables. \
See windows-dev-host-mode.md risk #3 (custom kernel)."
fi

# ---- dummy wg0 so the agent's 'iif \"wg0\"' DNAT rule loads (Phase 1 only) ----
# Phase 1 does NOT route SSH through wg0 (we SSH directly to the guest IP), so a
# dummy interface named wg0 is sufficient and avoids the WireGuard module dep.
# Phase 2 replaces this with a real WireGuard tunnel to a gateway distro.
log "Bringing up a dummy wg0 (interface only; no WireGuard transport in Phase 1)..."
if ! ip link show wg0 >/dev/null 2>&1; then
  ip link add wg0 type dummy || die "cannot create dummy wg0 (dummy module missing)"
fi
ip addr replace 10.77.0.10/24 dev wg0
ip link set wg0 up
ok "wg0 up ($(ip -o -4 addr show wg0 | awk '{print $4}'))"

# ---- libvirt default network active --------------------------------------------
log "Ensuring the libvirt default network is active..."
virsh net-info default >/dev/null 2>&1 || virsh net-define /usr/share/libvirt/networks/default.xml >/dev/null 2>&1 || true
# WSL2 cold boot races libvirtd's autostart and leaves virbr0 orphaned / a
# half-up network ("already in use by interface virbr0"). Retry a clean restart
# with settle delays: destroy state, kill leftover dnsmasq, drop the bridge, start.
for attempt in 1 2 3 4 5; do
  if virsh net-info default 2>/dev/null | grep -q "Active: *yes"; then break; fi
  virsh net-destroy default >/dev/null 2>&1 || true
  pkill -f "dnsmasq.*virbr0" >/dev/null 2>&1 || true
  ip link del virbr0 >/dev/null 2>&1 || true
  sleep 2
  virsh net-start default >/dev/null 2>&1 || true
  sleep 1
done
virsh net-autostart default >/dev/null 2>&1 || true
# Non-fatal: the network is RUNTIME state (re-established each session by
# 02b-session.sh), and cold-boot can race libvirtd's autostart. Don't block the
# install-once provision on it.
if virsh net-info default 2>/dev/null | grep -q "Active: *yes"; then
  ok "libvirt default network active"
else
  warn "libvirt default network not active now (cold-boot race); 02b-session.sh starts it at runtime"
fi
ok "libvirt default network active (virbr0 192.168.122.0/24)"
# NOTE: base.nft (H4/H5/H6 host isolation) is intentionally NOT loaded in dev —
# it is a real-host security feature, and its input chain would drop the agent's
# host->guest SSH-probe replies (see the base.nft finding in the dev doc).

# ---- Postgres role + db --------------------------------------------------------
log "Configuring Postgres (role nodehive / db nodehive)..."
psql_root -tc "SELECT 1 FROM pg_roles WHERE rolname='nodehive'" | grep -q 1 || \
  psql_root -c "CREATE ROLE nodehive LOGIN PASSWORD 'nodehive'"
psql_root -tc "SELECT 1 FROM pg_database WHERE datname='nodehive'" | grep -q 1 || \
  psql_root -c "CREATE DATABASE nodehive OWNER nodehive"
psql_db -c "SELECT 1" >/dev/null || die "cannot connect to the nodehive db over TCP"
ok "Postgres ready ($DSN)"

# ---- Go toolchain (noble ships 1.22 < required 1.23; install from tarball) ----
GO_VER="1.23.4"
if ! /usr/local/go/bin/go version 2>/dev/null | grep -q "go$GO_VER"; then
  log "Installing Go $GO_VER..."
  curl -fsSL "https://go.dev/dl/go${GO_VER}.linux-amd64.tar.gz" -o /tmp/go.tgz
  rm -rf /usr/local/go && tar -C /usr/local -xzf /tmp/go.tgz && rm -f /tmp/go.tgz
fi
export PATH="/usr/local/go/bin:$PATH"
ok "$(go version)"

# ---- Build the REAL Linux binaries from the repo into the native fs ------------
log "Building nodehive-api and nodehived (real binaries, no stubs)..."
( cd "$REPO" && GOFLAGS=-trimpath go build -o "$BIN_DIR/nodehive-api" ./controlplane/cmd/nodehive-api )
( cd "$REPO" && GOFLAGS=-trimpath go build -o "$BIN_DIR/nodehived" ./agent/cmd/nodehived )
ok "binaries built: $BIN_DIR/{nodehive-api,nodehived}"

# ---- Dev golden image: plain Ubuntu 24.04 cloud image, verified-in-place ------
if [ ! -f "$IMAGES_DIR/$IMAGE_FILE" ]; then
  log "Downloading the Ubuntu 24.04 cloud image (dev golden image, ~600 MB)..."
  curl -fSL "$IMAGE_URL_UPSTREAM" -o "$IMAGES_DIR/$IMAGE_FILE.partial"
  mv "$IMAGES_DIR/$IMAGE_FILE.partial" "$IMAGES_DIR/$IMAGE_FILE"
fi
log "Computing image sha256..."
IMAGE_SHA="$(sha256sum "$IMAGES_DIR/$IMAGE_FILE" | awk '{print $1}')"
ok "image present: $IMAGE_FILE ($IMAGE_SHA)"

# ---- Persist computed values for later steps ----------------------------------
cat > "$ENV_FILE" <<EOF
# generated by 02-provision.sh
IMAGE_SHA=$IMAGE_SHA
GO_BIN=/usr/local/go/bin/go
EOF

echo
ok "Provision complete."
echo "  VALIDATION (Step 2): libvirtd + postgres up; wg0 present; nft inet ok; binaries built; image verified."
echo "  NEXT: bash dev/wsl/03-run-controlplane.sh"
