# Getting Started: 4 Run Modes

AeroTest is engineered around **Progressive Scaling**: whether you are an individual mobile engineer debugging a single handset at your desk or an enterprise QA organization operating hundreds of Android, iOS, and HarmonyOS NEXT devices across data centers, you run the exact same zero-CGO binaries and wire protocol.

---

## Prerequisites: Prepare Your Physical Devices

Before starting AeroTest, enable USB/network debugging on your target phones (see [Tri-Platform Device Setup](/en/guide/devices) for OEM-specific tuning):

- **Android (Android 4.4 – 15+)**: Enable **Developer options → USB debugging** (on Xiaomi MIUI/HyperOS, also toggle *USB debugging (Security settings)* if available—though AeroTest automatically self-heals via ADB Shell input even if left off). Confirm `adb devices` shows `device`.
- **HarmonyOS NEXT (5.0+ Pure HarmonyOS)**: Enable **Developer options → USB debugging** and install Huawei DevEco Studio or standalone Command Line Tools (`hdc`). Confirm `hdc list targets` lists your UDID (AeroTest automatically discovers DevEco Studio SDK paths even when `hdc` is not in `PATH`).
- **HarmonyOS 2.0 – 4.2 (Dual-Framework)**: Connect via standard USB debugging (`adb`). AeroTest automatically fingerprints the HarmonyOS version, displays the HarmonyOS badge, and delivers 60fps Scrcpy H.264 hardware streaming.
- **iOS (iOS 12 – 18+)**: Connect via USB to a macOS host (or Linux host running `usbmuxd`), tap **Trust This Computer**, and ensure a signed WebDriverAgent (`WDA`, default port `8100`) is running on the device.

---

## Mode 1: Single Binary on Localhost (Zero Config, Passwordless)

Ideal for individual developers and QA engineers inspecting UI trees, streaming live Logcat/Hilog, and recording or replaying tests locally.

### 1. Download or Build from Source

Grab prebuilt archives for `darwin/arm64`, `darwin/amd64`, `linux/amd64`, `linux/arm64`, or `windows/amd64` from [GitHub Releases](https://github.com/EricChan-dev/aerotest/releases), or build statically from source:

```bash
git clone https://github.com/EricChan-dev/aerotest.git
cd aerotest
make build
```

This produces two `CGO_ENABLED=0` static binaries:
- `bin/aerotest-server` (~17 MB, embedding the React 19 Web Studio, pure-Go SQLite, and in-process `agentcore`)
- `bin/aerotest-agent` (~7.3 MB, standalone distributed device node)

### 2. Launch

```bash
./bin/aerotest-server
```

Default behavior:
- Binds strictly to loopback `127.0.0.1:8080` and enters **`local` passwordless mode** (accessible only to local processes for friction-free security).
- Runs the embedded `agentcore` (`--embed-agent=true`) over an in-process zero-copy memory bridge to manage local Android, iOS, and HarmonyOS devices immediately.
- Persists state in `~/.aerotest/data/aerotest.db`.

Open `http://127.0.0.1:8080` in your browser to start controlling devices.

---

## Mode 2: Native Desktop Client (3-State Hot-Switchable Roles)

For engineers who prefer a turnkey desktop app over CLI terminals, AeroTest ships native Electron clients:
- **macOS**: `AeroTest.app` (`.dmg` / `.zip` for Apple Silicon `arm64` and Intel `x64`)
- **Windows**: NSIS installer (`.exe` / `.zip`, hardened for Windows 1080p@150% HiDPI scaling without window clipping)
- **Linux**: `.AppImage` and `.deb`

### Desktop Hardening Highlights

1. **Automatic `adb` & `hdc` Discovery**: Automatically injects standard Android SDK and Huawei DevEco Studio toolchain directories (`%LOCALAPPDATA%\Android\Sdk\platform-tools`, `%LOCALAPPDATA%\Huawei\Sdk\*\toolchains`, `/Applications/DevEco-Studio.app/Contents/sdk/*/openharmony/toolchains`) into the Sidecar environment.
2. **Corporate Proxy Bypass**: Configures `proxyBypassRules: "<local>,127.0.0.1,localhost"` on startup so corporate HTTP proxies never hijack local Sidecar WebSockets.
3. **Sidecar Crash Self-Healing**: Exponential-backoff auto-restart (up to 3 consecutive recoveries) paired with live Sidecar logs and 1-click AI diagnostics.

### 1-Click Role Switching

Click the **"Desktop Engine · Ready"** pill in the top bar to switch roles live without restarting the application:

| Desktop Role | Runtime Behavior | Best For |
| :--- | :--- | :--- |
| **Local Personal (`local`)** | Runs embedded `aerotest-server` on `127.0.0.1` | Zero-login personal debugging of USB devices on your desk. |
| **LAN Shared (`lan_share`)** | Binds `0.0.0.0:8080` with mandatory JWT password auth | Sharing a test handset on your desk with teammates on the same Wi-Fi/LAN subnet. |
| **Cluster Agent (`cluster_agent`)** | Runs as `aerotest-agent` dialing a central Server | Contributing workstation or lab Mac mini devices into a company-wide device pool. |

---

## Mode 3: Docker & Docker Compose

Ideal for always-on team lab servers.

### Option A: Bridging Host ADB (macOS / Windows / Linux)

On macOS and Windows, Docker Desktop runs inside a lightweight VM without direct USB bus passthrough. Start the host ADB server in TCP listen mode first, then launch Compose:

```bash
# 1. Expose host ADB server on port 5037
adb -a nodaemon server start

# 2. Launch AeroTest container (connects to host.docker.internal:5037 by default)
docker compose up -d
```

### Option B: Linux Bare-Metal USB Bus Passthrough

On a Linux host, mount `/dev/bus/usb` directly into the container:

```bash
docker run -d \
  --name aerotest-server \
  --restart unless-stopped \
  --privileged \
  -p 8080:8080 \
  -v /dev/bus/usb:/dev/bus/usb \
  -v aerotest_data:/data \
  -e AEROTEST_LISTEN="0.0.0.0:8080" \
  -e AEROTEST_ADB_SERVER_ADDR="" \
  ghcr.io/ericchan-dev/aerotest:v0.2.0
```

> [!IMPORTANT]
> **Automatic Non-Loopback Auth Enforcement**: Whenever `--listen` / `AEROTEST_LISTEN` binds a non-loopback interface (such as `0.0.0.0:8080` or a LAN IP), AeroTest **always enforces `server` authentication mode**. Visiting `http://<server-ip>:8080` for the first time prompts you to initialize the primary `super_admin` account.

---

## Mode 4: Distributed Multi-Agent Cluster (1 Central Server + N Remote Agents)

When physical devices sit across multiple office locations, RF shield racks, or dedicated Mac minis, separate the control plane from device acquisition nodes:

```mermaid
flowchart LR
  Browser["Engineer Browser<br/>React 19 Web Studio"]
  Server["Central Control Plane<br/>aerotest-server (--embed-agent=false)"]
  NodeMac["Mac mini Node<br/>aerotest-agent (iOS + HarmonyOS)"]
  NodeLinux["Linux Rack Node<br/>aerotest-agent (32x Android USB Hub)"]
  NodeWin["Windows Test Bench<br/>aerotest-agent (IVI / HarmonyOS / Android)"]

  Browser <-->|"HTTP REST + 12B Binary WS / WebRTC"| Server
  NodeMac -->|"Outbound Reverse WS Mux Tunnel (AgentToken)"| Server
  NodeLinux -->|"Outbound Reverse WS Mux Tunnel (AgentToken)"| Server
  NodeWin -->|"Outbound Reverse WS Mux Tunnel (AgentToken)"| Server
```

### Step 1: Start the Central Control Plane

```bash
./bin/aerotest-server \
  --listen 0.0.0.0:8080 \
  --mode server \
  --embed-agent=false \
  --agent-token "agt_prod_9f8e7d6c5b4a3210"
```

### Step 2: Join Remote `aerotest-agent` Nodes

Each `aerotest-agent` dials outbound to the central Server over WebSocket (**no inbound port forwarding or public IP needed on lab machines—traverses corporate NAT cleanly**):

```bash
./bin/aerotest-agent \
  --server "http://10.20.30.40:8080" \
  --token "agt_prod_9f8e7d6c5b4a3210" \
  --name "SFO-Lab-MacMini-01"
```

All connected Android, iOS, and HarmonyOS NEXT devices appear in the central workspace within 1 second.

---

## CLI Flags & Environment Variables Reference

### `aerotest-server` Options

| CLI Flag | Environment Variable | Default | Description |
| :--- | :--- | :--- | :--- |
| `--listen` | `AEROTEST_LISTEN` | `127.0.0.1:8080` | HTTP/WebSocket listen address; non-loopback forces `server` auth mode |
| `--mode` | `AEROTEST_MODE` | `auto` | Auth mode: `auto` \| `local` (loopback only) \| `server` (JWT + RBAC) |
| `--embed-agent` | `AEROTEST_EMBED_AGENT` | `true` | Run embedded zero-copy local device Agent in-process |
| `--data-dir` | `AEROTEST_DATA_DIR` | `~/.aerotest/data` (`/data` in Docker) | Persistent data directory for SQLite and artifacts |
| `--database-url` | `AEROTEST_DATABASE_URL` | *(empty, uses SQLite)* | Set `postgres://...` to switch to pure-Go PostgreSQL storage |
| `--redis-url` | `AEROTEST_REDIS_URL` | *(empty, uses memory)* | Set `redis://...` to enable HA distributed lease locks & Pub/Sub sync |
| `--jwt-secret` | `AEROTEST_JWT_SECRET` | *(auto-generated)* | Shared JWT signing key required across multi-replica HA servers |
| `--agent-token` | `AEROTEST_AGENT_TOKEN` | *(auto-generated & logged)* | Shared bearer secret authenticating remote `aerotest-agent` nodes |
| `--trusted-proxies` | `AEROTEST_TRUSTED_PROXIES` | *(empty)* | Comma-separated trusted proxy IPs/CIDRs for real client IP watermark attribution |
| `--adb-addr` | `AEROTEST_ADB_SERVER_ADDR` | `127.0.0.1:5037` | ADB Smart Socket address for the embedded Agent |

### `aerotest-agent` Options

| CLI Flag | Environment Variable | Default | Description |
| :--- | :--- | :--- | :--- |
| `--server` | `AEROTEST_SERVER_URL` | `ws://127.0.0.1:8080/api/v1/agent/control` | Central Server base URL (`http://host:port`) or full control WS endpoint |
| `--token` | `AEROTEST_AGENT_TOKEN` | *(empty)* | Shared bearer token matching `--agent-token` on the Server |
| `--id` | `AEROTEST_AGENT_ID` | `agent-<hostname>` | Unique node identifier |
| `--name` | `AEROTEST_AGENT_NAME` | `<hostname>` | Human-readable node label shown in the Web Studio |
| `--adb-addr` | `AEROTEST_ADB_SERVER_ADDR` | `127.0.0.1:5037` | Local or bridged ADB Server socket address |
| *(env only)* | `AEROTEST_HDC_PATH` | *(auto-discovered)* | Optional explicit path to HarmonyOS `hdc` executable |

---

## Next Steps

- Explore how Zero-CGO compilation and the 4+1 compatibility ladder work: [Zero-CGO Architecture & Compatibility](/en/guide/architecture)
- Configure Android OEM ROMs, iOS WDA, and HarmonyOS NEXT devices: [Tri-Platform Device Setup](/en/guide/devices)
- Deploy stateless HA replicas on Docker Compose or Kubernetes Helm: [PostgreSQL + Redis Enterprise HA](/en/guide/enterprise-ha)
