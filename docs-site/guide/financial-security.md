# Financial & High-Security App Testing

Practical patterns for banking, fintech, and regulated teams running real-device labs under strict security policies.

---

## 1. Handling `FLAG_SECURE` Black Screens Safely

Production banking builds commonly set Android `FLAG_SECURE` on login, PIN, and transfer screens, blocking all screen capture.

- **Auto-Detection & 1:1 Simulated Overlay**: AeroTest detects `FLAG_SECURE` windows automatically and renders a **1:1 simulated interaction overlay** based on the UI hierarchy instead of leaving you stuck on a silent black screen.
- **Recommended Compliant Setup**:
  1. Disable `FLAG_SECURE` **only in SIT / UAT test build flavors** (never in Production releases).
  2. In **AeroTest Enterprise**, enforce **Dynamic Blind Screen Watermarks** (embedding operator name + timestamp), **Borrowing Approvals**, and **Immutable Audit Logs** so security teams maintain full traceability without blocking QA.

---

## 2. Testing Biometrics, Facial Liveness & QR Flows

| Scenario | Practical Strategy |
| :--- | :--- |
| **SMS OTP / Slider CAPTCHA** | Let AI pause via `request_human_takeover` and finish manually at 60fps in 5 seconds. |
| **QR / Barcode Scanning** | Push test QR fixture images directly into device Downloads via `push_file` or UI transfer. |
| **3D Facial Liveness / Biometrics** | Use SIT mock-callback builds for automated CI; keep 1–2 dedicated bench phones for manual pre-release acceptance. |

---

## 3. Air-Gapped Intranet Delivery

- AeroTest ships as self-contained static binaries with **zero mandatory cloud telemetry**.
- All bug forensics bundles automatically redact Bearer tokens, passwords, cookies, and API keys before export.
- Enterprise deployments validate offline via **Ed25519 signed `AERO1` licenses** and connect to private intranet **Ollama / vLLM** models.
