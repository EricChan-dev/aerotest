---
layout: page
sidebar: false
aside: false
title: AeroTest — Real-Device Infrastructure for the AI Testing Era
description: One zero-dependency binary for Android, iOS, and HarmonyOS NEXT. Drive real phones via deterministic UI trees and crystallize AI explorations into auditable engineering assets.
---

<script setup>
import { withBase } from 'vitepress'
</script>

<div class="at-home">
  <!-- 1. Hero -->
  <section class="at-band at-band-surface">
    <div class="at-container at-container-hero at-hero">
      <div class="at-hero-badge">
        <span class="at-hero-dot"></span>
        <span>AEROTEST v1.3.0 · ANDROID · iOS · HARMONYOS NEXT · 100% OFFLINE &amp; ZERO TELEMETRY</span>
      </div>
      <h1 class="at-hero-title">Real-Device Verification for the AI Era</h1>
      <p class="at-hero-tagline">
        AI has dramatically accelerated coding, yet mobile testing and verification still rely heavily on manual effort. AeroTest closes the loop on real Android, iOS, and HarmonyOS NEXT devices with a single zero-dependency binary — <strong>connect Cursor, Claude Code &amp; Antigravity in 60s</strong>, with <strong>100% offline air-gapped operation, zero telemetry, and packet-capture verifiability</strong>.
      </p>
      <div class="at-hero-actions">
        <a class="at-btn at-btn-primary" href="#mobile-mcp-60s">60s Mobile MCP Setup</a>
        <a class="at-btn at-btn-secondary" :href="withBase('/guide/getting-started')">30-Second Quick Start</a>
        <a class="at-btn at-btn-ghost" href="https://github.com/yingshuaichen/aerotest/releases" target="_blank" rel="noreferrer">GitHub Releases</a>
      </div>
      <div class="at-media-frame at-hero-media">
        <video :src="withBase('/screenshots/aerotest-demo.mp4')" :poster="withBase('/screenshots/01-ai-workbench.png')" controls playsinline preload="metadata"></video>
      </div>
    </div>
  </section>
  <!-- 2. 60-Second Mobile MCP Integration -->
  <section id="mobile-mcp-60s" class="at-band at-band-muted">
    <div class="at-container">
      <div class="at-section-header">
        <span class="at-eyebrow">Mobile MCP · 60-Second Integration</span>
        <h2 class="at-section-title">Connect Real Phones to Your AI Coding Agent in 60s</h2>
        <p class="at-section-subtitle">
          Keep <code>aerotest up</code> running to give <strong>Cursor, Claude Code, Antigravity, and Trae</strong> direct control over physical Android, iOS, and HarmonyOS NEXT phones plugged into your workstation.
        </p>
      </div>
      <div class="at-quickstart-grid">
        <div class="at-cmd-card">
          <div class="at-cmd-label">Streamable HTTP (Cursor / Antigravity / Universal)</div>
          <pre class="at-cmd-code"><code>{
  "mcpServers": {
    "aerotest": {
      "url": "http://127.0.0.1:8080/api/v1/mcp"
    }
  }
}</code></pre>
        </div>
        <div class="at-cmd-card">
          <div class="at-cmd-label">Local stdio Mode (Claude Code / Generic stdio)</div>
          <pre class="at-cmd-code"><code>{
  "mcpServers": {
    "aerotest": {
      "command": "aerotest",
      "args": ["mcp"]
    }
  }
}</code></pre>
        </div>
        <div class="at-cmd-card">
          <div class="at-cmd-label">1-Command Auto Setup (With Safe Backup)</div>
          <pre class="at-cmd-code"><code>aerotest mcp install --client cursor
aerotest mcp install --client claude-code
aerotest mcp install --client antigravity</code></pre>
        </div>
      </div>
      <div class="at-ux-grid" style="margin-top: 24px;">
        <article class="at-ux-card">
          <span class="at-ux-tag">STEP 01 · INSTALL &amp; LAUNCH</span>
          <h3>Push Fresh Builds Straight to Phone</h3>
          <p>Your agent invokes <code>install_app</code> + <code>launch_app</code> to deploy newly compiled <code>.apk</code> / <code>.ipa</code> / <code>.hap</code> packages directly onto real hardware.</p>
        </article>
        <article class="at-ux-card">
          <span class="at-ux-tag">STEP 02 · UI TREE / SCREENSHOT</span>
          <h3>Read Real UI Trees First</h3>
          <p>Calls <code>dump_ui_hierarchy</code> for compact button numbers (<code>#E1</code>, <code>#E2</code>) and <code>snapshotId</code> stale-page protection; uses <code>capture_screenshot</code> only when visual checks are needed.</p>
        </article>
        <article class="at-ux-card">
          <span class="at-ux-tag">STEP 03 · TEST &amp; FIX</span>
          <h3>Reproduce, Triage &amp; Re-Verify</h3>
          <p>Drives flows via <code>tap</code> / <code>input_text</code> / <code>batch_actions</code>, pulls <code>read_device_logs</code> and <code>capture_bug_triage_pack</code> on failure, patches code, and re-tests immediately.</p>
        </article>
      </div>
      <div class="at-section-footer">
        <a class="at-inline-link" :href="withBase('/guide/mcp-server')">Explore all 34 built-in MCP tools &amp; 3-tier safety gating →</a>
      </div>
    </div>
  </section>
  <!-- 3. Philosophy / Why AeroTest -->
  <section class="at-band at-band-surface">
    <div class="at-container">
      <div class="at-section-header">
        <span class="at-eyebrow">Philosophy · Why AeroTest</span>
        <h2 class="at-section-title">How Mobile Testing Changes in the AI Era</h2>
        <p class="at-section-subtitle">
          Four architectural bets behind AeroTest — built for deterministic reliability on real hardware rather than fragile demos.
        </p>
      </div>
      <div class="at-philosophy-grid">
        <article class="at-philosophy-card">
          <span class="at-card-index">01 / EXECUTION LAYER</span>
          <h3>The Bottleneck Is Real-Device Execution, Not Code Generation</h3>
          <p>
            Large models write mobile code in seconds. The real gap is letting AI inspect, operate, and verify physical phones safely, deterministically, and with full auditability.
          </p>
        </article>
        <article class="at-philosophy-card">
          <span class="at-card-index">02 / DETERMINISTIC PERCEPTION</span>
          <h3>Real UI Trees First — No Blind Screenshot Token Burn</h3>
          <p>
            AeroTest automatically assigns compact numeric labels (like <code>#E1</code>, <code>#E2</code>) to every button on screen so AI can tap accurately by number without uploading full screenshots every step. Before each tap, it checks whether the screen changed and blocks mis-clicks the instant a popup appears; protected password screens auto-render a 1:1 interactive overlay.
          </p>
        </article>
        <article class="at-philosophy-card">
          <span class="at-card-index">03 / ENGINEERING CRYSTALLIZATION</span>
          <h3>Explore Once, Crystallize Into Deterministic Assets</h3>
          <p>
            Once an AI exploration passes, freeze the verified path into declarative YAML cases and suites in one click — governed by a 4-stage Test Engineering Studio and 3-state release gates.
          </p>
        </article>
        <article class="at-philosophy-card">
          <span class="at-card-index">04 / SINGLE BINARY × OPEN ECOSYSTEM</span>
          <h3>Zero-Dependency Binary, MIT-Open Ecosystem</h3>
          <p>
            No external runtimes, databases, or dependency chains — one standalone binary starts in 30 seconds. The core evolves steadily while the Plugin SDK and Dual-Habitat <code>SKILL.md</code> catalog stay MIT open source.
          </p>
        </article>
      </div>
      <div class="at-section-footer">
        <a class="at-inline-link" :href="withBase('/guide/why-aerotest')">Read the full thesis in What is AeroTest →</a>
      </div>
    </div>
  </section>
  <!-- 3. Product Walkthrough -->
  <section class="at-band at-band-surface">
    <div class="at-container">
      <div class="at-section-header">
        <span class="at-eyebrow">Core Capabilities</span>
        <h2 class="at-section-title">Four Core Pillars in One Zero-Dependency Binary</h2>
        <p class="at-section-subtitle">
          Device control, AI-native execution, open plugin &amp; skill ecosystem, and test engineering share the same low-latency transport and deterministic UI-tree protocol. Click any screenshot to inspect in full resolution.
        </p>
      </div>
      <div class="at-showcase-list">
        <!-- 01 -->
        <div class="at-showcase-item">
          <div class="at-showcase-copy">
            <div class="at-showcase-kicker">01 · DEVICE COVERAGE &amp; REMOTE CONTROL</div>
            <h3>Device Coverage, Remote Control &amp; Diagnostics</h3>
            <p class="at-showcase-lead">
              Plug in physical Android, iOS, and HarmonyOS NEXT phones over USB for sub-40ms remote control, unlimited adaptive device walls, 1-to-N sync, and zero-root diagnostics.
            </p>
            <ul class="at-showcase-points">
              <li><strong>Plug-and-play multi-platform coverage</strong>: Native support for Android (4.4–15+), iOS (from mainstream legacy models to the latest iOS with 1-click managed WDA on macOS), and HarmonyOS NEXT, backed by a 6-state self-healing hardware watchdog and built-in remote-control anomaly guidance.</li>
              <li><strong>Sub-40ms 60fps remote control &amp; media capture</strong>: Smooth low-latency control with <strong>persistent screenshot &amp; screen-recording capture and 1-click sharing</strong>, concurrent <code>.apk</code> / <code>.ipa</code> / <code>.hap</code> installs, batch app resets, and transparent remote device tunnels.</li>
              <li><strong>Adaptive multi-device live wall &amp; 1-to-N sync</strong>: Monitor any number of real phones in an adaptive grid with <strong>2/3/4-column layout switching</strong> (not capped at 2×2), drive one master while followers replicate actions semantically — powered by the same script recording &amp; dual-mode playback foundation — and spot crashes or <code>5xx</code> errors via pulsing red-border alerts.</li>
              <li><strong>Built-in Deep Diagnostics Lab</strong>: Zero-root live CPU, PSS memory, FPS/Jank, and thermal curves paired with USB zero-config HTTP/HTTPS capture, SSL-Pinning auto-passthrough, natural-language API mocking, 6 overseas weak-network presets, and 1-click redacted Bug Forensics packs.</li>
            </ul>
            <a class="at-inline-link" :href="withBase('/guide/devices')">Explore Device Coverage →</a>
            &nbsp;&nbsp;·&nbsp;&nbsp;
            <a class="at-inline-link" :href="withBase('/guide/diagnostics-lab')">Deep Diagnostics Lab →</a>
          </div>
          <div class="at-showcase-media">
            <div class="at-media-frame">
              <img :src="withBase('/screenshots/03-device-hub.png')" alt="AeroTest Device Coverage & Remote Control" loading="lazy" />
            </div>
          </div>
        </div>
        <!-- 02 -->
        <div class="at-showcase-item is-reversed">
          <div class="at-showcase-copy">
            <div class="at-showcase-kicker">02 · AI-NATIVE WORKBENCH</div>
            <h3>AI Omni-Workbench</h3>
            <p class="at-showcase-lead">
              Drive physical phones in natural language with real-time execution traces, live mid-run steering, and seamless human-AI handoff.
            </p>
            <ul class="at-showcase-points">
              <li><strong>Natural-language control &amp; live mid-run steering</strong>: Describe a test goal in plain language and guide the agent mid-execution without restarting from scratch.</li>
              <li><strong>Compact button numbering &amp; anti-popup mis-click protection</strong>: Every on-screen control gets a short numeric label (like <code>#E1</code>, <code>#E2</code>) so AI clicks accurately without burning tokens on repeated screenshots; each action verifies the screen hasn't changed and immediately blocks mis-clicks when a popup suddenly appears.</li>
              <li><strong>4-state control mutex &amp; 60fps human takeover</strong>: Prevents human/AI touch conflicts, pauses cleanly on SMS OTPs, CAPTCHAs, or biometrics, and resumes right from the checkpoint after you hand control back.</li>
              <li><strong>Protected-screen overlay &amp; 1-click asset export</strong>: Auto-renders a 1:1 interactive overlay on blacked-out password and payment screens, and exports verified explorations into versionable YAML regression cases in one click.</li>
            </ul>
            <a class="at-inline-link" :href="withBase('/guide/agent-workbench')">Explore AI Omni-Workbench →</a>
          </div>
          <div class="at-showcase-media">
            <div class="at-media-frame">
              <img :src="withBase('/screenshots/01-ai-workbench.png')" alt="AeroTest AI-Native Workbench" loading="lazy" />
            </div>
          </div>
        </div>
        <!-- 03 -->
        <div class="at-showcase-item">
          <div class="at-showcase-copy">
            <div class="at-showcase-kicker">03 · OPEN PLUGIN &amp; SKILL ECOSYSTEM</div>
            <h3>Open Plugin SDK, MCP &amp; Dual-Habitat Skills</h3>
            <p class="at-showcase-lead">
              Built around an MIT-open ecosystem for custom workbench UI plugins, Dual-Habitat skills shared with AI coding agents, and community-grown device &amp; workflow recipes.
            </p>
            <ul class="at-showcase-points">
              <li><strong>UI Extension Plugins (3rd-pane sandbox slot)</strong>: Use the lightweight TypeScript Plugin SDK to build and mount custom companion panels in 10 minutes — from multi-language copy auditing (<code>i18n-inspector</code>) to test-data generators, environment switchers, and analytics validators.</li>
              <li><strong>Dual-Habitat Skill Library &amp; AI IDE integration</strong>: Share one <code>SKILL.md</code> format internally for team QA workflows and release patrols, and externally to empower Cursor, Claude Code, Codex, Trae, and Antigravity alongside <code>aerotest --json</code> CLI and 34 tiered MCP tools.</li>
              <li><strong>Community-driven device &amp; scenario evolution</strong>: Grow plugins, patrol templates, and evolving device/ROM compatibility rule packs together through the MIT open ecosystem.</li>
              <li><strong>Seamless System Embedding</strong>: Embed Full Portal or Chromeless single-device/report views (<code>layout=full</code> / <code>chromeless</code>) with short-lived scoped tokens straight into R&amp;D portals, CI dashboards, and issue trackers.</li>
            </ul>
            <a class="at-inline-link" :href="withBase('/guide/plugins-and-harness')">Explore Plugins &amp; Embedding →</a>
            &nbsp;&nbsp;·&nbsp;&nbsp;
            <a class="at-inline-link" :href="withBase('/guide/mcp-server')">CLI, MCP &amp; Skills →</a>
          </div>
          <div class="at-showcase-media">
            <div class="at-media-frame">
              <img :src="withBase('/screenshots/05-plugin-sandbox.png')" alt="AeroTest Open Plugin & Skill Ecosystem" loading="lazy" />
            </div>
          </div>
        </div>
        <!-- 04 -->
        <div class="at-showcase-item is-reversed">
          <div class="at-showcase-copy">
            <div class="at-showcase-kicker">04 · RECORDING, DUAL-MODE PLAYBACK &amp; TEST ENGINEERING</div>
            <h3>Script Recording, Dual-Mode Playback &amp; 4-Stage Studio</h3>
            <p class="at-showcase-lead">
              The core foundation for 1-to-N multi-device orchestration, batch operations, and batch automation: <strong>Record Once on 1 Device → Reuse Page/Element Library → Dual-Mode Playback → 1-to-N &amp; CI Automation</strong>.
            </p>
            <ul class="at-showcase-points">
              <li><strong>15+ event &amp; assertion auto-recording on real phones</strong>: Operate a live 60fps phone naturally instead of hand-writing brittle scripts — capturing <strong>smart Launcher-to-<code>launchApp</code> upgrade</strong>, <strong>continuous <code>inputText</code> + backspace aggregation</strong>, swipe/longPress/keyEvent, <strong>drag-and-drop step reordering</strong>, and one-click visibility/text assertions alongside visual/YAML editing or AI export.</li>
              <li><strong>Element-Library-First reuse &amp; one-click batch save</strong>: During recording, every tap or input queries your Project's <strong>Page Library &amp; Element Library</strong> first (reusing existing controls with an inline badge) and crops snapshots for newly discovered controls so you can batch-save them into Pages in one click.</li>
              <li><strong>Deterministic Dual-Mode Playback (3-tier resilience)</strong>: Replay on a single phone or fan out in parallel across a <strong>1-to-N multi-device matrix</strong> via <strong>Structured Locator → Pure-Go Element Snapshot Image Fallback → AI Self-Healing</strong> — zero CGo/OpenCV dependency.</li>
              <li><strong>One recording → batch automation, patrols &amp; strict CI gates</strong>: Turn one YAML recording into concurrent multi-device suites (with "Run From This Step" and step disable toggles), <strong>24/7 scheduled Cron patrols</strong>, strict 3-state release gates (<code>passed</code> / <code>failed</code> / <code>not_tested</code>), JUnit reports, pure-Go visual baselines, and Feishu / DingTalk / WeCom / Slack alerts.</li>
            </ul>
            <a class="at-inline-link" :href="withBase('/guide/automation-ai')">Explore Recording, Dual-Mode Playback &amp; CI →</a>
          </div>
          <div class="at-showcase-media">
            <div class="at-media-frame">
              <img :src="withBase('/screenshots/02-engineering-studio.png')" alt="AeroTest Script Recording, Dual-Mode Playback & Test Engineering" loading="lazy" />
            </div>
          </div>
        </div>
      </div>
    </div>
  </section>
  <!-- 4. High-Freedom Interactive Workspace -->
  <section class="at-band at-band-muted">
    <div class="at-container">
      <div class="at-section-header">
        <span class="at-eyebrow">Workspace Ergonomics</span>
        <h2 class="at-section-title">High-Freedom Interactive Experience</h2>
        <p class="at-section-subtitle">
          Designed for engineers who live inside their debugging tools all day — adapt the canvas freely across ultrawide and multi-monitor setups without clutter.
        </p>
      </div>
      <div class="at-ux-grid">
        <article class="at-ux-card">
          <span class="at-ux-tag">01 · Progressive Split</span>
          <h3>Progressive Split-Pane Canvas</h3>
          <p>Start from a focused, centered prompt canvas and smoothly unfold the live 60fps phone and inspector/plugin panes only when you need them.</p>
        </article>
        <article class="at-ux-card">
          <span class="at-ux-tag">02 · Stepless Resize</span>
          <h3>Centered Handle Stepless Dragging</h3>
          <p>Fine-tune pane widths with a tactile centered drag handle so the device screen, conversation trace, and UI tree always fit your task.</p>
        </article>
        <article class="at-ux-card">
          <span class="at-ux-tag">03 · Instant Reset</span>
          <h3>Double-Click Equal-Split Reset</h3>
          <p>Double-click any divider handle at any time to snap the workspace cleanly back to balanced equal proportions.</p>
        </article>
        <article class="at-ux-card">
          <span class="at-ux-tag">04 · Edge Dock</span>
          <h3>Edge-Dock Panel Minimize</h3>
          <p>Collapse side panels flush to the viewport edge to maximize screen real estate during focused manual testing or long traces.</p>
        </article>
        <article class="at-ux-card">
          <span class="at-ux-tag">05 · Multi-Monitor</span>
          <h3>Secondary Display Pop-Out Window</h3>
          <p>Detach the live phone canvas into an independent pop-out window and drag it onto a secondary monitor alongside your IDE.</p>
        </article>
        <article class="at-ux-card">
          <span class="at-ux-tag">06 · Dual Workflow</span>
          <h3>AI Workbench &amp; Classic Mode Switch</h3>
          <p>Toggle effortlessly between the AI-driven tri-pane console and classic remote-control mode without interrupting your active device session.</p>
        </article>
      </div>
    </div>
  </section>
  <!-- 5. Quick Start Strip -->
  <section class="at-band at-band-surface">
    <div class="at-container">
      <div class="at-section-header">
        <span class="at-eyebrow">Quick Start</span>
        <h2 class="at-section-title">Up and Running in 30 Seconds</h2>
        <p class="at-section-subtitle">
          Choose <strong>any one</strong> option: native desktop app (<code>.dmg</code> / <code>.exe</code> / <code>.AppImage</code>), 1-line CLI script, or zero-install <code>npx aerotest up</code> (auto-opens browser on ready, supports <code>--no-open</code>). Built-in zero-config SQLite stored under <code>~/.aerotest/</code>; defaults to <strong>Simplified Chinese</strong> with <strong>1-click switching to English</strong> in the top-right corner.
        </p>
      </div>
      <div class="at-quickstart-grid">
        <div class="at-cmd-card">
          <div class="at-cmd-label">macOS / Linux (arm64 · amd64)</div>
          <pre class="at-cmd-code"><code>curl -fsSL https://raw.githubusercontent.com/yingshuaichen/aerotest/main/scripts/install.sh | sh
aerotest up</code></pre>
        </div>
        <div class="at-cmd-card">
          <div class="at-cmd-label">Windows (PowerShell · amd64 · arm64)</div>
          <pre class="at-cmd-code"><code>irm https://raw.githubusercontent.com/yingshuaichen/aerotest/main/scripts/install.ps1 | iex
aerotest up</code></pre>
        </div>
        <div class="at-cmd-card">
          <div class="at-cmd-label">Zero-Install npx (aerotest@1.3.0)</div>
          <pre class="at-cmd-code"><code>npx aerotest up
<span class="at-cmd-comment"># Mainland China mirror:</span>
npx --registry=https://registry.npmmirror.com aerotest up</code></pre>
        </div>
      </div>
      <div class="at-downloads-grid">
        <div class="at-dl-card">
          <div class="at-dl-head">
            <h3>Desktop App Installers (v1.3.0)</h3>
            <a href="https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt" target="_blank" rel="noreferrer">SHA256SUMS.txt</a>
          </div>
          <div class="at-dl-table-wrap">
            <table class="at-dl-table">
              <thead>
                <tr><th>Platform</th><th>Downloads</th></tr>
              </thead>
              <tbody>
                <tr><td>macOS Apple Silicon (<code>arm64</code>)</td><td><a href="https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-mac-arm64.dmg">mac-arm64.dmg</a><span class="at-dl-sep">/</span><a href="https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-mac-arm64.zip">.zip</a></td></tr>
                <tr><td>macOS Intel (<code>x64</code>)</td><td><a href="https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-mac-x64.dmg">mac-x64.dmg</a><span class="at-dl-sep">/</span><a href="https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-mac-x64.zip">.zip</a></td></tr>
                <tr><td>Windows (<code>x64</code>)</td><td><a href="https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-win-x64.exe">win-x64.exe</a><span class="at-dl-sep">/</span><a href="https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-win-x64.zip">.zip</a></td></tr>
                <tr><td>Linux (<code>x86_64</code> / <code>amd64</code>)</td><td><a href="https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-linux-x86_64.AppImage">linux-x86_64.AppImage</a><span class="at-dl-sep">/</span><a href="https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-linux-amd64.deb">.deb</a></td></tr>
              </tbody>
            </table>
          </div>
        </div>
        <div class="at-dl-card">
          <div class="at-dl-head">
            <h3>6-Platform Single-File Binaries (v1.3.0)</h3>
            <a href="https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt" target="_blank" rel="noreferrer">SHA256SUMS.txt</a>
          </div>
          <div class="at-dl-table-wrap">
            <table class="at-dl-table">
              <thead>
                <tr><th>Platform</th><th>Binary Archive</th></tr>
              </thead>
              <tbody>
                <tr><td>macOS Apple Silicon (<code>arm64</code>)</td><td><a href="https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-darwin-arm64.tar.gz">aerotest-v1.3.0-darwin-arm64.tar.gz</a></td></tr>
                <tr><td>macOS Intel (<code>amd64</code>)</td><td><a href="https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-darwin-amd64.tar.gz">aerotest-v1.3.0-darwin-amd64.tar.gz</a></td></tr>
                <tr><td>Linux (<code>amd64</code>)</td><td><a href="https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-linux-amd64.tar.gz">aerotest-v1.3.0-linux-amd64.tar.gz</a></td></tr>
                <tr><td>Linux (<code>arm64</code>)</td><td><a href="https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-linux-arm64.tar.gz">aerotest-v1.3.0-linux-arm64.tar.gz</a></td></tr>
                <tr><td>Windows x64 (<code>amd64</code>)</td><td><a href="https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-windows-amd64.zip">aerotest-v1.3.0-windows-amd64.zip</a></td></tr>
                <tr><td>Windows ARM64 (<code>arm64</code>)</td><td><a href="https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-windows-arm64.zip">aerotest-v1.3.0-windows-arm64.zip</a></td></tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>
      <div class="at-editions-note" style="margin-top: 28px;">
        <strong>Privacy &amp; Security Commitment (100% Offline · Zero Telemetry · Packet-Capture Verifiable):</strong>
        AeroTest runs with an embedded SQLite database so all real-device streaming, UI-tree inspection, recording/playback, and reports stay 100% local or inside your private intranet — <strong>fully usable air-gapped with zero internet access</strong> (pair with local <code>Ollama</code> / <code>vLLM</code> for offline AI). <strong>Zero outbound telemetry, zero silent reporting, and no cloud login required</strong> — verify directly with Wireshark, Charles, or your corporate firewall: unless you configure an external LLM API or run <code>aerotest upgrade</code>, AeroTest makes zero outbound internet requests.
      </div>
      <div class="at-section-footer">
        <a class="at-inline-link" :href="withBase('/guide/getting-started')">Full installation, Docker &amp; AI IDE setup guide →</a>
      </div>
    </div>
  </section>
  <!-- 6. Editions -->
  <section class="at-band at-band-muted">
    <div class="at-container">
      <div class="at-section-header">
        <span class="at-eyebrow">Editions · Core-Closed, Ecosystem-Open</span>
        <h2 class="at-section-title">One Unified Binary From Local Dev to Enterprise Clusters</h2>
        <p class="at-section-subtitle">
          Start free on your machine and upgrade in place with an offline license — zero reinstallation or data migration.
        </p>
      </div>
      <div class="at-editions-grid">
        <article class="at-edition-card is-featured">
          <div class="at-edition-head">
            <h3 class="at-edition-name">Personal</h3>
            <span class="at-edition-tag">Free Forever</span>
          </div>
          <p class="at-edition-desc">
            Free forever for individual mobile engineers and QA specialists, with a built-in <strong>1-click 14-day Team trial</strong>.
          </p>
          <ul class="at-edition-list">
            <li>Localhost (<code>127.0.0.1</code>) only · up to <strong>5</strong> local USB devices</li>
            <li>Full recording, page &amp; multi-modal element library, single/multi-device concurrent playback &amp; test suite execution</li>
            <li>Full AI Omni-Workbench (free fallback + BYOK), local CLI / MCP &amp; Diagnostics Lab</li>
            <li>Protected-screen interactive overlay &amp; <code>aerotest doctor</code> (LAN sharing, Cron patrols, alerts, share links &amp; intranet embed require <code>Team</code>+)</li>
          </ul>
        </article>
        <article class="at-edition-card">
          <div class="at-edition-head">
            <h3 class="at-edition-name">Team</h3>
            <span class="at-edition-tag">LAN Collaboration</span>
          </div>
          <p class="at-edition-desc">
            Shared real-device studio and automated release gating for agile mobile teams.
          </p>
          <ul class="at-edition-list">
            <li>LAN team collaboration · up to <strong>2 nodes</strong> (e.g., host + 1 Mac worker for iOS) · up to <strong>15</strong> online devices total</li>
            <li>Unlocks Cron scheduled patrols, alerts/advanced notifications, 3-state release gates &amp; shared team models/Skill library</li>
            <li>Team share links for media &amp; reports · intranet full-site &amp; chromeless dual-mode embed</li>
            <li>Battery thermal patrol auto-pause with built-in 1-click 14-day free trial</li>
          </ul>
        </article>
        <article class="at-edition-card">
          <div class="at-edition-head">
            <h3 class="at-edition-name">Enterprise</h3>
            <span class="at-edition-tag">Multi-Site HA</span>
          </div>
          <p class="at-edition-desc">
            Air-gapped, high-availability device clusters with compliance controls for large organizations.
          </p>
          <ul class="at-edition-list">
            <li>Unlimited distributed <code>aerotest-agent</code> node clusters · PostgreSQL + Redis HA · Kubernetes</li>
            <li>Private LLM gateway (<code>vLLM</code> / <code>Ollama</code>), 5-tier RBAC / SSO &amp; audit logs</li>
            <li>Multi-workspace isolation, matrix sharding &amp; pure-Go W3C WebDriver gateway</li>
            <li>White-label seamless embed, smart-PDU physical power cutoff &amp; blind watermarks</li>
          </ul>
        </article>
      </div>
      <div class="at-editions-note">
        <strong>Open Ecosystem (MIT):</strong> The TypeScript Plugin SDK, official plugins, Dual-Habitat <code>SKILL.md</code> catalog, and CI/embed templates are open source at
        <a href="https://github.com/yingshuaichen/aerotest" target="_blank" rel="noreferrer">github.com/yingshuaichen/aerotest</a>.
        Compare tiers in <a :href="withBase('/guide/enterprise-ha')">Editions &amp; Enterprise HA</a> or email
        <a href="mailto:chenyingshuaieric@gmail.com">chenyingshuaieric@gmail.com</a>.
      </div>
    </div>
  </section>
</div>
