# AI Self-Healing & Enterprise Test Suites

AeroTest elevates mobile UI testing from brittle standalone scripts into a **CI/CD-native test engineering platform**, combining a non-blocking 12px semantic recorder, structured Test Suites (`Setup -> Cases -> Teardown`), dynamic `${var}` extraction, Popup Watchers, tri-platform 1-to-N semantic sync, and 3-tier multimodal AI locator self-healing.

---

## 1. 12px Non-Blocking "Action-First" Semantic Recorder

Legacy UI recorders interrupt live streaming with modal inspector overlays or slow screenshot-click modes that break natural swipe gestures.

AeroTest uses **Action-First Semantic Synthesis**:
1. Toggling recording displays only a **12px ultra-slim top status pill**, letting you interact directly with the 60fps device canvas with zero visual obstruction.
2. On every tap, long-press, swipe, or text input, an asynchronous background worker correlates your gesture against the live UI hierarchy snapshot, extracts a multi-attribute `SemanticTarget` fingerprint, and synthesizes human-readable locators in priority order:
   `id` (`resource-id` / ArkUI `id`) → `accessibilityId` (`content-desc` / iOS `name`) → `text` → `xpath` → `coordinates` (normalized `[0..1]` canvas fallback).
3. Captured controls can be promoted in one click to the project's **Shared Element Library (`SavedElement`)**, so updating a single locator propagates across every referencing test case.

---

## 2. Test Engineering & Advanced Step Orchestration

In `v0.2.0`, test cases scale cleanly across large QA teams with hierarchical **Folders (`folder`, e.g., `"Checkout/Payment"`)**, **Priorities (`P0` – `P3`)**, **Tags (`tags`)**, 1-click deep cloning, and composable step primitives.

### 1. `${var}` Variable Interpolation & Regex Capture (`extractText`)

Reference `${variableName}` placeholders anywhere inside `selector`, `text`, or `packageName`. At runtime, the Runner resolves placeholders in the following precedence order:

1. **Runtime Extracted Variables (`extractText` step)**: Reads live text from a matched UI node (optionally applying an `extractPattern` regular expression capture group) and stores it under `saveAs`;
2. **Project Environment Variables (`Project.Variables`)**: Centralized key-value dictionary (`${APP_PKG}`, `${LOGIN_USER}`, `${API_ENV}`);
3. **Built-in System Variables**: `${TIMESTAMP}` (current Unix millisecond timestamp for unique test emails/usernames) and `${DEVICE_SERIAL}` (the executing handset's serial/UDID).

**Example: Capturing a generated Order ID and asserting it on the Order History screen**
```yaml
- order: 1
  name: Capture generated order number
  type: extractText
  strategy: id
  selector: "${APP_PKG}:id/tv_order_no"
  extractPattern: "NO\\.([0-9]{10,})"
  saveAs: orderId
- order: 2
  name: Search by captured order number
  type: inputText
  strategy: id
  selector: "${APP_PKG}:id/et_search"
  text: "${orderId}"
- order: 3
  name: Verify order appears in results
  type: assertTextContains
  strategy: id
  selector: "${APP_PKG}:id/tv_result_item"
  text: "${orderId}"
```

### 2. Reusable Sub-Cases (`includeCase`) & Conditional Taps (`ifExistsTap`)

- **`includeCase` (Composable Sub-Case Reuse)**: Encapsulate common flows like *"Standard Account Login"* or *"Switch Staging Environment"* once, then embed them via `type: includeCase` (`refCaseId`). The Runner enforces **DAG cycle detection and a maximum nesting depth of 3 levels** to guarantee loop-free execution.
- **`ifExistsTap` (Optional Conditional Tap)**: Taps a target control if it appears within `timeoutMs` (ideal for seasonal splash banners or optional onboarding tips) and marks the step passed without failing the run when absent.

### 3. Automatic Popup Watchers (`Popup Watchers`)

Unexpected OS permission prompts, app update dialogs, and promotional modals are the #1 cause of flaky mobile UI regressions.

When `popupWatchers` are enabled on a project (pre-seeded with common permission and dismiss labels such as `Allow`, `While using the app`, `Skip`, `允许`, `始终允许`, `跳过`, `我知道了`, and extensible with custom match rules):
- Whenever a step's primary target is not immediately found, the Runner scans the live UI tree against active watcher rules;
- Upon matching a popup button, AeroTest **automatically taps to dismiss the dialog, records the dismissal in `dismissedPopups`, refreshes the UI hierarchy, and resumes the original step without failing**!

---

## 3. Test Suites, YAML GitOps & CI/CD Webhooks

### 1. Structured Test Suites (`Setup -> Cases -> Teardown`)

A **Test Suite** orchestrates an ordered end-to-end regression lifecycle and fans it out concurrently across **heterogeneous Android, iOS, and HarmonyOS NEXT physical device matrices**:

```mermaid
flowchart LR
  Setup["Global SetupCase<br/>e.g., Clear app state & sign in"] --> C1["Case 1<br/>Product Search & Cart"]
  C1 --> C2["Case 2<br/>Coupon & Checkout"]
  C2 --> C3["Case N<br/>Order Receipt Assertion"]
  C3 --> Teardown["Global TeardownCase<br/>e.g., Sign out & force-stop app"]
```

### 2. Portable YAML / JSON Project Bundles (GitOps)

Export an entire automation project—including metadata, `${var}` dictionaries, Popup Watchers, shared `SavedElement` entries, all `TestCase` definitions, and `TestSuite` graphs—into a single deterministic `aerotest.project.v1` YAML bundle (live `webhookToken` secrets are automatically scrubbed on export) for Git version control and code review:

```bash
# Export full project as a Git-friendly YAML bundle
curl -fsSL -H "Authorization: Bearer <JWT>" \
  "http://127.0.0.1:8080/api/v1/automation/projects/proj_default/export?format=yaml" \
  -o regression.aerotest.yaml

# Import into another workspace/cluster (remaps all internal IDs & issues fresh WebhookTokens)
curl -fsSL -X POST -H "Authorization: Bearer <JWT>" \
  -H "Content-Type: application/yaml" \
  --data-binary @regression.aerotest.yaml \
  "http://127.0.0.1:8080/api/v1/automation/projects/import"
```

### 3. 1-Line CI/CD Webhook Trigger & Standalone HTML Matrix Report

Every Test Suite generates a dedicated, constant-time verified `webhookToken`. From GitHub Actions, GitLab CI, or Jenkins, trigger physical device smoke suites with a single `curl`—no user JWT required:

```bash
# Option A: Auto-select up to 4 idle HarmonyOS devices in the workspace
curl -X POST "https://aerotest.internal.example.com/api/v1/webhooks/suites/suite_9a8b7c/trigger" \
  -H "X-AeroTest-Webhook-Token: whk_3f92c81a7b6e5d4c..." \
  -H "Content-Type: application/json" \
  -d '{
    "platform": "harmonyos",
    "maxDevices": 4
  }'

# Option B: Target an explicit matrix of Android, HarmonyOS, and iOS serials
# (Protects active human remote-control sessions by returning 409 DEVICE_BUSY if occupied)
curl -X POST "https://aerotest.internal.example.com/api/v1/webhooks/suites/suite_9a8b7c/trigger?token=whk_3f92c81a7b6e5d4c..." \
  -H "Content-Type: application/json" \
  -d '{"deviceSerials": ["emulator-5554", "FMR0224819001234", "00008110-001A2B3C"]}'
```

Fetch the **self-contained offline HTML Matrix Report** once the suite finishes:
```bash
curl -fsSL -H "Authorization: Bearer <JWT>" \
  "https://aerotest.internal.example.com/api/v1/automation/suite-runs/srun_1a2b3c/report.html" \
  -o suite-matrix-report.html
```
The generated `.html` file has **zero external CSS/JS dependencies** and embeds the multi-device pass/fail matrix, per-step latency breakdown, popup dismissal logs, AI self-healing diffs, and inline Base64 failure/healing screenshots—ready to attach directly as a CI build artifact.

---

## 4. Tri-Platform 1-to-N Element-Semantic Sync

Consumer cloud phone synchronizers blindly broadcast `(x%, y%)` coordinates, clicking the wrong UI elements whenever follower phones have different aspect ratios (e.g., foldables vs. slabs), font scales, or OS layouts.

AeroTest's **1-to-N Semantic Sync** synchronizes a master handset in real time across follower pools spanning **Android, iOS, and HarmonyOS NEXT**:
1. Tapping *"Buy Now"* on the master phone extracts the control's semantic signature (`text`, `resourceIdTail`, `accessibilityId`, class);
2. Followers concurrently resolve the matching semantic control in their own live UI trees (Android Accessibility, iOS WDA, or HarmonyOS `uitest dumpLayout`) and tap its exact rendered bounds;
3. For custom OpenGL/Canvas views without UI nodes, optional `coordinateFallback: true` falls back smoothly to normalized coordinates.

---

## 5. 3-Tier AI Locator Self-Healing & Intelligent Diagnostics

AeroTest follows a **Privacy-First + Zero-Key Ready** AI architecture: connect any OpenAI-compatible cloud endpoint (BYOK), an air-gapped on-premise **Ollama / vLLM** server, or rely on the built-in zero-network **Offline Heuristic Expert Engine**.

### 1. 3-Tier Playback Self-Healing Pipeline

When an app redesign renames a `resource-id` or restructures view nesting, AeroTest automatically escalates through three self-healing tiers before failing a step:

| Healing Tier | Mechanism | Latency & Dependency |
| :--- | :--- | :--- |
| **Tier 1 · Multi-Attribute DOM Similarity** | Scores candidate nodes across `resourceIdTail`, Levenshtein text similarity, accessibility labels, class type, and spatial proximity | `< 15ms` · **100% Local, Zero Network** |
| **Tier 2 · LLM UI-Tree Structural Reasoning** | Sends a pruned, sanitized candidate UI hierarchy and step intent to your configured LLM (e.g., Qwen2.5 / DeepSeek / GPT-4o) | `~400ms` · Supports On-Prem Ollama / BYOK |
| **Tier 3 · Vision Multimodal Screenshot Grounding** | Captures a live frame for Flutter/Canvas/unlabeled views and queries a Vision LLM to regress exact target bounding coordinates | `~900ms` · Multimodal VLM Ultimate Floor |

Self-healed steps never hide UI drift silently: reports highlight them as **`HEALED`** with explicit provenance (`Original broken selector -> Healed match method & confidence rationale`) so engineers know when to refresh the Element Library.

### 2. Natural-Language Case Generation & AI Root-Cause Analysis
- **Prompt-to-Test (`POST /api/v1/ai/generate-case`)**: Describe a test scenario in plain language alongside an online device serial; AeroTest grounds the prompt against the device's live UI tree to emit executable `TestStep` definitions.
- **1-Click Failure & Log Diagnostics**: Analyze failed `TestRun` traces or raw Logcat / Hilog / Sidecar stack traces into structured severity levels (`CRITICAL` / `WARNING` / `INFO`), root causes, and actionable fixes.
