---
name: aerotest-cli-mcp
description: Control Android, iOS (15-18+), and HarmonyOS NEXT real devices, inspect UI trees with #E1 snapshotId guards, install apps, capture MITM/crash logs, and run regression suites via AeroTest CLI (--json) or MCP.
---

# AeroTest Real-Device CLI & MCP Skill

Use this skill whenever the task requires **verifying mobile UI changes on a physical device, reproducing mobile crashes, automating Android/iOS/HarmonyOS flows, or inspecting real-device network and performance telemetry** through AeroTest.

## Core Operating Rules (Mandatory)

1. **UI-Tree First, Screenshot Second**:
   Always capture a structured UI hierarchy snapshot first (`aerotest act snapshot --serial <SERIAL> --json` or MCP `get_ui_hierarchy`). Only request visual screenshots when verifying canvas/WebGL rendering, visual layout regressions, or `FLAG_SECURE` screens.
2. **Enforce `snapshotId` Stale-Tree Guard on Every Mutation**:
   Every UI snapshot returns short element handles (`#E1`, `#E2`, ...) and a `snapshotId` fingerprint. Always pass `--snapshot-id <ID>` when tapping or typing:
   - If an ad, toast, or OS permission dialog appeared after your snapshot, AeroTest aborts the action with `STALE_SNAPSHOT` and returns the fresh UI tree instead of mis-clicking.
   - Re-read the updated `#E` handles from the fresh tree before retrying.
3. **Always Pass `--json` in Agent Workflows**:
   Pass `--json` to every `aerotest` CLI command so outputs are machine-parseable JSON objects.
4. **Pause for Human Confirmation on Destructive / Financial Actions**:
   Never submit real payment transactions, delete production user accounts, or factory-reset a physical device without explicit user confirmation.

## Standard CLI Verification Workflow

### Step 1: Health & Device Discovery

```bash
# Check local/remote server & tri-platform driver health
aerotest doctor --json

# List online Android / iOS / HarmonyOS devices
aerotest device list --state IDLE --json
```

### Step 2: Install Build Artifact (`.apk` / `.ipa` / `.hap`)

```bash
aerotest app install \
  --serial <SERIAL> \
  --file ./build/app-debug.apk \
  --launch \
  --json
```

### Step 3: Deterministic UI Inspection & Guarded Interaction

```bash
# 1. Capture live UI tree with #E handles and snapshotId
aerotest act snapshot --serial <SERIAL> --json

# 2. Tap element #E4 guarded by snapshotId
aerotest act tap \
  --serial <SERIAL> \
  --ref "#E4" \
  --snapshot-id "snap_9f3a2c10" \
  --json

# 3. Type into editable field #E7 guarded by snapshotId
aerotest act input \
  --serial <SERIAL> \
  --ref "#E7" \
  --text "qa-smoke@example.com" \
  --clear \
  --snapshot-id "snap_b41d8e02" \
  --json
```

### Step 4: Network Throttle, Logs & Crash Forensics

```bash
# Apply weak-network profile (direct | sea_4g_jitter | overseas_3g | lossy_wifi | offline)
aerotest diag throttle --serial <SERIAL> --preset sea_4g_jitter --json

# Fetch recent filtered device logs (logcat / ios-syslog / hilog) + HTTP errors
aerotest diag logs --serial <SERIAL> --tail 120 --level E --json

# Reset network profile to direct when finished
aerotest diag throttle --serial <SERIAL> --preset direct --json
```

### Step 5: Execute Engineering Suite & Check 3-State Quality Gate

```bash
aerotest suite run \
  --suite-id <SUITE_ID> \
  --serials <SERIAL_1>,<SERIAL_2> \
  --wait \
  --json
```

Interpret the 3-state verdict strictly:
- `PASSED`: All assertions succeeded within performance & crash budgets.
- `FAILED`: Functional assertion failure, ANR/crash, or visual diff breach—inspect `failedStep` and `forensicsBundle`.
- `NOT_TESTED`: Device went offline, USB authorization was revoked, or environment setup blocked execution—run `aerotest doctor --json` before blaming application code.
