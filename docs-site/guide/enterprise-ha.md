# Editions & Enterprise HA

AeroTest v1.3.0 uses a transparent **Core-Closed, Ecosystem-Open** architecture: **one unified `aerotest` binary** ships all tiers (`Personal`, `Team`, and `Enterprise`) and upgrades in place via offline licenses — no reinstallation or data migration required. All surrounding ecosystem packages (TypeScript Plugin SDK, official plugins, Dual-Habitat `SKILL.md` catalog, and CI/embed examples) are MIT open source at [`yingshuaichen/aerotest`](https://github.com/yingshuaichen/aerotest).

---

## 1. Personal vs. Team vs. Enterprise

| Capability | `Personal` *(Free Forever)* | `Team` *(LAN Collaboration)* | `Enterprise` *(Multi-Site HA)* |
| :--- | :--- | :--- | :--- |
| **Activation** | Free forever + **built-in 1-click 14-day Team trial** | Offline license in-place upgrade | Offline cluster license in-place upgrade |
| **Data Storage** | Built-in zero-config single-file **SQLite** (`~/.aerotest/`) | Built-in zero-config single-file **SQLite** (`~/.aerotest/`, or Docker `/data` volume) | **PostgreSQL + Redis** HA external storage |
| **Access & Device Quota** | Localhost (`127.0.0.1`) only · up to **5** local USB devices | LAN team collaboration · up to **2 nodes** (e.g., host + 1 Mac worker for iOS) · up to **15** online devices total | Unlimited distributed `aerotest-agent` node clusters · PostgreSQL + Redis HA · Kubernetes |
| **AI, CLI & MCP** | Full AI Omni-Workbench (free fallback + BYOK) · local `aerotest --json` CLI & MCP | Shared team models · team Dual-Habitat Skill library · LAN CLI/MCP | Private LLM gateway (`vLLM`/`Ollama`) · **5-tier RBAC / SSO** · immutable audit logs |
| **Test Engineering** | Full recording, page & multi-modal element library, single/multi-device concurrent playback & test suite execution | Unlocks Cron scheduled patrols, alerts/advanced notifications, 3-state gates (`passed / failed / not_tested`), media & report share links | Multi-workspace isolation · cross-host matrix sharding · pure-Go W3C WebDriver gateway |
| **Embed & Hardware Safety** | `aerotest doctor` · protected-screen interactive overlay (intranet embed & share links require `Team`+) | Intranet full-site & chromeless dual-mode embed · team share links · battery thermal patrol auto-pause | White-label seamless embed · **smart-PDU physical power cutoff watchdog** · OIDC/LDAP SSO & dynamic blind watermarks |

---

## 2. Zero-Config Local Storage & Enterprise HA

- **Zero-Config Embedded SQLite**: Both `Personal` and `Team` control nodes embed a single-file **SQLite** database with zero configuration. All test cases, suites, run histories, screenshots/recordings, and settings are stored locally under **`~/.aerotest/`** (or in the mounted `/data` volume for Docker) — no external database setup required. `Team` also supports connecting 1 remote `aerotest-agent` worker node (up to 2 nodes total, e.g., a Linux host + 1 Mac worker for iOS devices, up to 15 online devices total).
- **Multi-Host Agent Hub**: Distribute USB device racks across Linux and Mac mini hosts (avoiding USB controller limits) connected over outbound WebSockets to stateless HA control planes backed by PostgreSQL and Redis.
- **Air-Gapped & Offline Ready**: Zero external phone-home dependencies; validated via signed **Ed25519 offline `AERO1` license** files and compatible with intranet `vLLM` / `Ollama` LLM gateways.
- **Zero-Disruption W3C WebDriver Transition**: Point existing Python/Java/JS W3C WebDriver test suites at `https://<aerotest-cluster>/wd/hub` while gradually adopting AeroTest's AI Omni-Workbench and 4-stage YAML CI gates.
- **7×24 Hardware Protection**: Combines real-time battery thermal telemetry (`≥ 42°C`) with automated smart-PDU port power cutoff webhooks to prevent battery swelling in unattended labs.

---

## Request a Team / Enterprise License or POC

- **Instant Trial**: Click **Start 14-Day Team Trial** directly inside AeroTest v1.3.0.
- **Commercial Contact**: Email [chenyingshuaieric@gmail.com](mailto:chenyingshuaieric@gmail.com) with your approximate device count, deployment topology (LAN / on-prem / air-gapped), and target platforms.
