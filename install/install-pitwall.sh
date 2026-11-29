#!/usr/bin/env bash
# Install a prebuilt Pitwall bundle on a running 64-bit Raspberry Pi OS Lite
# system. This script intentionally does not alter Ethernet configuration,
# hostname, SSH, boot files, or the kernel.
set -euo pipefail

usage() {
  cat <<'EOF'
Usage: sudo ./install-pitwall.sh [--enable]

Install the Pitwall binaries, configuration, and systemd units from this
bundle. --enable also enables and starts first-boot Pitwall provisioning.
Without it, the Pi remains in its known-good Raspberry Pi OS state and prints
the explicit command to start Pitwall later.
EOF
}

enable=false
case "${1:-}" in
  '') ;;
  --enable) enable=true ;;
  -h|--help) usage; exit 0 ;;
  *) usage >&2; exit 2 ;;
esac

if [[ ${EUID} -ne 0 ]]; then
  echo 'Run this installer with sudo.' >&2
  exit 1
fi
if [[ $(dpkg --print-architecture) != arm64 ]]; then
  echo 'Pitwall requires 64-bit Raspberry Pi OS (arm64).' >&2
  exit 1
fi

bundle_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
for path in \
  "$bundle_dir/opt/pitwall/pitwall" \
  "$bundle_dir/opt/pitwall/pitwall-setup" \
  "$bundle_dir/usr/local/sbin/pitwall-splash" \
  "$bundle_dir/etc/pitwall/config.example.json" \
  "$bundle_dir/systemd/pitwall.service" \
  "$bundle_dir/systemd/pitwall-setup.service" \
  "$bundle_dir/systemd/pitwall-splash.service"; do
  [[ -f $path ]] || { echo "Incomplete bundle: missing $path" >&2; exit 1; }
done

# Do not install a networking profile or enable a networking daemon here.
# Raspberry Pi OS continues to own the existing wired connection throughout.
export DEBIAN_FRONTEND=noninteractive
# Prevent package post-install actions from starting NetworkManager, dnsmasq,
# or hostapd in the middle of a remote SSH deployment. An existing local
# policy is respected, and our temporary policy is removed even on failure.
temporary_policy=false
if [[ ! -e /usr/sbin/policy-rc.d ]]; then
  printf '%s\n' '#!/bin/sh' 'exit 101' > /usr/sbin/policy-rc.d
  chmod 0755 /usr/sbin/policy-rc.d
  temporary_policy=true
  trap 'if "$temporary_policy"; then rm -f /usr/sbin/policy-rc.d; fi' EXIT
fi
apt-get update
apt-get install --no-install-recommends -y \
  bluez ca-certificates dnsmasq hostapd iw libstdc++6 network-manager pi-bluetooth
if "$temporary_policy"; then
  rm -f /usr/sbin/policy-rc.d
  temporary_policy=false
  trap - EXIT
fi

# Pitwall launches these daemons with its temporary, per-boot configuration.
# Their distribution units must not start with empty/default configuration.
systemctl mask hostapd.service dnsmasq.service

install -D -m 0755 "$bundle_dir/opt/pitwall/pitwall" /opt/pitwall/pitwall
install -D -m 0755 "$bundle_dir/opt/pitwall/pitwall-setup" /opt/pitwall/pitwall-setup
install -D -m 0755 "$bundle_dir/usr/local/sbin/pitwall-splash" /usr/local/sbin/pitwall-splash
install -D -m 0644 "$bundle_dir/etc/pitwall/config.example.json" /opt/pitwall/config.example.json

# Preserve credentials and provisioning state on reinstalls.
if [[ ! -e /etc/pitwall/config.json ]]; then
  install -D -m 0600 "$bundle_dir/etc/pitwall/config.example.json" /etc/pitwall/config.json
fi

install -D -m 0644 "$bundle_dir/systemd/pitwall.service" /etc/systemd/system/pitwall.service
install -D -m 0644 "$bundle_dir/systemd/pitwall-setup.service" /etc/systemd/system/pitwall-setup.service
install -D -m 0644 "$bundle_dir/systemd/pitwall-splash.service" /etc/systemd/system/pitwall-splash.service
systemctl daemon-reload

if "$enable"; then
  systemctl enable --now pitwall-splash.service pitwall-setup.service
  echo 'Pitwall setup is enabled. Ethernet and SSH remain managed by Raspberry Pi OS.'
else
  cat <<'EOF'
Pitwall is installed but not started. Verify Ethernet/SSH first, then start it:

  sudo systemctl enable --now pitwall-splash.service pitwall-setup.service

To remove only Pitwall services during a hardware test:

  sudo systemctl disable --now pitwall-setup.service pitwall-splash.service pitwall.service
EOF
fi
