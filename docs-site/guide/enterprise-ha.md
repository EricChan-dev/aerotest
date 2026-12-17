# Editions & Enterprise HA

AeroTest v1.0.0 uses a transparent **Core-Closed, Ecosystem-Open** architecture: **one unified `aerotest` binary** ships all tiers (`Personal`, `Team`, and `Enterprise`) and unlocks capabilities in place via offline Ed25519 `AERO1` licenses — no reinstallation or data migration required. All surrounding ecosystem packages (TypeScript Plugin SDK, official plugins, Dual-Habitat `SKILL.md` catalog, and CI/embed examples) are MIT open source at [`yingshuaichen/aerotest`](https://github.com/yingshuaichen/aerotest).

---

## 1. Personal vs. Team vs. Enterprise

| Capability | `Personal` *(Free Forever)* | `Team` *(LAN Collaboration)* | `Enterprise` *(Multi-Site HA)* |
| :--- | :--- | :--- | :--- |
| **Activation** | Free forever, no nag popups + **1-click 14-day Team trial** | Offline Ed25519 `AERO1` license | Offline Ed25519 `AERO1` cluster license |
| **Access & Device Quota** | `127.0.0.1` localhost · up to **2** USB devices | `0.0.0.0` LAN collaboration · up to **15** devices/host | Unlimited multi-host clusters · PostgreSQL + Redis HA · Kubernetes |
| **AI, CLI & MCP** | Full AI Omni-Workbench (free fallback + BYOK) · local `aerotest --json` CLI & MCP | Shared team models · team Dual-Habitat Skill library · LAN CLI/MCP | Private LLM gateway (`vLLM`/`Ollama`) · **5-tier RBAC** · immutable audit logs |
| **Test Engineering** | Single YAML case authoring & local trial runs | Full **4-stage Test Studio** · 3-state gates (`passed / failed / not_tested`) · Cron patrols · ChatOps alerts | Multi-workspace isolation · cross-host matrix sharding · pure-Go `/wd/hub` W3C WebDriver gateway |
| **Embed & Hardware Safety** | Localhost `?embed=1` preview · `aerotest doctor` · `FLAG_SECURE` 1:1 overlay | Intranet `full`/`chromeless` iframe (`at_emb_...`) · battery thermal patrol auto-pause | White-label `hideBranding=1` · **smart-PDU power cutoff watchdog** · OIDC/LDAP SSO & dynamic blind watermarks |

---

## 2. Enterprise Architecture Highlights

- **Multi-Host Agent Hub**: Distribute USB device racks across Linux and Mac mini hosts (avoiding USB controller limits) connected over outbound WebSockets to stateless HA control planes backed by PostgreSQL and Redis.
- **Air-Gapped & Offline Ready**: Zero external phone-home dependencies; validated via signed **Ed25519 offline `AERO1` license** files and compatible with intranet `vLLM` / `Ollama` LLM gateways.
- **Zero-Disruption W3C WebDriver Transition**: Point existing Python/Java/JS W3C WebDriver test suites at `https://<aerotest-cluster>/wd/hub` while gradually adopting AeroTest's AI Omni-Workbench and 4-stage YAML CI gates.
- **7×24 Hardware Protection**: Combines real-time battery thermal telemetry (`≥ 42°C`) with automated smart-PDU port power cutoff webhooks to prevent battery swelling in unattended labs.

---

## Request a Team / Enterprise License or POC

- **Instant Trial**: Click **Start 14-Day Team Trial** directly inside AeroTest v1.0.0.
- **Commercial Contact**: Email [chenyingshuaieric@gmail.com](mailto:chenyingshuaieric@gmail.com) with your approximate device count, deployment topology (LAN / on-prem / air-gapped), and target platforms.
