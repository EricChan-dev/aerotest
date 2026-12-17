# 高频常见问题（FAQ）

本页汇总了安装交付、版本升级、系统安全放行与日常使用中最常被问到的问题。若涉及具体设备或报错排查，请前往 [排障中心总览](/zh/guide/troubleshooting)。

---

## 1. 单文件二进制（CLI / Server）和桌面安装包如何选择？

AeroTest v1.2.1 同时提供 **统一单文件二进制（`aerotest`）** 与 **原生桌面客户端安装包**，两者内核完全一致，按使用习惯选择即可：

| 形态 | 适用人群与场景 | 优势 |
| :--- | :--- | :--- |
| **单文件二进制（`aerotest`）** | 开发者、测试工程师、Linux 机柜主机、CI/CD 流水线 | 一条命令安装（`install.sh` / `install.ps1` / `npx`），零运行时依赖，同时提供 `up`、`doctor`、`run`、`connect`、`mcp`、`skill` 全套 CLI 能力。 |
| **桌面安装包（macOS / Windows / Linux）** | 偏好图形化托盘启动、双击即用的日常调试与演示用户 | 双击打开即自带托盘驻留与独立应用窗口，无需记忆命令行参数。 |
| **Docker 镜像** | Linux 实验室宿主机或企业 K8s 集群部署 | 标准化容器交付，配合数据卷持久化配置与测试资产。 |

---

## 2. macOS / Windows 首次运行被系统安全拦截怎么放行？

下载独立二进制或安装包后，首次运行可能会遇到操作系统针对未公证二进制的安全提示，执行对应一行放行即可：

### macOS（提示“无法验证开发者”或“应用程序打不开”）
```bash
# 对桌面版应用解除隔离属性
xattr -dr com.apple.quarantine /Applications/AeroTest.app

# 或对单文件二进制解除隔离属性
xattr -dr com.apple.quarantine "$(which aerotest)"
```

### Windows（SmartScreen 提示“Windows 已保护你的电脑”）
- **图形界面**：在 SmartScreen 蓝屏弹窗中点击 **「更多信息」→「仍要运行」**。
- **PowerShell 一行放行**：
  ```powershell
  Unblock-File -Path .\aerotest.exe
  ```

---

## 3. Personal / Team / Enterprise 如何离线原地升级？

AeroTest 的 `Personal`、`Team` 与 `Enterprise` 全部封装在**同一个 `aerotest` 二进制**中，无需重新下载安装包，也无需迁移数据库或用例数据：

1. **零门槛体验 Team**：在工作台界面内可一键开启 **14 天 Team 免费试用**，立即体验局域网多人共享（最多 15 台真机）、完整四阶测试工程中心、定时巡检与告警通知。
2. **正式离线升级**：获取离线签名的 **Ed25519 `AERO1` 许可证**后，在工作台 **设置 → 授权管理** 中粘贴或导入即可瞬间原地解锁对应能力。
3. **完全离线内网可用**：许可证校验纯本地加密验证，不依赖任何外网连接，完全满足金融与政企隔离内网要求。

---

## 4. 如何热更新到最新版本（`aerotest upgrade`）？

AeroTest 内置带 SHA-256 完整性校验的原子热更新机制，支持命令行与网页端两种方式：

- **命令行一键原地升级**：
  ```bash
  aerotest upgrade
  ```
  命令会自动检测最新正式版本、优先通过高速镜像下载并核验 `SHA256SUMS.txt` 签名后原地原子替换当前二进制。
- **Web 界面一键升级**：当顶栏右上角检测到新版本推送时，点击更新徽章即可在界面内一键下载并平滑重启服务。
- **全离线内网环境**：在可联网机器前往 [GitHub Releases](https://github.com/yingshuaichen/aerotest/releases) 下载对应平台压缩包与 `SHA256SUMS.txt`，拷贝至内网替换二进制文件并重启即可（数据目录向下兼容）。

---

## 5. 默认端口 `8080` 被占用或需要局域网其他人访问怎么办？

- **更换端口**：
  ```bash
  aerotest up --listen 127.0.0.1:8090
  ```
- **开放局域网团队共享（`Team` / 14 天免费试用）**：
  ```bash
  aerotest up --listen 0.0.0.0:8080
  ```
  开放非回环监听后，首次访问会引导设置管理员密码，确保局域网设备安全可控。同时请确认宿主机防火墙已放行对应 TCP 端口。

---

## 6. 为什么 `Personal` 模式只允许连接 2 台真机？

`Personal` 个人免费版面向工程师本机单人开发调试，默认免费提供完整的 AI 全域总控台、60fps 远控、诊断实验室、CLI 与 MCP 能力，并限定本机回环绑定、同时在线最多 **2 台** USB 真机。如需团队局域网共享或单机接入最多 **15 台**真机，可在界面内开启 **14 天 Team 免费试用**或升级至 `Team` / `Enterprise`。

---

## 7. 数据存放在哪里？需要额外安装数据库吗？重装或升级会丢失用例吗？

- **内置零配置 SQLite 数据库，无需额外部署**：个人版（`Personal`）与单机团队版（`Team`）内置**单文件 SQLite 数据库**，开箱即用，无需安装 MySQL / PostgreSQL 或 Redis。所有测试用例、测试套件、运行记录、视觉基线、远控截图与录屏文件及系统配置均持久化保存在本机用户目录 **`~/.aerotest/`** 下（Docker 部署则持久化在挂载卷 `/data` 中）。
- **原地升级不丢数据**：执行 `aerotest upgrade` 原地热更新或替换新版本二进制**不会删除 `~/.aerotest/` 数据目录**，所有工程、用例、媒体记录、插件与配置会自动保留。
- **工程一键导出备份**：重大变更前也支持在四阶测试工程中心一键导出整套工程包（`/api/v1/automation/projects/{id}/export`）进行备份或纳入 Git 仓库管理。

---

## 8. 可以在不配置任何大模型 API Key 的情况下使用吗？

可以，有两种零配置方式：
1. **内置免费兜底模型**：AeroTest v1.2.1 首次启动自带免费模型配额，直接体验自然语言控机与一键 AI 自动诊断。
2. **接入你现有的 AI 编程工具**：运行 `aerotest skill install --target cursor`（或 `claude-code` / `codex` / `trae` / `antigravity`）或安装 MCP Server，直接在 IDE 中通过对话操作真机，完全复用 IDE 的模型额度。
