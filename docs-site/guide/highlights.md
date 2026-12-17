# Craft & Highlights

Great testing tools are defined not only by architecture, but by the daily details that eliminate friction. Below are **11 signature craft highlights** engineered into AeroTest from real-world mobile verification workflows.

---

## 1. Progressive `1 → 2 → 3` Tri-Pane Workbench

The AI Workbench opens as a clean, centered command input with zero visual clutter. Once a task targets a phone, a live 60fps device canvas smoothly glides open beside it; when deeper inspection is needed, a third pane expands into an equal `1:1:1` tri-pane studio for UI trees, network tools, or plugins.

![AI Tri-Pane Workbench](/screenshots/01-ai-workbench.png)

- **Instant Mode Switching**: Toggle freely between **AI Workbench Mode** and **Classic Mode (Device Hub first)** from the top bar at any time.

---

## 2. High-Freedom Split & Multi-Monitor Ergonomics

Every split layout is tuned for both compact laptop screens and multi-monitor workstations:

- **Centered Grip-Pill Resizers**: Smooth, stepless drag handles between every pane.
- **Double-Click Equal Reset**: Double-click any divider to snap panes back to equal proportions.
- **Edge-Dock Minimize**: Collapse any auxiliary pane into a slim edge dock strip and restore it with one click.
- **Focus Maximize & Pop-Out Windows**: Maximize any single pane or pop the live device screen / inspector out onto a second monitor.
- **Persistent Layout Memory**: Your preferred pane ratios and collapsed states are restored automatically on your next visit.

---

## 3. 1:1 Interactive Overlay on Protected Black Screens

Banking, payment, and password screens block screen capture by design, leaving a solid black frame in ordinary remote tools. When AeroTest detects a protected screen, it reads the live interface structure and renders a **1:1 transparent clickable overlay** (including numeric keypads and confirm buttons) directly over the canvas, clearly labeled so you always know what you are interacting with.

- Toggleable anytime in system settings;
- On ultra-strict screens that also hide view metadata, AeroTest clearly explains the system restriction and guides physical on-device confirmation.

---

## 4. 4-State Control Mutex & 60fps Human Takeover

During automated runs, accidental manual taps break execution, while OTP codes, CAPTCHAs, or biometrics require human intervention. AeroTest coordinates both cleanly:

- **Automatic Control Lock**: Manual touch input is locked while AI or a test run is driving the phone, preventing accidental conflicts;
- **One-Click Human Takeover**: On login or verification checkpoints, execution pauses cleanly and surfaces a live status pill in the top bar;
- **Seamless Resume**: Take over at 60fps to complete verification, then hand control right back to resume from the exact step.

---

## 5. Compact Button Numbering & Anti-Popup Mis-Click Protection

Pure screenshot-based AI agents upload full images on every step and guess `(x, y)` pixel coordinates — burning tokens slowly and mis-tapping whenever the layout shifts. AeroTest combines **compact button numbering with pre-click screen-change verification**:

- **Automatic Numeric Labels for Every Control**: AeroTest reads the live UI tree and assigns a short numeric label (such as `#E1`, `#E2`) to every interactive button on screen. AI simply picks the number to click accurately — no repeated screenshot token burn.
- **Instant Mis-Click Blocking When Screens Change**: Right before executing a tap, the engine verifies whether the live screen still matches what AI saw. If an ad, permission dialog, or toast popped up a millisecond earlier, the stale click is blocked immediately and a fresh snapshot is returned so AI can dismiss the popup first.

---

## 6. Smart Popup & Splash-Ad Auto-Dismissal

Sudden permission prompts, privacy dialogs, version update banners, and splash ads are the #1 cause of flaky mobile runs:

- **Built-In Popup Guard**: Recognizes and dismisses recurring system permissions, update prompts, and splash ads automatically without cluttering every test case with defensive boilerplate.
- **Paired With Anti-Mis-Click Protection**: Even when an unseen promo modal appears mid-step, pre-click screen verification blocks wrong taps immediately so the main flow stays clean.

---

## 7. Three-Tier Error Cards & 1-Click AI Diagnostics

Instead of dumping raw stack traces on screen, every error across AeroTest uses a unified three-tier diagnostic card:

1. **Plain-Language Cause & Next Step**: Clear explanation of what went wrong and how to fix it;
2. **Collapsible Raw Details & 1-Click Copy**: Copy redacted diagnostic context in one click for troubleshooting or bug reports;
3. **1-Click AI Auto-Diagnosis**: Packages sanitized environment context to generate targeted root-cause analysis and ready-to-run repair commands.

---

## 8. Breakpoint Debugging & "Run From This Step"

Editing a 15-step flow should never force you to replay from step 1 every time. AeroTest's Test Engineering Studio supports iterative debugging out of the box:

![Test Engineering Studio](/screenshots/02-engineering-studio.png)

- **Disable Individual Steps**: Temporarily toggle steps off while isolating an issue;
- **Run From This Step**: Start execution directly from any intermediate step against the current screen state;
- **Flexible Pre-Run Picker & Temporary Overrides**: Select any number of real devices for concurrent suite runs and apply temporary environment overrides right before running, with automatic cleanup afterward.

---

## 9. Tri-State Release Gates & Anti-False-Green Checks

Standard pass/fail flags can hide untested flows or empty network captures behind misleading green badges:

![Unified Run Report & Tri-State Gates](/screenshots/08-unified-runs.png)

- **Strict Tri-State Outcomes**: Explicitly separates **Passed / Failed / Not Tested** so skipped steps never masquerade as passing gates;
- **Zero-Traffic Detection**: Flags zero-traffic network runs automatically to prevent false greens when requests never fired.

---

## 10. Hotplug Debounce, Hang Auto-Recovery & Black-Screen Watchdog

Engineered for unattended labs and long-running regression suites:

- **USB Hotplug Debounce**: Absorbs brief cable hiccups without tearing down active remote or test sessions;
- **Single-Device Hang Recovery**: Detects unresponsive devices and reconnects only the affected phone—never resetting other devices on the same host;
- **Frontend Black-Screen Watchdog**: Automatically wakes autoplay-paused video elements and rebuilds stalled decoders to request fresh keyframes.

---

## 11. 1-Click Environment Doctor & In-Place Self-Upgrade

- **Environment Doctor (`aerotest doctor`)**: Checks connected devices, drivers, ports, and thermal health in one command with actionable fixes;
- **In-Place Self-Upgrade (`aerotest upgrade`)**: Checks for new releases, verifies SHA-256 checksums with mirror fallback, and replaces the binary atomically—also available directly from the Web top bar with one-click restart.
