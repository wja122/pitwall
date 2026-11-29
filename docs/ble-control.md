# Bluetooth LE display control

Once Pitwall has completed Wi-Fi provisioning, the normal `pitwall.service`
advertises a paired Bluetooth LE peripheral named **`PITWALL`**. It works in
range without the phone joining the Pi's Wi-Fi network.

Pair with the peripheral before accessing either characteristic. The Pi
accepts the iOS **Just Works** pairing request automatically; after it has
completed, disconnect and reconnect in LightBlue if the characteristic list
was discovered before pairing. Reads and writes require BLE link encryption;
unpaired devices cannot control the display.

| UUID | Operation | Value |
| --- | --- | --- |
| `7a50d6d0-2d0d-4a10-a280-9afdb0f4a101` | Service | Pitwall control service |
| `7a50d6d0-2d0d-4a10-a280-9afdb0f4a102` | Encrypted write | UTF-8 command JSON |
| `7a50d6d0-2d0d-4a10-a280-9afdb0f4a103` | Encrypted read | Current compact status JSON |
| `7a50d6d0-2d0d-4a10-a280-9afdb0f4a104` | Encrypted read + notify | Live system status JSON |
| `7a50d6d0-2d0d-4a10-a280-9afdb0f4a004` | Encrypted read | Nearby Wi-Fi access points |

The status value has this shape:

```json
{"module":"home","brightness":75,"power":true}
```

Wi-Fi discovery is deliberately setup-only; it is exposed by the provisioning
service's `…a004` characteristic, not by the live control service.

Reading `…a104` polls the Pitwall for its active module, brightness and power,
plus host telemetry: CPU temperature in Celsius, total and used memory in MB,
memory percentage, uptime, and the first active non-loopback IPv4 address.
After pairing, subscribe to its **Notify** action to receive a snapshot
immediately and every five seconds. `…a104` is a characteristic within the
advertised `…a101` service; Bluetooth LE advertisements cannot separately list
characteristics.
Host values are `null` when that hardware or operating-system metric is not
available.

```json
{"module":"home","brightness":75,"power":true,"cpu_temp_c":48.2,"mem_total_mb":4096,"mem_used_mb":1234,"mem_pct":30,"uptime":"6h42m","uptime_s":24120,"ip":"192.168.1.42"}
```

Write one of the following commands with response. BLE test tools such as
LightBlue may ask for the UTF-8 bytes in hexadecimal. Select the command
characteristic's **Write** action (not Notify), then send the JSON as UTF-8.

```json
{"command":"brightness","brightness":40}
{"command":"power","on":false}
{"command":"activate","module":"home"}
{"command":"configure","module":"home","patch":{"clock_mode":"tz_only"}}
```

`activate` accepts any module listed by the web dashboard. `configure` uses
the same per-module validation as the dashboard, and only changes the named
module. This BLE API intentionally does not expose network configuration,
shell commands, or arbitrary HTTP requests.
