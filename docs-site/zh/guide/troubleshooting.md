# 排障总览与 `aerotest doctor` 体检指南

遇到设备未识别、画面黑屏、控件抓取超时或自动化断言失败时，建议按照 **「先体检 → 定层级 → 取证据 → 修复复验」** 的四步法快速定位，1 分钟内锁定根因。

---

## 1. 按现象快速跳转专项手册

| 常见现象 | 优先排查层级 | 专项排障手册 |
| :--- | :--- | :--- |
| Android `unauthorized`、国产 ROM 点不动、装包失败、模拟器接入 | USB / `adb` / 厂商 ROM 权限 | [Android 与国产 ROM 专项排障](/zh/guide/troubleshooting-android) |
| iOS 未信任、老机型 DDI 缺失、iOS 16+ 开发者模式、WDA 签名过期 | `usbmuxd` / DDI / WDA 通道 | [iOS 真机与 WDA 专项排障](/zh/guide/troubleshooting-ios) |
| 鸿蒙 `hdc` 未检测到、64 位 UDID 签名不匹配、`.hap`/`.hsp` 安装报错 | `hdc` 驱动 / 签名描述文件 | [HarmonyOS NEXT 专项排障](/zh/guide/troubleshooting-harmony) |
| 投屏黑屏、画面卡顿、局域网/HTTPS 反代 WebSocket 握手失败、密码页黑屏 | 视频编码 / WebSocket / 反向代理 | [投屏黑屏、卡顿与反代排障](/zh/guide/troubleshooting-stream) |
| 控件树超时、开屏弹窗打断、中文输入异常、三态门禁「未测」、AI 模型切换 | 控件引擎 / 弹窗守护 / AI 配置 | [自动化、控件树与 AI 工作台排障](/zh/guide/troubleshooting-automation) |
| 单文件 vs 桌面端、离线升级、`aerotest upgrade`、系统安全放行 | 安装、升级与授权 | [高频常见问题 FAQ](/zh/guide/faq) |

---

## 2. 1 分钟定位：运行 `aerotest doctor`

`aerotest doctor` 是 AeroTest v1.0.1 内置的一键环境体检命令，会自动扫描本机与全部已连真机的驱动、端口、工具链与设备健康状态，并给出可直接复制执行的修复命令。

```bash
# 终端彩色可读体检报告（附一键修复建议）
aerotest doctor

# 输出结构化 JSON（适用于 CI 自检、自动化巡检或提交工单）
aerotest doctor --json
```

### `aerotest doctor` 检查项一览

| 检查维度 | 检测内容 | 异常时典型提示 |
| :--- | :--- | :--- |
| **主机与端口** | 监听端口（默认 `8080`）占用、数据目录写权限、磁盘剩余空间 | 端口冲突时提示改用 `--listen 127.0.0.1:8090` |
| **Android 工具链** | 内置/系统 `adb` 版本、USB 设备授权状态、电池温度（`≥ 42°C` 预警） | 提示解锁授权或清理重复的 `adb` 守护进程 |
| **iOS 工具链** | USB 设备发现、开发者模式状态、macOS Xcode 与 WDA 托管可用性 | 提示信任电脑、开启开发者模式或启动托管 WDA |
| **HarmonyOS 工具链** | `hdc` 路径检测、设备连接状态、`uitest` 可用性 | 提示将 `hdc` 加入 `PATH` 或重新授权 USB 调试 |
| **网络与服务健康** | `/api/v1/health` 响应、存储驱动状态与许可证有效期 | 提示检查防火墙或反代配置 |

---

## 3. 使用界面「三层报错卡片」一键 AI 自动诊断

当 Web 工作台或桌面端发生驱动缺失、设备断连、装包异常或脚本失败时，AeroTest 会在全站统一弹出 **三层报错卡片**，无需手工翻找后台终端：

1. **第一层（人话结论与建议）**：直接用自然语言说明当前发生了什么（例如「设备未开启小米 USB 调试安全设置」或「目标包版本号低于已安装版本」），并给出最直接的操作指引。
2. **第二层（折叠原始堆栈与一键复制）**：点击展开查看原始错误码、命令输出与相关时间段日志，点击 **复制脱敏上下文** 即可安全粘贴给研发或团队群。
3. **第三层（一键 AI 自动诊断）**：点击卡片上的 **AI 自动诊断**，系统自动将当前设备状态、错误堆栈与环境信息打包发送至工作台模型（支持内置免费兜底模型或企业内网 Ollama / vLLM），直接输出根因分析、逐步修复方案与可执行的终端命令。

---

## 4. 导出自动脱敏诊断包与故障取证包

需要深度排查或提交问题反馈时，推荐使用内置脱敏导出能力，无需手动拼接日志文件：

- **全局系统诊断包**：在工作台 **设置 → 系统诊断** 点击导出，或直接请求：
  ```bash
  curl -o aerotest-diagnostics.zip http://127.0.0.1:8080/api/v1/diagnostics/bundle.zip
  ```
- **单设备故障取证包**：在设备远控栏或 1 控 N 异常红框卡片上点击 **导出取证包**（对应 `POST /api/v1/devices/{serial}/forensics-bundle?format=zip`），自动打包该设备的截图、实时日志、网络 HAR 摘要、性能曲线与控件树快照。

::: warning 信息安全与脱敏说明
AeroTest 导出的诊断包与取证包均经过内置脱敏过滤器自动处理，会自动抹除 JWT Token、Cookie、密码、`AERO1` 许可证私钥、大模型 API Key 等敏感字段。若自行截取浏览器 Network 或终端输出，仍请将 `Authorization`、`ticket` 与模型 Key 替换为 `***`。
:::

---

## 5. 提交工单前建议准备的信息

1. AeroTest 版本号（`aerotest --version`，如 `v1.0.1`）与操作系统架构（如 `macOS arm64` / `Linux amd64` / `Windows amd64`）。
2. `aerotest doctor --json` 的输出结果。
3. 目标设备型号、系统版本（如 `Android 14` / `iOS 17.5` / `HarmonyOS NEXT 5.0`）以及脱敏后的设备标识。
4. 最短复现步骤，以及影响范围（单设备 / 单页面 / 全量设备）。
5. 脱敏后的诊断包或三层报错卡片复制的上下文。
