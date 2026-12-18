---
name: foldable-and-font-scale-compat
title: 折叠屏展开/折叠态与大字号无障碍缩放兼容巡检
description: 面向折叠屏展开/折叠双形态与系统大字号/无障碍缩放模式，基于真实控件树 bounds 几何分析与截图复核，系统检测页面文本截断、元素重叠遮挡、弹窗变形及主操作按钮不可点击等布局兼容缺陷。
category: layout-a11y-compat
habitat: dual
executionMode: ai_goal
version: 1.0.0
tags:
  - foldable
  - font-scale
  - accessibility
  - layout-overflow
  - bounds-audit
  - cross-platform
guardrails:
  requireSnapshotIdGuard: true
  maxSteps: 26
  pauseOnHumanVerify:
    - physical_fold_toggle
    - captcha
    - sms_otp
    - biometric
parameters:
  - name: packageName
    label: 目标应用包名 / Bundle ID
    type: string
    description: Android packageName、iOS bundleId 或 HarmonyOS bundleName。
    required: true
  - name: targetPages
    label: 重点巡检页面清单
    type: string
    description: 需要检查折叠态自适应与大字号缩放弹性的核心业务页面。
    required: false
    default: 首页金刚区、多列列表卡片页、商品或内容详情页与底部表单确认页
  - name: fontScale
    label: 目标大字号缩放倍率
    type: select
    description: 期望验证的系统字体缩放倍率基准。
    required: false
    default: "1.3"
    options:
      - "1.3"
      - "1.5"
      - "2.0"
  - name: checkFoldState
    label: 折叠屏形态巡检模式
    type: select
    description: auto 自动根据设备屏幕形态决定；fold_and_unfold 强制覆盖折叠态与展开态；font_only 仅巡检大字号与无障碍缩放。
    required: false
    default: auto
    options:
      - auto
      - fold_and_unfold
      - font_only
---

# 折叠屏展开/折叠态与大字号无障碍缩放兼容巡检

面向折叠屏展开/折叠双形态与系统大字号/无障碍缩放模式，基于真实控件树 `bounds` 几何分析与截图复核，系统检测页面文本截断、元素重叠遮挡、弹窗变形及主操作按钮不可点击等布局兼容缺陷。

- Slug: `foldable-and-font-scale-compat`
- Category: `layout-a11y-compat`
- Habitat: `dual`
- Execution Mode: `ai_goal`
- Supported Platforms: Android / iOS / HarmonyOS NEXT

## Parameters

| Name | Type | Required | Secret | Default | Description |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `packageName` | `string` | yes | no | - | Android `packageName`、iOS `bundleId` 或 HarmonyOS `bundleName`。 |
| `targetPages` | `string` | no | no | 首页金刚区、多列列表卡片页、商品或内容详情页与底部表单确认页 | 需要检查折叠态自适应与大字号缩放弹性的核心业务页面。 |
| `fontScale` | `select` | no | no | `1.3` | 期望验证的系统字体缩放倍率基准（`1.3` / `1.5` / `2.0`）。 |
| `checkFoldState` | `select` | no | no | `auto` | 折叠屏形态巡检模式（`auto` / `fold_and_unfold` / `font_only`）。 |

## Invocation (AeroTest CLI & MCP)

```bash
aerotest skill run foldable-and-font-scale-compat --serial <DEVICE_SERIAL> \
  --param packageName="<PACKAGENAME>" \
  --param targetPages="首页金刚区、多列列表卡片页、商品或内容详情页与底部表单确认页" \
  --param fontScale="1.3" \
  --param checkFoldState="auto" \
  --json
```

MCP `tools/call` (`run_skill`):

```json
{
  "id": "foldable-and-font-scale-compat",
  "serials": ["<DEVICE_SERIAL>"],
  "params": {
    "packageName": "<PACKAGENAME>",
    "targetPages": "首页金刚区、多列列表卡片页、商品或内容详情页与底部表单确认页",
    "fontScale": "1.3",
    "checkFoldState": "auto"
  }
}
```

## AI Harness Exploratory Goal (`ai_goal`)

```prompt aerotest-goal
你正在执行【折叠屏展开/折叠态与大字号无障碍缩放兼容巡检】：
- 目标应用包名 / Bundle ID：{{packageName}}
- 重点巡检页面清单：{{targetPages}}
- 目标大字号缩放倍率：{{fontScale}}x
- 折叠态巡检模式：{{checkFoldState}}

请严格基于真实控件树（dump_ui_hierarchy 的 #E* 节点属性与 bounds 几何坐标）并结合 capture_screenshot 视觉复核，按以下步骤执行巡检：
1. 【设备基线采集】
   - 调用 list_devices 获取设备分辨率、系统平台与当前屏幕状态，调用 launch_app 启动 {{packageName}} 并清理首屏干扰弹窗。
2. 【大字号 / 无障碍缩放（{{fontScale}}x）几何与截断巡检】
   - 依次遍历 {{targetPages}}，在每个页面执行 dump_ui_hierarchy（长页面配合 swipe 分屏采集）与 capture_screenshot，重点核查：
     - 文本截断：标题栏、价格/金额标签、状态徽章、Tab 标签是否因固定宽高导致关键信息被省略号截断或换行溢出；
     - 控件重叠：比对同层级或相邻文本/按钮节点的 bounds 是否存在非预期的矩形相交遮挡；
     - 可点击性退化：检查主操作按钮（确认、提交、返回、关闭）是否被挤出屏幕可视区域、触控区域过窄（宽或高异常压缩）或被底部悬浮栏覆盖，并使用携带 expectedSnapshotId 的 tap 验证核心入口仍可正常响应。
3. 【折叠屏展开 / 折叠双形态兼容巡检（当 checkFoldState 非 font_only 时）】
   - 记录当前态（折叠态或展开态）的核心页面布局、弹窗宽度与分栏结构；
   - 如需物理切换折叠/展开形态，调用 request_human_takeover 提示现场人员切换屏幕形态后继续；
   - 形态切换后立即采集 dump_ui_hierarchy 与 capture_screenshot，核查是否存在：
     - 页面异常重启导致当前表单或滚动位置丢失；
     - 图片/视频卡片比例严重拉伸变形或弹窗被裁切；
     - 展开大屏下列表过度拉长、左右留白失衡或双栏交互失效。
4. 【异常取证与报告输出】
   - 巡检结束调用 read_device_logs(lines=100, errorsOnly=true) 排查配置变更（ConfigurationChanged / 屏幕尺寸切换）触发的崩溃或渲染异常；若存在阻断级缺陷，调用 capture_bug_triage_pack 归档证据。
   - 按「页面 / 形态与字号 / 缺陷类型（截断、重叠、不可点击、变形） / 控件 #E* 与 bounds / 严重等级」输出可落单的兼容巡检报告。
```
