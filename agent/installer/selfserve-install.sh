#!/usr/bin/env bash
# NodeHive self-serve host installer (Phase 4.7 / HOST-1). The one-line command
# the dashboard hands a host owner after "Add a host" (POST /v1/hosts):
#
#   curl -fsSL https://get.nodehive.io | sudo bash -s -- \
#       --enrollment-token nh_enroll_... --control-plane-url https://api.nodehive.io
#
# It detects the GPU, (optionally, with consent) runs the hostprep auto-
# provisioner, installs the agent, writes its config, and lets nodehived
# self-enrol. Reuses the same nodehived binary, agent.yaml shape, and systemd
# unit as the curated installer — this is the thin, keys-already-minted path.
#
# HONEST NOTE: a self-serve host enrols DRAINING and cannot serve until its
# WireGuard tunnel + gateway peer are provisioned by NodeHive and it passes the
# Host Go-Live Gate. That provisioning is platform-side (founder-ops 1B); this
# script gets the agent onto the fleet, reporting readiness, which is exactly
# where a self-serve host should start.
set -euo pipefail

CONTROL_PLANE_URL="${NH_CONTROL_PLANE_URL:-}"
ENROLLMENT_TOKEN="${NH_ENROLL_TOKEN:-}"
AGENT_URL="${NH_AGENT_URL:-}"          # where to fetch nodehived (release artifact)
AGENT_SHA256="${NH_AGENT_SHA256:-}"    # its published sha256 (R-37: no unverified install)
AUTO_PREPARE=0                         # --auto-prepare -> run hostprep with consent

fail() { echo "FAIL: $*" >&2; exit 1; }
info() { echo "==> $*"; }

while [[ $# -gt 0 ]]; do
  case "$1" in
    --control-plane-url) CONTROL_PLANE_URL="$2"; shift 2 ;;
    --enrollment-token)  ENROLLMENT_TOKEN="$2"; shift 2 ;;
    --agent-url)         AGENT_URL="$2"; shift 2 ;;
    --agent-sha256)      AGENT_SHA256="$2"; shift 2 ;;
    --auto-prepare)      AUTO_PREPARE=1; shift ;;
    -h|--help) echo "see header"; exit 2 ;;
    *) fail "unknown argument: $1" ;;
  esac
done

[[ $EUID -eq 0 ]] || fail "must run as root (pipe to 'sudo bash')"
[[ -n "$CONTROL_PLANE_URL" ]] || fail "--control-plane-url (or NH_CONTROL_PLANE_URL) required"
[[ -n "$ENROLLMENT_TOKEN" ]] || fail "--enrollment-token (from the dashboard) required"
command -v lspci >/dev/null || { info "installing pciutils…"; apt-get update -qq && apt-get install -y -qq pciutils; }

# ---- 1. detect the discrete NVIDIA GPU + its audio function ---------------------
info "detecting GPU…"
gpu_line=$(lspci -Dnn | grep -iE 'VGA|3D controller' | grep -i nvidia | head -1 || true)
[[ -n "$gpu_line" ]] || fail "no NVIDIA GPU found (lspci). A discrete NVIDIA GPU is required."
GPU_PCI=$(echo "$gpu_line" | awk '{print $1}')
GPU_MODEL=$(echo "$gpu_line" | sed -E 's/.*\[([^]]+)\].*\[([^]]+)\].*/\2/; s/.*: //' | tr -d '\n')
# audio function shares the slot, function .1
AUDIO_PCI=$(echo "$GPU_PCI" | sed -E 's/\.[0-9]+$/.1/')
lspci -Dnn -s "$AUDIO_PCI" 2>/dev/null | grep -qi audio || AUDIO_PCI=""
VRAM_MB=$(( $(nvidia-smi --query-gpu=memory.total --format=csv,noheader,nounits 2>/dev/null | head -1 || echo 0) ))
info "GPU: $GPU_MODEL at $GPU_PCI (audio: ${AUDIO_PCI:-none}, ${VRAM_MB}MB)"

# ---- 2. optional consented auto-provision (hostprep) ----------------------------
if [[ "$AUTO_PREPARE" -eq 1 ]]; then
  if command -v nodehive-hostprep >/dev/null; then
    info "auto-preparing this host (IOMMU/vfio) with your consent…"
    nodehive-hostprep --apply --i-consent || info "hostprep reported guided steps remain (see its output)"
  else
    info "nodehive-hostprep not present; skipping auto-prepare (install it to enable one-click setup)"
  fi
fi

# ---- 3. install the agent binary (sha256-verified, R-37) ------------------------
BIN_DST=/usr/local/bin/nodehived
if [[ -n "$AGENT_URL" ]]; then
  [[ -n "$AGENT_SHA256" ]] || fail "--agent-sha256 required when fetching the binary (no unverified install, R-37)"
  info "downloading nodehived…"
  tmp=$(mktemp)
  curl -fsSL "$AGENT_URL" -o "$tmp"
  echo "${AGENT_SHA256}  ${tmp}" | sha256sum -c - || fail "agent binary sha256 mismatch — refusing install"
  install -m 0755 "$tmp" "$BIN_DST"; rm -f "$tmp"
elif [[ -x "$BIN_DST" ]]; then
  info "using already-installed $BIN_DST"
else
  fail "no agent binary: pass --agent-url + --agent-sha256, or pre-place $BIN_DST"
fi

# ---- 4. write config + systemd unit ---------------------------------------------
install -d -m 0750 /etc/nodehive /var/lib/nodehive
gpu_spec="  - pci_address: \"$GPU_PCI\""
[[ -n "$AUDIO_PCI" ]] && gpu_spec="$gpu_spec"$'\n'"    audio_pci_address: \"$AUDIO_PCI\""
gpu_spec="$gpu_spec"$'\n'"    model: \"$GPU_MODEL\""$'\n'"    vram_mb: $VRAM_MB"
cat > /etc/nodehive/agent.yaml <<EOF
# NodeHive self-serve host config (selfserve-install.sh). No shape block (D6).
control_plane_url: $CONTROL_PLANE_URL
enrollment_token: $ENROLLMENT_TOKEN
wg_interface: wg0
state_dir: /var/lib/nodehive
log_level: info
images: []
gpus:
$gpu_spec
EOF
chmod 0640 /etc/nodehive/agent.yaml

cat > /etc/systemd/system/nodehived.service <<'EOF'
[Unit]
Description=NodeHive host agent (nodehived)
After=network-online.target libvirtd.service
Wants=network-online.target
[Service]
Type=simple
User=root
ExecStart=/usr/local/bin/nodehived
Restart=always
RestartSec=5
[Install]
WantedBy=multi-user.target
EOF

# ---- 5. start + self-enrol -------------------------------------------------------
systemctl daemon-reload
systemctl enable --now nodehived
info "nodehived installed and started; it is self-enrolling now."
info "Check the dashboard: your host should appear (DRAINING) within ~30s."
info "It will serve once NodeHive provisions its gateway tunnel and it passes the go-live gate."
