# 三端真机接入指南 (Android · iOS · HarmonyOS)

AeroTest v0.2.0 实现了 **Android、iOS 与 HarmonyOS（含纯血鸿蒙 HarmonyOS NEXT 与双框架鸿蒙 2.0–4.2）** 三大移动操作系统的物理真机统一接入。所有平台共享同一套租约锁、远控工作台、UI 控件树检查器、自动化录制回放、1 控 N 语义群控与三级 AI 自愈引擎。

---

## 一、Android 真机接入（Android 4.4 – 15+）

### 1. 宿主机工具链要求
- 安装 Android SDK `platform-tools`（包含 `adb`）。
- **桌面端免配置福利**：若使用 `AeroTest.app` / Windows 客户端，系统会自动探测 `%LOCALAPPDATA%\Android\Sdk\platform-tools`、`~/Library/Android/sdk/platform-tools` 等目录，无需手动配置系统 `PATH`。

### 2. 手机端标准配置步骤
1. 进入手机 **设置 → 关于手机**，连续点击 7 次「版本号」激活「开发者选项」。
2. 进入 **系统与更新 / 更多设置 → 开发者选项**：
   - 开启 **USB 调试**；
   - 建议开启 **充电时屏幕常亮（不锁定屏幕）** 与 **USB 安装**。
3. 使用具备数据传输能力的 USB 线连接宿主机，在手机弹窗上勾选「一律允许使用这台计算机进行调试」并点击确定。

### 3. 国产定制 ROM 专项优化清单

| 手机品牌 / 系统 | 关键开发者选项设置 | AeroTest 自愈兜底行为 |
| :--- | :--- | :--- |
| **小米 / Redmi** (`MIUI` / `HyperOS`) | 开启「USB 调试」+ **「USB 调试（安全设置）」** +「USB 安装」（需插入 SIM 卡或登录小米账号） | 若无法登录账号开启「安全设置」，AeroTest 捕获 `SecurityException` 后会**自动无感切换至 ADB Shell 触控兼容模式**，照常点击与滑动！ |
| **vivo / iQOO** (`OriginOS` / `FuntouchOS`) | 开启「USB 调试」+ **「USB 模拟点击」**（部分机型位于开发者选项底部） | 未开启时自动回退 ADB Shell 触控通道并在工作台标注 `touchFallback`。 |
| **OPPO / Realme / 一加** (`ColorOS`) | 开启「USB 调试」+ **「禁止权限监控」**（位于开发者选项最底部） | 自动避免包安装拦截与辅助事件注入限制。 |
| **荣耀** (`MagicOS`) | 开启「USB 调试」+ **「仅充电模式下允许 ADB 调试」** | 防止 USB 模式切换导致断连离线。 |
| **车机 / 机顶盒 / Android 4.4–6.0 老设备** | 开启 ADB（支持 USB 或 `adb connect <ip>:5555` 无线接入） | 若无硬件 H.264 编码器或 `SDKInt < 21`，自动启用 **Level 4 `screencap` JPEG 流兜底**，确保 100% 稳定投屏操控。 |

### 4. Android 专属增强能力
- **Scrcpy 2.7 实时音频同传**：Android 11 (`API 30`) 及以上真机进入远控会话后，点击工具栏扬声器图标即可实时收听真机内录音频（48kHz 双声道低延迟 PCM 流）。
- **任意文件拖拽直传**：将电脑上的图片、测试视频、配置 JSON 或 `.apk` 直接拖拽至真机屏幕画面上：
  - `.apk` 文件会自动触发应用安装；
  - 其他任意文件（上限 `512 MiB`）自动高速推送至真机 `/sdcard/Download/` 目录。

---

## 二、HarmonyOS 鸿蒙双栈真机接入

针对华为鸿蒙生态从「双框架兼容期」向「纯血鸿蒙原生期」演进的现状，AeroTest 独创了 **HarmonyOS 双栈驱动引擎**：

| 鸿蒙系统代际 | 底层通信协议栈 | 投屏与触控方式 | 应用包格式 | 工作台徽标展示 |
| :--- | :--- | :--- | :--- | :--- |
| **HarmonyOS NEXT (5.0+)**<br>*纯血鸿蒙单框架* | 原生 **`hdc`** (`HarmonyOS Device Connector`) | `hdc` 高速 JPEG 快照流 (`0x07`) + `uitest uiInput` 精准触控/按键/文本注入 | **`.hap`** (`bm install`) | 鸿蒙星环徽标 · `HarmonyOS NEXT 5.x (HDC)` |
| **HarmonyOS 2.0 – 4.2**<br>*双框架兼容机型* | 高性能 **`adb`** + Scrcpy 2.7 | 60fps H.264 GPU 硬解投屏 + 音频同传 + Scrcpy 控制轨 | **`.apk`** | 鸿蒙星环徽标 · `HarmonyOS 4.x (ADB)` |

### 1. 纯血鸿蒙 HarmonyOS NEXT (`hdc`) 环境准备

1. **安装 `hdc` 工具链**：
   安装 **DevEco Studio** 或华为 Command Line Tools。AeroTest Agent 按以下优先级自动寻址 `hdc`，**开箱即用无需手工配环境变量**：
   - 环境变量 `AEROTEST_HDC_PATH`（若显式指定）
   - 系统 `PATH` 中的 `hdc` / `hdc.exe`
   - **macOS**：`/Applications/DevEco-Studio.app/Contents/sdk/*/openharmony/toolchains/hdc` 与 `.../hms/toolchains/hdc`
   - **Windows**：`%LOCALAPPDATA%\Huawei\Sdk\*\toolchains\hdc.exe` 与 `%ProgramFiles%\Huawei\DevEco Studio\sdk\*\toolchains\hdc.exe`
   > [!NOTE]
   > 若宿主机未安装 `hdc`，鸿蒙采集器会静默休眠，零报错、零 CPU 占用，完全不影响 Android 与 iOS 使用。
2. **开启真机 USB 调试**：
   在搭载 HarmonyOS NEXT 的华为手机/平板上，进入 **设置 → 系统 → 开发者选项**，开启 **USB 调试**，连接 USB 并在设备弹窗上点击「允许」。
3. **验证设备在线**：
   ```bash
   hdc list targets -v
   ```
   当状态显示 `Connected` 时，AeroTest 工作台将自动发现设备并采集品牌、型号、`const.ohos.fullname` 系统全称、分辨率与电池电量。

### 2. HarmonyOS NEXT 全套研发与自动化能力

- **`.hap` 原生应用安装与生命周期管理**：
  在远控工作台「应用管理」面板直接上传或向屏幕拖拽 `.hap` 安装包，Agent 自动推送至 `/data/local/tmp/` 并调用 `bm install -p` 完成安装与临时包清理；支持 `bm dump -a` 包列表检索、`aa start -b <bundle> -a EntryAbility` 一键拉起、`aa force-stop` 强停与 `bm uninstall` 卸载。
- **拖拽文件直传**：将任意测试文件拖拽到鸿蒙远控画面，自动推送至设备 `/data/local/tmp/Download/<safeName>`（也可通过 API 指定目标目录）。
- **`uitest dumpLayout` 统一 UI 控件树**：
  点击「UI 检查器」或启动自动化录制/回放时，Agent 自动执行 `uitest dumpLayout`，将 ArkUI 组件树（`id`、`text`、`type`、`description`、`bounds`、`clickable`、`scrollable` 等属性）实时转换为与 Android/iOS 完全同构的 `UINode` 树。这意味着 **纯血鸿蒙真机可直接参与跨平台 1 控 N 语义群控、Test Suite 回归与三级 AI 定位自愈**！
- **实时 `Hilog` 与交互式 `HDC Shell`**：
  打开底部调试坞，日志面板自动桥接 `hdc -t <udid> shell hilog` 彩色流式日志，终端面板自动进入交互式 `hdc shell` 并提供鸿蒙高频快捷命令芯片。

---

## 三、iOS 真机接入（纯 Go `usbmuxd` + `WDA`）

AeroTest 内置纯 Go 编写的 `usbmuxd` 多路复用套接字客户端，不依赖任何 `libimobiledevice` CGO 动态库即可在 **macOS** 与 **Linux** 节点机上稳定驱动 iPhone 与 iPad 真机。

### 1. 宿主机前置条件
- **macOS**：系统原生自带 `usbmuxd`（位于 `/var/run/usbmuxd`），插线即识别，无需额外安装守护进程。
- **Linux**：通过包管理器安装并启动 `usbmuxd` 服务（例如 Ubuntu/Debian 执行 `sudo apt install usbmuxd`）。

### 2. Developer Disk Image (`DDI`) 与 WebDriverAgent (`WDA`) 配置

iOS 真机实现跨应用全局画面投屏与 XCUITest 自动化触控，需要在设备上运行签名的 **WebDriverAgentRunner (`WDA`)**：

1. **挂载开发者镜像 (`DDI`)**：
   连接 Xcode 自动挂载，或通过 AeroTest 工作台 / REST API (`GET` / `POST /api/v1/devices/{serial}/ios/ddi`) 校验带 SHA-256 完整性保护的 DDI 挂载状态。
2. **编译并启动 `WDA`**：
   使用您的 Apple 开发者证书通过 Xcode 或 `xcodebuild` 在真机上启动 `WebDriverAgentRunner`（默认在设备端监听 `:8100` HTTP 控制端口与 `:9100` MJPEG 视频流端口）：
   ```bash
   xcodebuild -project WebDriverAgent.xcodeproj \
     -scheme WebDriverAgentRunner \
     -destination "id=<DEVICE_UDID>" \
     USE_PORT=8100 MJPEG_SERVER_PORT=9100 \
     test
   ```
3. **自动端口桥接与会话绑定**：
   AeroTest Agent 通过 `usbmuxd` 自动建立宿主机到 iOS 设备内部 `:8100` 与 `:9100` 端口的本地流式隧道（也可通过工作台或 `POST /api/v1/devices/{serial}/ios/wda` 自定义外部 WDA URL）：
   - **投屏链路**：优先读取 `:9100` 高帧率 MJPEG 流封装为 `0x07 FrameVideoJPEG`；若老款 iPhone（iOS 12–15）MJPEG 端口断流，**自动无缝回退至 8–12 FPS 自适应节流的 `GET /screenshot` 帧拉取**，确保远控永不黑屏。
   - **控制与检查器**：触控、滑动、Home/音量物理键、文本注入、`.ipa` 应用列表与实时 `XCUITest` 控件树抓取全部通过复用连接池高速完成。
   - **Safari / WKWebView 远程调试**：支持通过 `/api/v1/devices/{serial}/webviews` 探测 iOS WebKit Inspector 靶点并执行远程 JS 表达式求值。

---

## 四、常见排障 FAQ

### Q1：手机已插上电脑，但设备列表为空？
1. 检查使用的是否为「仅充电线」（换一根支持数据传输的线缆，观察手机是否弹出「传输文件 / USB 调试授权」提示）。
2. Android 设备在宿主机执行 `adb devices`，若显示 `unauthorized`，请解锁手机屏幕点击允许调试；鸿蒙 NEXT 设备执行 `hdc list targets` 检查是否为 `Connected`。
3. Docker 部署在 macOS/Windows 时，请确认已在宿主机执行 `adb -a nodaemon server start` 开启跨容器桥接监听。

### Q2：Android 投屏画面正常，但鼠标点击没有反应？
这通常发生在小米（HyperOS/MIUI）或 vivo 机型未开启「USB 调试（安全设置）/ USB 模拟点击」时。在 AeroTest v0.2.0 中，您只需点击一次屏幕，系统在捕获底层 `SecurityException` 后的 1 秒内就会**自动切换至 ADB Shell 触控自愈模式**，随后即可正常点击与滑动；若追求 60Hz 丝滑跟手的多点触控体验，建议在手机开发者选项中打开「USB 调试（安全设置）」。
