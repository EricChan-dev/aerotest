# 接入移动真机（Android · iOS · 纯血鸿蒙）

插上 USB 数据线即可在 **设备矩阵（`⌘1`）** 自动发现设备，无需手动配置繁琐的桥接服务。

![多平台真机矩阵](/screenshots/03-device-hub.png)

---

## Android（4.4 ~ 15+）

1. 在手机中开启 **开发者选项 → USB 调试**。
2. 插上 USB 数据线，在手机弹窗中勾选「一律允许使用这台计算机进行调试」。
3. 回到 AeroTest 设备矩阵，设备自动上线并展示实时画面。

::: tip 国产 ROM 触控权限提示（小米 / vivo / OPPO）
如果画面流畅但点击屏幕无响应，请额外打开以下系统开关：
- **小米 / 澎湃 OS**：开启「USB 调试（安全设置）」。
- **vivo / iQOO / OPPO / 一加**：开启「禁止权限监控」或允许模拟点击。
- 即使未开启，AeroTest 也会自动切换为兜底触控模式并在界面顶部提示。
:::

---

## iOS（iPhone / iPad 真机）

AeroTest 原生发现 USB 连接的 iOS 真机，兼容主流老机型与最新 iOS 系统，并在 macOS 上内置 **WDA 一键托管启动器**。

1. 用数据线连接 iPhone/iPad，在手机上点击「信任此电脑」。
2. iOS 16 及以上系统需在 **设置 → 隐私与安全性 → 开发者模式** 中打开开关并重启。
3. 在设备卡片上点击 **WDA 配置**：
   - **推荐（macOS 已装 Xcode）**：直接点击「使用本机 Xcode 一键托管启动 WDA」，完成后即可立即远控。
   - **自定义签名 / 远端 Mac**：可复制生成的启动命令手动运行，或在高级设置中填写自定义 WDA 地址。

::: info 为什么默认不显示附近未插线的 Wi-Fi iPhone？
为了避免办公室附近通过 macOS 互通感知到的个人手机误入真机池，AeroTest 默认只展示真实 USB 插入的 iOS 设备。如确需纳管 Wi-Fi 配对设备，可设置环境变量 `AEROTEST_IOS_INCLUDE_WIFI_PAIRED=true`。
:::

---

## 纯血鸿蒙 HarmonyOS NEXT（`hdc`）

1. 在鸿蒙手机上开启 **开发者选项 → USB 调试**。
2. 确保本机已安装 `hdc` 工具并在 `PATH` 中，插上 USB 线并授权调试。
3. AeroTest 自动识别设备并提供完整能力：
   - 实时画面远控与触控/物理按键输入
   - `.hap` / `.hsp` 应用安装与启动
   - 控件树检视（`uitest`）与语义录制
   - ArkWeb WebView CDP 检视、浏览器级 F12 调试及 AI/MCP H5 自动化
   - 透明远程 HDC 端口隧道（`aerotest connect <udid> --target harmony_hdc`）
   - 实时 `hilog` 日志与 `hdc shell` 终端

---

## 常见问题速查

| 现象 | 排查方式 |
| :--- | :--- |
| 插线后列表未出现设备 | 确认数据线支持数据传输，重新插拔并在手机端点击「信任/允许调试」 |
| 金融或密码页黑屏 | 应用启用了防截屏保护（`FLAG_SECURE`），详见 [金融与高安全测试](/zh/guide/financial-security) |
| 老旧 Android 4.4–6.0 无法流畅投屏 | 系统会自动降级为兼容截屏流模式，无需手动配置 |
