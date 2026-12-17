# 4-Stage Test Studio, Matrix & CI Gate

Scale from single-phone debugging to 4-stage YAML test engineering, multi-device fleet verification, transparent remote device tunneling, and deterministic CI pipelines.

![4-Stage Test Engineering Studio](/screenshots/02-engineering-studio.png)

---

## 1. Multi-Device Batch Ops & Unlimited 1-to-N Live Wall

Select any number of online Android, iOS, and HarmonyOS NEXT devices in **Device Matrix (`⌘1`)** to:

- **Batch Install & Launch**: Upload one `.apk`, `.ipa`, or `.hap` and install concurrently across selected devices.
- **Batch Maintenance**: Clear app data, launch/stop apps, return Home, or apply weak-network presets across the fleet.
- **Adaptive Multi-Device Live Wall & 1-to-N Semantic Sync**: Monitor any number of real phones in an adaptive grid (not limited to 2×2); operate one master device while follower phones replicate actions semantically; any follower that triggers a crash, HTTP `5xx`, or severe frame drop flashes a **red-border alert** with 1-click Bug Forensics.

---

## 2. Transparent Remote Device Tunnels (`connect`)

Need to attach local CLI scripts, debuggers, or custom automation runners to remote phones in your AeroTest lab without changing your workflow?

```bash
# Expose a remote Android (Virtual adbd), iOS (WDA HTTP proxy), or HarmonyOS NEXT (HDC proxy) locally
aerotest connect <DEVICE_SERIAL>
```

- **Zero `adb tcpip 5555`** and zero disruption to live screen streaming.
- Cleanly tears down and releases the device lease on `Ctrl+C`.
- See our CI & YAML workflow templates in [`examples/`](https://github.com/yingshuaichen/aerotest/tree/main/examples).

---

## 3. Case Authoring, Dual-Track Assertions, Concurrent Fleet Runs & CI Gate (`run`)

The 4-Stage Test Engineering Studio unifies authoring, assertions, debugging, and multi-device gating:

- **Manual Authoring & Live Auto-Recording Side by Side**: Visually compose steps or edit declarative YAML on the left paired with a **live 60fps real-device screen on the right**, automatically record semantic scripts across 15+ event types while operating a phone — complete with **automatic app-launch detection, continuous text-input aggregation, drag-and-drop step reordering, full assertion events, and Element-Library-First reuse** (matching active project elements inline and batch-saving newly cropped elements on case save) — or export directly from an AI run.
- **Project → Page Library → Multi-Mode Element Library**: Organize reusable UI assets by page manually (safe page deletion moves elements to **Ungrouped**) or via **One-Click AI Page Capture** (auto page cover, filtered interactive elements, cropped thumbnails, AI semantic naming with zero-config heuristic fallback, and `New / Existing / Update` deduplication preview). Elements support Structured Locators (`id` / `accessibilityId` / `text` / `xpath`), **Pure-Go Cropped Element Snapshot Image Matching** (`image_only`, zero CGo/OpenCV dependency), and **Dual-Mode Resilience** (`locator_first` with automatic image snapshot fallback before AI self-healing).
- **Manual Assertions & AI-Generated Assertions**: Insert precise assertions manually while recording or editing (text, control attributes, HTTP status codes, visual baselines), or let AI generate verification assertions automatically during exploration.
- **Concurrent Execution on Any Device Selection & Fast Debugging**: Select any number of real devices to run suites concurrently, and iterate rapidly with "Run From This Step", per-step disable toggles, and temporary environment overrides.
- **3-Tier AI Locator Self-Healing & Strict 3-State Gates**: Recovers cleanly from minor UI ID shifts, enforces strict **`passed` / `failed` / `not_tested`** release gates against false greens, and exports offline HTML matrix reports plus JUnit XML for GitHub Actions, GitLab CI, or Jenkins:

```bash
aerotest run ./tests/checkout-smoke.yaml \
  --server http://lab.internal:8080 \
  --token "$AEROTEST_TOKEN" \
  --wait \
  --junit ./reports/junit.xml
```

| Exit Code | Meaning |
| :--- | :--- |
| **`0`** | All test cases passed across target devices |
| **`1`** | One or more assertions failed or timed out |
| **`2`** | Invalid CLI arguments, YAML syntax, or server connection error |

![Multi-Device Suites & 3-State Release Gates](/screenshots/07-suites-and-gates.png)

---

## 4. Visual Regression, Cron Patrols & ChatOps Alerts

- **Pure-Go Visual Regression (`assertVisual`)**: Capture baseline screenshots in **Test Projects → Visual Baselines (`⌘4`)** with automatic status-bar masking and custom normalized ignore regions. Add `assertVisual` steps in YAML cases or call `compare_visual_baseline` from AI/MCP to inspect heatmap / side-by-side / curtain-slider diffs and approve UI updates in 1 click.
- **Scheduled Cron Patrols**: Configure recurring 5-field Cron or `@every` schedules in **Test Projects → Scheduled Patrols (`⌘4`)** to run saved suites, test cases, or AI smoke patrols automatically with overlap protection.
- **Multi-Channel Alerting**: Connect **Feishu**, **DingTalk** (HMAC-SHA256 signed), **WeCom**, **Slack** (Block Kit), or custom signed **Webhooks** in **Extensions → Alert Channels (`⌘6`)** for suite/patrol/visual failures, unexpected device disconnects, and battery thermal alerts (`≥ 42°C`).

![Unified Execution Runs & Reports](/screenshots/08-unified-runs.png)

::: tip Migrating Large Legacy W3C WebDriver Suites?
**AeroTest Enterprise** includes a built-in pure-Go `/wd/hub` W3C WebDriver gateway so existing Python/Java/JS W3C WebDriver suites can target your AeroTest fleet directly without maintaining heavy external hub clusters.
:::
