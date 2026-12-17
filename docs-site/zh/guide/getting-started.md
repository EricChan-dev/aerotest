# 30 秒快速上手

AeroTest v1.1.0 同时提供**原生桌面客户端安装包**（`.dmg` / `.exe` / `.AppImage` / `.deb`）与**统一单文件二进制（`aerotest`）**，原生支持 macOS、Linux 与 Windows，无需安装 Java、Python、Node.js 或外部数据库。

---

## 1. 安装并启动（`v1.1.0`）

### 原生桌面客户端安装包（`.dmg` / `.exe` / `.AppImage`，双击即用）

| 平台架构 | 推荐安装包 | 绿色版 / 系统包 | 校验文件 |
| :--- | :--- | :--- | :--- |
| **macOS Apple Silicon (`arm64`)** | [AeroTest-Desktop-1.1.0-mac-arm64.dmg](https://github.com/yingshuaichen/aerotest/releases/download/v1.1.0/AeroTest-Desktop-1.1.0-mac-arm64.dmg) | [AeroTest-Desktop-1.1.0-mac-arm64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.1.0/AeroTest-Desktop-1.1.0-mac-arm64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.1.0/SHA256SUMS.txt) |
| **macOS Intel (`x64`)** | [AeroTest-Desktop-1.1.0-mac-x64.dmg](https://github.com/yingshuaichen/aerotest/releases/download/v1.1.0/AeroTest-Desktop-1.1.0-mac-x64.dmg) | [AeroTest-Desktop-1.1.0-mac-x64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.1.0/AeroTest-Desktop-1.1.0-mac-x64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.1.0/SHA256SUMS.txt) |
| **Windows (`x64`)** | [AeroTest-Desktop-1.1.0-win-x64.exe](https://github.com/yingshuaichen/aerotest/releases/download/v1.1.0/AeroTest-Desktop-1.1.0-win-x64.exe) | [AeroTest-Desktop-1.1.0-win-x64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.1.0/AeroTest-Desktop-1.1.0-win-x64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.1.0/SHA256SUMS.txt) |
| **Linux (`x86_64` / `amd64`)** | [AeroTest-Desktop-1.1.0-linux-x86_64.AppImage](https://github.com/yingshuaichen/aerotest/releases/download/v1.1.0/AeroTest-Desktop-1.1.0-linux-x86_64.AppImage) | [AeroTest-Desktop-1.1.0-linux-amd64.deb](https://github.com/yingshuaichen/aerotest/releases/download/v1.1.0/AeroTest-Desktop-1.1.0-linux-amd64.deb) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.1.0/SHA256SUMS.txt) |

### macOS & Linux（`arm64` / `amd64`）

```bash
curl -fsSL https://raw.githubusercontent.com/yingshuaichen/aerotest/main/scripts/install.sh | sh
aerotest up
```

### Windows（PowerShell · `amd64` / `arm64`）

```powershell
irm https://raw.githubusercontent.com/yingshuaichen/aerotest/main/scripts/install.ps1 | iex
aerotest up
```

### `npx` 免安装直启（`aerotest@1.1.0`，支持国内镜像）

```bash
# 国内高速镜像推荐
npx --registry=https://registry.npmmirror.com aerotest up

# 官方 npm 源
npx aerotest up
```

### 6 平台单文件二进制（`v1.1.0`）

| 平台架构 | 二进制压缩包 | 校验文件 |
| :--- | :--- | :--- |
| **macOS Apple Silicon (`arm64`)** | [aerotest-v1.1.0-darwin-arm64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.1.0/aerotest-v1.1.0-darwin-arm64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.1.0/SHA256SUMS.txt) |
| **macOS Intel (`amd64`)** | [aerotest-v1.1.0-darwin-amd64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.1.0/aerotest-v1.1.0-darwin-amd64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.1.0/SHA256SUMS.txt) |
| **Linux (`amd64`)** | [aerotest-v1.1.0-linux-amd64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.1.0/aerotest-v1.1.0-linux-amd64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.1.0/SHA256SUMS.txt) |
| **Linux (`arm64`)** | [aerotest-v1.1.0-linux-arm64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.1.0/aerotest-v1.1.0-linux-arm64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.1.0/SHA256SUMS.txt) |
| **Windows x64 (`amd64`)** | [aerotest-v1.1.0-windows-amd64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.1.0/aerotest-v1.1.0-windows-amd64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.1.0/SHA256SUMS.txt) |
| **Windows ARM64 (`arm64`)** | [aerotest-v1.1.0-windows-arm64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.1.0/aerotest-v1.1.0-windows-arm64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.1.0/SHA256SUMS.txt) |

### Docker 单容器 *（Linux 实验室主机 · `amd64` / `arm64`）*

```bash
docker run -d \
  --name aerotest \
  -p 8080:8080 \
  -v aerotest-data:/data \
  ghcr.io/yingshuaichen/aerotest:v1.1.0
```

> 全部正式版安装包、二进制归档与 `SHA256SUMS.txt` 均发布于 [GitHub Releases（`v1.1.0`）](https://github.com/yingshuaichen/aerotest/releases/tag/v1.1.0)。

---

## 2. 首次启动引导与免费模型兜底

运行 `aerotest up` 后：

1. **本机免密直连与语言切换**：浏览器打开 **`http://127.0.0.1:8080`**（或直接启动桌面客户端），`Personal` 模式默认安全绑定本机回环，免登录直接进入工作台。`v1.1.0` 默认界面为**英文**，可在页面**右上角一键切换为简体中文**。
2. **插上手机即用**：通过 USB 连接 Android、iOS 或 HarmonyOS NEXT 真机，系统自动识别并建立亚 40ms 60fps 画面通道；多机实时墙支持 **2 / 3 / 4 列自由切换**，遇到连接或画面异常时画布内置**远控异常引导**直接给出分步修复建议。
3. **开箱即用 AI 免费兜底 + BYOK**：首次启动引导内置免费兜底模型配额，无需配置 API Key 即可体验自然语言控机；随时可切换为自备 OpenAI 兼容接口（OpenAI、DeepSeek、通义千问、Gemini 或内网 **Ollama / vLLM**）。
4. **局域网多人协同（`Team` / 14 天免费试用）**：在界面内一键开启 **14 天 Team 免费试用**或导入 `AERO1` 离线密钥后，使用 `aerotest up --listen 0.0.0.0:8080` 即可向同局域网团队共享单机最多 15 台真机。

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
