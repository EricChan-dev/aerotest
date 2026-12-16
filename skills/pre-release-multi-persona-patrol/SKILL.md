---
name: pre-release-multi-persona-patrol
title: 发版前多真机多人设探索巡检
description: 面向待发版移动应用安装包，在 1..N 台物理真机上覆盖深色模式对比度/漏白、系统大字号截断、多语种超长词溢出与弱网抖动四大人设并发探索走查。
category: release-patrol
habitat: dual
executionMode: ai_goal
version: 1.0.0
tags:
  - release-gate
  - multi-persona
  - dark-mode
  - i18n
  - a11y
  - weak-network
personas:
  - dark_mode
  - large_font
  - multi_lang_i18n
  - weak_net_jitter
guardrails:
  requireSnapshotIdGuard: true
  maxSteps: 24
  pauseOnHumanVerify:
    - captcha
    - sms_otp
    - biometric
    - real_payment
  restoreEnvOnExit: true
  networkPreset: sea_4g_jitter
parameters:
  - name: packageName
    label: 目标应用包名 / Bundle ID
    type: string
    description: Android packageName、iOS bundleId 或 HarmonyOS bundleName。
    required: true
  - name: entryFlow
    label: 核心巡检业务路径
    type: string
    description: 需要重点探索走查的核心页面与交互链路说明。
    required: false
    default: 首页核心导航、列表卡片详情页与个人中心设置页
  - name: networkPreset
    label: 弱网抖动人设网络预设
    type: select
    description: weak_net_jitter 人设阶段应用的网络节流预设。
    required: false
    default: sea_4g_jitter
    options:
      - direct
      - sea_4g_jitter
      - overseas_3g
      - lossy_wifi
---

# 发版前多真机多人设探索巡检

面向待发版移动应用安装包，在 1..N 台物理真机上覆盖深色模式对比度/漏白、系统大字号截断、多语种超长词溢出与弱网抖动四大人设并发探索走查。

- Slug: `pre-release-multi-persona-patrol`
- Category: `release-patrol`
- Habitat: `dual`
- Execution Mode: `ai_goal`
- Personas: `dark_mode`, `large_font`, `multi_lang_i18n`, `weak_net_jitter`

## Parameters

| Name | Type | Required | Secret | Default | Description |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `packageName` | `string` | yes | no | - | Android packageName、iOS bundleId 或 HarmonyOS bundleName。 |
| `entryFlow` | `string` | no | no | 首页核心导航、列表卡片详情页与个人中心设置页 | 需要重点探索走查的核心页面与交互链路说明。 |
| `networkPreset` | `select` | no | no | sea_4g_jitter | weak_net_jitter 人设阶段应用的网络节流预设。 |

## Invocation (AeroTest CLI & MCP)

```bash
aerotest skill run pre-release-multi-persona-patrol --serial <DEVICE_SERIAL> \
  --param packageName="<PACKAGENAME>" \
  --param entryFlow="首页核心导航、列表卡片详情页与个人中心设置页" \
  --param networkPreset="sea_4g_jitter" \
  --json
```

MCP `tools/call` (`run_skill`):

```json
{
  "id": "pre-release-multi-persona-patrol",
  "serials": ["<DEVICE_SERIAL>"],
  "params": {
    "packageName": "<PACKAGENAME>",
    "entryFlow": "首页核心导航、列表卡片详情页与个人中心设置页",
    "networkPreset": "sea_4g_jitter"
  }
}
```

## AI Harness Exploratory Goal (`ai_goal`)

```prompt aerotest-goal
你正在执行【发版前多真机多人设探索巡检】：
- 目标应用包名/Bundle ID：{{packageName}}
- 重点巡检业务路径：{{entryFlow}}
- 弱网抖动网络预设：{{networkPreset}}

请严格坚持「真实控件树（#E1 / @e1 + snapshotId 防误触守卫）优先、视觉截图辅助」原则，依次围绕以下四大人设维度完成深度探索走查：
1. [dark_mode] 深色模式视觉与对比度巡检：
   - 检查页面背景、卡片容器、弹窗与底部导航栏是否存在未适配的刺眼漏白区域，核对深色背景下深色文字的低对比度不可读缺陷。
2. [large_font] 系统大字号（1.3x）排版弹性巡检：
   - 检查固定高度按钮、顶部标题栏、多列宫格与价格标签是否存在文本截断、重叠遮挡或主操作按钮被挤出可视区无法点击（bounds 异常）。
3. [multi_lang_i18n] 多语种膨胀与本地化巡检：
   - 检查界面是否存在未翻译的裸露 i18n Key（如 home.btn.submit_key）、混合语种残留，或长单词语种下的控件文本溢出边界。
4. [weak_net_jitter] 弱网高抖动（{{networkPreset}}）交互韧性巡检：
   - 联动网络节流模拟高延迟丢包，检查页面切换与提交按钮是否具备明确的骨架屏/Loading 反馈与防重复提交保护，严禁出现白屏卡死或 ANR/Crash。

安全护栏要求：
- 每次点击或输入必须携带最新控件树 snapshotId；若返回 409 SNAPSHOT_STALE，必须先读取最新控件树重新识别弹窗后再决策。
- 遇到图形验证码、短信 OTP、人脸/指纹核验或真实资金支付确认页，必须立即调用 request_human_takeover 暂停并等待人工介入。
- 巡检结束退出前必须将设备网络节流恢复为 direct，并汇总四大人设的通过项、缺陷证据（控件节点属性 + 最近异常日志/慢接口）与阻塞等级。
```
