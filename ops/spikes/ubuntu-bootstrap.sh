#!/usr/bin/env bash
# ubuntu-bootstrap.sh — one-shot setup of a fresh Ubuntu 24.04 box for the
# TE-1b GPU-passthrough proof. Idempotent; safe to re-run. Installs the KVM/
# libvirt stack + build deps + Go, clones the NodeHive repo, and builds the
# agent. Run it in the persistent Ubuntu you install on the pendrive, BEFORE
# starting a new Claude Code session there.
#
#   sudo bash ubuntu-bootstrap.sh   [REPO_URL]   [BRANCH]
#
# Then: install Claude Code (see TE1B-PENDRIVE-RUNBOOK.md), `cd ~/NodeHive`,
# start Claude Code, and paste the handoff prompt.
set -euo pipefail
REPO="${1:-https://github.com/shingaladeep23-gif/nodehive.git}"
BRANCH="${2:-main}"
USERHOME="$(getent passwd "${SUDO_USER:-$USER}" | cut -d: -f6)"

say(){ printf '\n== %s\n' "$*"; }
[[ "$(id -u)" -eq 0 ]] || { echo "run with sudo"; exit 1; }

say "apt: KVM/libvirt + build + passthrough tooling"
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y -qq \
  qemu-kvm libvirt-daemon-system libvirt-clients virtinst ovmf \
  build-essential git curl jq pciutils cpu-checker \
  cloud-image-utils genisoimage nftables wireguard \
  postgresql postgresql-client >/dev/null
systemctl enable --now libvirtd >/dev/null 2>&1 || true
adduser "${SUDO_USER:-$USER}" libvirt >/dev/null 2>&1 || true
adduser "${SUDO_USER:-$USER}" kvm >/dev/null 2>&1 || true

say "Go toolchain (for building nodehived + running the test suite)"
if ! command -v go >/dev/null || [[ "$(go version 2>/dev/null)" != *go1.2* ]]; then
  GOTGZ=/tmp/go.tgz
  curl -fsSL https://go.dev/dl/go1.23.4.linux-amd64.tar.gz -o "$GOTGZ"
  rm -rf /usr/local/go && tar -C /usr/local -xzf "$GOTGZ"
  grep -q '/usr/local/go/bin' /etc/profile.d/go.sh 2>/dev/null || \
    echo 'export PATH=$PATH:/usr/local/go/bin' > /etc/profile.d/go.sh
fi
export PATH=$PATH:/usr/local/go/bin

say "clone + build NodeHive"
if [[ ! -d "$USERHOME/NodeHive/.git" ]]; then
  sudo -u "${SUDO_USER:-$USER}" git clone --branch "$BRANCH" "$REPO" "$USERHOME/NodeHive"
else
  sudo -u "${SUDO_USER:-$USER}" git -C "$USERHOME/NodeHive" pull --ff-only || true
fi
cd "$USERHOME/NodeHive"
sudo -u "${SUDO_USER:-$USER}" env PATH="$PATH" go build ./...
sudo -u "${SUDO_USER:-$USER}" env PATH="$PATH" go build -o bin/nodehived ./agent/cmd/nodehived

say "KVM sanity"
kvm-ok || echo "WARNING: kvm-ok failed — check SVM/AMD-V is enabled in BIOS"

cat <<EOF

BOOTSTRAP DONE.
  - repo:     $USERHOME/NodeHive   (built; bin/nodehived present)
  - next:     install Claude Code, then run the TE-1b spike:
              sudo bash $USERHOME/NodeHive/ops/spikes/te1b-linux-spike.sh --check
  - log out/in once so libvirt/kvm group membership applies.
EOF
