# 30-Second Quick Start

AeroTest v1.0.1 ships as a **single zero-dependency binary** (`aerotest`) across macOS, Linux, and Windows — no Java, Python, Node.js, or external database required.

---

## 1. Install & Launch (`aerotest up`)

### macOS & Linux (`arm64` / `amd64`)

```bash
curl -fsSL https://raw.githubusercontent.com/yingshuaichen/aerotest/main/scripts/install.sh | sh
aerotest up
```

### Windows (PowerShell)

```powershell
irm https://raw.githubusercontent.com/yingshuaichen/aerotest/main/scripts/install.ps1 | iex
aerotest up
```

### Zero-Install via `npx`

```bash
npx aerotest up

# Mainland China mirror:
npx --registry=https://registry.npmmirror.com aerotest up
```

### Docker Container *(Linux Lab Hosts · `amd64` / `arm64`)*

```bash
docker run -d \
  --name aerotest \
  -p 8080:8080 \
  -v aerotest-data:/data \
  ghcr.io/yingshuaichen/aerotest:v1.0.1
```

> Direct binary archives and `SHA256SUMS.txt` are also available on [GitHub Releases](https://github.com/yingshuaichen/aerotest/releases).

---

## 2. First-Run Onboarding & Free Model Fallback

When `aerotest up` starts:

1. **Passwordless Localhost**: Open **`http://127.0.0.1:8080`** in your browser — `Personal` mode binds safely to loopback without requiring a login screen.
2. **Plug In Any Phone**: Connect an Android, iOS, or HarmonyOS NEXT device via USB. The studio auto-detects devices and streams at up to 60fps.
3. **Instant AI Workbench (Free Fallback + BYOK)**: New installations include a built-in free fallback model quota so you can test natural-language device control immediately, and you can switch to your own OpenAI-compatible key (OpenAI, DeepSeek, Qwen, Gemini, or local **Ollama / vLLM**) anytime.
4. **LAN Sharing (`Team` / 14-Day Trial)**: Activate the 1-click **14-day Team trial** or apply an `AERO1` license, then start with `--listen 0.0.0.0:8080` to share up to 15 devices/host across your LAN.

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
