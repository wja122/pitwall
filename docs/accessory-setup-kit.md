# iOS AccessorySetupKit companion

`pitwall-setup` exposes a BlueZ BLE peripheral only while setup is active.

| UUID | Operation | Value |
| --- | --- | --- |
| `7a50d6d0-2d0d-4a10-a280-9afdb0f4a001` | Service | Pitwall setup service |
| `…a002` | Encrypted write | UTF-8 JSON: `{"ssid":"Home","password":"secret"}` |
| `…a003` | Encrypted read | Setup status JSON |
| `…a004` | Encrypted read | Nearby Wi-Fi JSON: `[{"ssid":"Home","password_required":true,"rssi":-51}]` |

AccessorySetupKit belongs in the iOS companion app, not on the Pi. It presents
Apple's picker and authorizes the chosen BLE peripheral; CoreBluetooth then
reads `…a004` to populate its Wi-Fi picker, and writes the selected credentials
to the credentials characteristic. The scan is captured before the Pi switches
its Wi-Fi interface into hotspot mode, so it remains available over BLE.

```swift
import AccessorySetupKit
import CoreBluetooth

let service = CBUUID(string: "7A50D6D0-2D0D-4A10-A280-9AFDB0F4A001")
var descriptor = ASDiscoveryDescriptor()
descriptor.bluetoothServiceUUID = service
descriptor.bluetoothNameSubstring = "PITWALL-SETUP"
let item = ASPickerDisplayItem(name: "Pitwall", productImage: productImage,
                               descriptor: descriptor)
session.showPicker(for: [item]) { error in /* handle error */ }
```

The iOS target must declare `NSAccessorySetupKitSupports` (`Bluetooth`) and
the matching Bluetooth service/name discovery values in Info.plist. After the
picker emits `accessoryAdded` and then `pickerDidDismiss`, retrieve the
authorized `bluetoothIdentifier` with `CBCentralManager`, connect, and write
the credentials JSON using `.withResponse`. Test on physical iOS/iPadOS
hardware; Simulator cannot run this pairing flow. See Apple's
[AccessorySetupKit overview](https://developer.apple.com/documentation/AccessorySetupKit)
and [discovery guide](https://developer.apple.com/documentation/AccessorySetupKit/discovering-and-configuring-accessories).
