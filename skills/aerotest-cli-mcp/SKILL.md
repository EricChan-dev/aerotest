---
name: aerotest-cli-mcp
description: Control Android, iOS (15-18+), and HarmonyOS NEXT physical devices, inspect live UI accessibility hierarchies with #E1/@e1 handles and snapshotId stale-page protection, install packages, capture MITM network traffic and crash logs, and execute Dual-Habitat QA skills via AeroTest CLI (--json) or MCP.
---

# AeroTest Real-Device CLI, MCP & Dual-Habitat Skill Guide

Use this skill whenever the task involves **verifying mobile UI changes on a physical Android, iOS, or HarmonyOS NEXT device, reproducing mobile crashes, automating cross-platform user flows, inspecting live network/performance telemetry, or invoking team-shared QA skills** through AeroTest.

## Mandatory Operating Principles

1. **UI Accessibility Hierarchy First, Screenshot Second**:
   Always inspect the live UI hierarchy first (`aerotest act snapshot --serial <SERIAL> --json` or MCP `dump_ui_hierarchy`). Request screenshots (`capture_screenshot`) only when checking WebGL/Canvas rendering, visual baseline diffs, or `FLAG_SECURE` masked views.
2. **Enforce `snapshotId` Stale-Page Guard on Every Mutating Action**:
   Every UI hierarchy dump returns deterministic short element handles (`#E1..#En`, alias `@e1..@en`) paired with a `snapshotId` (`snap_<16hex>`). Always pass `expectedSnapshotId` (MCP) or `--snapshot-id` (CLI) on `tap`, `input_text`, `swipe`, `press_key`, and `batch_actions`:
   - If a sudden splash ad, toast, or OS permission dialog changes the UI tree before execution, AeroTest aborts the action with `409 SNAPSHOT_STALE` and returns the refreshed `snapshotId` and `compactElements` instead of mis-clicking.
   - Read the refreshed `#E` handles before retrying.
3. **Reuse Co-Built Dual-Habitat Skills Before Improvising Long Flows**:
   Call MCP `list_skills` / `get_skill` (or `aerotest skill list --json`) to check whether the workspace already provides an official or team-customized skill (such as `universal-login-env-switch`, `first-screen-popup-cleaner`, or `pre-release-multi-persona-patrol`). Trigger existing skills via `run_skill` (`secret: true` credentials are automatically masked as `***REDACTED***` in audit trails).
4. **Always Pass `--json` in Agent CLI Workflows**:
   Pass `--json` to every `aerotest` CLI command so responses are deterministic JSON envelopes.
5. **Pause for Human Takeover on Sensitive Verification**:
   When encountering CAPTCHA, SMS OTP, biometric FaceID/TouchID, or real financial payment confirmation screens, invoke `request_human_takeover` rather than guessing inputs.

## Standard CLI Workflow

### 1. Environment Health & Device Discovery

```bash
# Verify server connectivity and Android/iOS/HarmonyOS driver readiness
aerotest doctor --json

# List online idle physical devices in the active workspace
aerotest device list --state IDLE --json
```

### 2. Package Installation & Launch (`.apk` / `.ipa` / `.hap`)

```bash
aerotest app install \
  --serial <SERIAL> \
  --file ./build/app-debug.apk \
  --launch \
  --json
```

### 3. Deterministic `#E1` Inspection & `snapshotId`-Guarded Actions

```bash
# Capture compact UI elements (#E1..#En) and deterministic snapshotId
aerotest act snapshot --serial <SERIAL> --json

# Tap #E4 guarded by expected snapshotId
aerotest act tap \
  --serial <SERIAL> \
  --ref "#E4" \
  --snapshot-id "snap_9f3a2c104b8e1120" \
  --json

# Focus and type into editable field #E7 guarded by snapshotId
aerotest act input \
  --serial <SERIAL> \
  --ref "#E7" \
  --text "qa-smoke@example.com" \
  --clear \
  --snapshot-id "snap_b41d8e0277c19a04" \
  --json
```

### 4. Discovering & Running Dual-Habitat Skills

```bash
# List official built-in and team custom skills
aerotest skill list --json

# Execute built-in popup hygiene skill on a target device
aerotest skill run first-screen-popup-cleaner \
  --serial <SERIAL> \
  --json

# Install SKILL.md into Claude Code / Codex / Cursor / Trae / Antigravity
aerotest skill install aerotest-cli-mcp --agent claude --json
```

### 5. Network Conditioning, Forensics & 3-State Suite Verdicts

```bash
# Apply weak-network profile (direct | sea_4g_jitter | overseas_3g | lossy_wifi | offline)
aerotest diag throttle --serial <SERIAL> --preset sea_4g_jitter --json

# Read recent error/crash device logs
aerotest diag logs --serial <SERIAL> --lines 120 --errors-only --json

# Restore direct network profile after testing
aerotest diag throttle --serial <SERIAL> --preset direct --json

# Trigger regression suite and inspect 3-state quality gate verdict
aerotest suite run --suite-id <SUITE_ID> --serials <SERIAL_1>,<SERIAL_2> --wait --json
```

## Standard MCP Tool Reference

- **Perception & Read-Only Diagnostics (`readonly` profile compatible)**:
  - `list_devices`, `dump_ui_hierarchy`, `capture_screenshot`, `read_device_logs`, `get_device_performance`, `list_network_requests`, `capture_bug_triage_pack`, `list_webviews`, `webview_get_dom`, `webview_inspect_storage`, `compare_visual_baseline`, `list_scheduled_patrols`, `list_skills`, `get_skill`
- **Guarded Device Control & Skill Execution (`standard` / `full` profiles)**:
  - `acquire_device_lease`, `release_device_lease`, `install_app`, `launch_app`, `tap`, `swipe`, `input_text`, `press_key`, `batch_actions`, `push_file`, `control_network_capture`, `set_network_throttle`, `upsert_network_mock`, `webview_click`, `webview_fill`, `webview_navigate`, `webview_eval`, `trigger_scheduled_patrol`, `run_skill`, `request_human_takeover`, `export_session_to_testcase`
- **Privileged Diagnostics (`full` profile only)**:
  - `run_device_shell`, `webview_cdp_command`

## Interpreting 3-State Quality Verdicts

- `PASSED`: All functional steps, visual baselines, and crash/performance budgets succeeded.
- `FAILED`: Application functional defect, crash/ANR, HTTP 5xx contract failure, or visual diff breach; inspect failed step evidence and `capture_bug_triage_pack`.
- `NOT_TESTED`: Physical device disconnected, USB trust revoked, thermal protection paused execution, or pre-flight setup blocked the run; run `aerotest doctor --json` to resolve infrastructure state first.
