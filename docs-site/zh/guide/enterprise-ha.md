# 版本体系与企业高可用

AeroTest v1.3.0 采用清晰的 **Core-Closed, Ecosystem-Open（核心引擎闭源统一分发，外围生态 MIT 开源）** 架构：**同一个单文件二进制 `aerotest`** 包含全部版本能力（`Personal`、`Team`、`Enterprise`），通过离线许可证原地升级解锁，无需重装或迁移数据。周边生态（TypeScript 插件 SDK、官方插件、双栖 `SKILL.md` 技能库与 CI/嵌入示例）全部在 [`yingshuaichen/aerotest`](https://github.com/yingshuaichen/aerotest) 以 MIT 协议开源。

---

## 1. Personal vs. Team vs. Enterprise

| 能力维度 | `Personal` 个人免费版 | `Team` 敏捷团队版 | `Enterprise` 企业旗舰版 |
| :--- | :--- | :--- | :--- |
| **激活方式** | 永久免费 + **内置一键 14 天团队版免费试用** | 离线许可证原地升级 | 离线集群许可证原地升级 |
| **数据存储** | 内置零配置单文件 **SQLite**（`~/.aerotest/`） | 内置零配置单文件 **SQLite**（`~/.aerotest/`，Docker 挂载卷 `/data`） | **PostgreSQL + Redis** 高可用外部存储 |
| **访问与设备配额** | 仅限本机（`127.0.0.1`）· 最多连接 **5 台**本地 USB 真机 | 局域网多人协作 · 最多 **2 个节点**（如主控机 + 1 台 Mac 副节点接入 iOS 真机）· 总计最多 **15 台**在线真机 | 无限分布式 `aerotest-agent` 节点集群 · PostgreSQL + Redis HA · Kubernetes |
| **AI、CLI 与 MCP** | 完整 AI 全域总控台（免费兜底 + BYOK）· 本机 `aerotest --json` CLI 与 MCP | 团队共享模型 · 团队双栖 Skill 库 · 局域网 CLI/MCP | 内网私有大模型网关（`vLLM`/`Ollama`）· **5 级 RBAC / SSO** · 不可篡改审计日志 |
| **测试工程中心** | 完整开放录制、页面与多模元素库、单机/多机并发回放与测试套件执行 | 解锁定时巡检（Cron）、告警/高级推送、套件三态门禁（`通过/失败/未测`）、媒体与报告分享链接 | 多工作区隔离 · 跨机矩阵分片 · 纯 Go W3C WebDriver 兼容网关 |
| **嵌入与安全护机** | `aerotest doctor` · 密码页安全模拟点击（内网嵌入与分享链接需 `Team`+） | 内网整站与单页无框双模嵌入 · 媒体与报告团队分享链接 · 电池超温自动暂停巡检 | 白标无痕嵌入 · **智能 PDU 物理断电护机** · OIDC/LDAP SSO 与盲水印 |

---

## 2. 零配置本地存储与企业级高可用

- **内置 SQLite，零运维起步**：个人版（`Personal`）与团队版（`Team`）主控节点内置单文件 **SQLite** 数据库，零配置开箱即用；所有用例、套件、运行记录、截图录屏与配置均保存在本机用户目录 **`~/.aerotest/`** 下（Docker 部署在挂载卷 `/data` 中），无需额外部署数据库。`Team` 同时支持挂载 1 台远端 `aerotest-agent` 副节点（共 2 个节点，例如 Linux 主控机搭配 1 台 Mac 副节点接入 iOS 真机，总计最多 15 台在线真机）。
- **多主机分布式机柜**：将 Android、iOS、鸿蒙手机分散接入多台 Linux 与 Mac mini 节点，通过出向加密 WebSocket 统一汇入由 PostgreSQL + Redis 支撑的无状态高可用集群，彻底突破单机 USB 控制器上限。
- **全离线内网交付**：无任何外部联网依赖，采用离线签名的 **Ed25519 `AERO1` 许可证**完成校验，并可无缝对接内网 `vLLM` / `Ollama` 私有大模型网关。
- **存量 W3C WebDriver 脚本零重写过渡**：把现有 Python/Java/JS W3C WebDriver 脚本当中的 Hub 地址指向 `https://<aerotest-cluster>/wd/hub` 即可直接跑在 AeroTest 真机集群上，平滑过渡到 AI 总控台与四阶 YAML 门禁。
- **7×24 硬件防鼓包护机**：实时监测电池温升（`≥ 42°C`）并联动智能 PDU 插座自动断电降温，保护无人值守真机机柜。

---

## 试用与商业授权咨询

- **立即体验**：在 AeroTest v1.3.0 界面内即可一键开启 **14 天 Team 免费试用**。
- **商业与 POC 咨询**：发送邮件至 [chenyingshuaieric@gmail.com](mailto:chenyingshuaieric@gmail.com)，说明预计纳管真机数量、部署方式（局域网 / 内网离线 / 多机房）与目标平台即可。
