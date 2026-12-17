---
layout: page
sidebar: false
aside: false
title: AeroTest — AI 时代的移动真机验证基础设施
description: 单文件零依赖覆盖 Android、iOS 与 HarmonyOS NEXT。以确定性控件树操控真机，把 AI 探索沉淀为可审计的测试工程资产。
---

<script setup>
import { withBase } from 'vitepress'
</script>

<div class="at-home">
  <!-- 1. 首屏 Hero -->
  <section class="at-band at-band-surface">
    <div class="at-container at-container-hero at-hero">
      <div class="at-hero-badge">
        <span class="at-hero-dot"></span>
        <span>AEROTEST v1.0.1 · ANDROID · iOS · HARMONYOS NEXT</span>
      </div>
      <h1 class="at-hero-title">AI 时代的移动真机验证基础设施</h1>
      <p class="at-hero-tagline">
        AI 时代极大加速了编码，但移动端的测试与验证仍需大量人工参与。AeroTest 用零依赖单二进制覆盖 Android、iOS 与 HarmonyOS NEXT 真机，以确定性控件树完善面向真实设备的自动化验证机制。
      </p>
      <div class="at-hero-actions">
        <a class="at-btn at-btn-primary" :href="withBase('/zh/guide/getting-started')">30 秒快速开始</a>
        <a class="at-btn at-btn-secondary" :href="withBase('/zh/guide/why-aerotest')">查看核心理念</a>
        <a class="at-btn at-btn-ghost" href="https://github.com/yingshuaichen/aerotest/releases" target="_blank" rel="noreferrer">GitHub Releases</a>
      </div>
      <div class="at-media-frame at-hero-media">
        <video :src="withBase('/screenshots/aerotest-demo.mp4')" :poster="withBase('/screenshots/01-ai-workbench.png')" controls playsinline preload="metadata"></video>
      </div>
    </div>
  </section>
  <!-- 2. 核心理念与 AI 时代思考 -->
  <section class="at-band at-band-muted">
    <div class="at-container">
      <div class="at-section-header">
        <span class="at-eyebrow">Philosophy · Why AeroTest</span>
        <h2 class="at-section-title">对 AI 时代移动测试的四个核心判断</h2>
        <p class="at-section-subtitle">
          AeroTest 不是把聊天框贴在投屏窗口旁边，而是围绕“真机执行确定性”与“工程资产沉淀”重新设计的底座。
        </p>
      </div>
      <div class="at-philosophy-grid">
        <article class="at-philosophy-card">
          <span class="at-card-index">01 / 真机执行底座</span>
          <h3>瓶颈在真机执行层，而非脚本生成</h3>
          <p>
            大模型几秒就能写完代码，真正的缺口是让 AI 安全、稳定、可审计地操控真实手机，并在登录、验证码与异常断点间无缝完成人机协同。
          </p>
        </article>
        <article class="at-philosophy-card">
          <span class="at-card-index">02 / 确定性感知协议</span>
          <h3>真实控件树优先，拒绝盲目截图烧 Token</h3>
          <p>
            <code>#E1</code> 短门牌号与 <code>snapshotId</code> 页面指纹护栏，兼顾极低 Token 消耗与工业级点击确定性；遇到密码与支付黑屏保护页自动生成 1:1 可交互模拟盖板，实现密码页安全模拟点击。
          </p>
        </article>
        <article class="at-philosophy-card">
          <span class="at-card-index">03 / 工程资产沉淀</span>
          <h3>一次探索，沉淀为确定性工程资产</h3>
          <p>
            AI 自由探索跑通后，一键固化为声明式 YAML 用例与多机套件，纳入四阶测试工程中心与三态发版门禁，彻底告别重复抽卡与维护漂移。
          </p>
        </article>
        <article class="at-philosophy-card">
          <span class="at-card-index">04 / 单二进制 × 开放生态</span>
          <h3>极致轻量单二进制 × 生态开放共建</h3>
          <p>
            零外部运行环境与数据库依赖，单文件即起；核心引擎稳定演进，外围 TypeScript 插件 SDK 与双栖 <code>SKILL.md</code> 技能库全面 MIT 开源。
          </p>
        </article>
      </div>
      <div class="at-section-footer">
        <a class="at-inline-link" :href="withBase('/zh/guide/why-aerotest')">深入阅读《什么是 AeroTest》 →</a>
      </div>
    </div>
  </section>
  <!-- 3. 四大核心功能 -->
  <section class="at-band at-band-surface">
    <div class="at-container">
      <div class="at-section-header">
        <span class="at-eyebrow">Core Capabilities</span>
        <h2 class="at-section-title">四大核心功能，同源单二进制交付</h2>
        <p class="at-section-subtitle">
          设备覆盖与实时远控、AI 原生工作台、开放插件与技能生态以及测试工程化能力共享同一套低延迟真机通道与控件树协议，点击任意截图可全屏放大检视细节。
        </p>
      </div>
      <div class="at-showcase-list">
        <!-- 01 -->
        <div class="at-showcase-item">
          <div class="at-showcase-copy">
            <div class="at-showcase-kicker">01 · DEVICE COVERAGE &amp; REMOTE CONTROL</div>
            <h3>设备覆盖与实时远控</h3>
            <p class="at-showcase-lead">
              统一纳管 Android、iOS 与 HarmonyOS NEXT 物理真机，提供亚 40ms 低延迟远控、批量并发操作、1 控 N 同步镜像墙与零 Root 深度诊断。
            </p>
            <ul class="at-showcase-points">
              <li>零依赖纯 Go 硬件引擎，内置 6 态断连自愈看门狗、多机并发装包（<code>.apk</code> / <code>.ipa</code> / <code>.hap</code>）与 1 控 N 异常红框预警墙。</li>
              <li>同源深度诊断实验室：实时采集 CPU、PSS 内存、渲染 FPS / Jank 与电池温度曲线，并支持 Android USB 零配抓包与 SSL Pinning 智能透传。</li>
              <li>支持自然语言一句话改 Mock、6 档出海弱网预设，以及一键导出自动脱敏的 AI 故障取证包。</li>
            </ul>
            <a class="at-inline-link" :href="withBase('/zh/guide/devices')">了解移动真机接入 →</a>
            &nbsp;&nbsp;·&nbsp;&nbsp;
            <a class="at-inline-link" :href="withBase('/zh/guide/diagnostics-lab')">了解深度诊断实验室 →</a>
          </div>
          <div class="at-showcase-media">
            <div class="at-media-frame">
              <img :src="withBase('/screenshots/03-device-hub.png')" alt="AeroTest 设备覆盖与实时远控" loading="lazy" />
            </div>
          </div>
        </div>
        <!-- 02 -->
        <div class="at-showcase-item is-reversed">
          <div class="at-showcase-copy">
            <div class="at-showcase-kicker">02 · AI-NATIVE WORKBENCH</div>
            <h3>AI 原生工作台</h3>
            <p class="at-showcase-lead">
              左侧自然语言指挥与口头纠偏，中间 60fps 实时真机画布，右侧控件检视与沙箱插件槽，完整打通人机协同闭环。
            </p>
            <ul class="at-showcase-points">
              <li>4 态控机互斥锁保障人机不抢触控，遇验证码或生物识别 60fps 一键人工接管并断点续跑。</li>
              <li><code>#E1</code> + <code>snapshotId</code> 双重指纹校验，开屏广告或弹窗瞬变时精准拦截陈旧误触。</li>
              <li>遇到密码与支付黑屏保护页自动生成 1:1 可交互模拟盖板，实现密码页安全模拟点击。</li>
            </ul>
            <a class="at-inline-link" :href="withBase('/zh/guide/agent-workbench')">了解 AI 全域总控台 →</a>
          </div>
          <div class="at-showcase-media">
            <div class="at-media-frame">
              <img :src="withBase('/screenshots/01-ai-workbench.png')" alt="AeroTest AI 原生工作台" loading="lazy" />
            </div>
          </div>
        </div>
        <!-- 03 -->
        <div class="at-showcase-item">
          <div class="at-showcase-copy">
            <div class="at-showcase-kicker">03 · OPEN PLUGIN &amp; SKILL ECOSYSTEM</div>
            <h3>开放插件与技能生态</h3>
            <p class="at-showcase-lead">
              MIT 开源 TypeScript 插件 SDK 赋能第 3 栏沙箱扩展，双栖 <code>SKILL.md</code> 与分级 MCP 打通外部 AI 编程工具，并支持系统无缝嵌入企业研发门户。
            </p>
            <ul class="at-showcase-points">
              <li>第 3 栏开放沙箱插件槽，可挂载多语种截断走查（<code>i18n-inspector</code>）、测试造数等业务扩展面板，实时同步设备与选中控件。</li>
              <li>统一 <code>aerotest --json</code> CLI、34 个分级 MCP 工具与双栖 <code>SKILL.md</code> 技能库，一键直连 Cursor、Claude Code、Codex、Trae 与 Antigravity。</li>
              <li>支持系统无缝嵌入（整站与单页无框模式），轻松将真机画面或测试报告嵌入企业研发门户与缺陷工单系统。</li>
            </ul>
            <a class="at-inline-link" :href="withBase('/zh/guide/plugins-and-harness')">了解插件 SDK 与系统无缝嵌入 →</a>
            &nbsp;&nbsp;·&nbsp;&nbsp;
            <a class="at-inline-link" :href="withBase('/zh/guide/mcp-server')">了解 CLI、MCP 与双栖 Skill →</a>
          </div>
          <div class="at-showcase-media">
            <div class="at-media-frame">
              <img :src="withBase('/screenshots/05-plugin-sandbox.png')" alt="AeroTest 开放插件与技能生态" loading="lazy" />
            </div>
          </div>
        </div>
        <!-- 04 -->
        <div class="at-showcase-item is-reversed">
          <div class="at-showcase-copy">
            <div class="at-showcase-kicker">04 · TEST ENGINEERING &amp; DELIVERY</div>
            <h3>测试工程化能力</h3>
            <p class="at-showcase-lead">
              将单次探索平滑升级为团队级自动化资产：从声明式 YAML 创作、多机套件编排到三态发版门禁、视觉回归与定时巡检。
            </p>
            <ul class="at-showcase-points">
              <li>左侧编排 YAML 用例、右侧联动真机实时预览，支持从 AI 会话或手动录制一键导出。</li>
              <li>多机套件执行内置严格三态门禁（<code>通过 / 失败 / 未测</code>），原生输出 JUnit 报告接入 CI/CD。</li>
              <li>内置纯 Go 视觉回归基线对比、Cron 定时巡检与飞书 / 钉钉 / 企业微信 / Slack 告警推送。</li>
            </ul>
            <a class="at-inline-link" :href="withBase('/zh/guide/automation-ai')">了解测试工程化与 CI 门禁 →</a>
          </div>
          <div class="at-showcase-media">
            <div class="at-media-frame">
              <img :src="withBase('/screenshots/02-engineering-studio.png')" alt="AeroTest 测试工程化能力" loading="lazy" />
            </div>
          </div>
        </div>
      </div>
    </div>
  </section>
  <!-- 4. 高自由度交互体验 -->
  <section class="at-band at-band-muted">
    <div class="at-container">
      <div class="at-section-header">
        <span class="at-eyebrow">Workspace Ergonomics</span>
        <h2 class="at-section-title">为高频调试打磨的高自由度交互体验</h2>
        <p class="at-section-subtitle">
          从笔记本单屏到超宽屏与双显示器桌面，工作台每一处布局细节都可按手势自由伸缩、折叠与拆窗，把屏幕空间还给真机与代码。
        </p>
      </div>
      <div class="at-ux-grid">
        <article class="at-ux-card">
          <span class="at-ux-tag">01 · 渐进式分屏</span>
          <h3>渐进式 1:1:1 分屏展开</h3>
          <p>默认以居中极简自然语言输入框起步，选中真机或开启控件检视时平滑展开为三联屏，告别一进门就密密麻麻的工具栏压迫感。</p>
        </article>
        <article class="at-ux-card">
          <span class="at-ux-tag">02 · 无级拖拽</span>
          <h3>居中抓手无级拖拽调宽</h3>
          <p>栏间内置居中触控抓手，按住即可丝滑无级调整 AI 对话、真机画布与检视栏宽度，适配任意屏幕比例。</p>
        </article>
        <article class="at-ux-card">
          <span class="at-ux-tag">03 · 一键复位</span>
          <h3>双击抓手一键均分复位</h3>
          <p>拖拽调整后想恢复规整布局？双击任意分栏抓手即可瞬间回归均分比例，干净利落。</p>
        </article>
        <article class="at-ux-card">
          <span class="at-ux-tag">04 · 贴边折叠</span>
          <h3>侧栏贴边最小化收纳</h3>
          <p>支持将侧栏一键贴边最小化折叠，专注手点真机或长链路排障时释放最大画布视野。</p>
        </article>
        <article class="at-ux-card">
          <span class="at-ux-tag">05 · 副屏飞出</span>
          <h3>真机画面副屏飞出独立窗口</h3>
          <p>可将实时 60fps 真机画面一键飞出为独立窗口，拖到副屏与 IDE 并排对照开发调试。</p>
        </article>
        <article class="at-ux-card">
          <span class="at-ux-tag">06 · 双模切换</span>
          <h3>AI 工作台与经典模式自由切换</h3>
          <p>在 AI 驱动的三联总控台与传统全功能远控经典模式之间一键切换，真机连接与会话上下文全程不断连。</p>
        </article>
      </div>
    </div>
  </section>
  <!-- 5. 30 秒极速启动 -->
  <section class="at-band at-band-surface">
    <div class="at-container">
      <div class="at-section-header">
        <span class="at-eyebrow">Quick Start</span>
        <h2 class="at-section-title">30 秒极速启动</h2>
        <p class="at-section-subtitle">
          启动后浏览器访问 <code>http://localhost:8080</code>，插上手机即可开测，并通过统一 CLI、MCP 与 <code>SKILL.md</code> 直连 Cursor、Claude Code、Codex、Trae 与 Antigravity。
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
          <div class="at-cmd-label">一键自更新与环境体检</div>
          <pre class="at-cmd-code"><code>aerotest upgrade
<span class="at-cmd-comment"># 一键检测移动真机驱动与连接状态：</span>
aerotest doctor</code></pre>
        </div>
      </div>
      <div class="at-section-footer">
        <a class="at-inline-link" :href="withBase('/zh/guide/getting-started')">查看完整安装、Docker 与 AI IDE 接入指南 →</a>
      </div>
    </div>
  </section>
  <!-- 6. 三档版本一览 -->
  <section class="at-band at-band-muted">
    <div class="at-container">
      <div class="at-section-header">
        <span class="at-eyebrow">Editions · Core-Closed, Ecosystem-Open</span>
        <h2 class="at-section-title">同源单二进制，从本机开发平滑演进至企业集群</h2>
        <p class="at-section-subtitle">
          所有版本共享同一个单文件二进制，通过离线许可证原地升级解锁能力，无需重装或迁移数据。
        </p>
      </div>
      <div class="at-editions-grid">
        <article class="at-edition-card is-featured">
          <div class="at-edition-head">
            <h3 class="at-edition-name">Personal</h3>
            <span class="at-edition-tag">永久免费</span>
          </div>
          <p class="at-edition-desc">
            面向移动研发与 QA 个人日常调试永久免费，内置 <strong>一键开启 14 天团队版免费试用</strong>。
          </p>
          <ul class="at-edition-list">
            <li>仅限本机使用 · 最多连接 <strong>2 台</strong> USB 真机</li>
            <li>完整 AI 三联总控台（免费兜底 + BYOK）与本机 CLI / MCP</li>
            <li>单条 YAML 用例创作、诊断实验室与密码页安全模拟点击</li>
            <li>本机无框嵌入预览与 <code>aerotest doctor</code> 环境体检</li>
          </ul>
        </article>
        <article class="at-edition-card">
          <div class="at-edition-head">
            <h3 class="at-edition-name">Team</h3>
            <span class="at-edition-tag">局域网协同</span>
          </div>
          <p class="at-edition-desc">
            面向敏捷研发与测试团队的局域网共享真机池与自动化发版门禁。
          </p>
          <ul class="at-edition-list">
            <li>支持局域网团队协作 · 单机最多 <strong>15 台</strong>真机</li>
            <li>完整四阶测试工程中心、三态发版门禁与 Cron 定时巡检</li>
            <li>团队共享模型、双栖 Skill 技能库与多通道 ChatOps 告警</li>
            <li>内网整站与单页无框嵌入 · 电池超温自动暂停巡检</li>
          </ul>
        </article>
        <article class="at-edition-card">
          <div class="at-edition-head">
            <h3 class="at-edition-name">Enterprise</h3>
            <span class="at-edition-tag">多机房高可用</span>
          </div>
          <p class="at-edition-desc">
            面向中大型企业与金融级合规场景的离线多机房真机集群方案。
          </p>
          <ul class="at-edition-list">
            <li>跨机房无限机柜节点 · PostgreSQL + Redis HA · Kubernetes</li>
            <li>内网私有大模型网关（<code>vLLM</code> / <code>Ollama</code>）、5 级 RBAC 与全量审计</li>
            <li>多工作区隔离、跨机矩阵分片与纯 Go W3C WebDriver 兼容网关</li>
            <li>白标去角标嵌入、智能 PDU 断电护机、SSO 与动态盲水印</li>
          </ul>
        </article>
      </div>
      <div class="at-editions-note">
        <strong>MIT 开放生态：</strong>TypeScript 插件 SDK、官方插件、双栖 <code>SKILL.md</code> 技能库与 CI/嵌入示例全部开源于
        <a href="https://github.com/yingshuaichen/aerotest" target="_blank" rel="noreferrer">github.com/yingshuaichen/aerotest</a>。
        查看完整对比请阅读 <a :href="withBase('/zh/guide/enterprise-ha')">版本体系与企业高可用</a>，商业咨询请联系
        <a href="mailto:chenyingshuaieric@gmail.com">chenyingshuaieric@gmail.com</a>。
      </div>
    </div>
  </section>
</div>
