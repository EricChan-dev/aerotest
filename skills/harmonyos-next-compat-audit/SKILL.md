---
name: harmonyos-next-compat-audit
title: HarmonyOS NEXT 纯血鸿蒙应用迁移兼容全链路验收
description: 面向 HarmonyOS NEXT 纯血鸿蒙真机，围绕冷启首屏、系统权限授权、侧滑返回手势、深色模式切换、系统大字号与折叠/分屏基础布局开展五维迁移兼容性全链路验收，并联动 hilog 日志排查 ArkTS 运行时异常。
category: harmonyos-compat
habitat: dual
executionMode: ai_goal
version: 1.0.0
tags:
  - harmonyos-next
  - arkui
  - migration-audit
  - dark-mode
  - gesture-back
  - hilog
guardrails:
  requireSnapshotIdGuard: true
  maxSteps: 28
  pauseOnHumanVerify:
    - captcha
    - sms_otp
    - biometric
    - real_payment
parameters:
  - name: bundleName
    label: 鸿蒙应用 Bundle Name
    type: string
    description: 目标 HarmonyOS NEXT 应用的 bundleName（如 com.example.app）。
    required: true
  - name: entryFlow
    label: 核心验收业务路径
    type: string
    description: 需要重点验证侧滑返回、深色模式与布局弹性的核心页面路径说明。
    required: false
    default: 冷启首屏、底部主导航、二级详情页与个人中心设置页
  - name: verifyFoldOrSplit
    label: 折叠/分屏基础验收策略
    type: select
    description: auto 根据设备形态自动判定；enabled 强制执行折叠/分屏验收；skip 仅做常规直板机验收。
    required: false
    default: auto
    options:
      - auto
      - enabled
      - skip
---

# HarmonyOS NEXT 纯血鸿蒙应用迁移兼容全链路验收

面向 HarmonyOS NEXT 纯血鸿蒙真机，围绕冷启首屏、系统权限授权、侧滑返回手势、深色模式切换、系统大字号与折叠/分屏基础布局开展五维迁移兼容性全链路验收，并联动 `hilog` 日志排查 ArkTS 运行时异常。

- Slug: `harmonyos-next-compat-audit`
- Category: `harmonyos-compat`
- Habitat: `dual`
- Execution Mode: `ai_goal`
- Supported Platforms: HarmonyOS NEXT

## Parameters

| Name | Type | Required | Secret | Default | Description |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `bundleName` | `string` | yes | no | - | 目标 HarmonyOS NEXT 应用的 `bundleName`（如 `com.example.app`）。 |
| `entryFlow` | `string` | no | no | 首页核心路径（冷启首屏、底部主导航、二级详情页与个人中心设置页） | 需要重点验证侧滑返回、深色模式与布局弹性的核心页面路径说明。 |
| `verifyFoldOrSplit` | `select` | no | no | `auto` | 折叠/分屏基础验收策略（`auto` / `enabled` / `skip`）。 |

## Invocation (AeroTest CLI & MCP)

```bash
aerotest skill run harmonyos-next-compat-audit --serial <DEVICE_SERIAL> \
  --param bundleName="com.example.app" \
  --param entryFlow="冷启首屏、底部主导航、二级详情页与个人中心设置页" \
  --param verifyFoldOrSplit="auto" \
  --json
```

MCP `tools/call` (`run_skill`):

```json
{
  "id": "harmonyos-next-compat-audit",
  "serials": ["<DEVICE_SERIAL>"],
  "params": {
    "bundleName": "com.example.app",
    "entryFlow": "冷启首屏、底部主导航、二级详情页与个人中心设置页",
    "verifyFoldOrSplit": "auto"
  }
}
```

## AI Harness Exploratory Goal (`ai_goal`)

```prompt aerotest-goal
你正在执行【HarmonyOS NEXT 纯血鸿蒙应用迁移兼容全链路验收】：
- 目标鸿蒙应用 Bundle Name：{{bundleName}}
- 核心验收业务路径：{{entryFlow}}
- 折叠/分屏验收策略：{{verifyFoldOrSplit}}

请严格坚持「真实 ArkUI 控件树（#E1 / @e1 + expectedSnapshotId）优先、视觉截图辅助」原则，依次完成以下 5 项全链路验收：
1. 【冷启首屏验收】
   - 调用 list_devices 确认设备为 HarmonyOS NEXT 真机并记录系统版本与屏幕分辨率；
   - 调用 launch_app 启动 {{bundleName}}，采集 dump_ui_hierarchy 校验首屏 ArkUI 控件树完整渲染、无长时间白屏或卡死，并清理隐私协议与开屏引导弹窗。
2. 【系统权限授权验收】
   - 遍历 {{entryFlow}} 中触发系统定位、通知、相机/相册或剪贴板授权的场景；
   - 通过 dump_ui_hierarchy 识别鸿蒙系统授权弹窗按钮（如「仅使用期间允许」「允许」「禁止」），携带 expectedSnapshotId 点击授权并验证授权后业务功能可正常继续，拒绝态应有友好引导而无闪退。
3. 【侧滑返回手势验收】
   - 进入至少 2 个二级详情页或设置子页，调用 swipe 执行左/右边缘侧滑返回手势（或配合 press_key BACK 对比验证）；
   - 重抓 dump_ui_hierarchy 确认页面精准回退至上一级页面，未出现侧滑无响应、手势与横向轮播冲突卡死，或在二级页误直接退出到桌面的缺陷。
4. 【深色模式切换验收】
   - 在核心页面（首页、列表详情页、弹窗与底部导航）检查深色模式适配表现，必要时调用 capture_screenshot 辅助核验；
   - 重点排查未适配深色主题导致的刺眼漏白卡片、深底黑字不可读、分割线与返回图标隐身等视觉缺陷。
5. 【大字号与折叠/分屏基础验收】
   - 解析控件树节点 bounds 与文本内容，排查大字号下的文本截断、价格/状态标签重叠、主操作按钮被挤出可视区等问题；
   - 当 verifyFoldOrSplit 为 enabled 或 auto 检测到折叠屏/宽屏设备时，检查展开/折叠或分屏切换后的页面自适应布局与状态保持（如需物理折叠展开设备，调用 request_human_takeover 协同完成）。

取证与收尾要求：
- 验收完成后调用 read_device_logs(lines=150, errorsOnly=true) 检索 hilog 中的 ArkTS Error、JS Crash、AppFreeze 或权限拒绝异常；若发现阻塞性缺陷，调用 capture_bug_triage_pack 归档完整证据包。
- 输出五维验收矩阵（通过 / 警告 / 失败）、具体缺陷页面与控件 #E* 证据，以及迁移修复优先级建议。
```
