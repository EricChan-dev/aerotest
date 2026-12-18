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
        <span>AEROTEST v1.3.0 · ANDROID · iOS · HARMONYOS NEXT · 100% 纯离线零遥测</span>
      </div>
      <h1 class="at-hero-title">AI 时代的移动真机验证基础设施</h1>
      <p class="at-hero-tagline">
        AI 时代极大加速了编码，但移动端的测试与验证仍需大量人工参与。AeroTest 用零依赖单二进制覆盖 Android、iOS 与 HarmonyOS NEXT 真机，<strong>60 秒接入 Cursor / Claude Code / Antigravity</strong>，且 <strong>100% 纯离线断网可用、零外联遥测、可抓包自证</strong>。
      </p>
      <div class="at-hero-actions">
        <a class="at-btn at-btn-primary" href="#mobile-mcp-60s">60 秒接入 Mobile MCP</a>
        <a class="at-btn at-btn-secondary" :href="withBase('/zh/guide/getting-started')">30 秒快速开始</a>
        <a class="at-btn at-btn-ghost" href="https://github.com/yingshuaichen/aerotest/releases" target="_blank" rel="noreferrer">GitHub Releases</a>
      </div>
      <div class="at-media-frame at-hero-media">
        <video :src="withBase('/screenshots/aerotest-demo.mp4')" :poster="withBase('/screenshots/01-ai-workbench.png')" controls playsinline preload="metadata"></video>
      </div>
    </div>
  </section>
  <!-- 2. 60 秒接入 Mobile MCP -->
  <section id="mobile-mcp-60s" class="at-band at-band-muted">
    <div class="at-container">
      <div class="at-section-header">
        <span class="at-eyebrow">Mobile MCP · 60-Second Integration</span>
        <h2 class="at-section-title">60 秒给 AI 编程助手接上真机（Mobile MCP）</h2>
        <p class="at-section-subtitle">
          保持 <code>aerotest up</code> 运行，即可让 <strong>Cursor、Claude Code、Antigravity、Trae</strong> 直接操控插在本机上的 Android、iOS 与 HarmonyOS NEXT 真机，无需反复手工点测。
        </p>
      </div>
      <div class="at-quickstart-grid">
        <div class="at-cmd-card">
          <div class="at-cmd-label">Streamable HTTP 直连（Cursor / Antigravity / 通用）</div>
          <pre class="at-cmd-code"><code>{
  "mcpServers": {
    "aerotest": {
      "url": "http://127.0.0.1:8080/api/v1/mcp"
    }
  }
}</code></pre>
        </div>
        <div class="at-cmd-card">
          <div class="at-cmd-label">本地 stdio 模式（Claude Code / 通用 stdio）</div>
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
          <div class="at-cmd-label">一行命令自动写入配置（含备份）</div>
          <pre class="at-cmd-code"><code>aerotest mcp install --client cursor
aerotest mcp install --client claude-code
aerotest mcp install --client antigravity</code></pre>
        </div>
      </div>
      <div class="at-ux-grid" style="margin-top: 24px;">
        <article class="at-ux-card">
          <span class="at-ux-tag">STEP 01 · 装包启动</span>
          <h3>编译完直接装进真机</h3>
          <p>AI 调用 <code>install_app</code> + <code>launch_app</code> 将最新 <code>.apk</code> / <code>.ipa</code> / <code>.hap</code> 推送到真机并拉起，省去手工安装与切包。</p>
        </article>
        <article class="at-ux-card">
          <span class="at-ux-tag">STEP 02 · 控件树 / 截图</span>
          <h3>读真实控件树，拒绝盲目烧 Token</h3>
          <p>优先调用 <code>dump_ui_hierarchy</code> 获取极简按钮编号（<code>#E1</code>、<code>#E2</code>）与 <code>snapshotId</code> 防误触护栏，仅在视觉校验时按需调用 <code>capture_screenshot</code>。</p>
        </article>
        <article class="at-ux-card">
          <span class="at-ux-tag">STEP 03 · 点测修 Bug</span>
          <h3>自动复现、取证、修复闭环</h3>
          <p>通过 <code>tap</code> / <code>input_text</code> / <code>batch_actions</code> 点测核心路径，遇错立即拉取 <code>read_device_logs</code> 与 <code>capture_bug_triage_pack</code>，修完代码立刻重验。</p>
        </article>
      </div>
      <div class="at-section-footer">
        <a class="at-inline-link" :href="withBase('/zh/guide/mcp-server')">查看 34 个内置 MCP 工具与三档权限门禁 →</a>
      </div>
    </div>
  </section>
  <!-- 3. 核心理念与 AI 时代思考 -->
  <section class="at-band at-band-surface">
    <div class="at-container">
      <div class="at-section-header">
        <span class="at-eyebrow">Philosophy · Why AeroTest</span>
        <h2 class="at-section-title">对 AI 时代移动测试的四个核心判断</h2>
        <p class="at-section-subtitle">
          AeroTest 不是在投屏窗口旁贴一个聊天框，而是围绕真机执行确定性与工程资产沉淀打造的测试底座。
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
            自动为屏幕上的每个按钮编上极简数字编号（如 <code>#E1</code>、<code>#E2</code>），AI 只需报编号就能精准点击，无需反复上传高清截图烧 Token；操作前自动核对画面是否发生变化，弹窗突然跳出时立刻拦截误点，密码与支付黑屏页自动生成 1:1 可交互模拟盖板。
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
              统一纳管 Android、iOS 与 HarmonyOS NEXT 物理真机，提供亚 40ms 流畅远控、任意多机实时同步墙与零 Root 深度诊断。
            </p>
            <ul class="at-showcase-points">
              <li><strong>全平台真机即插即用</strong>：原生覆盖 Android（4.4–15+）、iOS（兼容主流老机型与最新系统，macOS 内置 WDA 一键托管）与纯血鸿蒙 HarmonyOS NEXT，纯 Go 引擎内置 6 态断连自愈看门狗与画布内远控异常引导。</li>
              <li><strong>亚 40ms 流畅远控与截图录屏分享</strong>：60fps 低延迟画面操控，支持<strong>截图与录屏持久化保存及一键分享</strong>、多机并发装包（<code>.apk</code> / <code>.ipa</code> / <code>.hap</code>）、批量清理数据、强停与远程真机隧道直连。</li>
              <li><strong>任意多机实时墙与 1 控 N 同步协同</strong>：自适应网格同时监控任意多台真机（支持 <strong>2 / 3 / 4 列自由切换</strong>，不限 2×2 数量），操控一台主机即可让其余从机基于同源脚本录制与双模回放底座按语义同步响应，任意设备报错立即红框脉冲预警。</li>
              <li><strong>同源内置深度诊断实验室</strong>：无需 Root 实时联动 CPU / 内存 / FPS / 电池温度曲线、Android USB 零配抓包与 SSL Pinning 透传、自然语言改 Mock、6 档出海弱网预设及一键脱敏故障取证包。</li>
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
              <li><strong>自然语言指挥与运行中随时纠偏</strong>：一句话描述测试目标即可驱动真机执行，过程中可实时发送口头补充指令调整路径，无需中断重来。</li>
              <li><strong>极简按钮编号精准控机与防弹窗误触</strong>：自动为屏幕上的每个按钮编上极简数字编号（如 <code>#E1</code>、<code>#E2</code>），AI 报编号即可精准点击、省去反复传截图烧 Token；操作前自动核对画面是否变化，弹窗突然跳出时立刻拦截误点。</li>
              <li><strong>4 态人机互斥与验证码一键接管</strong>：AI 控机时自动防误触，遇到短信验证码、滑块或生物识别自动暂停，点击即可 60fps 人工接管，处理完毕交回 AI 断点续跑。</li>
              <li><strong>黑屏模拟盖板与探索一键固化</strong>：密码与支付黑屏保护页自动生成 1:1 可交互模拟盖板实现安全模拟点击；探索跑通的链路一键固化为可版本管理的 YAML 回归资产。</li>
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
              围绕轻量插件 SDK、双栖技能库与 MIT 开源生态，让团队快速沉淀专属工具、打通外部 AI 编程助手，并与社区共建持续演进的机型与场景能力。
            </p>
            <ul class="at-showcase-points">
              <li><strong>UI 扩展插件（第 3 栏沙箱槽）</strong>：开放轻量 TypeScript 插件 SDK，团队 10 分钟即可开发并在工作台第 3 栏挂载专属面板（多语种文案走查 <code>i18n-inspector</code>、测试造数、环境切流、埋点校验等），实时同步设备与选中控件。</li>
              <li><strong>双栖 Skill 技能库与外部 AI 编程直连</strong>：同一份 <code>SKILL.md</code> 对内沉淀团队业务测试流程与发版巡检模板，对外无缝赋能 Cursor、Claude Code、Codex、Trae、Antigravity 等 AI 编程工具，结合 CLI 与 34 个分级 MCP 工具直接操控真机验证代码。</li>
              <li><strong>持续演进的机型与场景共建</strong>：通过 MIT 开源生态汇集社区插件、行业巡检技能模板与持续演进的机型/ROM 兼容规则包，让平台能力与真机适配随社区持续生长。</li>
              <li><strong>系统无缝嵌入企业门户</strong>：支持整站门户与单页无框模式（<code>layout=full</code> / <code>chromeless</code>）及短效作用域令牌，轻松将真机实时画面或测试报告嵌入企业研发门户、CI 看板与缺陷工单系统。</li>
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
            <div class="at-showcase-kicker">04 · RECORDING, DUAL-MODE PLAYBACK &amp; TEST ENGINEERING</div>
            <h3>脚本自动化录制、双模回放与四阶工程中心</h3>
            <p class="at-showcase-lead">
              1 控 N 多机协同、批量操作与批量自动化的核心底座：<strong>单机录制一次 → 优先复用页面/元素库 → 确定性双模回放 → 1 控 N 批量自动化与 CI 门禁</strong>。
            </p>
            <ul class="at-showcase-points">
              <li><strong>真机自然操作，自动录制 15+ 类事件与断言</strong>：告别手写脆弱脚本，在右侧<strong>实时 60fps 真机画面</strong>上直接点击操作，自动捕获<strong>桌面点击升级 <code>launchApp</code></strong>、<strong>连续 <code>inputText</code> 与退格聚合</strong>、滑动/长按/按键、<strong>步骤拖拽排序</strong>及一键可见性/文本断言，并支持手动编排与 AI 探索一键固化。</li>
              <li><strong>元素库优先复用与一键批量入库</strong>：录制期每次点击/输入自动先检索项目<strong>页面库与元素库</strong>（命中即标注复用徽标），对新控件自动裁切快照缩略图，保存用例时一键批量归档至对应页面。</li>
              <li><strong>确定性双模回放（三级容错，零 CGo/OpenCV 依赖）</strong>：单机回放或跨 <strong>1 控 N 多机矩阵 / 批量套件</strong>并发执行，依次走通<strong>结构化定位 → 纯 Go 元素快照图像兜底 → AI 自愈</strong>，兼顾执行精度与跨机型抗抖动能力。</li>
              <li><strong>一份录制资产 → 1 控 N 批量自动化、巡检与发版门禁</strong>：单份录制 YAML 即刻驱动多机并发批量回归（支持「从此步开跑」与单步禁用）、<strong>24/7 Cron 定时巡检</strong>、严格三态门禁（<code>通过 / 失败 / 未测</code>）、JUnit 报告、纯 Go 视觉回归与飞书 / 钉钉 / 企业微信 / Slack 告警。</li>
            </ul>
            <a class="at-inline-link" :href="withBase('/zh/guide/automation-ai')">了解脚本录制、双模回放与 CI 门禁 →</a>
          </div>
          <div class="at-showcase-media">
            <div class="at-media-frame">
              <img :src="withBase('/screenshots/02-engineering-studio.png')" alt="AeroTest 脚本自动化录制、双模回放与测试工程化" loading="lazy" />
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
          以下方式<strong>任选其一即可</strong>：原生桌面客户端（<code>.dmg</code> / <code>.exe</code> / <code>.AppImage</code>）、一行安装脚本或 <code>npx aerotest up</code>（启动后自动打开浏览器，支持 <code>--no-open</code>）。内置单文件 SQLite 数据库，零配置保存于 <code>~/.aerotest/</code>；默认<strong>简体中文</strong>界面，<strong>右上角随时切换英文</strong>。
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
          <div class="at-cmd-label">npx 免安装直启（aerotest@1.3.0）</div>
          <pre class="at-cmd-code"><code>npx --registry=https://registry.npmmirror.com aerotest up
<span class="at-cmd-comment"># 或使用官方 npm 源：</span>
npx aerotest up</code></pre>
        </div>
      </div>
      <div class="at-downloads-grid">
        <div class="at-dl-card">
          <div class="at-dl-head">
            <h3>桌面客户端安装包（v1.3.0）</h3>
            <a href="https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt" target="_blank" rel="noreferrer">SHA256SUMS.txt</a>
          </div>
          <div class="at-dl-table-wrap">
            <table class="at-dl-table">
              <thead>
                <tr><th>平台架构</th><th>直链下载</th></tr>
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
            <h3>6 平台单文件二进制（v1.3.0）</h3>
            <a href="https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt" target="_blank" rel="noreferrer">SHA256SUMS.txt</a>
          </div>
          <div class="at-dl-table-wrap">
            <table class="at-dl-table">
              <thead>
                <tr><th>平台架构</th><th>二进制压缩包</th></tr>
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
        <strong>隐私与安全承诺（100% 纯离线 · 零遥测 · 可抓包自证）：</strong>
        AeroTest 内置单文件 SQLite 数据库，全部真机投屏、控件树解析、录制回放与测试报告均在本机或内网闭环完成，<strong>彻底断网（Air-Gapped）依然完整可用</strong>（离线 AI 支持直连内网 <code>Ollama</code> / <code>vLLM</code>）；<strong>零外联遥测、零静默上报、无需云端账号登录</strong>；欢迎使用 Wireshark / Charles 或企业出口网关抓包自证——除用户主动调用外部大模型 API 或手动执行 <code>aerotest upgrade</code> 外，运行期间零外网出站请求。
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
            <li>仅限本机（<code>127.0.0.1</code>）· 最多连接 <strong>5 台</strong>本地 USB 真机</li>
            <li>完整开放录制、页面与多模元素库、单机/多机并发回放与测试套件执行</li>
            <li>完整 AI 三联总控台（免费兜底 + BYOK）、本机 CLI / MCP 与诊断实验室</li>
            <li>密码页安全模拟点击与 <code>aerotest doctor</code>（局域网协同、巡检、告警、分享与内网嵌入需 <code>Team</code>+）</li>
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
            <li>局域网多人协作 · 最多 <strong>2 个节点</strong>（如主控机 + 1 台 Mac 副节点接入 iOS 真机）· 总计最多 <strong>15 台</strong>在线真机</li>
            <li>解锁 Cron 定时巡检、告警/高级推送、三态发版门禁与团队共享模型/Skill 库</li>
            <li>支持媒体与报告团队分享链接、内网整站与单页无框双模嵌入</li>
            <li>电池超温自动暂停巡检，支持内置一键 14 天免费试用</li>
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
            <li>无限分布式 <code>aerotest-agent</code> 节点集群 · PostgreSQL + Redis HA · Kubernetes</li>
            <li>内网私有大模型网关（<code>vLLM</code> / <code>Ollama</code>）、5 级 RBAC / SSO 与全量审计</li>
            <li>多工作区隔离、跨机矩阵分片与纯 Go W3C WebDriver 兼容网关</li>
            <li>白标无痕嵌入、智能 PDU 物理断电护机与动态盲水印</li>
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
