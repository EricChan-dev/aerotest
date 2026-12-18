---
name: secure-screen-payment-fallback
title: FLAG_SECURE 防截屏页面安全控件树验收方案
description: 面向金融、登录密码、银行卡绑定与支付确认等启用 FLAG_SECURE 防截屏黑屏保护的敏感页面，放弃对纯视觉截屏的依赖，转而基于真实控件树 #E* 句柄与节点状态属性完成安全功能验收，并在真实资金或生物核验节点严格触发人工接管。
category: secure-screen-compat
habitat: dual
executionMode: ai_goal
version: 1.0.0
tags:
  - flag-secure
  - fintech
  - payment
  - login-security
  - ui-hierarchy
  - human-takeover
guardrails:
  requireSnapshotIdGuard: true
  maxSteps: 16
  pauseOnHumanVerify:
    - captcha
    - sms_otp
    - biometric
    - real_payment
    - secure_keyboard_pin
parameters:
  - name: packageName
    label: 目标应用包名 / Bundle ID
    type: string
    description: 待验收的金融、支付或含安全登录页的应用包名/Bundle ID。
    required: true
  - name: secureFlow
    label: 防截屏敏感验收链路
    type: string
    description: 需要使用控件树句柄安全走查的页面流程说明。
    required: false
    default: 登录密码页、安全设置与支付确认前态检查
  - name: allowTestAccountInput
    label: 是否允许向测试账号输入演示数据
    type: select
    description: false 仅执行只读状态核验与导航检查；true 允许在非真实资金测试账号中输入脱敏测试凭据。
    required: false
    default: "false"
    options:
      - "false"
      - "true"
---

# FLAG_SECURE 防截屏页面安全控件树验收方案

面向金融、登录密码、银行卡绑定与支付确认等启用 `FLAG_SECURE` 防截屏黑屏保护的敏感页面，放弃对纯视觉截屏的依赖，转而基于真实控件树 `#E*` 句柄与节点状态属性完成安全功能验收，并在真实资金或生物核验节点严格触发人工接管。

- Slug: `secure-screen-payment-fallback`
- Category: `secure-screen-compat`
- Habitat: `dual`
- Execution Mode: `ai_goal`
- Supported Platforms: Android / iOS / HarmonyOS NEXT

## Parameters

| Name | Type | Required | Secret | Default | Description |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `packageName` | `string` | yes | no | - | 待验收的金融、支付或含安全登录页的应用包名/Bundle ID。 |
| `secureFlow` | `string` | no | no | 登录密码页、安全设置与支付确认前态检查 | 需要使用控件树句柄安全走查的页面流程说明。 |
| `allowTestAccountInput` | `select` | no | no | `false` | 是否允许向测试账号输入演示数据（`false` / `true`）。 |

## Invocation (AeroTest CLI & MCP)

```bash
aerotest skill run secure-screen-payment-fallback --serial <DEVICE_SERIAL> \
  --param packageName="<PACKAGENAME>" \
  --param secureFlow="登录密码页、安全设置与支付确认前态检查" \
  --param allowTestAccountInput="false" \
  --json
```

MCP `tools/call` (`run_skill`):

```json
{
  "id": "secure-screen-payment-fallback",
  "serials": ["<DEVICE_SERIAL>"],
  "params": {
    "packageName": "<PACKAGENAME>",
    "secureFlow": "登录密码页、安全设置与支付确认前态检查",
    "allowTestAccountInput": "false"
  }
}
```

## AI Harness Exploratory Goal (`ai_goal`)

```prompt aerotest-goal
你正在执行【FLAG_SECURE 防截屏页面安全控件树验收方案】：
- 目标应用包名 / Bundle ID：{{packageName}}
- 敏感验收链路：{{secureFlow}}
- 是否允许测试账号输入：{{allowTestAccountInput}}

请严格执行以下安全验收规程，严禁在黑屏页面盲点坐标或反复死循环截图：
1. 【识别防截屏保护并切换纯控件树模式】
   - 调用 list_devices 确认设备在线，调用 launch_app 进入 {{packageName}} 并导航至 {{secureFlow}} 目标页；
   - 可调用一次 capture_screenshot 确认当前页是否受 FLAG_SECURE / 系统安全窗保护（若截图为全黑或被系统屏蔽，记录为「防截屏策略已生效」），随后全程以 dump_ui_hierarchy 返回的真实控件树 #E* 句柄作为唯一操作与断言依据。
2. 【基于控件树属性的完整状态验收】
   - 解析 dump_ui_hierarchy 中的关键节点属性，逐项核验：
     - 页面核心标题、订单脱敏金额、收款方或账号脱敏展示是否准确；
     - 协议复选框 checked 状态、安全提示文案与错误提示容器是否符合预期；
     - 主操作按钮（登录 / 下一步 / 确认支付）的 enabled、clickable、visible 及 bounds 位置是否正常；
     - 若 allowTestAccountInput 为 true 且处于测试环境，可通过携带 expectedSnapshotId 的 tap 与 input_text 验证密码框输入前后主按钮 enabled 状态跃迁（严禁在回复或日志中输出任何明文密码或敏感凭据）。
3. 【敏感核验与真实资金支付零越权红线】
   - 一旦控件树检测到以下任一高敏节点，必须立即停止自动点击并调用 request_human_takeover 请求人工接管：
     - 自定义安全数字键盘密码（PIN / 支付密码）输入；
     - 短信 OTP 验证码、图形滑块验证码；
     - 人脸识别（Face ID / 刷脸）或指纹生物核验；
     - 真实资金扣款最终确认按钮。
4. 【人工完成后的结果复核与日志审计】
   - 人工交回控制权后，重新调用 dump_ui_hierarchy 确认页面已安全跳转至预期结果页（如登录成功首页或支付结果页），并调用 read_device_logs(lines=80, errorsOnly=true) 核对无安全组件崩溃或异常堆栈。
   - 输出结构化安全验收报告：防截屏生效状态、控件树关键状态断言结果、人工接管节点记录与脱敏风险结论。
```
