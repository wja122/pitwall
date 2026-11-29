# Pitwall Bookworm image

This is the production, headless Raspberry Pi 4 image definition. It is native
`rpi-image-gen` YAML, based on a trimmed Bookworm Pi base; it deliberately
contains no desktop, Python provisioning runtime, web server, or compiler
toolchain. SSH administration is explicitly included for this image.

The first service is `pitwall-splash.service`. It starts at `sysinit.target`,
after GPIO modules load but before the Wi-Fi device, BlueZ, NetworkManager, or
Gin portal are needed. It renders exactly one static matrix frame and sleeps.
When `pitwall-setup.service` eventually starts, its systemd conflict stops the
splash before setup takes the matrix. That makes the setup path safe without a
shared HTTP handoff or two programs driving GPIO concurrently.

Build the image on a 64-bit Bookworm Raspberry Pi host (the supported
`rpi-image-gen` environment):

```sh
git clone https://github.com/raspberrypi/rpi-image-gen.git
cd /path/to/pitwall/rpi-image-gen
make image RPI_IMAGE_GEN=/path/to/rpi-image-gen/rpi-image-gen
```

The build stages three Go arm64 artifacts into `artifacts/`, then invokes
`rpi-image-gen` with this directory as its source root. The layer's native YAML
customize hook copies those artifacts into the target filesystem and enables
only the splash and provisioning units. `pitwall.service` is started by
`pitwall-setup.service` after a completed provision or immediately on a
subsequent already-provisioned boot.

On an x86 host, artifact staging can cross-compile the three arm64 binaries:

```sh
make artifacts TARGET=arm64
```

Do the `make image` step on the Bookworm arm64 host. `rpi-image-gen` can be
made to work with QEMU on other hosts, but that is outside its supported build
environment. For CachyOS/Arch, install `qemu-user-static` and
`qemu-user-static-binfmt`; the static emulator is required because mmdebstrap
chroots into a dynamically linked arm64 Debian userspace. This project supplies
a host-only arm64 `arch-test` compatibility probe for mmdebstrap. The build
also needs `debian-archive-keyring` and a host/container with `CAP_SYS_ADMIN`,
because mmdebstrap mounts `/proc`, `/sys`, and `devpts` inside its build
namespace.

The image explicitly installs and enables NetworkManager for `wlan0`, which
the setup portal uses through `nmcli`. The minimal base's `systemd-networkd`
continues to own DHCP on `eth0`, so a wired Pi is reachable even if Wi-Fi
hardware is late or absent. The remaining runtime packages are `libstdc++6`,
`bluez`, `hostapd`, `dnsmasq`, `iw`, and OpenSSH, plus the Pi kernel, firmware,
Bookworm base, and systemd requirements. The factory login is `pitwall` with
password `lightsout` and password-authenticated sudo. Change it before
deployment. The login MOTD reports the splash, setup, dashboard, and network
state.
