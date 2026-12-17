# 四阶测试工程中心、多机矩阵与 CI 门禁

从单台真机调试平滑扩展到四阶 YAML 测试工程编排、多机批量发版验证、透明远程真机隧道以及接入 CI/CD 持续集成门禁。

![四阶测试工程中心](/screenshots/02-engineering-studio.png)

---

## 1. 多机矩阵批量操作与 1 控 N 同步镜像墙

在 **设备矩阵（`⌘1`）** 勾选多台 Android、iOS 或鸿蒙真机，即可并发执行：

- **批量装包与冷启动**：上传一个 `.apk` / `.ipa` / `.hap`，并发安装并启动到多台设备。
- **批量运维动作**：一键批量清理应用数据、强停应用、返回桌面或统一切换弱网配置。
- **1 控 N 跨端同步镜像墙**：操控一台主机，其余从机按语义同步执行；任意从机出现崩溃、接口 `5xx` 或严重掉帧时自动**红框脉冲预警**，点一下即可导出故障取证包。

---

## 2. 透明远程真机隧道（`connect`）

需要将本地调试脚本、命令行工具或自研执行器直接接入 AeroTest 远端真机池？一行命令即可零修改透明映射：

```bash
# 将远程 Android（虚拟 adbd）、iOS（WDA 代理）或纯血鸿蒙（HDC 代理）透明映射至本机端口
aerotest connect <DEVICE_SERIAL>
```

- 无需开启 `adb tcpip 5555`，不中断正在进行的网页远控画面。
- 按 `Ctrl+C` 自动断开并释放真机租约。
- 更多 CI 与声明式 YAML 流水线模板见 [`examples/`](https://github.com/yingshuaichen/aerotest/tree/main/examples)。

---

## 3. 确定性 YAML 回归与 CI 门禁（`run`）

在远控台使用「语义录制器」或在 AI 工作台探索完成后，一键导出确定性 YAML 用例并接入 GitHub Actions / GitLab CI / Jenkins：

```bash
aerotest run ./tests/checkout-smoke.yaml \
  --server http://lab.internal:8080 \
  --token "$AEROTEST_TOKEN" \
  --wait \
  --junit ./reports/junit.xml
```

| 退出码 | 含义 |
| :--- | :--- |
| **`0`** | 所有目标设备用例全部通过 |
| **`1`** | 存在断言失败或执行超时 |
| **`2`** | 参数错误、YAML 格式有误或服务端连接异常 |

- 同时内置 **四阶测试工程中心**（左侧 YAML 用例编排联动右侧真机实时预览 → 多机套件与三态门禁 `通过 / 失败 / 未测` → 单文件离线 HTML 多机报告与视觉热力图 → CI Webhook 触发）以及 **三级 AI 定位自愈**。

![多机测试套件与三态发版门禁](/screenshots/07-suites-and-gates.png)

---

## 4. 视觉回归基线、定时 Cron 巡检与多通道告警

- **纯 Go 视觉回归（`assertVisual`）**：在 **测试工程 → 视觉基线（`⌘4`）** 一键采集基准图，支持状态栏自动屏蔽与自定义忽略区域；在 YAML 用例中添加 `assertVisual` 或通过 AI/MCP 调用 `compare_visual_baseline`，在页面内通过热力图 / 并排 / 卷帘滑块对比差异并一键批准更新基线。
- **定时 Cron 巡检**：在 **测试工程 → 定时巡检（`⌘4`）** 配置标准 5 段 Cron 或 `@every` 表达式，按计划自动调度测试套件、单条用例或 AI 冒烟巡检（内置防重叠锁）。
- **多通道 ChatOps 告警**：在 **扩展 → 告警通知（`⌘6`）** 接入 **飞书、钉钉（HMAC-SHA256 加签）、企业微信、Slack 或自定义 Webhook**，自动推送套件/巡检/视觉回归失败、设备意外离线与电池高温（`≥ 42°C`）预警。

![统一执行记录与测试报告](/screenshots/08-unified-runs.png)

::: tip 有大量存量 W3C WebDriver 脚本需要平滑迁移？
**AeroTest Enterprise** 内置纯 Go `/wd/hub` W3C WebDriver 兼容网关，现有 Python/Java/JS W3C WebDriver 自动化脚本改个地址即可直连 AeroTest 集群，告别沉重的外部代理节点运维。
:::
