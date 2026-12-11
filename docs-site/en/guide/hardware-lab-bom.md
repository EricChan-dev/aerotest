# Enterprise Device Lab Hardware BOM & Anti-Swelling Guide

Engineering leaders planning a private physical mobile device farm often assume they must purchase **¥300,000+ (\$40,000+)** proprietary metal phone cabinets. In reality, over 80% of legacy cabinet pricing is locked-in software markup. By respecting three physical engineering rules—**independent industrial 12V power delivery, xHCI USB controller endpoint sharding, and lithium battery thermal/charge management**—teams can build a rock-solid 24/7 50-device lab using **¥3,000–5,000 (\$500–\$800) in off-the-shelf industrial components + AeroTest software**.

This guide provides battle-tested **tiered Bills of Materials (BOM)** and **battery anti-swelling safeguards**.

---

## 1. Tiered Hardware Blueprint by Fleet Size

### Tier 1: Agile Desktop Pod (`1 ~ 15 Devices` · Zero-Cabinet Setup)
Ideal for feature squads, overseas regional offices hosting local carrier SIM cards, or DevEx pilot pods:

| Component | Recommended Specification | Est. Budget | Critical Engineering Notes |
| :--- | :--- | :--- | :--- |
| **Collector Host** | Repurposed Mac mini (M1/M2/M4) or Intel NUC mini-PC (`8GB+` RAM) | Repurposed / ¥2,000–3,500 | Choose macOS or Linux (`usbmuxd`) if hosting **physical iOS devices** alongside Android & HarmonyOS |
| **Industrial Powered USB Hub** | **16-Port Metal Industrial USB 3.0 Hub** with dedicated **12V/7.5A–10A (90W–120W)** external PSU and per-port ESD/overcurrent protection | ¥350 ~ ¥650 | **Never use unpowered plastic office hubs!** 10 phones waking screens simultaneously draw 50W+, causing endless USB brownout disconnects |
| **Shielded Short Cables** | 30cm–50cm heavy-gauge braided Type-C / Lightning data cables | ¥12 ~ ¥25 / ea | Long thin cables suffer voltage drop and EMI noise that destabilize `adb` / `hdc` high-speed streams |
| **Open-Air Desktop Stand** | Anodized aluminum multi-slot vertical rack (`>= 2.5cm` slot spacing) | ¥80 ~ ¥180 | Never stack active phones flat on top of one another; maintain vertical convective airflow |

---

### Tier 2: Core Enterprise QA Lab (`15 ~ 50 Devices` · Open Rack + Multi-Host Agents)
The sweet spot for mid-market financial institutions, 50–1,000 person global mobile teams, and automotive/IoT labs (**total rack & hub BOM ~¥3,000–5,000, saving ¥300k+ vs. custom cabinets**):

```mermaid
flowchart TB
  Server["Central Control Plane: aerotest-server<br/>(Intranet VM / K8s · Optional PostgreSQL + Redis)"]
  subgraph Rack["19-Inch Open-Frame Ventilated Server Rack (Hardware BOM ≈ ¥3,500~5,000)"]
    Host1["Mini-PC Node-01 (aerotest-agent 7.5MB)<br/>12~15 Phones · Dedicated 12V Industrial USB Hub"]
    Host2["Mini-PC Node-02 (aerotest-agent 7.5MB)<br/>12~15 Phones · Dedicated 12V Industrial USB Hub"]
    Host3["Mini-PC Node-03 (aerotest-agent 7.5MB)<br/>12~15 Phones · Dedicated 12V Industrial USB Hub"]
    SmartPlug["Webhook-Controlled Smart PDU + Cross-Flow Cooling Fan Trays"]
  end

  Host1 -->|"Reverse WS Tunnel"| Server
  Host2 -->|"Reverse WS Tunnel"| Server
  Host3 -->|"Reverse WS Tunnel"| Server
  Server -.->|"AEROTEST_THERMAL_WEBHOOK_URL<br/>Auto Power Cutoff on >=42°C or >72h 100%"| SmartPlug
```

#### Why Shard Across Multiple Mini-PCs Running `7.5MB` `aerotest-agent` Instead of Plugging 50 Phones Into One Big Server?
> [!IMPORTANT]
> **Avoiding the Motherboard xHCI USB Endpoint Hardware Ceiling**
> Standard desktop and server xHCI USB host controllers enforce a hard silicon limit of **96 or 128 endpoints**. Each smartphone with `USB Debugging + Audio/MTP` enabled consumes **4 to 7 endpoints**. Beyond **16–20 devices** on a single motherboard, the 21st phone fails at the OS kernel level (`Not enough host controller resources for new device state`), regardless of PSU wattage!
>
> **Architecture Best Practice**: Deploy AeroTest's **`7.5MB` `aerotest-agent`** across compact mini-PCs at **12–15 phones + one 16-port 12V industrial USB hub per host**, completely eliminating xHCI endpoint exhaustion and USB bus contention.

#### Reference 50-Device Lab BOM

| # | Item | Recommended Specification | Qty | Est. Total (CNY) |
| :--- | :--- | :--- | :--- | :--- |
| 1 | 19-Inch Open-Frame Mesh Rack | `22U ~ 32U` perforated open rack with 3 ventilated shelves | 1 | ¥600 ~ ¥1,100 |
| 2 | 16-Port Industrial 12V USB Hub | Metal chassis, 12V/10A PSU, per-port rocker switches or programmable power | 3–4 | ¥1,400 ~ ¥2,200 |
| 3 | Agent Collector Mini-PCs | N100 / Core i5 mini-PC or Mac mini running `aerotest-agent` | 3–4 | Repurposed or ¥2,400+ |
| 4 | Rackmount Cooling Fan Trays | Quiet dual-ball-bearing axial fan bars mounted beneath phone shelves | 2 | ¥240 ~ ¥400 |
| 5 | Networked Smart PDU / Smart Plugs | LAN HTTP API-controllable power strip for thermal/charge cycling | 1–2 | ¥300 ~ ¥600 |
| 6 | 30cm–50cm Shielded Data Cables | Industrial strain-relief Type-C / Lightning cables + cable organizers | 50 | ¥600 ~ ¥900 |

---

### Tier 3: Hyperscale Labs & Tier-1 Bank Data Centers (`100+ Devices` · OEM Empty Cabinet + AeroTest)
For 100+ device farms or strict Tier-1 IDC data centers requiring **RF-shielded chambers, per-port hardware relay hard-rebooting, and certified fire-suppression sensors**:
- Source standard **unbundled hardware cabinets directly from Shenzhen/Dongguan OEM cabinet manufacturers** and pre-install `aerotest-agent` + `aerotest-server` HA—combining physical data-center compliance with modern Zero-CGO software economics.

---

## 2. Three Layers of Defense Against Lithium Battery Swelling

Smartphones kept plugged into 5V USB power 24/7 at **`100%` (`4.35V–4.4V` float voltage)** under continuous test heat frequently develop lithium-ion gas generation and **battery swelling within 3–6 months**.

AeroTest mitigates swelling across OS settings, automated watchdog telemetry, and hardware modifications:

### Layer 1: Enable OEM Charge-Limit / Bypass Charging Caps
Before racking any device, cap maximum state-of-charge in system settings:
- **HUAWEI / HarmonyOS NEXT**: `Settings -> Battery -> More Battery Settings -> Smart Charge / Custom Charge Limit (70%–80%)`;
- **iPhone / iPad (iOS 15+)**: Enable `Optimized Battery Charging`, or lock **`80% Limit`** directly on iPhone 15 and newer;
- **Xiaomi / vivo / OPPO / Samsung**: Enable `Protect Battery (80% maximum charge)` in Battery settings.

### Layer 2: AeroTest Battery & Thermal Watchdog (`>= 42°C` & `> 72h` Full-Charge Alerts)
AeroTest Agents continuously sample battery level and temperature (`batteryTempC` down to `0.1°C`), feeding the central Hub health watchdog:

1. **Real-Time Console Visual Alerts**:
   - When `batteryTempC >= 42.0°C`, the Device Hub card highlights a rose alert pill: `🔥 电池高温告警 (43.5°C) · 请检查散热或断电`;
   - When a device remains pinned at `100%` charge continuously for **`>= 72 hours`**, the card raises an amber anti-swelling warning: `⚠️ 连续满电 >72h · 建议放电防锂电池鼓包`;
   - During interactive remote sessions, use the hardware dock's **Screen-Off Mirror (`熄屏镜像`)** button to turn off physical OLED/LCD backlight while keeping 60fps remote control active—cutting device thermal output by ~40%.
2. **Automated Smart-Plug Cutoff via `AEROTEST_THERMAL_WEBHOOK_URL`**:
   Configure `AEROTEST_THERMAL_WEBHOOK_URL` on `aerotest-server`:

   ```bash
   AEROTEST_THERMAL_WEBHOOK_URL="http://192.168.10.50/api/pdu/cutoff" ./bin/aerotest-server
   ```

   Whenever any device enters `high_temp` or `prolonged_full_charge`, AeroTest dispatches a JSON webhook payload (`event`, `alert`, `serial`, `model`, `battery`, `batteryTempC`, `fullChargeSince`, `timestamp`) so your smart PDU or programmable USB hub cuts charging power automatically to cool and discharge the battery (devices connected over LAN ADB/HDC Wi-Fi remain online even while charging power is cycled!).

### Layer 3: Dummy-Battery Direct DC Power Modification (Zero-Cell Permanence)
For dedicated, out-of-warranty Android regression benchmark phones running 365-day stress suites:
- Hardware technicians can replace the lithium pouch cell (retaining the original BMS protection PCB + NTC thermistor ribbon) with a regulated **`4.0V–4.2V DC` dummy-battery power module**;
- With **zero lithium electrolyte inside the chassis**, battery swelling and thermal runaway risks drop permanently to **0%**.

---

## Further Reading

- [Why AeroTest? (Architectural Generational Gap vs. OpenSTF, Sonic & Appium)](/en/guide/why-aerotest)
- [Tri-Platform Physical Device Setup (Android, iOS & HarmonyOS NEXT)](/en/guide/devices)
- [Financial & High-Security App Testing Best Practices (`FLAG_SECURE` & Air-Gap)](/en/guide/financial-security)
