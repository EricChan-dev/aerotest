# What is AeroTest?

AeroTest is a lightweight, self-hosted **AI-native real-device cloud testing platform** for physical **Android, iOS (15–26), and HarmonyOS NEXT** phones.

Instead of stitching together a heavy device farm, a separate proxy tool, a profiler, and brittle UI scripts, AeroTest combines all four into one clean workspace.

---

## Problems AeroTest Solves

1. **Legacy device farms are too heavy to deploy**
   Traditional open-source farms require maintaining multiple runtimes and databases, and struggle to support modern Android, iOS, and HarmonyOS NEXT together. AeroTest starts in 30 seconds from a single zero-dependency `aerotest` binary.
2. **Remote screens alone do not fix bugs**
   Seeing a phone screen is only step one. AeroTest builds live performance graphs, HTTP/HTTPS traffic capture, natural-language API mocking, overseas weak-network simulation, and 1-click bug forensics right into the same studio.
3. **AI coding tools need a safe, shared real-device pool**
   AI assistants can write mobile code quickly, yet cannot easily grab a shared test phone, pause for human login/CAPTCHA, or turn explorations into repeatable CI checks. AeroTest connects AI IDEs directly to real hardware via MCP and exports verified runs as deterministic YAML tests.

---

## How AeroTest Fits the Ecosystem

AeroTest replaces legacy device farms (**OpenSTF / Sonic**) while **working alongside** modern AI execution engines (**Midscene.js, Maestro, mobile-mcp**):

| Area | **AeroTest** | **OpenSTF / Sonic** | **Midscene.js / Maestro / mobile-mcp** |
| :--- | :--- | :--- | :--- |
| **Setup** | Single `aerotest` binary (`aerotest up`, 30s start) | Multi-service stack (`Sonic` archived) | Local CLI / Node / Java runtime |
| **Tri-Platform Hardware** | Android, iOS & HarmonyOS NEXT | Partial Android/iOS | Varies (mostly local USB) |
| **Shared Pool & Batch Matrix** | ✅ Personal / Team LAN / Enterprise pool, batch ops, 1-to-N sync wall | Basic screen share only | Local USB only *(connects to AeroTest remote pool via `aerotest connect`)* |
| **Diagnostics & Forensics** | ✅ Live Profiler, capture, NL Mock, weak-net, 1-click ZIP | Logs & screenshots only | Focused on UI actions |
| **AI MCP & Human Takeover** | ✅ 34 MCP tools (incl. WebView CDP & Visual Diff), 60fps human takeover & YAML CI | None | Script/CLI driven (no web 60fps takeover) |

---

## The Explore → Standardize → Gate Loop

1. **Explore**: Run manual 1-to-N checks, let an AI IDE explore via `aerotest --json` / MCP, or attach Midscene.js via `aerotest connect`.
2. **Diagnose**: Capture network traffic, mock edge cases in natural language, or export a 1-click bug forensics bundle when something fails.
3. **Standardize**: Save verified steps as clean YAML and gate every pull request with `aerotest run --wait --junit`.

👉 Ready to try it? Head to [Quick Start](/guide/getting-started).
