---
name: weak-net-502-fault-walkthrough
title: 弱网与 502/超时容错体验走查
description: 联动 AeroTest 诊断实验室的网络节流器与 HTTP 502/网关超时 Mock 规则，验证客户端在接口故障与弱网重连场景下的 Loading 提示、空态兜底、无白屏崩溃以及网络恢复后的重试自愈能力。
category: chaos-resilience
habitat: dual
executionMode: ai_goal
version: 1.0.0
tags:
  - weak-network
  - 502-mock
  - fault-injection
  - resilience
  - retry
personas:
  - weak_net_jitter
guardrails:
  requireSnapshotIdGuard: true
  maxSteps: 20
  pauseOnHumanVerify:
    - captcha
    - sms_otp
    - real_payment
  restoreEnvOnExit: true
  networkPreset: lossy_wifi
parameters:
  - name: urlPattern
    label: 故障注入接口 URL 匹配规则
    type: string
    description: 需要注入 502/高延迟故障的核心业务 API 路径或通配符（例如 */api/v1/feed*）。
    required: true
    default: '*/api/*'
  - name: faultStatus
    label: 注入 HTTP 错误状态码
    type: select
    description: Mock 规则返回的异常 HTTP 状态码。
    required: false
    default: "502"
    options:
      - "502"
      - "503"
      - "504"
      - "500"
      - "429"
  - name: throttlePreset
    label: 弱网节流预设
    type: select
    description: 并发施加的弱网延迟与丢包模型。
    required: false
    default: lossy_wifi
    options:
      - sea_4g_jitter
      - overseas_3g
      - lossy_wifi
      - offline
---

# 弱网与 502/超时容错体验走查

联动 AeroTest 诊断实验室的网络节流器与 HTTP 502/网关超时 Mock 规则，验证客户端在接口故障与弱网重连场景下的 Loading 提示、空态兜底、无白屏崩溃以及网络恢复后的重试自愈能力。

- Slug: `weak-net-502-fault-walkthrough`
- Category: `chaos-resilience`
- Habitat: `dual`
- Execution Mode: `ai_goal`
- Personas: `weak_net_jitter`

## Parameters

| Name | Type | Required | Secret | Default | Description |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `urlPattern` | `string` | yes | no | */api/* | 需要注入 502/高延迟故障的核心业务 API 路径或通配符（例如 */api/v1/feed*）。 |
| `faultStatus` | `select` | no | no | 502 | Mock 规则返回的异常 HTTP 状态码。 |
| `throttlePreset` | `select` | no | no | lossy_wifi | 并发施加的弱网延迟与丢包模型。 |

## Invocation (AeroTest CLI & MCP)

```bash
aerotest skill run weak-net-502-fault-walkthrough --serial <DEVICE_SERIAL> \
  --param urlPattern="*/api/*" \
  --param faultStatus="502" \
  --param throttlePreset="lossy_wifi" \
  --json
```

MCP `tools/call` (`run_skill`):

```json
{
  "id": "weak-net-502-fault-walkthrough",
  "serials": ["<DEVICE_SERIAL>"],
  "params": {
    "urlPattern": "*/api/*",
    "faultStatus": "502",
    "throttlePreset": "lossy_wifi"
  }
}
```

## AI Harness Exploratory Goal (`ai_goal`)

```prompt aerotest-goal
你正在执行【弱网与 {{faultStatus}}/超时容错体验走查】：
- 目标故障注入接口匹配：{{urlPattern}}
- 模拟异常 HTTP 状态码：{{faultStatus}}
- 弱网节流预设：{{throttlePreset}}

请按以下四个阶段严格执行容错验收：
1. 开启网络抓包与弱网节流（set_network_throttle preset={{throttlePreset}}），并针对 {{urlPattern}} 配置状态码为 {{faultStatus}}（附带 1500ms 响应延迟）的 Mock 规则（upsert_network_mock）。
2. 在真机触发依赖 {{urlPattern}} 的页面刷新或业务操作（始终使用 #E1 + expectedSnapshotId），通过控件树核对客户端是否展示友好错误态、缓存兜底数据或「重试」按钮，同时通过 read_device_logs(errorsOnly=true) 确认未发生未捕获异常（Uncaught Exception / JSON 解析空指针崩溃 / 白屏无控件）。
3. 禁用该异常 Mock 规则并将网络节流恢复为 direct，点击客户端页面上的「点击重试」或执行下拉刷新，校验页面能否无需杀进程重启即原地恢复正常业务数据渲染。
4. 输出完整的容错体验评估报告（Loading 反馈及时性、{{faultStatus}} 错误文案友好度、崩溃/错误日志数、网络恢复后重试自愈是否通过），并确保退出前所有 Mock 与节流配置均已清理复原。
```
