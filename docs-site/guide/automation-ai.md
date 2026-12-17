# Script Recording, Dual-Mode Playback, Multi-Device Matrix & CI Gate

Scale smoothly from operating one real phone to **Script Automation Recording & Dual-Mode Playback** — the core foundation for **1-to-N multi-device orchestration, batch operations, parallel regression suites, and deterministic CI/CD release gates**.

![4-Stage Test Engineering Studio](/screenshots/02-engineering-studio.png)

---

## 1. Script Recording, Library Reuse & Dual-Mode Batch Playback

Instead of hand-writing brittle selectors or maintaining fragile screen-coordinate scripts, AeroTest turns natural real-device operation into reusable, resilient automation assets:

**Record Once on 1 Device → Reuse Page & Element Library → Dual-Mode Playback → 1-to-N & Batch Automation**

### Step 1: Record Naturally on 1 Real Device (15+ Event & Assertion Types)
Open any case in **4-Stage Test Engineering Studio (`⌘4`)** with the **live 60fps real-device screen on the right** and start recording:
- **Smart Launcher-to-`launchApp` Upgrade**: Tapping an app icon on the home screen automatically resolves the package/bundle ID and records a portable `launchApp` step instead of a fragile coordinate tap.
- **Continuous `inputText` + Backspace Aggregation**: Typing a full field (including corrections/backspaces) coalesces cleanly into a single semantic `inputText` step rather than dozens of noisy keystroke events.
- **Full Gesture, Key & Assertion Coverage**: Captures taps, swipes, long presses, hardware/system `keyEvent` actions, and **one-click visibility/text/attribute assertions** right during recording.
- **Visual Editing & Drag-and-Drop Reordering**: Reorder steps by dragging, toggle individual steps off/on, or edit the underlying declarative YAML at any time — or export a verified flow directly from an AI Workbench run.

### Step 2: Element-Library-First Reuse & One-Click Batch Save
- **Automatic Library Match During Recording**: Every recorded tap or input queries your active Project's **Page Library & Element Library** first. When a matching element already exists, AeroTest binds it automatically and displays an inline **reused** badge so teams avoid duplicate locators.
- **Auto-Cropped Snapshots & Batch Save**: For newly discovered controls, AeroTest captures both structured locators (`id` / `accessibilityId` / `text` / `xpath`) and a cropped element snapshot thumbnail. When saving the case, batch-save new elements into target Pages in one click.
- **One-Click AI Page Capture**: Populate or refresh a Page Library in seconds with automatic page cover capture, interactive control filtering, cropped thumbnails, AI semantic naming (with zero-config heuristic fallback), and `New / Existing / Update` deduplication preview. Safe page deletion moves elements to **Ungrouped** without losing assets.

### Step 3: Deterministic Dual-Mode Playback (3-Tier Resilience)
Every recorded or authored step executes through a **3-tier resilience chain** with **zero CGo/OpenCV dependency**:
1. **Structured Locator (`locator_first`)**: Fast, deterministic UI-tree lookup (`id` / `accessibilityId` / `text` / `xpath`).
2. **Pure-Go Element Snapshot Image Fallback (`image_only` or fallback)**: If a UI tree node changes or renders inside a custom canvas/WebView, AeroTest automatically falls back to pure-Go template matching against the element's cropped snapshot.
3. **AI Self-Healing**: When both locator and visual snapshot shift across app versions, AI self-healing locates the intended control and keeps your suite green without silent mis-clicks.

### Step 4: Fan Out From 1 Device to 1-to-N & Batch Automation
Once verified on one phone, that single recorded YAML workflow immediately powers every downstream automation workflow:
- **Single-Device Rapid Debugging**: Iterate with **"Run From This Step"**, per-step disable toggles, and temporary environment overrides without restarting long flows from step 1.
- **1-to-N Parallel Batch Suites**: Select any N Android, iOS, or HarmonyOS NEXT devices to replay the same flow concurrently across models, resolutions, and OS versions.
- **24/7 Scheduled Patrols & CI/CD Release Gates**: Attach the recorded workflow to recurring Cron patrols or trigger it headlessly from GitHub Actions, GitLab CI, or Jenkins.

---

## 2. Multi-Device Batch Ops & Unlimited 1-to-N Live Wall

Select any number of online Android, iOS, and HarmonyOS NEXT devices in **Device Matrix (`⌘1`)** to:

- **Batch Install & Launch**: Upload one `.apk`, `.ipa`, or `.hap` and install concurrently across selected devices.
- **Batch Maintenance**: Clear app data, launch/stop apps, return Home, or apply weak-network presets across the fleet.
- **Adaptive Multi-Device Live Wall & 1-to-N Semantic Sync**: Monitor any number of real phones in an adaptive grid (2/3/4 columns, not limited to 2×2); operate one master device while follower phones replicate actions semantically on the same recording/playback foundation; any follower that triggers a crash, HTTP `5xx`, or severe frame drop flashes a **red-border alert** with 1-click Bug Forensics.

---

## 3. Transparent Remote Device Tunnels (`connect`)

Need to attach local CLI scripts, debuggers, or custom automation runners to remote phones in your AeroTest lab without changing your workflow?

```bash
# Expose a remote Android (Virtual adbd), iOS (WDA HTTP proxy), or HarmonyOS NEXT (HDC proxy) locally
aerotest connect <DEVICE_SERIAL>
```

- **Zero `adb tcpip 5555`** and zero disruption to live screen streaming.
- Cleanly tears down and releases the device lease on `Ctrl+C`.
- See our CI & YAML workflow templates in [`examples/`](https://github.com/yingshuaichen/aerotest/tree/main/examples).

---

## 4. Dual-Track Assertions, Concurrent Fleet Runs & CI Gate (`run`)

Combine recorded/authored YAML cases with strict verification gates across any device fleet:

- **Manual Assertions & AI-Generated Assertions**: Insert precise assertions manually while recording or editing (text, control attributes, HTTP status codes, visual baselines), or let AI generate verification assertions automatically during exploration.
- **Strict 3-State Release Gates & CI Reporting**: Enforces strict **`passed` / `failed` / `not_tested`** release gates against false greens, and exports offline HTML matrix reports plus JUnit XML for GitHub Actions, GitLab CI, or Jenkins:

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

## 5. Visual Regression, Cron Patrols & ChatOps Alerts

- **Pure-Go Visual Regression (`assertVisual`)**: Capture baseline screenshots in **Test Projects → Visual Baselines (`⌘4`)** with automatic status-bar masking and custom normalized ignore regions. Add `assertVisual` steps in YAML cases or call `compare_visual_baseline` from AI/MCP to inspect heatmap / side-by-side / curtain-slider diffs and approve UI updates in 1 click.
- **Scheduled Cron Patrols**: Configure recurring 5-field Cron or `@every` schedules in **Test Projects → Scheduled Patrols (`⌘4`)** to run saved suites, test cases, or AI smoke patrols automatically with overlap protection.
- **Multi-Channel Alerting**: Connect **Feishu**, **DingTalk** (HMAC-SHA256 signed), **WeCom**, **Slack** (Block Kit), or custom signed **Webhooks** in **Extensions → Alert Channels (`⌘6`)** for suite/patrol/visual failures, unexpected device disconnects, and battery thermal alerts (`≥ 42°C`).

![Unified Execution Runs & Reports](/screenshots/08-unified-runs.png)

::: tip Migrating Large Legacy W3C WebDriver Suites?
**AeroTest Enterprise** includes a built-in pure-Go `/wd/hub` W3C WebDriver gateway so existing Python/Java/JS W3C WebDriver suites can target your AeroTest fleet directly without maintaining heavy external hub clusters.
:::
