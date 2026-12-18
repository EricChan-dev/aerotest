# AeroTest 3rd-Pane UI & Tool Plugins

AeroTest Studio provides an isolated, sandboxed `iframe` slot in the right-hand pane of the `1:1:1` workspace (`Extensions` & `Omni-Workbench`) so QA and mobile teams can build domain-specific helper tools in under 10 minutes—even with a single zero-build HTML file.

## Design & Security Principles

1. **Sandboxed `postMessage` Bridge**: UI plugins run inside a restricted `iframe` (`sandbox="allow-scripts"`) and communicate exclusively over the typed `aerotest-plugin-v1` message channel defined in [`../sdk/plugin-runtime.d.ts`](../sdk/plugin-runtime.d.ts).
2. **Least-Privilege Permissions**: Every `plugin.json` explicitly declares required permissions (`device:read`, `ui-tree:read`, `screenshot:read`, `device:act`, `network:read`, `clipboard:write`, `storage:plugin`). Unlisted RPC calls are rejected by the host.
3. **Precision Studio Visual Harmony**:
   - Support both **Paper Light** (`#FAFAFA` / `#FFFFFF`) and **Matte Dark** (`#0C0C0D` / `#111113`) themes via `aerotest:plugin:theme-changed`.
   - Use crisp monochrome inline SVG line icons and `JetBrains Mono` for coordinates, element handles (`#E1`), and status counters.
   - Zero build step, single-file `index.html`, zero external CDN dependencies (fully usable offline).
   - Avoid decorative emojis or intrusive modal alerts; use inline feedback (e.g. switching a copy button to a monochrome check icon + `已复制`).

## Directory Layout of a Plugin

```text
plugins/<your-plugin-id>/
├── plugin.json       # Plugin metadata, permissions & 3rd-pane slot config
└── index.html        # Self-contained HTML/CSS/JS entry (zero build step required)
```

## Official Open-Source Plugins (10)

### 兼容性修复与走查

| 插件 ID | 名称 | 所需权限 | 核心能力与适用场景 |
| :--- | :--- | :--- | :--- |
| [`rom-compat-doctor`](./rom-compat-doctor/) | 国产 ROM 兼容自检与一键修复台 | `device:read`, `ui-tree:read`, `device:act`, `clipboard:write` | 按真机 `brand`/`platform`/`osVersion` 自动匹配小米 HyperOS/MIUI、华为 EMUI、荣耀 MagicOS、OPPO ColorOS、vivo OriginOS、HarmonyOS NEXT 与 iOS 17–26 兼容档案，扫描并一键放行阻塞弹窗，提供专项避坑清单。 |
| [`foldable-dpi-guard`](./foldable-dpi-guard/) | 折叠屏 / 异形屏 / 大字号布局走查器 | `device:read`, `ui-tree:read`, `clipboard:write` | 基于屏幕分辨率与实时 UI 树坐标，检出超出屏幕边界裁切、顶部状态栏/刘海/灵动岛安全区侵入、底部手势导航条遮挡及大字号/窄容器文本挤压 4 类缺陷，支持画布高亮定位与一键复制 Markdown。 |
| [`ios-harmony-bridge-helper`](./ios-harmony-bridge-helper/) | iOS / 鸿蒙三端兼容与定位适配助手 | `device:read`, `ui-tree:read`, `clipboard:write` | 自动识别 Android / iOS / HarmonyOS NEXT 平台，审计可交互元素定位稳定性（推荐 `accessibilityId`/`resourceId`、标出脆弱 XPath），并内置 iOS 17–26 与 HarmonyOS `hdc` 一键复制排障命令。 |
| [`deeplink-scheme-runner`](./deeplink-scheme-runner/) | 三端 DeepLink / 路由兼容验证器 | `device:read`, `ui-tree:read`, `device:act`, `storage:plugin`, `clipboard:write` | 通过 `storage:plugin` 持久化保存团队常用 DeepLink / Universal Link 路由清单，按三端生成标准唤起命令，对比跳转前后前台包名与页面快照并一键导出兼容验证表。 |
| [`perf-thermal-guard`](./perf-thermal-guard/) | 真机状态与长跑兼容性预警台 | `device:read`, `clipboard:write` | 展示真机平台、系统版本、分辨率形态与健康状态，提供供电温控、防休眠、DPI 档位与安全输入法关闭等长跑/并发自检清单，一键生成标准化环境基线 Markdown。 |
| [`popup-guard`](./popup-guard/) | 首屏与系统弹窗清理助手 | `device:read`, `ui-tree:read`, `device:act`, `clipboard:write` | 抓取真机 UI 树并自动识别系统权限、应用安装、隐私协议与开屏广告弹窗按钮，支持单项/一键点击清理及复制规则草稿 JSON。 |

### 质量与网络诊断

| 插件 ID | 名称 | 所需权限 | 核心能力与适用场景 |
| :--- | :--- | :--- | :--- |
| [`i18n-inspector`](./i18n-inspector/) | 多语种文案与截断走查 | `device:read`, `ui-tree:read`, `clipboard:write` | 审计当前真机 UI 树文本节点，识别未翻译裸露 Key、多语种膨胀溢出与窄容器截断风险，一键复制走查报告。 |
| [`a11y-touch-auditor`](./a11y-touch-auditor/) | 无障碍与触控热区走查 | `device:read`, `ui-tree:read`, `clipboard:write` | 审计可点击控件热区过小（`< 44px` 逻辑像素）、缺少无障碍标签、热区重叠与视图层级过深问题，支持按级别筛选并导出 Markdown/JSON 报告。 |
| [`api-error-radar`](./api-error-radar/) | 接口异常与慢请求雷达 | `device:read`, `network:read`, `clipboard:write` | 实时读取真机抓包记录，高亮筛选 `4xx/5xx` 错误与超阈值慢请求（默认 `1500ms` 可调），一键复制单条 cURL 或 Markdown 异常汇总缺陷单。 |

### 生态与规则共建

| 插件 ID | 名称 | 所需权限 | 核心能力与适用场景 |
| :--- | :--- | :--- | :--- |
| [`device-quirk-collector`](./device-quirk-collector/) | 机型兼容信息与规则草稿采集器 | `device:read`, `ui-tree:read`, `clipboard:write` | 一键采集真机 `platform`/`brand`/`model`/`osVersion`/分辨率、前台包名与勾选控件特征，拼装标准 `device-quirks` JSON 规则模板并一键复制。 |

## Local Installation & Hot Reload

1. Copy one or more plugin directories from `plugins/` into `<aerotest-data-dir>/plugins/<plugin-id>/` (e.g. `cp -R plugins/popup-guard ~/.aerotest/plugins/`).
2. Open AeroTest Studio -> **扩展 / Extensions (`Cmd+6`)** -> click **重新加载本地插件 / Reload Local Plugins** (`reloadDiskPlugins`).
3. Toggle the plugin in the 3rd-pane tab switcher during live device debugging (hovering a UI card highlights its live bounds on the device canvas).
