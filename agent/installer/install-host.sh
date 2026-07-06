#!/usr/bin/env bash
# NodeHive host installer (T33). Founder-run over SSH on Ubuntu 24.04.
# Spec: UNIFIED_DESIGN.md 2.4, 5.4, 5.5; host-agent-plan.md 2 (installer).
# Hard gates exit non-zero with a FAIL line. Idempotent re-run safe.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
NODEHIVE_ETC=/etc/nodehive
BIN_DST=/usr/local/bin/nodehived

fail() { echo "FAIL: $*" >&2; exit 1; }
info() { echo "==> $*"; }

usage() {
  cat <<'USAGE'
Usage: install-host.sh [options]
  --agent-binary PATH        nodehived binary to install (required)
  --agent-sha256 HEX         CI-published sha256 of the binary (or env NODEHIVE_AGENT_SHA256) (R-37)
  --control-plane-url URL    control plane base URL (required)
  --enrollment-token TOKEN   nh_enroll_ token (required)
  --host-wg-ip IP            this host's WG IP, e.g. 10.77.0.10 (required)
  --gateway-pubkey KEY       gateway WireGuard public key (required)
  --gpu SPEC                 repeatable: pci_address,audio_pci_address,model,vram_mb[,rom_file]
                             e.g. --gpu "0000:01:00.0,0000:01:00.1,RTX 3080,10240"
                             rom_file (optional, absolute) supplies an extracted vBIOS for
                             dGPUs whose ROM is not device-readable (laptop GPUs; B3)
                             (omit to be prompted interactively)
  --image SPEC               repeatable: filename,sha256,url (golden image entries for agent.yaml)
USAGE
  exit 2
}

AGENT_BINARY="" AGENT_SHA256="${NODEHIVE_AGENT_SHA256:-}"
CONTROL_PLANE_URL="" ENROLLMENT_TOKEN="" HOST_WG_IP="" GATEWAY_PUBKEY=""
GPU_SPECS=() IMAGE_SPECS=()

while [[ $# -gt 0 ]]; do
  case "$1" in
    --agent-binary)     AGENT_BINARY="$2"; shift 2 ;;
    --agent-sha256)     AGENT_SHA256="$2"; shift 2 ;;
    --control-plane-url) CONTROL_PLANE_URL="$2"; shift 2 ;;
    --enrollment-token) ENROLLMENT_TOKEN="$2"; shift 2 ;;
    --host-wg-ip)       HOST_WG_IP="$2"; shift 2 ;;
    --gateway-pubkey)   GATEWAY_PUBKEY="$2"; shift 2 ;;
    --gpu)              GPU_SPECS+=("$2"); shift 2 ;;
    --image)            IMAGE_SPECS+=("$2"); shift 2 ;;
    -h|--help)          usage ;;
    *) fail "unknown argument: $1" ;;
  esac
done

[[ $EUID -eq 0 ]] || fail "must run as root"
[[ -n "$AGENT_BINARY" ]] || fail "--agent-binary is required"
[[ -f "$AGENT_BINARY" ]] || fail "agent binary not found: $AGENT_BINARY"
[[ -n "$AGENT_SHA256" ]] || fail "CI-published sha256 required (--agent-sha256 or NODEHIVE_AGENT_SHA256) -- refusing unverified install (R-37)"
[[ -n "$CONTROL_PLANE_URL" ]] || fail "--control-plane-url is required"
[[ -n "$ENROLLMENT_TOKEN" ]] || fail "--enrollment-token is required"
[[ -n "$HOST_WG_IP" ]] || fail "--host-wg-ip is required"
[[ -n "$GATEWAY_PUBKEY" ]] || fail "--gateway-pubkey is required"

# ---- GPU list: args or interactive prompt (founder-entered, 2.4) -------------
if [[ ${#GPU_SPECS[@]} -eq 0 ]]; then
  info "No --gpu args given; entering interactive GPU entry."
  while true; do
    read -r -p "GPU PCI address (e.g. 0000:01:00.0, empty to finish): " g_pci
    [[ -z "$g_pci" ]] && break
    read -r -p "  audio function PCI address (e.g. 0000:01:00.1): " g_audio
    read -r -p "  model (e.g. RTX 3080): " g_model
    read -r -p "  VRAM MB (e.g. 10240): " g_vram
    read -r -p "  vBIOS rom_file abs path (optional, empty for none): " g_rom
    GPU_SPECS+=("${g_pci},${g_audio},${g_model},${g_vram},${g_rom}")
  done
fi
[[ ${#GPU_SPECS[@]} -gt 0 ]] || fail "at least one GPU must be configured"

norm_pci() {  # accept 01:00.0 or 0000:01:00.0
  local a="$1"
  [[ "$a" =~ ^[0-9a-fA-F]{2}:[0-9a-fA-F]{2}\.[0-9]$ ]] && a="0000:$a"
  [[ "$a" =~ ^[0-9a-fA-F]{4}:[0-9a-fA-F]{2}:[0-9a-fA-F]{2}\.[0-9]$ ]] \
    || fail "bad PCI address: $1"
  echo "$a"
}

GPU_PCIS=() GPU_AUDIOS=() GPU_MODELS=() GPU_VRAMS=() GPU_ROMS=()
for spec in "${GPU_SPECS[@]}"; do
  IFS=',' read -r s_pci s_audio s_model s_vram s_rom <<<"$spec"
  GPU_PCIS+=("$(norm_pci "$s_pci")")
  GPU_AUDIOS+=("$(norm_pci "$s_audio")")
  GPU_MODELS+=("$s_model")
  [[ "$s_vram" =~ ^[0-9]+$ ]] || fail "vram_mb must be an integer in: $spec"
  GPU_VRAMS+=("$s_vram")
  [[ -z "$s_rom" || "$s_rom" == /* ]] || fail "rom_file must be an absolute path in: $spec"
  GPU_ROMS+=("$s_rom")
done

# ---- packages (libvirt stack + tooling; idempotent) --------------------------
info "Installing host packages (libvirt stack, nftables, wireguard)..."
export DEBIAN_FRONTEND=noninteractive
apt-get update -q
apt-get install -y -q qemu-kvm libvirt-daemon-system libvirt-clients virtinst \
  ovmf cloud-image-utils nftables wireguard-tools qemu-utils dnsmasq-utils \
  apparmor unattended-upgrades

# ---- HARD GATE 1: IOMMU active + clean groups (H1; no ACS override EVER) -----
info "Gate 1: IOMMU groups..."
if ! compgen -G "/sys/kernel/iommu_groups/*/devices/*" > /dev/null; then
  fail "IOMMU is not active (no /sys/kernel/iommu_groups entries). Enable VT-d/AMD-Vi in BIOS and intel_iommu=on/amd_iommu=on. HOST DISQUALIFIED until fixed."
fi
for i in "${!GPU_PCIS[@]}"; do
  gpu="${GPU_PCIS[$i]}"; audio="${GPU_AUDIOS[$i]}"
  [[ -e "/sys/bus/pci/devices/$gpu" ]]   || fail "GPU $gpu not present on PCI bus"
  [[ -e "/sys/bus/pci/devices/$audio" ]] || fail "audio function $audio not present on PCI bus"
  group_link="/sys/bus/pci/devices/$gpu/iommu_group"
  [[ -e "$group_link" ]] || fail "GPU $gpu has no IOMMU group -- IOMMU not active for this device"
  group="$(basename "$(readlink -f "$group_link")")"
  members="$(ls "/sys/kernel/iommu_groups/$group/devices/" | sort)"
  expected="$(printf '%s\n%s\n' "$gpu" "$audio" | sort)"
  if [[ "$members" != "$expected" ]]; then
    echo "IOMMU group $group for $gpu contains:" >&2
    echo "$members" | sed 's/^/    /' >&2
    fail "IOMMU group is SHARED (must contain ONLY the GPU + its audio function). This host is DISQUALIFIED. ACS override is never acceptable (H1)."
  fi
  info "  GPU $gpu + $audio alone in IOMMU group $group: OK"
done

# ---- HARD GATE 2: GPUs bound to vfio-pci -------------------------------------
info "Gate 2: vfio-pci binding..."
for dev in "${GPU_PCIS[@]}" "${GPU_AUDIOS[@]}"; do
  drv_link="/sys/bus/pci/devices/$dev/driver"
  [[ -e "$drv_link" ]] || fail "$dev has no driver bound (expected vfio-pci)"
  drv="$(basename "$(readlink -f "$drv_link")")"
  [[ "$drv" == "vfio-pci" ]] || fail "$dev is bound to '$drv', expected vfio-pci. Configure vfio-pci ids + initramfs and reboot."
  info "  $dev -> vfio-pci: OK"
done

# ---- HARD GATE 3: virt-host-validate ------------------------------------------
info "Gate 3: virt-host-validate..."
if ! virt-host-validate qemu; then
  fail "virt-host-validate reported failures (see above)."
fi

# ---- HARD GATE 4: AppArmor / sVirt confinement for qemu (H2) ------------------
info "Gate 4: AppArmor/sVirt..."
[[ "$(cat /sys/module/apparmor/parameters/enabled 2>/dev/null)" == "Y" ]] \
  || fail "AppArmor is not enabled in the kernel. Remove 'apparmor=0' from the kernel cmdline and reboot. HOST DISQUALIFIED (H2)."
[[ -e /etc/apparmor.d/abstractions/libvirt-qemu ]] \
  || fail "libvirt AppArmor integration missing (no libvirt-qemu abstraction). Reinstall libvirt-daemon-system. (H2)"
# Ubuntu's default (commented) security_driver = apparmor. Fail ONLY on an active
# line that disables it ("none") or sets a driver list without apparmor.
if sd="$(grep -E '^[[:space:]]*security_driver[[:space:]]*=' /etc/libvirt/qemu.conf 2>/dev/null)"; then
  echo "$sd" | grep -q '"none"' && fail "libvirt security_driver is set to \"none\" -- sVirt disabled. HOST DISQUALIFIED (H2)."
  echo "$sd" | grep -q 'apparmor' || fail "libvirt security_driver set but omits apparmor: ${sd} (H2)."
fi
info "  AppArmor enabled + libvirt sVirt active: OK"

# ---- Agent binary: verify CI sha256, install, record (R-37) -------------------
info "Verifying agent binary sha256 (R-37)..."
actual_sha="$(sha256sum "$AGENT_BINARY" | awk '{print $1}')"
if [[ "$actual_sha" != "$AGENT_SHA256" ]]; then
  fail "agent binary sha256 mismatch: expected $AGENT_SHA256 got $actual_sha -- REFUSING install (R-37)"
fi
if systemctl is-active --quiet nodehived 2>/dev/null; then
  systemctl stop nodehived
fi
install -m 0755 "$AGENT_BINARY" "$BIN_DST"
mkdir -p "$NODEHIVE_ETC"
echo "$actual_sha" > "$NODEHIVE_ETC/agent.sha256"
info "Installed $BIN_DST (sha256 recorded in $NODEHIVE_ETC/agent.sha256)"

# ---- WireGuard: keypair + wg0.conf from template (idempotent) -----------------
info "Configuring WireGuard..."
umask 077
mkdir -p /etc/wireguard
if [[ -f /etc/wireguard/wg0.key ]]; then
  info "  reusing existing WG private key"
else
  wg genkey > /etc/wireguard/wg0.key
fi
chmod 600 /etc/wireguard/wg0.key
WG_PRIV="$(cat /etc/wireguard/wg0.key)"
WG_PUB="$(wg pubkey < /etc/wireguard/wg0.key)"
sed -e "s|__HOST_WG_IP__|$HOST_WG_IP|" \
    -e "s|__GENERATED__|$WG_PRIV|" \
    -e "s|__GATEWAY_PUBKEY__|$GATEWAY_PUBKEY|" \
    "$SCRIPT_DIR/wg0.conf.tmpl" > /etc/wireguard/wg0.conf
chmod 600 /etc/wireguard/wg0.conf
umask 022
systemctl enable wg-quick@wg0 >/dev/null
if systemctl is-active --quiet wg-quick@wg0; then
  systemctl restart wg-quick@wg0
else
  systemctl start wg-quick@wg0
fi
echo
echo "=============================================================="
echo " HOST WIREGUARD PUBLIC KEY (add as gateway peer, AllowedIPs"
echo " ${HOST_WG_IP}/32 -- founder gateway step):"
echo
echo "   $WG_PUB"
echo
echo "=============================================================="
echo

# ---- base.nft: persist + load at boot via nftables.service (R-20) -------------
info "Installing $NODEHIVE_ETC/base.nft (inet nodehive_base, H4/H5/H6 + R-21)..."
install -m 0644 "$SCRIPT_DIR/base.nft" "$NODEHIVE_ETC/base.nft"
if ! grep -qF 'include "/etc/nodehive/base.nft"' /etc/nftables.conf 2>/dev/null; then
  echo 'include "/etc/nodehive/base.nft"' >> /etc/nftables.conf
fi
systemctl enable nftables.service >/dev/null
nft delete table inet nodehive_base 2>/dev/null || true
nft -f "$NODEHIVE_ETC/base.nft"
info "  inet nodehive_base loaded; persists at boot via nftables.service"

# ---- libvirt default network: <port isolated='yes'/> (H6), stock NAT/DHCP -----
info "Applying <port isolated='yes'/> to libvirt default network (H6)..."
systemctl enable --now libvirtd >/dev/null
if virsh net-dumpxml default | grep -q "<port isolated='yes'/>"; then
  info "  default network already isolated"
else
  tmp_xml="$(mktemp)"
  virsh net-dumpxml default \
    | sed "s|</network>|  <port isolated='yes'/>\n</network>|" > "$tmp_xml"
  was_active=0
  if virsh net-info default | grep -q "Active: *yes"; then was_active=1; fi
  [[ $was_active -eq 1 ]] && virsh net-destroy default
  virsh net-define "$tmp_xml"
  rm -f "$tmp_xml"
  virsh net-autostart default >/dev/null
  virsh net-start default
fi

# ---- Host auto-updates: unattended-upgrades (H9) -----------------------------
# Security patches land unattended on the HOST (the guest golden image
# deliberately does the opposite). Deterministic config, then enable the service.
info "Enabling unattended-upgrades (H9)..."
cat > /etc/apt/apt.conf.d/20auto-upgrades <<'EOF'
APT::Periodic::Update-Package-Lists "1";
APT::Periodic::Unattended-Upgrade "1";
EOF
systemctl enable --now unattended-upgrades >/dev/null 2>&1 || true
info "  unattended-upgrades enabled"

# ---- agent.yaml from template (founder-entered gpus[]) -------------------------
info "Writing $NODEHIVE_ETC/agent.yaml..."
images_block=""
if [[ ${#IMAGE_SPECS[@]} -eq 0 ]]; then
  images_block="  []"
else
  for spec in "${IMAGE_SPECS[@]}"; do
    IFS=',' read -r im_file im_sha im_url <<<"$spec"
    images_block+="  - filename: ${im_file}"$'\n'
    images_block+="    sha256: ${im_sha}"$'\n'
    images_block+="    url: ${im_url}"$'\n'
  done
  images_block="${images_block%$'\n'}"
fi
gpus_block=""
for i in "${!GPU_PCIS[@]}"; do
  gpus_block+="  - pci_address: \"${GPU_PCIS[$i]}\""$'\n'
  gpus_block+="    audio_pci_address: \"${GPU_AUDIOS[$i]}\""$'\n'
  gpus_block+="    model: \"${GPU_MODELS[$i]}\""$'\n'
  gpus_block+="    vram_mb: ${GPU_VRAMS[$i]}"$'\n'
  [[ -n "${GPU_ROMS[$i]}" ]] && gpus_block+="    rom_file: \"${GPU_ROMS[$i]}\""$'\n'
done
gpus_block="${gpus_block%$'\n'}"
tmp_yaml="$(mktemp)"
while IFS= read -r line; do
  case "$line" in
    __IMAGES_BLOCK__) printf '%s\n' "$images_block" ;;
    __GPUS_BLOCK__)   printf '%s\n' "$gpus_block" ;;
    *)
      line="${line//__CONTROL_PLANE_URL__/$CONTROL_PLANE_URL}"
      line="${line//__ENROLLMENT_TOKEN__/$ENROLLMENT_TOKEN}"
      printf '%s\n' "$line"
      ;;
  esac
done < "$SCRIPT_DIR/agent.yaml.tmpl" > "$tmp_yaml"
install -m 0600 "$tmp_yaml" "$NODEHIVE_ETC/agent.yaml"
rm -f "$tmp_yaml"

# ---- state dir + systemd unit ---------------------------------------------------
# 0711: traversable (not listable) so unprivileged libvirt-qemu can reach per-VM
# disks under instances/<id>/ and the golden image under images/ (H2).
mkdir -p /var/lib/nodehive
chmod 0711 /var/lib/nodehive
install -m 0644 "$SCRIPT_DIR/../systemd/nodehived.service" /etc/systemd/system/nodehived.service
systemctl daemon-reload
systemctl enable nodehived >/dev/null
systemctl restart nodehived

echo
info "Install complete."
info "  agent: $BIN_DST (sha256 $actual_sha)"
info "  WG pubkey printed above -- complete the gateway peer step before expecting heartbeats."
info "  Re-running this installer is safe (idempotent)."
