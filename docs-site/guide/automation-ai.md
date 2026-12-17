# 4-Stage Test Studio, Matrix & CI Gate

Scale from single-phone debugging to 4-stage YAML test engineering, multi-device fleet verification, transparent remote device tunneling, and deterministic CI pipelines.

![4-Stage Test Engineering Studio](/screenshots/02-engineering-studio.png)

---

## 1. Multi-Device Batch Ops & 1-to-N Sync Wall

Select multiple online Android, iOS, and HarmonyOS NEXT devices in **Device Matrix (`⌘1`)** to:

- **Batch Install & Launch**: Upload one `.apk`, `.ipa`, or `.hap` and install concurrently across selected devices.
- **Batch Maintenance**: Clear app data, launch/stop apps, return Home, or apply weak-network presets across the fleet.
- **1-to-N Cross-Platform Sync Mirror Wall**: Operate one master device while follower phones replicate semantic actions simultaneously; any follower that triggers a crash, HTTP `5xx`, or severe frame drop flashes a **red-border alert** with 1-click Bug Forensics.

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

## 3. Deterministic YAML CI Gate (`run`)

Turn manual recordings (`12px` semantic recorder) or AI explorations into versioned YAML files and run them in GitHub Actions, GitLab CI, or Jenkins:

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

- Also supports the **4-Stage Test Engineering Studio** (live-preview YAML authoring → multi-device suites with 3-state gates `passed / failed / not_tested` → HTML matrix reports with visual diff heatmaps → CI Webhooks) and **3-tier AI locator self-healing** when UI IDs shift slightly.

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
