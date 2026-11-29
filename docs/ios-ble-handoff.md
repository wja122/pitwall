# Pitwall BLE handoff for iOS

This is the Bluetooth LE contract for the iOS app. Pitwall has two mutually exclusive BLE modes.

| Device state | Advertised local name | Service | Purpose |
| --- | --- | --- | --- |
| First boot / Wi-Fi not provisioned | `PITWALL-SETUP` by default | `…a001` | Submit Wi-Fi credentials and read setup state. |
| Normal runtime / Wi-Fi provisioned | `PITWALL` | `…a101` | Control the display and read its status. |

The setup name can change when the Pi is launched with a different hotspot name. Identify a peripheral by its service UUID, not by the advertised name or a saved CoreBluetooth peripheral ID.

All characteristics require an encrypted link. Pitwall uses BlueZ **Just Works** pairing: iOS should present the system pairing prompt during the first protected read or write. There is no PIN and no application-level BLE authentication.

## CoreBluetooth flow

1. Scan only for the service UUID appropriate to the app flow. Advertisements name the service, not characteristics.
2. Connect, discover the service, then discover its characteristics.
3. Read or write a protected characteristic. If iOS asks to pair, finish pairing and retry after the encryption/connection state settles. Rediscovering services after pairing is a safe recovery step.
4. Send commands with `.withResponse`, wait for `didWriteValueFor`, then refresh status. Successful writes carry no response payload.
5. Retain the `CBPeripheral` while connected. Notifications stop when the connection or subscription ends.

Use `CBError` / `CBATTError` for transport UX only. Invalid commands return an ATT failure, but Pitwall does not provide a stable structured BLE error body. For rich validation feedback, use the IP API.

## Normal display-control service

Service UUID: `7a50d6d0-2d0d-4a10-a280-9afdb0f4a101`

| UUID suffix | Full UUID | Properties | Value |
| --- | --- | --- | --- |
| `a102` | `7a50d6d0-2d0d-4a10-a280-9afdb0f4a102` | encrypted write, write without response | UTF-8 command JSON, maximum 4,096 bytes |
| `a103` | `7a50d6d0-2d0d-4a10-a280-9afdb0f4a103` | encrypted read | Compact display status JSON |
| `a104` | `7a50d6d0-2d0d-4a10-a280-9afdb0f4a104` | encrypted read, notify | Display status plus host telemetry JSON |

### Commands (`…a102`)

Encode a single JSON object as UTF-8. There are no command IDs, idempotency keys, or batches, so serialize UI actions and avoid retrying after an ambiguous disconnect unless the desired final state is known.

```json
{"command":"brightness","brightness":40}
{"command":"power","on":false}
{"command":"activate","module":"home"}
{"command":"configure","module":"home","patch":{"clock_mode":"tz_only"}}
```

| Command | Required fields | Result |
| --- | --- | --- |
| `brightness` | integer `brightness` | Sets and persists brightness; valid range is `0...100`. |
| `power` | Boolean `on` | Turns the panel on/off for this process only; it resets to on after restart. |
| `activate` | non-empty `module` | Activates and persists a module. Discover names with `GET /api/modules`. |
| `configure` | non-empty `module`, non-empty object `patch` | Merge-updates and persists one module’s config. Validation matches the IP API. |

Unknown commands, missing fields, invalid modules/config, and invalid brightness are rejected. A configuration update can recreate the active module, so the display may briefly refresh.

### Status (`…a103` and `…a104`)

`…a103` is the compact state suitable for a post-command refresh:

```json
{"module":"home","brightness":75,"power":true}
```

`…a104` supplies system status; host fields can be `null`:

```json
{"module":"home","brightness":75,"power":true,"cpu_temp_c":48.2,"mem_total_mb":4096,"mem_used_mb":1234,"mem_pct":30,"uptime":"6h42m","uptime_s":24120,"ip":"192.168.1.42"}
```

Read `…a104` for an immediate snapshot. Subscribe using `setNotifyValue(true, for:)` for a snapshot immediately after subscribing and approximately every five seconds afterward. Decode host fields as optional and ignore unknown future keys.

## First-boot Wi-Fi provisioning service

Service UUID: `7a50d6d0-2d0d-4a10-a280-9afdb0f4a001`

This service exists only until Pitwall joins Wi-Fi successfully. It is not advertised by the normal runtime. The nearby-network result is a cached scan taken before the Pi starts its temporary hotspot, not a live rescan.

| UUID suffix | Full UUID | Properties | Value |
| --- | --- | --- | --- |
| `a002` | `7a50d6d0-2d0d-4a10-a280-9afdb0f4a002` | encrypted write | Wi-Fi credential JSON |
| `a003` | `7a50d6d0-2d0d-4a10-a280-9afdb0f4a003` | encrypted read | Provisioning status JSON |
| `a004` | `7a50d6d0-2d0d-4a10-a280-9afdb0f4a004` | encrypted read | Cached nearby access points JSON |

Write credentials to `…a002`:

```json
{"ssid":"Paddock Garage","password":"correct horse battery staple"}
```

`ssid` must be non-blank; an empty password is valid for an open network. A write only means the connection attempt was accepted. Poll `…a003` until `complete` or `failed`:

```json
{"phase":"hotspot"}
{"phase":"connecting","network":"Paddock Garage","source":"ble"}
{"phase":"complete","network":"Paddock Garage","source":"ble"}
{"phase":"failed","error":"…"}
```

The networks characteristic returns an array sorted by strongest RSSI:

```json
[{"ssid":"Paddock Garage","password_required":true,"rssi":-48.5}]
```

On success the Pi exits setup shortly afterward and the BLE connection is expected to drop. Scan for `…a101` after it hands off to the normal runtime. On failure, the temporary hotspot is restored and another credentials payload can be submitted.

## iOS product notes

- Declare `NSBluetoothAlwaysUsageDescription`. Background BLE is a product decision; normal control assumes the app is foregrounded and nearby.
- Do not put Wi-Fi credentials, API keys, or full configuration documents in BLE diagnostic logs.
- Use BLE for paired nearby control. Use the IP API for full setup, module discovery, and configuration UI.
