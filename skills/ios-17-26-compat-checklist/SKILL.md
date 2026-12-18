---
name: ios-17-26-compat-checklist
title: iOS 17–26 真机专项兼容走查清单
description: 面向 iOS 17 至 iOS 26 物理真机，系统化走查系统权限与 ATT 追踪弹窗、顶部灵动岛/刘海安全区遮挡、底部 Home Indicator 避让、软键盘弹出遮挡输入框以及前后台切换恢复五大高频兼容问题。
category: ios-compat
habitat: dual
executionMode: ai_goal
version: 1.0.0
tags:
  - ios
  - ios-17-26
  - safe-area
  - dynamic-island
  - att-dialog
  - keyboard-overlap
  - lifecycle
guardrails:
  requireSnapshotIdGuard: true
  maxSteps: 28
  pauseOnHumanVerify:
    - captcha
    - sms_otp
    - biometric
    - real_payment
parameters:
  - name: bundleId
    label: iOS 应用 Bundle ID
    type: string
    description: 目标 iOS 应用的 Bundle ID（如 com.example.iosapp）。
    required: true
  - name: inputPageFlow
    label: 含输入框与核心页面路径
    type: string
    description: 需要重点走查安全区、软键盘避让与前后台恢复的业务页面说明。
    required: false
    default: 首页导航、搜索或登录输入页、列表详情页与底部操作栏页面
  - name: attPolicy
    label: ATT 追踪弹窗处理策略
    type: select
    description: 遇到 App Tracking Transparency 弹窗时优先点击「要求 App 不跟踪」还是「允许」。
    required: false
    default: ask_not_to_track
    options:
      - ask_not_to_track
      - allow
---

# iOS 17–26 真机专项兼容走查清单

面向 iOS 17 至 iOS 26 物理真机，系统化走查系统权限与 ATT 追踪弹窗、顶部灵动岛/刘海安全区遮挡、底部 Home Indicator 避让、软键盘弹出遮挡输入框以及前后台切换恢复五大高频兼容问题。

- Slug: `ios-17-26-compat-checklist`
- Category: `ios-compat`
- Habitat: `dual`
- Execution Mode: `ai_goal`
- Supported Platforms: iOS 17 – iOS 26

## Parameters

| Name | Type | Required | Secret | Default | Description |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `bundleId` | `string` | yes | no | - | 目标 iOS 应用的 Bundle ID（如 `com.example.iosapp`）。 |
| `inputPageFlow` | `string` | no | no | 首页导航、搜索或登录输入页、列表详情页与底部操作栏页面 | 需要重点走查安全区、软键盘避让与前后台恢复的业务页面说明。 |
| `attPolicy` | `select` | no | no | `ask_not_to_track` | 遇到 ATT 追踪弹窗时的处理策略（`ask_not_to_track` / `allow`）。 |

## Invocation (AeroTest CLI & MCP)

```bash
aerotest skill run ios-17-26-compat-checklist --serial <DEVICE_SERIAL> \
  --param bundleId="com.example.iosapp" \
  --param inputPageFlow="首页导航、搜索或登录输入页、列表详情页与底部操作栏页面" \
  --param attPolicy="ask_not_to_track" \
  --json
```

MCP `tools/call` (`run_skill`):

```json
{
  "id": "ios-17-26-compat-checklist",
  "serials": ["<DEVICE_SERIAL>"],
  "params": {
    "bundleId": "com.example.iosapp",
    "inputPageFlow": "首页导航、搜索或登录输入页、列表详情页与底部操作栏页面",
    "attPolicy": "ask_not_to_track"
  }
}
```

## AI Harness Exploratory Goal (`ai_goal`)

```prompt aerotest-goal
你正在执行【iOS 17–26 真机专项兼容走查清单】：
- 目标 iOS 应用 Bundle ID：{{bundleId}}
- 重点走查页面路径：{{inputPageFlow}}
- ATT 追踪弹窗策略：{{attPolicy}}

请严格坚持「真实控件树（#E1 / @e1 + expectedSnapshotId）优先、截图核验安全区与遮挡」原则，依次完成以下 5 项 iOS 专项兼容检查：
1. 【系统权限与 ATT 追踪弹窗处理】
   - 调用 list_devices 确认目标设备型号（是否具备灵动岛/刘海）与 iOS 版本，调用 launch_app 启动 {{bundleId}}；
   - 通过 dump_ui_hierarchy 捕获首屏弹出的通知、定位、本地网络及 ATT 追踪授权框，按 {{attPolicy}} 策略（要求 App 不跟踪 / Ask App Not to Track 或 允许 / Allow）携带 expectedSnapshotId 安全处理，确认关闭后主页面无卡死。
2. 【顶部灵动岛 / 刘海安全区遮挡检查】
   - 在首页与二级详情页采集 dump_ui_hierarchy，核对顶部导航栏标题、返回按钮、右上角功能图标的 bounds.y 坐标是否落入状态栏/灵动岛安全区内；
   - 配合 capture_screenshot 视觉复核是否存在标题与时间/灵动岛重叠、点击区域被系统状态栏拦截的问题。
3. 【底部 Home Indicator 安全区避让检查】
   - 核对底部 TabBar、固定吸底操作按钮（如提交、确认、立即购买）与底部弹窗的 bounds 底部坐标，确认已留足 Home Indicator 安全区内边距；
   - 验证在底部操作区点击主按钮时不会误触发系统上滑手势或被横条遮挡文字。
4. 【软键盘弹出遮挡输入框检查】
   - 导航至 {{inputPageFlow}} 中的输入框页面，先抓取 dump_ui_hierarchy 记录输入框与提交按钮位置；
   - 对目标输入框 #E* 调用 tap 与 input_text（输入无害测试文本，遇到短信验证码或 Face ID 时调用 request_human_takeover）；
   - 键盘弹起后立即重抓 dump_ui_hierarchy 与 capture_screenshot，检查输入框焦点区域及主提交按钮是否被软键盘遮挡、页面是否支持 swipe 滚动露出按钮，收起键盘后页面底部空白与布局是否完整恢复。
5. 【前后台切换恢复验证】
   - 在业务停留页调用 press_key 返回主屏幕将应用退入后台，等待 2-3 秒后再次调用 launch_app 切回前台；
   - 重抓 dump_ui_hierarchy 核对页面路由与输入状态是否保留、无白屏/黑屏或列表错位；调用 read_device_logs(lines=120, errorsOnly=true) 排查 iOS syslog 中的 Swift fatalError、NSException 或内存回收异常。

若任一检查项失败，调用 capture_bug_triage_pack 留存证据包，并输出结构化 5 项走查报告（机型与 iOS 版本、每项结果、异常控件 bounds 与修复建议）。
```
