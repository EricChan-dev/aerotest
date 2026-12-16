# AeroTest

[English](./README.md) | **简体中文**

> **后 Sonic 时代零依赖、AI 原生三端真机测试与诊断平台**
> 单文件二进制开箱即用，统一覆盖 **Android、iOS (15 ~ 18+) 与 HarmonyOS NEXT** 真机远控、确定性控件树自动化、抓包弱网诊断、四阶测试工程中心与双模无框 `iframe` 嵌入。

AeroTest 采用 **Core-Closed, Ecosystem-Open（核心引擎闭源统一分发，插件/技能/生态全面开源共建）** 架构：无需安装 Java/JVM、无需配置 Python `tidevice` 环境、无需额外部署外部数据库，一条命令即可在本地或内网拉起工业级移动真机测试工作台。

本仓库（`EricChan-dev/aerotest`）是 AeroTest 官方 **开源生态与全球分发门面仓**，承载：
- **全球 + 国内双镜像极速安装脚本与官方 Releases 分发**（`scripts/`）
- **第三栏沙箱 `iframe` 业务插件 TypeScript SDK 与官方插件集**（`sdk/`、`plugins/`）
- **外部编程 Agent `SKILL.md` 与内部共建探索巡检模板库**（`skills/`）
- **CI/CD 流水线门禁、双模 `?embed=1` 嵌入与声明式 YAML 用例示例**（`examples/`）

---

## 30 秒极速安装

### 方式一：`npx` 秒级拉起（支持官方 npm 与国内 `npmmirror` 镜像）

```bash
# 国内高速镜像推荐
npx --registry=https://registry.npmmirror.com aerotest up

# 全球官方 npm 源
npx aerotest up
```

### 方式二：一键二进制安装脚本（自动识别架构 + 国内外镜像测速回退 + SHA256 强校验）

**macOS & Linux (`arm64` / `amd64`)：**

```bash
curl -fsSL https://raw.githubusercontent.com/EricChan-dev/aerotest/main/scripts/install.sh | sh
aerotest up
```

**Windows PowerShell (`amd64` / `arm64`)：**

```powershell
irm https://raw.githubusercontent.com/EricChan-dev/aerotest/main/scripts/install.ps1 | iex
aerotest up
```

### 方式三：Docker 容器化启动（GHCR & Docker Hub 双源）

```bash
docker run -d \
  --name aerotest \
  --privileged \
  -p 8080:8080 \
  -v /dev/bus/usb:/dev/bus/usb \
  -v aerotest_data:/var/lib/aerotest \
  ghcr.io/ericchan-dev/aerotest:latest
```

启动后浏览器直接访问 `http://127.0.0.1:8080`（本机回环默认免密直进），插入 Android / iOS / 鸿蒙真机即可开始 60fps 远控与 AI 协同测试。

---

## 核心技术特性

1. **零外部运行时依赖的三端原生硬件引擎**
   - **Android**：亚 40ms H.264 低延迟流、`yadb` + `uiautomator` 双擎控件树采集（彻底解决轮播图/直播动态页 `uiautomator` 卡死 10 秒痛点）、`FLAG_SECURE` 防截屏黑屏页 1:1 控件树模拟密码盖板。
   - **iOS 15 ~ 18+**：纯 Go 实现 `usbmuxd` / `lockdownd` / iOS 17+ `CoreDevice` RemoteXPC 驱动隧道守护与 WebDriverAgent 掉线自动重拉起，告别繁琐 Python 依赖。
   - **HarmonyOS NEXT**：低延迟帧队列防积压、`hdc` 闪断自动自愈、全屏任意处拖入 `.hap` / `.hsp` 自动预检设备 64 位 UDID 与签名描述文件。
2. **真实控件树优先 + `#E1` 短门牌号 + `snapshotId` 防误触护栏**
   - 每个可交互节点自动分配精简引用号（`#E1` / `@e1`）并绑定当前页面 `snapshotId` 指纹；若点击前瞬间弹出系统授权框或广告弹窗导致控件树指纹变更，引擎立即物理拦截误点并返回最新快照。
3. **`Precision Studio` 高自由度 `1:1:1` 三联工作台与三层报错自动诊断**
   - 全站分栏标配居中圆角抓手（Grip Pill）无级拖拽、双击分割条一键恢复均分、`28px` 边缘最小化停靠窄条、单栏最大化聚焦以及 `Pop-out` 副屏独立飞出窗口。
   - 全站报错统一经由三层 `<DiagnosticErrorCard>` 呈现：① 人话原因与操作指引 → ② 折叠原始堆栈与原位复制 → ③ 一键 `AI 自动诊断`（自动脱敏打包上下文给出修复步骤与可复制终端命令）。
4. **全网络拓扑无缝兼容**
   - `localhost` / HTTPS 下自动启用 WebCodecs 硬件解码，局域网明文 HTTP IP（`http://192.168.x.x:8080`）非安全上下文自动无感回退兼容流防黑屏；内置受信反向代理 `X-Forwarded-Proto/Host` 识别，根除 HTTPS Nginx 反代下 WebSocket `403` 拦截问题。

---

## 版本档位矩阵（`Personal` / `Team` / `Enterprise`）

AeroTest 采用**单一核心二进制分发**，通过离线 Ed25519 签名许可证原地解锁对应能力，升级版本无需重装或迁移数据：

| 能力域 | `Personal` 个人免费版 | `Team` 敏捷团队版 | `Enterprise` 企业旗舰集群版 |
| :--- | :--- | :--- | :--- |
| **激活方式与试用** | 默认免激活开箱即用，**零催费弹窗**，内置**一键开启 14 天 `Team` 团队版免费试用** | 离线 Ed25519 `AERO1` `team` 密钥 | 离线 Ed25519 `AERO1` `enterprise` 密钥 |
| **网络访问与真机配额** | 仅限 `127.0.0.1` 本机单人访问，最多同时连接 **2 台** 本地 USB 真机 | 解锁 **`0.0.0.0` 局域网多人协同访问**（单主机最多 **15 台** 并发真机） | **跨机房无限 `aerotest-agent` 分布式节点集群** + PostgreSQL/Redis HA + K8s Helm |
| **外部 CLI 与 MCP 接入** | 仅限 `127.0.0.1` 本机开发直连 | 解锁跨局域网团队远程 CLI 与 MCP 接入 | 管理员级总开关 + 5 级 RBAC 角色精细授权 Profile + 外部 AI 调用全量审计 |
| **AI 工作台与模型网关** | 完整 `1:1:1` AI 工作台 + 免费基础文本模型兜底 + 个人 BYOK | 团队共享模型配置 + 内部共建团队业务 Skill 库 | 企业内网私有大模型网关（`vLLM` / `Ollama`）统一托管、免客户端配 Key、Token 配额与脱敏审计 |
| **测试工程化中心** | 单条 YAML 用例本地编辑与单机试跑 | **完整四阶测试工程中心**（套件契约与三态门禁、7×24 Cron 定时巡检、飞书/企微/钉钉/Slack 告警、AI 一键自愈） | 多工作区租户隔离、跨主机矩阵并发分片、纯 Go **`/wd/hub` Appium 兼容网关** |
| **硬件护机与安全合规** | 6 态防假在线守护、`aerotest doctor`、黑屏模拟盖板、电池温度提醒 | 电池超温自动暂停后台巡检并推送团队群告警 | **7×24 智能 PDU / 可控 USB Hub 物理断电护机**、借机审批、动态实名盲水印、OIDC/SAML SSO |
| **双模 `iframe` 嵌入** | 仅限 `127.0.0.1` 本机开发调试预览 | 内网 `layout=full\|chromeless` 作用域嵌入（保留轻量 `Powered by AeroTest` 角标） | 跨域名 `allowedOrigins`（`CSP frame-ancestors`）+ **White-label `hideBranding` 无痕去品牌角标** |

---

## 双模受限作用域 `iframe` 嵌入指南（`?embed=1`）

AeroTest 支持在顶栏点击 **`[嵌入]`** 按钮或调用 `POST /api/v1/embed/tokens` 签发免第三方 Cookie 的 HMAC-SHA256 签名令牌（`at_emb_...`），彻底规避现代浏览器跨站 Cookie 拦截：

1. **整站完整嵌入（`layout=full`，默认）**
   保留左侧 `ActivityRail`、顶部 `TopContextBar` 与底部 `StatusBar`，只需一行 `<iframe>` 即可把整座 AeroTest 工作台无缝嵌入企业自研 DevOps / 研发效能门户的一级页签。
2. **单视图无框组件嵌入（`layout=chromeless`）**
   自动剥离全部外层导航栏并屏蔽 `⌘1~6` 跨模块切页快捷键，仅纯净全屏渲染单台远控真机画布或单份测试运行报告，适合嵌入 CI 构建详情页、缺陷工单或飞书/内部技术文档。

### 细粒度安全参数

- `scope`：`workspace`（全工作区）| `device`（仅限指定 `targetId` 设备序列号）| `run`（仅限指定 `targetId` 测试/套件运行报告）
- `readonly`：`true`（只读观摩模式，服务端物理阻断触控帧、Shell、隧道与一切写接口）| `false`（允许交互控制）
- `allowedOrigins`：动态生成 `Content-Security-Policy: frame-ancestors 'self' <origins>` 与受控 CORS 响应头
- `hideBranding`：`Enterprise` 企业版专属白标开关（必须经由服务端签名验签确认，前端绝不信任 URL 伪造的 `?hideBranding=1` 参数）

完整双模对比演示页面请参见 [`examples/iframe-dual-mode-embed.html`](./examples/iframe-dual-mode-embed.html)。

---

## 开放插件与 `SKILL.md` 共建指南

### 1. 10 分钟构建第三栏沙箱 `iframe` 业务插件（`sdk/` & `plugins/`）

AeroTest 在工作台第三栏提供高隔离沙箱 `iframe` 插件槽。借助 [`sdk/plugin-runtime.d.ts`](./sdk/plugin-runtime.d.ts) 定义的标准 `postMessage` 类型协议，团队用 AI 仅需 10 分钟即可生成一个单文件 HTML 业务辅助面板（如多语种文案截断走查、测试账号一键造数、业务环境切流开关）：

- 运行时类型定义：[`sdk/plugin-runtime.d.ts`](./sdk/plugin-runtime.d.ts)
- 官方无 Emoji `Precision Studio` 风格示例插件：[`plugins/i18n-inspector/`](./plugins/i18n-inspector/)
- 插件开发文档：[`plugins/README.md`](./plugins/README.md)

### 2. 内外部双栖 `Skill` 技能库（`skills/`）

- **外部编程 Agent 技能**（[`skills/aerotest-cli-mcp/SKILL.md`](./skills/aerotest-cli-mcp/SKILL.md)）：支持一键安装至 Claude Code、Codex、Cursor、Trae 或 Antigravity，让 AI 编程助手在改完客户端代码后自动调用 `aerotest --json` CLI 或 MCP 在真实手机上验证 UI 与交互。
- **内部探索巡检模板**（[`skills/patrol-templates/pre-release-multi-persona.yaml`](./skills/patrol-templates/pre-release-multi-persona.yaml)）：预置发版前多真机多人设（深色模式 / 系统大字号 / 多语种切换 / 东南亚 4G 弱网抖动）巡检工程模板，可直接导入 AeroTest 工作台使用并支持团队自定义沉淀。

---

## 目录结构

```text
.
├── LICENSE                                         # 生态开源 MIT 协议 + 二进制版本许可说明
├── README.md                                       # 英文主文档
├── README.zh-CN.md                                 # 简体中文文档
├── sdk/
│   └── plugin-runtime.d.ts                         # 第三栏沙箱 iframe 业务插件完整 TypeScript SDK 类型定义
├── plugins/
│   ├── README.md                                   # 插件开发、权限模型与目录热加载指南
│   └── i18n-inspector/                             # 官方示例：10 分钟多语种文案走查与截断检测插件
│       ├── plugin.json
│       └── index.html
├── skills/
│   ├── README.md                                   # 内外部双栖 Skill 安装与共建指南
│   ├── aerotest-cli-mcp/
│   │   └── SKILL.md                                # 供 Claude Code / Codex / Cursor / Trae / Antigravity 安装的外部技能
│   └── patrol-templates/
│       └── pre-release-multi-persona.yaml          # 发版前多真机多人设探索巡检内部模板
├── examples/
│   ├── github-actions-ci.yml                       # GitHub Actions 真机回归测试与三态门禁流水线示例
│   ├── iframe-dual-mode-embed.html                 # 双模 (layout=full vs layout=chromeless) iframe 嵌入示例页
│   └── checkout-smoke-case.yaml                    # 电商结算主链路真机冒烟 YAML 用例模板
└── scripts/
    ├── install.sh                                  # macOS / Linux 一键安装脚本（含镜像测速回退与 SHA256 校验）
    └── install.ps1                                 # Windows PowerShell 一键安装脚本（含镜像测速回退与 SHA256 校验）
```

---

## 问题反馈与生态共建

- **问题反馈**：遇到机型兼容或网络环境问题，可直接点击界面报错卡片上的 **`[复制异常信息]`** 或运行 `aerotest doctor --json`，在 [GitHub Issues](https://github.com/EricChan-dev/aerotest/issues) 提交反馈。
- **贡献插件与技能**：欢迎通过 Pull Request 向 `plugins/` 提交通用辅助插件，或向 `skills/` 提交高质量移动测试 `SKILL.md` 与巡检 YAML 模板。
