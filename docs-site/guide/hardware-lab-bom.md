# Device Lab Hardware BOM & Battery Safety

Practical hardware sizing and anti-swelling guidelines for building reliable 5-to-50+ phone labs on a sensible budget.

---

## 1. Recommended Topology by Lab Size

| Lab Size | Recommended Setup | Key Advice |
| :--- | :--- | :--- |
| **1–8 Phones** *(Desk Pod)* | 1× Mac mini or Linux host + powered USB 3.0 Hub (12V/5A+) | Keep under ~8–10 phones per single USB host controller to avoid Intel/Apple xHCI endpoint exhaustion. |
| **10–30 Phones** *(Small Rack)* | 2–3× lightweight hosts (`aerotest-agent`) + industrial 10/16-port 12V USB Hubs | Split iOS devices onto Mac mini nodes and Android/HarmonyOS onto Linux/mini-PC nodes. |
| **30–100+ Phones** *(Testing Center)* | **AeroTest Enterprise HA** + multi-rack `aerotest-agent` nodes + smart PDUs | Isolate power per rack, enforce cooling airflow, and enable automated thermal cut-off webhooks. |

---

## 2. USB Stability Rules (Avoid Random Disconnects)

- **Always use externally powered industrial Hubs** (dedicated 12V power brick, per-port overcurrent protection).
- **Use short (0.5m–1m) high-gauge data cables** — long thin charging cables cause voltage drops and ADB/USB resets.
- **Avoid daisy-chaining USB Hubs**; plug each Hub directly into a motherboard root USB port.

---

## 3. Preventing Battery Swelling (7×24 Labs)

Phones plugged in continuously at 100% charge and high heat will swell within months.

- **Real-Time Telemetry (`Personal` / `Team` / `Enterprise`)**: AeroTest displays live battery percentage and temperature (`°C`) on every device card and diagnostics panel. `Team` automatically pauses scheduled patrols on overheating devices.
- **Hardware Mitigation**: Enable OEM charge-limit features (e.g. cap charge at 80%) or use dummy batteries where supported.
- **Automated Smart-PDU Watchdog (Enterprise)**: Automatically fires webhooks to cut smart-PDU port power when a device exceeds `42°C` or remains plugged in past continuous-charge thresholds.
