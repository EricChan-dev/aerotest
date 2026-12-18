# Frequently Asked Questions (FAQ)

Quick answers to the most common questions on installation formats, offline edition upgrades, self-updates, and OS security prompts. For device or streaming diagnostics, start at the [Troubleshooting Overview](/guide/troubleshooting).

---

## 1. Single-File Binary vs. Desktop Installer: Which Should I Choose?

AeroTest v1.3.0 ships both a **unified single-file binary (`aerotest`)** and **native desktop installers** powered by the exact same core engine:

| Format | Best For | Key Advantages |
| :--- | :--- | :--- |
| **Single-File Binary (`aerotest`)** | Developers, QA engineers, Linux lab hosts, CI/CD runners | One-command install (`install.sh` / `install.ps1` / `npx`), zero runtime dependencies, full CLI (`up`, `doctor`, `run`, `connect`, `mcp`, `skill`). |
| **Desktop Installer (macOS / Windows / Linux)** | Engineers who prefer double-click launch and system tray access | Launches with a native window and tray icon — no terminal commands required. |
| **Docker Image** | Linux lab servers and Enterprise Kubernetes clusters | Standardized containerized deployment with persistent `/data` volume storage. |

---

## 2. How to Allow First-Run Execution on macOS / Windows?

If your OS blocks an independently downloaded binary or app bundle on first launch, run the corresponding one-liner:

### macOS ("App cannot be opened because the developer cannot be verified")
```bash
# For the Desktop app bundle
xattr -dr com.apple.quarantine /Applications/AeroTest.app

# Or for the single-file binary
xattr -dr com.apple.quarantine "$(which aerotest)"
```

### Windows (SmartScreen "Windows protected your PC")
- **GUI**: Click **"More info" → "Run anyway"** in the SmartScreen prompt.
- **PowerShell one-liner**:
  ```powershell
  Unblock-File -Path .\aerotest.exe
  ```

---

## 3. How Do Offline Upgrades Between Personal / Team / Enterprise Work?

`Personal`, `Team`, and `Enterprise` are all built into the **exact same `aerotest` binary** — no reinstall or database migration is ever needed:

1. **Try Team Free for 14 Days**: Activate the built-in **14-day Team Free Trial** in one click from the UI to unlock LAN team collaboration (up to **2 nodes**, up to **15** online devices total), Cron patrols, alerts/advanced notifications, media & report share links, and intranet dual-mode embedding.
2. **Offline In-Place Activation**: Paste or import your offline-signed **Ed25519 `AERO1` license key** under **Settings → License** to unlock `Team` or `Enterprise` features immediately.
3. **100% Air-Gapped Friendly**: License verification is purely cryptographic and local — zero outbound internet calls are required.

---

## 4. How Do I Hot-Upgrade to the Latest Release (`aerotest upgrade`)?

AeroTest includes atomic in-place self-updates verified against `SHA256SUMS.txt`:

- **CLI one-command upgrade**:
  ```bash
  aerotest upgrade
  ```
  Automatically checks the latest official release, downloads via fast mirrors, verifies SHA-256 checksums, and atomically replaces the binary in place.
- **Web UI 1-click upgrade**: When a new release is detected, click the update badge in the top navigation bar to download and restart smoothly.
- **Air-gapped networks**: Download the target archive and `SHA256SUMS.txt` from [GitHub Releases](https://github.com/yingshuaichen/aerotest/releases), copy the binary into your offline host, and restart (data directories remain backward compatible).

---

## 5. Port `8080` Is Already in Use — or I Need LAN Teammates to Connect

- **Change the local port**:
  ```bash
  aerotest up --listen 127.0.0.1:8090
  ```
- **Enable LAN team sharing (`Team` / 14-day free trial)**:
  ```bash
  aerotest up --listen 0.0.0.0:8080
  ```
  Binding to a non-loopback interface automatically prompts you to set an admin password on first visit. Make sure your host firewall allows inbound TCP traffic on the chosen port.

---

## 6. What Are the Capabilities and Quotas of `Personal` Edition?

`Personal` is permanently free for local development on `127.0.0.1` with up to **5** local USB devices, and **fully unlocks** the AI Omni-Workbench, 60fps remote control, recording, page & multi-modal element library, single/multi-device concurrent playback, test suite execution, Diagnostics Lab, CLI, and MCP server. For LAN team collaboration, up to **2 nodes** (e.g., host + 1 Mac worker for iOS devices) and **15** online devices total, plus Cron patrols, alerts/advanced notifications, media & report share links, and intranet dual-mode embedding, start the built-in **1-click 14-day Team Free Trial** or upgrade to `Team` / `Enterprise`.

---

## 7. Where Is My Data Stored? Do I Need an External Database? Will Upgrading Erase My Tests?

- **Built-in Zero-Config SQLite Database**: Both `Personal` and `Team` control nodes ship with a **built-in single-file SQLite database** — no MySQL, PostgreSQL, or Redis required. All test cases, suites, run histories, visual baselines, remote-control screenshots & screen recordings, and settings are persisted locally under **`~/.aerotest/`** (or inside the mounted `/data` volume for Docker deployments).
- **Safe In-Place Upgrades**: Running `aerotest upgrade` or replacing the binary **never deletes `~/.aerotest/`** — all projects, test cases, media captures, plugins, and settings are automatically preserved.
- **1-Click Project Export**: You can also export an entire project archive at any time from 4-Stage Studio (`GET /api/v1/automation/projects/{id}/export`) for backup or Git version control.

---

## 8. Can I Use AeroTest Without Configuring Any LLM API Key?

Yes — in two zero-config ways:
1. **Built-in Free Fallback Quota**: AeroTest v1.3.0 includes a free fallback model quota right out of the box for natural-language driving and 1-click AI auto-diagnosis.
2. **Use Your Existing AI Coding IDE**: Run `aerotest skill install --target cursor` (or `claude-code`, `codex`, `trae`, `antigravity`) or connect via MCP to drive physical devices directly through your IDE's existing model subscription.
