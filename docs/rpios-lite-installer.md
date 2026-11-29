# Raspberry Pi OS Lite installer

This is the supported deployment path while Paddock is being validated on
hardware. It starts with the official 64-bit Raspberry Pi OS Lite image and
does not replace its boot files, kernel, SSH, or wired-network configuration.

## Prepare the Pi

Use Raspberry Pi Imager to write **Raspberry Pi OS Lite (64-bit)**. In Imager's
customisation step, set a username/password and enable SSH. Boot the Pi with
Ethernet, log in, and confirm its known-good network before installing
Paddock:

```sh
ip -br addr
ping -c 1 1.1.1.1
```

## Build and install the bundle

On the development machine, build the ARM64 release bundle:

```sh
make bundle-arm64
```

Copy it to the Pi, extract it, and install without starting Paddock services:

```sh
scp build/pitwall-arm64.tar.gz <pi-user>@<pi-host>:/tmp/
ssh <pi-user>@<pi-host>
mkdir -p /tmp/pitwall-install
tar -C /tmp/pitwall-install -xzf /tmp/pitwall-arm64.tar.gz
sudo /tmp/pitwall-install/install-pitwall.sh
```

The installer retains the Raspberry Pi OS Ethernet configuration. It installs
the runtime packages and Paddock files but deliberately does not start any
Paddock process. Confirm SSH/Ethernet still work, then enable the matrix splash
and Wi-Fi/BLE provisioning service:

```sh
sudo systemctl enable --now pitwall-splash.service pitwall-setup.service
```

## Provisioning without BLE

The setup portal listens on port 80 on the Pi's existing Ethernet address as
well as on its temporary Wi-Fi hotspot. This is the recommended first setup
path: while connected to the wired network, open `http://<pi-ip>/` in a
browser and submit the Wi-Fi credentials there.

After provisioning succeeds, `pitwall-setup.service` exits and hands off to
the normal dashboard. Open `http://<pi-ip>:7476/` from the same LAN to control
the display. The dashboard intentionally has no authentication, so do not
expose port 7476 to an untrusted network.

On Raspberry Pi OS Trixie Lite, the onboard Bluetooth controller may reject LE
advertisements with BlueZ's `Rejected (0x0b)` error. In that state
`PITWALL-SETUP` will not appear in a BLE scanner even though
`pitwall-setup.service` is running. Use the Ethernet portal above instead;
BLE can be retried after a Raspberry Pi OS update/reboot.

If the BlueZ journal reports `Failed to add advertisement: Rejected (0x0b)`,
reset the onboard controller before restarting setup:

```sh
sudo systemctl stop pitwall-setup.service bluetooth.service
sudo btmgmt --index 0 power off
sudo systemctl start bluetooth.service
sudo systemctl start pitwall-setup.service
sudo journalctl -u pitwall-setup -b --no-pager | tail -30
```

The installer includes `pi-bluetooth`, which provides the Raspberry Pi-specific
Bluetooth controller support. The reset is safe to repeat and does not affect
Ethernet or SSH.

If a matrix hardware test needs to be reversed, stop only Paddock services;
the base OS network remains untouched:

```sh
sudo systemctl disable --now pitwall-setup.service pitwall-splash.service pitwall.service
```
