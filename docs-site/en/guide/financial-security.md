# Financial & High-Security App Testing Best Practices (`FLAG_SECURE` Blind Watermarks, Liveness & Air-Gap Compliance)

Licensed banks, brokerages, insurers, cross-border Fintechs, and government R&D centers face three strict security constraints that break conventional mobile cloud testing tools:

1. **Zero Public Cloud Uploads**: Unreleased SIT/UAT `.apk`, `.hap`, and `.ipa` builds wired to internal core banking endpoints—and funded test accounts—are strictly prohibited from leaving the corporate intranet;
2. **`FLAG_SECURE` Black Screens & Secure Keyboards**: Financial login screens, payment checkouts, and custom PIN pads enable Android `WindowManager.LayoutParams.FLAG_SECURE` by default, turning remote streams and screenshots pitch black;
3. **Biometric Liveness Checks, Card OCR & Physical SIM OTPs**: Unattended scripts and black-box AI Agents stall immediately when confronted with 3D facial liveness or carrier hardware prompts.

This guide outlines the CISO-approved reference architecture for deploying **AeroTest** inside regulated financial and high-security enterprises.

---

## 1. Solving `FLAG_SECURE` Black Screens: SIT/UAT Flag Disable + AeroTest Dynamic Blind Watermarks

### Why Rooting Phones to Bypass `FLAG_SECURE` Backfires in Finance
Some ad-hoc setups root test phones and inject Xposed/Zygisk hooks to strip `FLAG_SECURE`. In financial apps, **rooting immediately trips anti-tamper Runtime Application Self-Protection (RASP) SDKs**, invalidating test fidelity—while the CISO team blocks un-watermarked remote screens due to leak risks from on-site contractors photographing monitors.

### The CISO-Compliant Compensating Control Architecture (Covers 95% of SIT/UAT Testing)
Replace OS-level screen blanking in `sitDebug` / `uat` build flavors with **platform-enforced anti-leakage blind watermarks, borrowing approvals, and immutable audit trails**:

```mermaid
flowchart LR
  Build["CI SIT/UAT Test Build<br/>Disables FLAG_SECURE via BuildConfig<br/>(Retains full RASP & Secure Keyboard logic)"] --> Studio["AeroTest Intranet Studio & Suite Runner<br/>100% Visible Video · UI Inspector & AI Healing"]
  Studio --> Sec["AeroTest CISO Compensating Controls<br/>1. Mandatory Username + Real Client IP + Time Watermark<br/>2. Time-Bounded Device Borrowing Approvals<br/>3. Immutable Full-Action Security Audit Logs"]
```

- **Real-Time `FLAG_SECURE` Sniffing & Non-Blocking Advisory Banner**:
  AeroTest Agents inspect the active Android window via `dumpsys window`. Whenever `FLAG_SECURE` is active (`device.flagSecure = true`), Remote Studio automatically displays a non-blocking compliance banner so engineers never mistake OS security blanking for a broken video stream:
  > `🔒 检测到当前窗口启用了系统防截屏保护 (FLAG_SECURE)，画面已被系统隐藏（触控与指令仍可交互）；内网测试包建议关闭该标志并开启 AeroTest 动态盲水印保护`
- **Touch & Key Commands Remain 100% Interactive**:
  Even while a production Release build blanks video frames under `FLAG_SECURE`, touch gestures, hardware keys, and coordinate/accessibility actions continue to execute cleanly. For final production Release visual sign-off, labs typically pair 2–3 engineering-ROM verification phones alongside the main SIT/UAT fleet.

---

## 2. Passing CISO Internal Audits: 4-Pillar Anti-Leakage Governance

To eliminate the risks of shared metal cabinets, Excel sign-out sheets, and contractor screen leaks, AeroTest Enterprise embeds four governance controls:

| Security Control | Built-In AeroTest Capability | Compliance Outcome |
| :--- | :--- | :--- |
| **1. Dynamic Anti-Leakage Screen Watermark** | Overlays an always-on diagonal watermark grid directly across the live device viewport encoding **`Authenticated User + Server-Detected Client IP + Timestamp + Classification Label`** | Even an off-screen smartphone photo of a monitor immediately identifies the exact user, workstation IP, and second of capture |
| **2. Device Borrowing Approval Workflow** | Enabling `requireBorrowApproval` gates remote access behind a structured **Duration (`30–480 min`) + Business Justification** request approved by workspace admins | Physical phones stay locked inside the server room; contractors receive time-boxed, auditable remote leases that auto-expire |
| **3. Multi-Tenant Workspaces & 5-Tier RBAC** | Enforces tenant isolation across `super_admin`, `workspace_admin`, `qa_engineer`, `developer`, and `viewer` roles integrated with enterprise **`OIDC` & `LDAP` (Active Directory)** | Retail Banking, Credit Card, and Wealth teams share one HA cluster with strict device/project isolation and instant LDAP offboarding |
| **4. Immutable Security Audit Trail** | Records every login, lease acquisition, force-takeover, `.apk`/`.hap` install, file push, ADB/HDC shell command, and approval review with actor ID, client IP, and device serial | Satisfies financial regulatory inspection and ISO 27001 / SOC 2 traceability requirements |

---

## 3. Three-Tier Verification Strategy for Facial Liveness, QR Payments & SIM OTPs

Combine AeroTest capabilities across three testing tiers to handle biometric KYC and payment verification without manual bottlenecks:

1. **Tier 1 (90% Daily Regression Suites) — SIT/UAT Whitelist & SDK Mock Baffles**:
   - Configure dedicated SIT/UAT test accounts with KYC mock responses or deterministic OTPs so nightly AeroTest `TestSuite` Webhook runs verify core banking flows 100% unattended.
2. **Tier 2 (QR Scanning & Document Upload Flows) — Direct File Push + Album Scan**:
   - Use drag-and-drop file transfer or MCP `push_file` to deliver dynamically generated payment QR codes into `/sdcard/Download/` (Android) or `/data/local/tmp/Download/` (HarmonyOS), then invoke "Scan QR from Album" in your `TestCase`.
3. **Tier 3 (Production Anti-Spoofing 3D Liveness & Overseas Carrier SIM Prompts) — 60fps Human-in-the-Loop Live Takeover**:
   - When verifying production anti-injection liveness SDKs or live overseas SIM USSD/OTP dialogs, the AI Agent or test runner invokes **`request_human_takeover`**;
   - An authorized lab operator or engineer clicks the pulsing alert banner, completes the 5-second biometric/OTP step over 60fps Remote Studio, and releases control so automated steps finish downstream ledger assertions.

---

## 4. 30-Minute Air-Gapped Intranet Delivery

Deploying traditional multi-service device clouds inside air-gapped bank networks often takes days of offline Maven/npm/Docker dependency mirroring.

AeroTest's **`CGO_ENABLED=0` static single-binary architecture** shrinks air-gapped delivery to **under 30 minutes**:

1. **Copy-and-Run Zero External Dependencies**:
   Transfer `aerotest-server` (embedding the complete React 19 UI and SQLite store) and `aerotest-agent` across your intranet bastion host, `chmod +x`, and launch—**zero internet access and zero host OS library installations**.
2. **Automatic Corporate Proxy Bypass on Loopback**:
   Both the desktop client (`AeroTest.app` / `.exe`) and the `aerotest-server mcp` CLI automatically bypass corporate `HTTP_PROXY` rules on `127.0.0.1` / `localhost`, preventing intranet proxy gateways from hijacking local sidecar traffic.
3. **100% On-Premise Private LLM Self-Healing (`vLLM` / `Ollama`)**:
   Point AeroTest's AI endpoint to your internal GPU cluster running **Ollama or vLLM** (e.g., intranet Qwen2.5-VL / DeepSeek). UI locator self-healing and crash log root-cause diagnosis run **100% inside your air-gapped security perimeter**.

---

## Further Reading

- [PostgreSQL + Redis Enterprise HA & Security Operations](/en/guide/enterprise-ha)
- [Enterprise Device Lab Hardware BOM & Anti-Swelling Guide](/en/guide/hardware-lab-bom)
- [Native MCP Server Guide (AI Coding Agents & Human-in-the-Loop Takeover)](/en/guide/mcp-server)
