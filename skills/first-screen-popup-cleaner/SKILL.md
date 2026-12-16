---
name: first-screen-popup-cleaner
title: 首屏开屏广告与系统权限弹窗清理
description: 基于真实控件树语义匹配，按序清理移动应用冷启动后的开屏倒计时跳过广告、隐私合规协议勾选同意框、青少年/版本升级提示以及 Android/iOS/HarmonyOS 系统权限授权弹窗。
category: popup-hygiene
habitat: dual
executionMode: steps_yaml
version: 1.0.0
tags:
  - popup-cleaner
  - cold-start
  - permissions
  - onboarding
  - deterministic
parameters:
  - name: packageName
    label: 可选冷启动应用包名
    type: string
    description: 若填写则在清理前拉起目标应用；留空则直接清理当前屏幕顶层弹窗。
    required: false
  - name: settleWaitMs
    label: 首屏渲染等待毫秒数
    type: number
    description: 执行弹窗扫描前的等待时长（毫秒）。
    required: false
    default: "800"
---

# 首屏开屏广告与系统权限弹窗清理

基于真实控件树语义匹配，按序清理移动应用冷启动后的开屏倒计时跳过广告、隐私合规协议勾选同意框、青少年/版本升级提示以及 Android/iOS/HarmonyOS 系统权限授权弹窗。

- Slug: `first-screen-popup-cleaner`
- Category: `popup-hygiene`
- Habitat: `dual`
- Execution Mode: `steps_yaml`

## Parameters

| Name | Type | Required | Secret | Default | Description |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `packageName` | `string` | no | no | - | 若填写则在清理前拉起目标应用；留空则直接清理当前屏幕顶层弹窗。 |
| `settleWaitMs` | `number` | no | no | 800 | 执行弹窗扫描前的等待时长（毫秒）。 |

## Invocation (AeroTest CLI & MCP)

```bash
aerotest skill run first-screen-popup-cleaner --serial <DEVICE_SERIAL> \
  --param packageName="<PACKAGENAME>" \
  --param settleWaitMs="800" \
  --json
```

MCP `tools/call` (`run_skill`):

```json
{
  "id": "first-screen-popup-cleaner",
  "serials": ["<DEVICE_SERIAL>"],
  "params": {
    "packageName": "<PACKAGENAME>",
    "settleWaitMs": "800"
  }
}
```

## Deterministic Steps Template (`steps_yaml`)

```yaml aerotest-steps
steps:
  - id: optional_launch_app
    order: 1
    name: 按需启动目标应用 {{packageName}}
    type: launchApp
    packageName: "{{packageName}}"
    onError: continue
  - id: wait_splash
    order: 2
    name: 等待首屏与开屏弹窗稳定 ({{settleWaitMs}}ms)
    type: waitMs
    durationMs: "{{settleWaitMs}}"
  - id: dismiss_privacy_agree_cn
    order: 3
    name: 清理隐私政策同意按钮
    type: ifExistsTap
    strategy: text
    selector: 同意并继续
    timeoutMs: 1200
    onError: continue
  - id: dismiss_agree_short_cn
    order: 4
    name: 清理通用同意按钮
    type: ifExistsTap
    strategy: text
    selector: 同意
    timeoutMs: 1000
    onError: continue
  - id: dismiss_splash_skip_cn
    order: 5
    name: 跳过中文开屏广告
    type: ifExistsTap
    strategy: text
    selector: 跳过
    timeoutMs: 1200
    onError: continue
  - id: dismiss_splash_skip_en
    order: 6
    name: 跳过英文开屏广告
    type: ifExistsTap
    strategy: text
    selector: Skip
    timeoutMs: 1000
    onError: continue
  - id: allow_perm_while_using_cn
    order: 7
    name: 授权仅在使用期间允许权限
    type: ifExistsTap
    strategy: text
    selector: 仅在使用中允许
    timeoutMs: 1200
    onError: continue
  - id: allow_perm_while_using_ios_cn
    order: 8
    name: 授权使用App时允许权限
    type: ifExistsTap
    strategy: text
    selector: 使用App时允许
    timeoutMs: 1000
    onError: continue
  - id: allow_perm_while_using_en
    order: 9
    name: 授权英文仅在使用期间允许权限
    type: ifExistsTap
    strategy: text
    selector: While using the app
    timeoutMs: 1000
    onError: continue
  - id: allow_perm_generic_cn
    order: 10
    name: 授权系统允许按钮
    type: ifExistsTap
    strategy: text
    selector: 允许
    timeoutMs: 1000
    onError: continue
  - id: allow_perm_generic_en
    order: 11
    name: 授权英文系统允许按钮
    type: ifExistsTap
    strategy: text
    selector: Allow
    timeoutMs: 1000
    onError: continue
  - id: dismiss_guide_got_it
    order: 12
    name: 关闭新手引导我知道了弹窗
    type: ifExistsTap
    strategy: text
    selector: 我知道了
    timeoutMs: 1000
    onError: continue
  - id: dismiss_promo_close_desc
    order: 13
    name: 关闭营销活动弹窗关闭图标
    type: ifExistsTap
    strategy: accessibilityId
    selector: 关闭
    timeoutMs: 1000
    onError: continue
```

## AI Harness Exploratory Goal (`ai_goal`)

```prompt aerotest-goal
你正在执行【首屏开屏广告与系统权限弹窗清理】：
- 目标冷启动应用包名（若非空则先调用 launch_app 拉起）：{{packageName}}
- 首屏渲染稳定等待时长：{{settleWaitMs}}ms

若 packageName 非空则先拉起应用并等待 {{settleWaitMs}}ms；随后采集当前设备真实控件树（dump_ui_hierarchy），识别顶层遮挡主界面的开屏跳过按钮、隐私协议同意弹窗、系统定位/通知权限框或活动营销关闭按钮，始终携带 expectedSnapshotId 逐一安全清理，直至主业务导航控件可见且无遮挡。
```
