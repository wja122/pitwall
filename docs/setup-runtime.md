# Dedicated Go setup service

`pitwall-setup` is the sole first-boot provisioning executable. It does not
start the regular dashboard or import any Python provisioning code.

Build the Pi binary with the LED hardware implementation:

```bash
make setup-arm64
```

For a manual install, copy the dashboard, setup, and splash binaries to the
paths referenced by the units. Install
[`pitwall-splash.service`](../systemd/pitwall-splash.service),
[`pitwall-setup.service`](../systemd/pitwall-setup.service), and
[`pitwall.service`](../systemd/pitwall.service) in `/etc/systemd/system/`, then
run:

```bash
sudo systemctl daemon-reload
sudo systemctl enable pitwall-splash.service pitwall-setup.service
sudo systemctl start pitwall-setup.service
```

`pitwall-splash.service` begins at `sysinit.target`, after GPIO modules load.
It paints one static boot frame and has no dependency on `wlan0`, BlueZ,
NetworkManager, D-Bus, or Gin. The setup unit conflicts with the splash, so
systemd stops the splash and releases the matrix before setup starts after
`wlan0` and BlueZ are present. The setup service starts `pitwall.service` only
after it exits cleanly. It expects `nmcli`, `hostapd`, `dnsmasq`, and
`bluetoothd` on the Pi.

The complete Bookworm headless image is defined in
[`rpi-image-gen/`](../rpi-image-gen/). It uses a native YAML configuration and
`bookworm-minbase`; the image carries no Python provisioning runtime or desktop
stack.

At first boot it generates a temporary WPA2 hotspot password, displays its
standard Wi-Fi QR payload on the LED panel, serves the Gin captive portal at
`http://10.3.3.3`, and advertises the BLE provisioning service. Credentials
from either transport are tried asynchronously. A failed attempt restores the
temporary hotspot; a successful one writes `provisioning_complete` and
`wifi_ssid` atomically to the shared config, then hands off through systemd.

For development, `make setup` builds a stub-display binary. To review the
mobile portal without Wi-Fi, BLE, matrix hardware, or config writes, run:

```bash
build/pitwall-setup -preview -listen :8080
```

Open `http://localhost:8080`. `Paddock Garage` and `Paddock Guest` demonstrate
the connecting/completed path; `Preview failure (any password)` demonstrates
the retry state. The page also contains a live pixel-perfect 128×192 matrix
stub, rendered by the same Go setup renderer as the physical LED display.
When the captive portal is opened or BlueZ detects a BLE device connection, a
small transport-colored car races around the QR border (orange for portal,
cyan for BLE) before Wi-Fi credentials are submitted.
The hardware renderer and matrix-stub refresh target 60 FPS; the QR image is
pre-rendered once so the animation does not re-encode it each frame.
Use **Simulate BLE connection** in preview mode to exercise the same animation
path that a BlueZ `Device1.Connected` event uses on the Pi.
`-no-ble` disables BlueZ for an HTTP-only hardware test, and `-no-handoff`
leaves the completed phase on screen instead of exiting to `pitwall.service`.
