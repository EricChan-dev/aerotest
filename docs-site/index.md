---
layout: page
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
        <span>AEROTEST v1.0.1 · ANDROID · iOS · HARMONYOS NEXT</span>
      </div>
      <h1 class="at-hero-title">Real-Device Verification for the AI Era</h1>
      <p class="at-hero-tagline">
        AI has dramatically accelerated coding, yet mobile testing and verification still rely heavily on manual effort. AeroTest closes the verification loop on real Android, iOS, and HarmonyOS NEXT devices with a single zero-dependency binary.
      </p>
      <div class="at-hero-actions">
        <a class="at-btn at-btn-primary" :href="withBase('/guide/getting-started')">30-Second Quick Start</a>
        <a class="at-btn at-btn-secondary" :href="withBase('/guide/why-aerotest')">Read Core Philosophy</a>
        <a class="at-btn at-btn-ghost" href="https://github.com/yingshuaichen/aerotest/releases" target="_blank" rel="noreferrer">GitHub Releases</a>
      </div>
      <div class="at-media-frame at-hero-media">
        <video :src="withBase('/screenshots/aerotest-demo.mp4')" :poster="withBase('/screenshots/01-ai-workbench.png')" controls playsinline preload="metadata"></video>
      </div>
    </div>
  </section>
  <!-- 2. Philosophy / Why AeroTest -->
  <section class="at-band at-band-muted">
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
            Compact <code>#E1</code> handles paired with <code>snapshotId</code> page-fingerprint guardrails cut token overhead while blocking popup mis-clicks. Protected password and payment screens auto-render a 1:1 interactive overlay for safe clicks.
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
        <span class="at-eyebrow">Product Walkthrough</span>
        <h2 class="at-section-title">Four Integrated Studios in One Binary</h2>
        <p class="at-section-subtitle">
          Every workspace shares the same low-latency device transport, deterministic UI tree, and diagnostics pipeline. Click any screenshot to inspect in full resolution.
        </p>
      </div>
      <div class="at-showcase-list">
        <!-- 01 -->
        <div class="at-showcase-item">
          <div class="at-showcase-copy">
            <div class="at-showcase-kicker">01 · AI OMNI-WORKBENCH</div>
            <h3>AI Tri-Pane Console</h3>
            <p class="at-showcase-lead">
              Drive physical phones in natural language with real-time execution traces, live mid-run steering, and seamless human-AI handoff.
            </p>
            <ul class="at-showcase-points">
              <li>4-state device control mutex lock with instant 60fps human takeover on OTP, CAPTCHA, or biometric prompts.</li>
              <li><code>#E1</code> + <code>snapshotId</code> verification rejects stale clicks when splash ads or permission dialogs appear mid-step.</li>
              <li>Sandboxed 3rd-pane extension slot for live UI hierarchy inspection and MIT TypeScript SDK companion plugins.</li>
            </ul>
            <a class="at-inline-link" :href="withBase('/guide/agent-workbench')">Explore AI Omni-Workbench →</a>
          </div>
          <div class="at-showcase-media">
            <div class="at-media-frame">
              <img :src="withBase('/screenshots/01-ai-workbench.png')" alt="AeroTest AI Omni-Workbench" loading="lazy" />
            </div>
          </div>
        </div>
        <!-- 02 -->
        <div class="at-showcase-item is-reversed">
          <div class="at-showcase-copy">
            <div class="at-showcase-kicker">02 · TEST ENGINEERING STUDIO</div>
            <h3>4-Stage Test Engineering &amp; Release Gates</h3>
            <p class="at-showcase-lead">
              Turn exploratory runs into maintainable YAML suites that gate every pull request and scheduled patrol across your device fleet.
            </p>
            <ul class="at-showcase-points">
              <li>Split-screen YAML case authoring with live device preview and 1-click export from AI or manual sessions.</li>
              <li>Multi-device suites with strict 3-state release verdicts (<code>passed</code> / <code>failed</code> / <code>not_tested</code>) and JUnit CI output.</li>
              <li>Built-in pure-Go visual regression baselines, Cron patrols, and Feishu / DingTalk / WeCom / Slack alerts.</li>
            </ul>
            <a class="at-inline-link" :href="withBase('/guide/automation-ai')">Explore 4-Stage Studio &amp; CI →</a>
          </div>
          <div class="at-showcase-media">
            <div class="at-media-frame">
              <img :src="withBase('/screenshots/02-engineering-studio.png')" alt="AeroTest 4-Stage Test Engineering Studio" loading="lazy" />
            </div>
          </div>
        </div>
        <!-- 03 -->
        <div class="at-showcase-item">
          <div class="at-showcase-copy">
            <div class="at-showcase-kicker">03 · MULTI-PLATFORM DEVICE HUB</div>
            <h3>Android, iOS &amp; HarmonyOS NEXT Matrix</h3>
            <p class="at-showcase-lead">
              Plug in physical phones over USB for sub-40ms H.264 remote control, unified batch operations, and 1-to-N synchronized verification.
            </p>
            <ul class="at-showcase-points">
              <li>Zero-dependency pure-Go hardware engine covering Android, iOS, and HarmonyOS NEXT in one view.</li>
              <li>Concurrent <code>.apk</code> / <code>.ipa</code> / <code>.hap</code> batch install and 1-to-N sync wall with live anomaly red-border alerts.</li>
              <li>6-state self-healing hardware watchdog and multi-tier compatibility fallback for legacy devices and restricted ROMs.</li>
            </ul>
            <a class="at-inline-link" :href="withBase('/guide/devices')">Explore Device Setup →</a>
          </div>
          <div class="at-showcase-media">
            <div class="at-media-frame">
              <img :src="withBase('/screenshots/03-device-hub.png')" alt="AeroTest Multi-Platform Device Hub" loading="lazy" />
            </div>
          </div>
        </div>
        <!-- 04 -->
        <div class="at-showcase-item is-reversed">
          <div class="at-showcase-copy">
            <div class="at-showcase-kicker">04 · DEEP DIAGNOSTICS LAB</div>
            <h3>Zero-Root Profiler, Capture &amp; Bug Forensics</h3>
            <p class="at-showcase-lead">
              Correlate system telemetry, network waterfalls, and crash logs directly beside the live screen — without rooting phones or juggling external proxies.
            </p>
            <ul class="at-showcase-points">
              <li>Real-time CPU, PSS memory, render FPS/Jank, and battery thermal curves with CSV/JSON export.</li>
              <li>USB zero-config HTTP/HTTPS capture with SSL-Pinning auto-passthrough, natural-language API mocking, and 6 overseas weak-network presets.</li>
              <li>1-click redacted Bug Forensics bundle (screenshot, failing requests, crash logs, metrics, root-cause triage).</li>
            </ul>
            <a class="at-inline-link" :href="withBase('/guide/diagnostics-lab')">Explore Diagnostics Lab →</a>
          </div>
          <div class="at-showcase-media">
            <div class="at-media-frame">
              <img :src="withBase('/screenshots/04-diagnostics-lab.png')" alt="AeroTest Deep Diagnostics Lab" loading="lazy" />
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
          Launch the local studio at <code>http://localhost:8080</code>, plug in any phone over USB, and connect Cursor, Claude Code, Codex, Trae, or Antigravity via CLI or MCP.
        </p>
      </div>
      <div class="at-quickstart-grid">
        <div class="at-cmd-card">
          <div class="at-cmd-label">macOS / Linux (arm64 · amd64)</div>
          <pre class="at-cmd-code"><code>curl -fsSL https://raw.githubusercontent.com/yingshuaichen/aerotest/main/scripts/install.sh | sh
aerotest up</code></pre>
        </div>
        <div class="at-cmd-card">
          <div class="at-cmd-label">Windows (PowerShell)</div>
          <pre class="at-cmd-code"><code>irm https://raw.githubusercontent.com/yingshuaichen/aerotest/main/scripts/install.ps1 | iex
aerotest up</code></pre>
        </div>
        <div class="at-cmd-card">
          <div class="at-cmd-label">1-Command Self-Upgrade &amp; Doctor</div>
          <pre class="at-cmd-code"><code>aerotest upgrade
<span class="at-cmd-comment"># Diagnose connected devices &amp; drivers:</span>
aerotest doctor</code></pre>
        </div>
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
            <li>Localhost single-user mode · up to <strong>2</strong> USB devices</li>
            <li>Full AI Omni-Workbench (free fallback + BYOK) &amp; local CLI / MCP</li>
            <li>Single YAML case authoring, Diagnostics Lab &amp; protected-screen interactive overlay</li>
            <li>Localhost frameless embed preview &amp; <code>aerotest doctor</code></li>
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
            <li>LAN team collaboration · up to <strong>15</strong> devices per host</li>
            <li>Full 4-stage Test Engineering Studio, 3-state gates &amp; Cron patrols</li>
            <li>Shared team models, team Dual-Habitat Skill library &amp; ChatOps alerts</li>
            <li>Intranet full-site &amp; chromeless embed · battery thermal patrol auto-pause</li>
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
            <li>Unlimited multi-host racks · PostgreSQL + Redis HA · Kubernetes</li>
            <li>Private LLM gateway (<code>vLLM</code> / <code>Ollama</code>), 5-tier RBAC &amp; audit logs</li>
            <li>Multi-workspace isolation, matrix sharding &amp; pure-Go W3C WebDriver gateway</li>
            <li>White-label branding removal, smart-PDU power cutoff, SSO &amp; blind watermarks</li>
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
