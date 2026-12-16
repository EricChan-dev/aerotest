---
name: universal-login-env-switch
title: 通用测试环境切换与账号登录模板
description: 参数化封装测试环境切换（dev/sit/staging/uat）与测试账号密码登录前置流程，敏感密码参数默认启用 secret:true 全链路日志与审计自动脱敏，供研发测试团队一键 Fork 定制公司专属登录积木。
category: auth-env
habitat: dual
executionMode: steps_yaml
version: 1.0.0
tags:
  - login
  - env-switch
  - auth
  - secret-redaction
  - fork-template
parameters:
  - name: packageName
    label: 目标应用包名 / Bundle ID
    type: string
    description: 待启动并执行环境切换与登录的应用包名。
    required: true
    default: com.example.app
  - name: envName
    label: 目标测试环境名称
    type: select
    description: 在客户端开发者环境切换面板中选中的目标环境标签。
    required: true
    default: staging
    options:
      - dev
      - sit
      - staging
      - uat
      - pre-prod
  - name: username
    label: 测试登录账号
    type: string
    description: 测试手机号、邮箱或工号用户名。
    required: true
  - name: password
    label: 测试登录密码
    type: string
    description: '敏感登录口令（标记 secret: true，在 CLI/MCP 审计与运行摘要中自动掩码为 ***REDACTED***）。'
    required: true
    secret: true
---

# 通用测试环境切换与账号登录模板

参数化封装测试环境切换（dev/sit/staging/uat）与测试账号密码登录前置流程，敏感密码参数默认启用 secret:true 全链路日志与审计自动脱敏，供研发测试团队一键 Fork 定制公司专属登录积木。

- Slug: `universal-login-env-switch`
- Category: `auth-env`
- Habitat: `dual`
- Execution Mode: `steps_yaml`

## Parameters

| Name | Type | Required | Secret | Default | Description |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `packageName` | `string` | yes | no | com.example.app | 待启动并执行环境切换与登录的应用包名。 |
| `envName` | `select` | yes | no | staging | 在客户端开发者环境切换面板中选中的目标环境标签。 |
| `username` | `string` | yes | no | - | 测试手机号、邮箱或工号用户名。 |
| `password` | `string` | yes | yes (redacted) | - | 敏感登录口令（标记 secret: true，在 CLI/MCP 审计与运行摘要中自动掩码为 ***REDACTED***）。 |

## Invocation (AeroTest CLI & MCP)

```bash
aerotest skill run universal-login-env-switch --serial <DEVICE_SERIAL> \
  --param packageName="com.example.app" \
  --param envName="staging" \
  --param username="<USERNAME>" \
  --param password="<SECRET_PASSWORD>" \
  --json
```

MCP `tools/call` (`run_skill`):

```json
{
  "id": "universal-login-env-switch",
  "serials": ["<DEVICE_SERIAL>"],
  "params": {
    "packageName": "com.example.app",
    "envName": "staging",
    "username": "<USERNAME>",
    "password": "<SECRET_PASSWORD>"
  }
}
```

## Deterministic Steps Template (`steps_yaml`)

```yaml aerotest-steps
steps:
  - id: launch_target_app
    order: 1
    name: 启动目标应用 {{packageName}}
    type: launchApp
    packageName: "{{packageName}}"
  - id: wait_app_ready
    order: 2
    name: 等待登录或首页加载
    type: waitMs
    durationMs: 1200
  - id: open_env_switcher
    order: 3
    name: 尝试打开测试环境切换入口
    type: ifExistsTap
    strategy: text
    selector: 切换环境
    timeoutMs: 1500
    onError: continue
  - id: select_target_env
    order: 4
    name: 选择目标环境 {{envName}}
    type: ifExistsTap
    strategy: text
    selector: "{{envName}}"
    timeoutMs: 1500
    onError: continue
  - id: focus_and_input_username
    order: 5
    name: 输入测试账号 {{username}}
    type: inputText
    strategy: text
    selector: 请输入账号
    text: "{{username}}"
  - id: focus_and_input_password
    order: 6
    name: 输入脱敏登录口令 {{password}}
    type: inputText
    strategy: text
    selector: 请输入密码
    text: "{{password}}"
  - id: agree_login_terms
    order: 7
    name: 勾选登录隐私协议（若存在）
    type: ifExistsTap
    strategy: text
    selector: 已阅读并同意
    timeoutMs: 1000
    onError: continue
  - id: tap_login_submit
    order: 8
    name: 点击登录提交按钮
    type: tap
    strategy: text
    selector: 登录
  - id: wait_login_complete
    order: 9
    name: 等待登录态跳转完成
    type: waitMs
    durationMs: 1500
```

## AI Harness Exploratory Goal (`ai_goal`)

```prompt aerotest-goal
启动应用 {{packageName}}，若当前页面存在测试环境切换入口则先切换至 {{envName}} 环境；随后使用真实控件树（#E1 + expectedSnapshotId）在账号输入框填入 {{username}}，在密码输入框调用 input_text 填入登录口令 {{password}}（该参数受 secret:true 全链路脱敏保护，严禁在思考或总结文本中复述口令），勾选必要的用户协议后点击登录按钮；若触发图形验证码或短信二次校验，立即调用 request_human_takeover 请求人工协助完成验证。
```
