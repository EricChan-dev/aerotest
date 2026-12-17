# HarmonyOS NEXT 专项排障

AeroTest v1.2.1 原生支持纯血鸿蒙 **HarmonyOS NEXT**，完整覆盖实时投屏远控、`.hap` / `.hsp` 安装、控件树检视（`uitest`）、ArkWeb WebView CDP 调试、透明远程 HDC 隧道与实时 `hilog` 日志。本页汇总了鸿蒙真机接入与调试的高频排障方法。

---

## 1. `hdc` 驱动检测与环境变量配置

AeroTest 通过本机 `hdc`（HarmonyOS Device Connector）工具链与鸿蒙真机通信。如果插上手机后设备矩阵未显示，请按以下步骤检查：

### 第一步：运行 `aerotest doctor` 或检查 `hdc` 路径
```bash
which hdc
hdc -v
hdc list targets
```

- **提示 `hdc: command not found`**：
  - 安装 DevEco Studio 或独立 HarmonyOS Command Line Tools，将 `hdc` 所在目录加入系统 `PATH`：
    - macOS 典型路径：`/Applications/DevEco-Studio.app/Contents/sdk/default/openharmony/toolchains`
    - Windows 典型路径：`C:\Program Files\Huawei\DevEco Studio\sdk\default\openharmony\toolchains`
  - 配置完成后重启终端并重新运行 `aerotest doctor` 验证。

### 第二步：手机端 USB 调试授权
1. 在鸿蒙手机中进入 **设置 → 关于本机**，连续点击 **软件版本** 7 次开启开发者模式。
2. 进入 **设置 → 系统 → 开发者选项**，打开 **USB 调试**。
3. 插上数据线后，在手机弹窗中点击 **允许**（建议勾选始终允许此计算机调试）。
4. 若 `hdc list targets` 返回 `[Empty]`，检查数据线是否支持数据传输，并尝试重启 `hdc` 守护进程：
   ```bash
   hdc kill -r
   hdc list targets
   ```

---

## 2. 64 位 UDID 与签名描述文件预检

与 Android 不同，HarmonyOS NEXT 真机安装任何调试版 `.hap` / `.hsp` 应用都严格校验签名与设备 **64 位 UDID**。

### 获取真机 64 位 UDID
```bash
hdc shell bm get --udid
```

### 常见签名与预检失败场景
| 现象 / 报错关键字 | 根因说明 | 解决方法 |
| :--- | :--- | :--- |
| `error: failed to install bundle. code:9568289` / `signature verification failed` | 安装包未签名，或签名证书无效 | 使用 DevEco Studio 或签名工具对 `.hap`/`.hsp` 完成真机调试签名后再上传安装。 |
| `code:9568322` / `install failed due to grant request permissions failed` | 请求了受限权限（ACL）但签名描述文件未包含对应权限声明 | 在 AppGallery Connect 重新申请受限权限并更新 `.p7b` 描述文件后重签。 |
| `UDID not in profile` / `verify provision failed` | 当前真机的 64 位 UDID 未添加到调试描述文件（`.p7b`）中 | 用 `hdc shell bm get --udid` 复制 UDID，加入项目调试设备列表并重新生成描述文件重签。 |

::: tip 批量装包前先核对设备白名单
向多台鸿蒙真机批量分发 `.hap` 前，确保全部目标设备的 64 位 UDID 均已包含在同一份调试描述文件中，避免部分设备成功、部分设备因签名校验失败。
:::

---

## 3. `.hap` / `.hsp` 安装失败排查

### 多模块应用（含 `.hsp` 共享包）安装顺序
如果应用拆分为入口模块 `.hap` 与动态共享库 `.hsp`：
- 单独安装依赖 `.hsp` 的 `.hap` 会报错缺少依赖模块；
- 请将相关的 `.hap` 与 `.hsp` 一并安装，或使用包含完整模块的 `.app` 产物进行部署。

### 覆盖安装与版本冲突
- **错误提示版本降级或签名不一致**：先在设备矩阵或通过 `hdc uninstall <bundleName>` 卸载旧版应用，再重新安装目标版本。
- **安装超时或设备存储不足**：清理设备冗余测试包，确保剩余空间充足。

---

## 4. 帧队列堆积、画面停滞与连接恢复

### 现象与自愈机制
在 USB 链路短暂波动、屏幕分辨率切换或设备高负载时，可能出现投屏画面短暂定格或延迟升高：
1. **自动丢帧保低延迟**：AeroTest 鸿蒙画面通道采用最新帧优先策略，避免旧帧在缓冲队列中无限堆积造成操作“慢半拍”。
2. **断连防抖与单机恢复**：当底层 `hdc` 会话出现瞬态中断时，系统会先进行防抖缓冲；若确认通道不可用，会自动针对该单台鸿蒙设备重建推流与 `uitest` 会话，不干扰其他在线真机。
3. **手动快速复位**：如果设备刚经历系统升级或长时间休眠，可在远控画布右上角点击 **刷新会话**，或在主机终端检查 `hdc list targets` 是否仍在线。

---

## 5. ArkWeb WebView CDP 与远程 `hdc` 隧道排障

- **ArkWeb WebView 检视列表为空**：
  1. 确认被测鸿蒙应用已在 Debug 构建中开启 WebView 调试开关（`webview.WebviewController.setWebDebuggingAccess(true)`）。
  2. 确保应用正停留在已渲染 ArkWeb 页面的前台窗口，再刷新调试器。
- **使用透明远程 HDC 隧道连接远端鸿蒙真机**：
  ```bash
  aerotest connect <DEVICE_SERIAL> --target harmony_hdc
  ```
  如果隧道建立后本机 `hdc` 无法发现映射端口，请确认本机 `hdc` 版本与服务端主机版本一致，避免跨大版本协议不兼容。
