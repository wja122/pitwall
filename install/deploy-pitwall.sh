#!/usr/bin/env bash
# Build and deploy the complete Go Pitwall bundle to a Raspberry Pi over SSH.
set -euo pipefail

usage() {
  cat <<'EOF'
Usage: ./install/deploy-pitwall.sh user@pi-host [--enable]

Builds the ARM64 bundle, uploads it to a temporary directory on the Pi, runs
the bundled installer, and restarts pitwall.service. --enable is for a first
installation: it also enables and starts the provisioning services.
EOF
}

target=${1:-}
enable=${2:-}
if [[ -z $target || ($enable != "" && $enable != "--enable") ]]; then
  usage >&2
  exit 2
fi

repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
archive="$repo_dir/build/pitwall-arm64.tar.gz"

make -C "$repo_dir" bundle-arm64

remote_dir=$(ssh "$target" 'mktemp -d /tmp/pitwall-release.XXXXXX')
if [[ -z $remote_dir ]]; then
  echo 'Could not create a remote staging directory.' >&2
  exit 1
fi

scp "$archive" "$target:$remote_dir/pitwall-arm64.tar.gz"

install_args=()
if [[ $enable == "--enable" ]]; then
  install_args+=(--enable)
fi

ssh "$target" "set -e
  tar -xzf '$remote_dir/pitwall-arm64.tar.gz' -C '$remote_dir'
  cd '$remote_dir'
  sudo ./install-pitwall.sh ${install_args[*]}
  sudo systemctl restart pitwall.service
  sudo systemctl --no-pager --full status pitwall.service"

echo "Deployed Pitwall to $target. Bundle remains in $remote_dir for inspection."
