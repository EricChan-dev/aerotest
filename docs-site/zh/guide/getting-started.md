# 30 秒快速上手

AeroTest 同时提供**原生桌面客户端安装包**（`.dmg` / `.exe` / `.AppImage` / `.deb`）与**统一单文件二进制（`aerotest`）**，原生支持 macOS、Linux 与 Windows，无需安装 Java、Python、Node.js 或任何外部数据库。

::: tip 零配置本地数据库
个人版（`Personal`）与团队版（`Team`）主控节点内置**单文件 SQLite 数据库**，零配置开箱即用。所有测试用例、测试套件、运行记录、截图与录屏文件及系统配置均持久化保存在本机用户目录 **`~/.aerotest/`** 下（Docker 部署则保存在挂载卷 `/data` 中），无需额外部署数据库。
:::

::: info 隐私与安全承诺：100% 纯离线断网可用 · 零遥测 · 可抓包自证
- **100% 纯离线断网可用**：全部设备连接、60fps 远控投屏、控件树解析、录制回放与测试报告均在本机或内网闭环完成；拔掉外网（Air-Gapped 内网环境）依然完整可用，离线 AI 可直接对接内网 `Ollama` / `vLLM`。
- **零外联遥测、零静默上报**：不采集设备序列号、应用包名、截图、控件树、抓包明文或使用行为，无需云端账号登录，无后台统计打点。
- **支持内网抓包自证**：欢迎在 Wireshark、Charles 或企业出口网关下直接抓包核验——除非你主动配置外部大模型 API 或手动执行 `aerotest upgrade`，运行期间不会发起任何外网出站请求。
:::

---

## 1. 安装并启动（以下方式任选其一即可）

### 方式一：下载原生桌面客户端（推荐，双击即用）

直接下载对应系统的原生客户端安装包，安装后双击即可启动，无需命令行操作：

| 平台架构 | 推荐安装包 | 便携包 / Linux 安装包 | 校验文件 |
| :--- | :--- | :--- | :--- |
| **macOS Apple Silicon (`arm64`)** | [AeroTest-Desktop-1.3.0-mac-arm64.dmg](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-mac-arm64.dmg) | [AeroTest-Desktop-1.3.0-mac-arm64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-mac-arm64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **macOS Intel (`x64`)** | [AeroTest-Desktop-1.3.0-mac-x64.dmg](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-mac-x64.dmg) | [AeroTest-Desktop-1.3.0-mac-x64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-mac-x64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **Windows (`x64`)** | [AeroTest-Desktop-1.3.0-win-x64.exe](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-win-x64.exe) | [AeroTest-Desktop-1.3.0-win-x64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-win-x64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **Linux (`x86_64` / `amd64`)** | [AeroTest-Desktop-1.3.0-linux-x86_64.AppImage](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-linux-x86_64.AppImage) | [AeroTest-Desktop-1.3.0-linux-amd64.deb](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-linux-amd64.deb) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |

> 说明：`.zip` 为免安装便携压缩包，解压即用；`AppImage` 为 Linux 通用单文件免安装格式（赋予执行权限后双击即可运行）；`.deb` 为 Debian/Ubuntu 系统安装包。

### 方式二：一行命令安装并启动（`curl` / `irm`，启动后自动打开浏览器）

执行 `aerotest up` 后服务就绪将**自动打开系统默认浏览器**进入工作台；在无头服务器或 CI 环境中可附加 `--no-open` 禁用自动打开浏览器。

**macOS & Linux（`arm64` / `amd64`）**：

```bash
curl -fsSL https://raw.githubusercontent.com/yingshuaichen/aerotest/main/scripts/install.sh | sh
aerotest up
```

**Windows（PowerShell · `amd64` / `arm64`）**：

```powershell
irm https://raw.githubusercontent.com/yingshuaichen/aerotest/main/scripts/install.ps1 | iex
aerotest up
```

### 方式三：`npx` 免安装直启

无需手动安装二进制，直接通过 `npx` 拉起（支持国内高速镜像，启动后同样自动打开浏览器，支持 `--no-open`）：

```bash
# 国内高速镜像推荐
npx --registry=https://registry.npmmirror.com aerotest up

# 官方 npm 源
npx aerotest up
```

---

## 其他部署方式（手动下载二进制 / Docker）

### 6 平台单文件二进制（`v1.3.0`）

| 平台架构 | 二进制压缩包 | 校验文件 |
| :--- | :--- | :--- |
| **macOS Apple Silicon (`arm64`)** | [aerotest-v1.3.0-darwin-arm64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-darwin-arm64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **macOS Intel (`amd64`)** | [aerotest-v1.3.0-darwin-amd64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-darwin-amd64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **Linux (`amd64`)** | [aerotest-v1.3.0-linux-amd64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-linux-amd64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **Linux (`arm64`)** | [aerotest-v1.3.0-linux-arm64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-linux-arm64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **Windows x64 (`amd64`)** | [aerotest-v1.3.0-windows-amd64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-windows-amd64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **Windows ARM64 (`arm64`)** | [aerotest-v1.3.0-windows-arm64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-windows-arm64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |

### Docker 单容器 *（Linux 实验室主机 · `amd64` / `arm64`）*

```bash
docker run -d \
  --name aerotest \
  -p 8080:8080 \
  -v aerotest-data:/data \
  ghcr.io/yingshuaichen/aerotest:v1.3.0
```

> 全部正式版安装包、二进制归档与 `SHA256SUMS.txt` 均发布于 [GitHub Releases](https://github.com/yingshuaichen/aerotest/releases)。

---

## 2. 首次启动引导与免费模型兜底

运行 `aerotest up`（或双击桌面客户端）后：

1. **自动打开工作台与语言切换**：`aerotest up` 就绪后会自动打开浏览器访问 **`http://127.0.0.1:8080`**（需要静默启动时可加 `--no-open`）。`Personal` 模式默认安全绑定本机回环，免登录直接进入工作台。默认界面为**简体中文**，可在页面**右上角随时一键切换为英文**。
2. **插上手机即用**：通过 USB 连接 Android、iOS 或 HarmonyOS NEXT 真机，系统自动识别并建立亚 40ms 60fps 画面通道；远控支持**截图与录屏持久化保存及一键分享**；多机实时墙支持 **2 / 3 / 4 列自由切换**，遇到连接或画面异常时画布内置**远控异常引导**直接给出分步修复建议。
3. **开箱即用 AI 免费兜底 + BYOK**：首次启动引导内置免费兜底模型配额，无需配置 API Key 即可体验自然语言控机；随时可切换为自备 OpenAI 兼容接口（OpenAI、DeepSeek、通义千问、Gemini 或内网 **Ollama / vLLM**）。
4. **局域网多人协同（`Team` / 14 天免费试用）**：在界面内一键开启 **14 天 Team 免费试用**或导入 `AERO1` 离线密钥后，使用 `aerotest up --listen 0.0.0.0:8080` 即可开启局域网协作，支持最多 **2 个节点**（如主控机 + 1 台 Mac 副节点接入 iOS 真机）、总计最多 **15 台**在线真机，并解锁定时巡检、告警推送、团队分享链接与内网双模嵌入。

---

## 3. 一键环境体检（`aerotest doctor`）

遇到 USB 未识别、驱动缺失或端口冲突时，随时运行 `aerotest doctor` 自动排查并给出修复建议：

```bash
# 人类可读的终端体检报告与一键修复建议
aerotest doctor

# 结构化 JSON 输出（适用于 CI 检查或提交 GitHub Issue）
aerotest doctor --json
```

---

## 4. 接入 AI 编程工具（`aerotest skill install`）

一条命令将内置极简按钮编号控机与防弹窗误触能力的双栖技能安装到 **Cursor、Claude Code、Codex、Trae 或 Antigravity**：

```bash
# 安装官方双栖 Skill 到常用 AI 编程工具
aerotest skill install --target cursor
aerotest skill install --target claude-code
aerotest skill install --target codex
aerotest skill install --target trae
aerotest skill install --target antigravity

# 或直接写入 MCP Server 配置
aerotest mcp install --client cursor

# 在任意脚本或 Agent 中以 JSON 查询在线真机
aerotest devices --json
```

---

## 工作台常用快捷键

| 快捷键 | 视图 | 主要用途 |
| :--- | :--- | :--- |
| `⌘1` / `Alt+1` | **设备矩阵** | 查看 Android、iOS 与鸿蒙真机、筛选状态、多机批量操作 |
| `⌘2` / `Alt+2` | **AI 全域总控台** | `1:1:1` 三联屏 AI 控机、人工接管与第 3 栏插件槽 |
| `⌘3` / `Alt+3` | **远控精调台** | 60fps 远控、控件树检视、录制与 1 控 N 同步 |
| `⌘4` / `Alt+4` | **四阶测试工程中心** | YAML 用例实时预览编排、三态套件门禁与报告 |
| `⌘5` / `Alt+5` | **诊断实验室** | 实时性能曲线、抓包、自然语言 Mock 与弱网 |
| `⌘6` / `Alt+6` | **扩展与 MCP** | 沙箱插件、双栖 Skill 库与 MCP 权限档位 |
| `⌘K` | **全局命令面板** | 快速切换设备、预设场景或执行动作 |

---

## 下一步

- 接入物理手机：[接入移动真机（Android / iOS / 鸿蒙）](/zh/guide/devices)
- 掌握三联屏工作台：[AI 全域总控台](/zh/guide/agent-workbench)
- 接入 Cursor / Claude Code：[CLI、MCP 与 Skill](/zh/guide/mcp-server)
- 开发插件或嵌入研发门户：[插件 SDK 与系统无缝嵌入](/zh/guide/plugins-and-harness)
