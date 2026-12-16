---
name: crash-network-root-cause-triage
title: 崩溃堆栈与异常网络报文联合定责
description: 一键采集真机最近崩溃/ANR 系统日志（Logcat / iOS syslog / HarmonyOS hilog）、HTTP 4xx/5xx 与慢接口抓包时间轴及当前控件树快照，交叉对齐毫秒级时间戳输出清晰的前后端定责结论与修复建议。
category: forensics-triage
habitat: dual
executionMode: ai_goal
version: 1.0.0
tags:
  - crash-triage
  - logcat
  - network-forensics
  - root-cause
  - anr
guardrails:
  requireSnapshotIdGuard: true
  maxSteps: 10
parameters:
  - name: symptom
    label: 观测到的异常现象描述
    type: string
    description: 测试人员或自动化任务观测到的闪退、卡死、白屏或报错现象说明。
    required: false
    default: 页面操作后出现异常报错、卡顿或闪退
  - name: logLines
    label: 回溯错误日志行数
    type: number
    description: 从真机缓冲区提取的最近异常日志最大行数。
    required: false
    default: "120"
---

# 崩溃堆栈与异常网络报文联合定责

一键采集真机最近崩溃/ANR 系统日志（Logcat / iOS syslog / HarmonyOS hilog）、HTTP 4xx/5xx 与慢接口抓包时间轴及当前控件树快照，交叉对齐毫秒级时间戳输出清晰的前后端定责结论与修复建议。

- Slug: `crash-network-root-cause-triage`
- Category: `forensics-triage`
- Habitat: `dual`
- Execution Mode: `ai_goal`

## Parameters

| Name | Type | Required | Secret | Default | Description |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `symptom` | `string` | no | no | 页面操作后出现异常报错、卡顿或闪退 | 测试人员或自动化任务观测到的闪退、卡死、白屏或报错现象说明。 |
| `logLines` | `number` | no | no | 120 | 从真机缓冲区提取的最近异常日志最大行数。 |

## Invocation (AeroTest CLI & MCP)

```bash
aerotest skill run crash-network-root-cause-triage --serial <DEVICE_SERIAL> \
  --param symptom="页面操作后出现异常报错、卡顿或闪退" \
  --param logLines="120" \
  --json
```

MCP `tools/call` (`run_skill`):

```json
{
  "id": "crash-network-root-cause-triage",
  "serials": ["<DEVICE_SERIAL>"],
  "params": {
    "symptom": "页面操作后出现异常报错、卡顿或闪退",
    "logLines": "120"
  }
}
```

## AI Harness Exploratory Goal (`ai_goal`)

```prompt aerotest-goal
你正在执行【崩溃堆栈与异常网络报文联合定责】：
- 待定责异常现象：{{symptom}}
- 日志回溯窗口行数：{{logLines}}

请按以下标准取证流程完成交叉定责（只读取证，不执行破坏性操作）：
1. 调用 capture_bug_triage_pack 或依次调用 dump_ui_hierarchy、read_device_logs(lines={{logLines}}, errorsOnly=true)、list_network_requests 与 get_device_performance，获取当前真机的完整现场证据链。
2. 将设备崩溃/异常堆栈（Fatal Exception、ANR、NullPointerException、Swift fatalError、JS TypeError、ArkTS Error）的发生时间与最近 HTTP 4xx/5xx 错误响应、超时失败或畸形响应字段进行时间轴交叉比对：
   - 若上游接口先返回 5xx / 网关超时 / 非契约空字段，且客户端未做防御性判空导致崩溃，判定为【后端主责 + 客户端缺少容错兜底次责】；
   - 若接口返回 200 且报文符合契约，客户端因主线程阻塞、UI 越界或状态机错误崩溃，判定为【客户端主责】；
   - 若接口返回 4xx 参数校验错误，核对请求载荷判断是【客户端传参缺陷】还是【服务端鉴权/环境配置异常】。
3. 输出结构化定责摘要：
   - 定责归属结论（客户端 / 服务端 / 测试环境与网络基础设施）；
   - 关键崩溃堆栈首帧与触发链路；
   - 关联异常 HTTP 请求（Method、脱敏 URL、状态码、耗时）；
   - 可直接粘贴至缺陷工单的复现与修复建议。
```
