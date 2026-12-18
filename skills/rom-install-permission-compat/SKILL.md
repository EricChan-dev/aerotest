---
name: rom-install-permission-compat
title: 国产 ROM 安装二次确认与多层权限弹窗兼容处理
description: 面向小米 HyperOS/MIUI、华为 EMUI、荣耀 MagicOS、OPPO ColorOS、vivo OriginOS 等国产 Android 定制 ROM，基于真实控件树与 snapshotId 防误触守卫，自动识别并处理 APK 安装二次确认、USB 安装安全拦截与多层运行时权限弹窗，遇账号密码验证时自动触发人工接管。
category: rom-compat
habitat: dual
executionMode: steps_yaml
version: 1.0.0
tags:
  - rom-compat
  - android
  - apk-install
  - permissions
  - hyperos
  - emui
  - magicos
  - coloros
  - originos
guardrails:
  requireSnapshotIdGuard: true
  maxSteps: 18
  pauseOnHumanVerify:
    - vendor_account_password
    - sms_otp
    - biometric
parameters:
  - name: apkPath
    label: 可选待安装 APK 路径
    type: string
    description: 若填写则先调用 install_app 安装目标 APK 并伴随清理安装拦截弹窗；留空则直接处理当前屏幕的 ROM 拦截与权限弹窗。
    required: false
  - name: packageName
    label: 可选目标应用包名
    type: string
    description: 安装完成或直接检测权限弹窗时拉起的目标 Android 应用包名。
    required: false
  - name: romVendor
    label: 目标 ROM 厂商提示
    type: select
    description: 指定优先适配的国产 ROM 规则集；默认 auto 由工具结合设备信息与控件树自动识别。
    required: false
    default: auto
    options:
      - auto
      - xiaomi_hyperos
      - huawei_emui
      - honor_magicos
      - oppo_coloros
      - vivo_originos
  - name: settleWaitMs
    label: 弹窗稳定等待毫秒数
    type: number
    description: 每次触发安装或启动后等待系统弹窗渲染稳定的时长（毫秒）。
    required: false
    default: "1200"
---

# 国产 ROM 安装二次确认与多层权限弹窗兼容处理

面向小米 HyperOS/MIUI、华为 EMUI、荣耀 MagicOS、OPPO ColorOS、vivo OriginOS 等国产 Android 定制 ROM，基于真实控件树与 `snapshotId` 防误触守卫，自动识别并处理 APK 安装二次确认、USB 安装安全拦截与多层运行时权限弹窗，遇账号密码验证时自动触发人工接管。

- Slug: `rom-install-permission-compat`
- Category: `rom-compat`
- Habitat: `dual`
- Execution Mode: `steps_yaml`
- Supported Platforms: Android (HyperOS / MIUI / EMUI / MagicOS / ColorOS / OriginOS)

## Parameters

| Name | Type | Required | Secret | Default | Description |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `apkPath` | `string` | no | no | - | 若填写则先调用 `install_app` 安装目标 APK 并伴随清理安装拦截弹窗；留空则直接处理当前屏幕的 ROM 拦截与权限弹窗。 |
| `packageName` | `string` | no | no | - | 安装完成或直接检测权限弹窗时拉起的目标 Android 应用包名。 |
| `romVendor` | `select` | no | no | `auto` | 指定优先适配的国产 ROM 规则集（`auto` / `xiaomi_hyperos` / `huawei_emui` / `honor_magicos` / `oppo_coloros` / `vivo_originos`）。 |
| `settleWaitMs` | `number` | no | no | `1200` | 每次触发安装或启动后等待系统弹窗渲染稳定的时长（毫秒）。 |

## Invocation (AeroTest CLI & MCP)

```bash
aerotest skill run rom-install-permission-compat --serial <DEVICE_SERIAL> \
  --param apkPath="./build/app-release.apk" \
  --param packageName="<PACKAGENAME>" \
  --param romVendor="auto" \
  --param settleWaitMs="1200" \
  --json
```

MCP `tools/call` (`run_skill`):

```json
{
  "id": "rom-install-permission-compat",
  "serials": ["<DEVICE_SERIAL>"],
  "params": {
    "apkPath": "./build/app-release.apk",
    "packageName": "<PACKAGENAME>",
    "romVendor": "auto",
    "settleWaitMs": "1200"
  }
}
```

## Deterministic Steps Template (`steps_yaml`)

```yaml aerotest-steps
steps:
  - id: wait_rom_dialog_settle
    order: 1
    name: 等待 ROM 安装或权限弹窗渲染稳定 ({{settleWaitMs}}ms)
    type: waitMs
    durationMs: "{{settleWaitMs}}"
  - id: confirm_usb_install_continue
    order: 2
    name: 确认 USB 安装继续安装按钮
    type: ifExistsTap
    strategy: text
    selector: 继续安装
    timeoutMs: 1500
    onError: continue
  - id: confirm_install_anyway
    order: 3
    name: 确认风险提示仍要安装按钮
    type: ifExistsTap
    strategy: text
    selector: 仍要安装
    timeoutMs: 1200
    onError: continue
  - id: confirm_allow_install
    order: 4
    name: 确认允许本次安装按钮
    type: ifExistsTap
    strategy: text
    selector: 允许安装
    timeoutMs: 1200
    onError: continue
  - id: confirm_rom_continue
    order: 5
    name: 确认系统二次提示继续按钮
    type: ifExistsTap
    strategy: text
    selector: 继续
    timeoutMs: 1200
    onError: continue
  - id: confirm_install_done
    order: 6
    name: 点击安装完成页完成按钮
    type: ifExistsTap
    strategy: text
    selector: 完成
    timeoutMs: 1200
    onError: continue
  - id: optional_launch_target_app
    order: 7
    name: 按需启动目标应用 {{packageName}}
    type: launchApp
    packageName: "{{packageName}}"
    onError: continue
  - id: wait_after_launch
    order: 8
    name: 等待首屏与系统权限弹窗出现 ({{settleWaitMs}}ms)
    type: waitMs
    durationMs: "{{settleWaitMs}}"
  - id: allow_perm_while_using
    order: 9
    name: 授权仅在使用中允许
    type: ifExistsTap
    strategy: text
    selector: 仅在使用中允许
    timeoutMs: 1200
    onError: continue
  - id: allow_perm_always
    order: 10
    name: 授权始终允许
    type: ifExistsTap
    strategy: text
    selector: 始终允许
    timeoutMs: 1000
    onError: continue
  - id: allow_perm_once_or_generic
    order: 11
    name: 授权通用允许按钮
    type: ifExistsTap
    strategy: text
    selector: 允许
    timeoutMs: 1000
    onError: continue
  - id: dismiss_rom_notice_got_it
    order: 12
    name: 关闭厂商安全提示我知道了
    type: ifExistsTap
    strategy: text
    selector: 我知道了
    timeoutMs: 1000
    onError: continue
```

## AI Harness Exploratory Goal (`ai_goal`)

```prompt aerotest-goal
你正在执行【国产 ROM 安装二次确认与多层权限弹窗兼容处理】：
- 待安装 APK 路径（若非空先安装）：{{apkPath}}
- 目标应用包名（若非空则拉起验证）：{{packageName}}
- 目标 ROM 厂商提示：{{romVendor}}
- 弹窗稳定等待时长：{{settleWaitMs}}ms

请严格遵循「真实控件树（#E1 / @e1 + expectedSnapshotId）优先」原则，按以下流程处理国产 ROM 兼容拦截：
1. 调用 list_devices 确认目标设备型号、Android 版本与厂商信息；若 apkPath 非空，调用 install_app 安装并伴随轮询 dump_ui_hierarchy 观察系统拦截弹窗。
2. 针对五大国产 ROM 典型拦截场景分别处理，每次 tap 必须携带最新 expectedSnapshotId（遇到 409 SNAPSHOT_STALE 立即重读最新控件树后再决策）：
   - 小米 HyperOS / MIUI：识别「USB 安装提示」与「继续安装」按钮；若存在倒计时禁用态（enabled=false），等待倒计时结束后重抓 dump_ui_hierarchy 再点击；若弹出小米账号密码校验，立即调用 request_human_takeover。
   - 华为 EMUI / 荣耀 MagicOS：识别「纯净模式/增强防护」风险提示与「了解风险」勾选框，先勾选再点击「仍然安装 / 继续安装」；处理多层敏感权限（悬浮窗、通知、存储、定位）逐级授权。
   - OPPO ColorOS / vivo OriginOS：识别安全检测二次确认弹窗（「继续安装 / 允许」）；若触发厂商账号密码输入弹窗，严禁猜测密码，立即调用 request_human_takeover 等待人工完成验证。
3. 若 packageName 非空，调用 launch_app 拉起应用，等待 {{settleWaitMs}}ms 后连续巡检 dump_ui_hierarchy，清理连续弹出的多层系统运行时权限弹窗与自启动/后台保活引导，直至目标应用主页面控件清晰可见。
4. 若安装或授权失败，调用 read_device_logs(lines=100, errorsOnly=true) 与 capture_screenshot 留存现场，输出包含设备 ROM 信息、已处理弹窗清单、阻断原因及下一步修复建议的兼容报告。
```
