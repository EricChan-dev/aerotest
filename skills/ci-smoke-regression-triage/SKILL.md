---
name: ci-smoke-regression-triage
title: 1 控 N 回归失败三合一自动定界
description: 面向 CI 1 控 N 多真机冒烟与回归测试失败场景，自动拉取各失败设备的当前 UI 控件树、系统错误日志与网络抓包摘要进行三合一交叉比对，快速区分 App 代码缺陷、后端接口异常还是特定机型 ROM 兼容问题。
category: ci-regression-triage
habitat: dual
executionMode: ai_goal
version: 1.0.0
tags:
  - ci-cd
  - smoke-regression
  - multi-device
  - triage
  - forensics
  - rom-vs-backend
guardrails:
  requireSnapshotIdGuard: true
  maxSteps: 14
parameters:
  - name: failedSerials
    label: 失败设备序列号列表（逗号分隔）
    type: string
    description: CI 回归中标记为 FAILED 或 NOT_TESTED 的设备序列号；留空则自动通过 list_devices 扫描在线设备。
    required: false
  - name: failedStepSummary
    label: 失败步骤与断言摘要
    type: string
    description: 回归失败的用例名、失败步骤说明或超时报错信息。
    required: false
    default: CI 冒烟回归步骤执行失败或元素等待超时
  - name: packageName
    label: 被测应用包名 / Bundle ID
    type: string
    description: 可选，用于过滤与聚焦目标应用的崩溃日志与前后台状态。
    required: false
  - name: logLines
    label: 单台设备回溯错误日志行数
    type: number
    description: 每台失败设备拉取的最近错误日志最大行数。
    required: false
    default: "150"
---

# 1 控 N 回归失败三合一自动定界

面向 CI 1 控 N 多真机冒烟与回归测试失败场景，自动拉取各失败设备的当前 UI 控件树、系统错误日志与网络抓包摘要进行三合一交叉比对，快速区分 App 代码缺陷、后端接口异常还是特定机型 ROM 兼容问题。

- Slug: `ci-smoke-regression-triage`
- Category: `ci-regression-triage`
- Habitat: `dual`
- Execution Mode: `ai_goal`
- Supported Platforms: Android / iOS / HarmonyOS NEXT

## Parameters

| Name | Type | Required | Secret | Default | Description |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `failedSerials` | `string` | no | no | - | CI 回归中标记为 `FAILED` 或 `NOT_TESTED` 的设备序列号（逗号分隔）；留空则自动通过 `list_devices` 扫描在线设备。 |
| `failedStepSummary` | `string` | no | no | CI 冒烟回归步骤执行失败或元素等待超时 | 回归失败的用例名、失败步骤说明或超时报错信息。 |
| `packageName` | `string` | no | no | - | 可选，用于过滤与聚焦目标应用的崩溃日志与前后台状态。 |
| `logLines` | `number` | no | no | `150` | 每台失败设备拉取的最近错误日志最大行数。 |

## Invocation (AeroTest CLI & MCP)

```bash
aerotest skill run ci-smoke-regression-triage --serial <DEVICE_SERIAL> \
  --param failedSerials="<SERIAL_1>,<SERIAL_2>" \
  --param failedStepSummary="首页登录按钮点击后 10s 未进入主页面" \
  --param packageName="<PACKAGENAME>" \
  --param logLines="150" \
  --json
```

MCP `tools/call` (`run_skill`):

```json
{
  "id": "ci-smoke-regression-triage",
  "serials": ["<DEVICE_SERIAL>"],
  "params": {
    "failedSerials": "<SERIAL_1>,<SERIAL_2>",
    "failedStepSummary": "首页登录按钮点击后 10s 未进入主页面",
    "packageName": "<PACKAGENAME>",
    "logLines": "150"
  }
}
```

## AI Harness Exploratory Goal (`ai_goal`)

```prompt aerotest-goal
你正在执行【1 控 N 回归失败三合一自动定界】（只读取证模式，严禁执行破坏性清理或重装操作）：
- 失败设备序列号清单：{{failedSerials}}
- 失败步骤与断言摘要：{{failedStepSummary}}
- 被测应用包名 / Bundle ID：{{packageName}}
- 日志回溯行数：{{logLines}}

请按以下三合一自动定界流程完成跨设备根因分流：
1. 【设备清单与三合一现场采集】
   - 调用 list_devices 获取目标设备的机型、厂商、OS 版本与连接状态（若设备离线、USB 信任失效或过热挂起，优先判定为环境/设备基础设施异常 `NOT_TESTED`）；
   - 对每台在线失败设备调用 capture_bug_triage_pack，或依次调用 dump_ui_hierarchy、read_device_logs(lines={{logLines}}, errorsOnly=true)、list_network_requests 与 get_device_performance，必要时补充 capture_screenshot 留存视觉现场。
2. 【跨设备横向比对与三类定界规则】
   - **App 代码缺陷**：多台不同品牌/系统机型在相同步骤均失败，且日志存在明确客户端崩溃/ANR/主线程卡死（Fatal Exception、NullPointerException、Swift fatalError、ArkTS Error），或网络请求均返回 HTTP 200 且响应正常但 UI 控件树卡在错误态/白屏。
   - **后端接口 / 测试环境异常**：list_network_requests 显示关键业务接口出现 HTTP 4xx/5xx、连接超时、DNS/TLS 异常或响应体缺字段，且客户端在接口失败时间点之后才出现错误提示、空态或未判空崩溃。
   - **特定机型 ROM 兼容问题**：仅单一厂商或特定 OS 版本失败（其余机型通过），且 dump_ui_hierarchy 显示顶层被系统安装二次确认、厂商安全弹窗、运行时权限框、刘海/灵动岛遮挡、软键盘遮挡或折叠屏布局截断所阻挡。
3. 【输出可直接回写 CI 的结构化定界报告】
   - 汇总表：设备序列号 | 机型/ROM/OS | 定界分类（App 代码 / 后端接口 / ROM 兼容 / 设备基础设施）| 置信度 | 一句话根因；
   - 关键证据摘要：顶层阻断控件树节点、日志首帧堆栈、异常 HTTP 请求（脱敏 URL + 状态码 + 耗时）；
   - 下一步分派建议：明确建议指派客户端研发、后端研发、QA 脚本/ROM 规则库维护还是设备机房运维，并附上最小复现条件。
```
