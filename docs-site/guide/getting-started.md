# 30-Second Quick Start

AeroTest ships as both **native Desktop App installers** (`.dmg` / `.exe` / `.AppImage` / `.deb`) and a **single zero-dependency binary** (`aerotest`) across macOS, Linux, and Windows — no Java, Python, Node.js, or external database required.

::: tip Zero-Config Local Database
Both `Personal` and `Team` control nodes include a **built-in, single-file SQLite database** with zero setup. All test cases, suites, run histories, screenshots, screen recordings, and settings are stored locally under **`~/.aerotest/`** (or inside the mounted `/data` volume for Docker deployments) — no external database needed.
:::

::: info Privacy & Security Commitment: 100% Offline · Zero Telemetry · Packet-Capture Verifiable
- **100% Offline & Air-Gapped Ready**: Device connections, 60fps remote streaming, UI-tree inspection, recording/playback, and test reports all run strictly on your local host or private intranet — fully usable even with zero internet access (pair with local `Ollama` / `vLLM` for air-gapped AI).
- **Zero Outbound Telemetry & Zero Silent Phone-Home**: No device serials, package names, screenshots, UI trees, captured traffic, or usage analytics are collected or uploaded, and no cloud account login is required.
- **Verifiable by Packet Capture**: Audit outbound traffic directly with Wireshark, Charles, or your corporate firewall — unless you explicitly configure an external LLM API or manually run `aerotest upgrade`, AeroTest initiates zero outbound internet requests.
:::

---

## 1. Install & Launch (Choose Any One Option Below)

### Option 1: Download Native Desktop App (Recommended, Double-Click to Launch)

Download the installer for your OS and launch AeroTest Desktop directly — zero CLI setup required:

| Platform | Primary Installer | Portable / Linux Package | Checksum |
| :--- | :--- | :--- | :--- |
| **macOS Apple Silicon (`arm64`)** | [AeroTest-Desktop-1.3.0-mac-arm64.dmg](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-mac-arm64.dmg) | [AeroTest-Desktop-1.3.0-mac-arm64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-mac-arm64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **macOS Intel (`x64`)** | [AeroTest-Desktop-1.3.0-mac-x64.dmg](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-mac-x64.dmg) | [AeroTest-Desktop-1.3.0-mac-x64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-mac-x64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **Windows (`x64`)** | [AeroTest-Desktop-1.3.0-win-x64.exe](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-win-x64.exe) | [AeroTest-Desktop-1.3.0-win-x64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-win-x64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **Linux (`x86_64` / `amd64`)** | [AeroTest-Desktop-1.3.0-linux-x86_64.AppImage](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-linux-x86_64.AppImage) | [AeroTest-Desktop-1.3.0-linux-amd64.deb](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-linux-amd64.deb) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |

> Note: `.zip` is a portable archive (unzip and run, no installer required); `AppImage` is a universal single-file Linux format (mark executable and double-click to run); `.deb` is the standard Debian/Ubuntu system package.

### Option 2: 1-Line Install & Launch (`curl` / `irm`, Auto-Opens Browser)

Once `aerotest up` is ready, it **automatically opens your default browser** to the studio (pass `--no-open` on headless hosts or in CI to suppress opening a browser).

**macOS & Linux (`arm64` / `amd64`)**:

```bash
curl -fsSL https://raw.githubusercontent.com/yingshuaichen/aerotest/main/scripts/install.sh | sh
aerotest up
```

**Windows (PowerShell · `amd64` / `arm64`)**:

```powershell
irm https://raw.githubusercontent.com/yingshuaichen/aerotest/main/scripts/install.ps1 | iex
aerotest up
```

### Option 3: Zero-Install via `npx`

Launch directly via `npx` without installing a binary (also auto-opens your browser; pass `--no-open` to disable):

```bash
npx aerotest up

# Mainland China mirror:
npx --registry=https://registry.npmmirror.com aerotest up
```

---

## Other Deployment Options (Standalone Binary / Docker)

### 6-Platform Single-File Binaries (`v1.3.0`)

| Platform | Binary Archive | Checksum |
| :--- | :--- | :--- |
| **macOS Apple Silicon (`arm64`)** | [aerotest-v1.3.0-darwin-arm64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-darwin-arm64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **macOS Intel (`amd64`)** | [aerotest-v1.3.0-darwin-amd64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-darwin-amd64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **Linux (`amd64`)** | [aerotest-v1.3.0-linux-amd64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-linux-amd64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **Linux (`arm64`)** | [aerotest-v1.3.0-linux-arm64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-linux-arm64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **Windows x64 (`amd64`)** | [aerotest-v1.3.0-windows-amd64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-windows-amd64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **Windows ARM64 (`arm64`)** | [aerotest-v1.3.0-windows-arm64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-windows-arm64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |

### Docker Container *(Linux Lab Hosts · `amd64` / `arm64`)*

```bash
docker run -d \
  --name aerotest \
  -p 8080:8080 \
  -v aerotest-data:/data \
  ghcr.io/yingshuaichen/aerotest:v1.3.0
```

> All release installers, binaries, and `SHA256SUMS.txt` are published on [GitHub Releases](https://github.com/yingshuaichen/aerotest/releases).

---

## 2. First-Run Onboarding & Free Model Fallback

When `aerotest up` starts (or when you launch AeroTest Desktop):

1. **Auto-Open Studio & Language Switch**: `aerotest up` automatically opens **`http://127.0.0.1:8080`** in your browser (use `--no-open` to disable). `Personal` mode binds safely to loopback without requiring a login screen. The UI defaults to **Simplified Chinese** and supports **1-click switching to English** in the top-right header at any time.
2. **Plug In Any Phone**: Connect an Android, iOS, or HarmonyOS NEXT device via USB. The studio auto-detects devices, streams at up to 60fps, supports **persistent screenshot & screen-recording capture with 1-click sharing**, offers **2/3/4-column multi-device wall switching**, and displays **in-canvas remote-control anomaly guidance** if USB authorization or streaming needs attention.
3. **Instant AI Workbench (Free Fallback + BYOK)**: New installations include a built-in free fallback model quota so you can test natural-language device control immediately, and you can switch to your own OpenAI-compatible key (OpenAI, DeepSeek, Qwen, Gemini, or local **Ollama / vLLM**) anytime.
4. **LAN Sharing (`Team` / 14-Day Trial)**: Activate the 1-click **14-day Team trial** or apply an `AERO1` license, then start with `--listen 0.0.0.0:8080` to enable LAN collaboration across up to **2 nodes** (e.g., host + 1 Mac worker for iOS devices) and up to **15** online devices total, unlocking Cron patrols, alerts, team share links, and intranet dual-mode embedding.

---

## 3. Environment Diagnostics (`aerotest doctor`)

Run `aerotest doctor` anytime to verify USB connectivity, ADB / iOS / HDC toolchains, port availability, and host health:

```bash
# Human-readable diagnostic report with remediation hints
aerotest doctor

# Machine-readable JSON output (great for CI or GitHub Issues)
aerotest doctor --json
```

---

## 4. Connect Your AI Coding Agent (`aerotest skill install`)

Teach **Cursor, Claude Code, OpenAI Codex, Trae, or Antigravity** how to drive real phones with compact button numbering and anti-popup mis-click protection in one command:

```bash
# Install the official Dual-Habitat skill into your AI coding agent
aerotest skill install --target cursor
aerotest skill install --target claude-code
aerotest skill install --target codex
aerotest skill install --target trae
aerotest skill install --target antigravity

# Or register the AeroTest MCP server directly
aerotest mcp install --client cursor

# Query connected devices as JSON from any shell or agent
aerotest devices --json
```

---

## Studio Navigation Shortcuts

| Shortcut | Workspace | Purpose |
| :--- | :--- | :--- |
| `⌘1` / `Alt+1` | **Device Matrix** | View Android, iOS & HarmonyOS devices, filter status, run batch ops |
| `⌘2` / `Alt+2` | **AI Omni-Workbench** | `1:1:1` tri-pane AI control, human takeover, plugin slot |
| `⌘3` / `Alt+3` | **Remote Studio** | 60fps control, UI inspector, recorder, 1-to-N sync |
| `⌘4` / `Alt+4` | **4-Stage Test Studio** | YAML authoring with live preview, 3-state suites & reports |
| `⌘5` / `Alt+5` | **Diagnostics Lab** | Live profiler, capture, natural-language Mock & weak-net |
| `⌘6` / `Alt+6` | **Extensions & MCP** | Sandboxed plugins, Dual-Habitat skills & MCP profiles |
| `⌘K` | **Command Palette** | Jump to any device, preset, or action |

---

## Next Steps

- Connect physical hardware: [Connect Devices (Android / iOS / HarmonyOS)](/guide/devices)
- Master the tri-pane console: [AI Omni-Workbench](/guide/agent-workbench)
- Wire up AI IDEs & CLI: [CLI, MCP & Skills](/guide/mcp-server)
- Build plugins or embed into your R&D portal: [Plugins SDK & Seamless System Embedding](/guide/plugins-and-harness)
