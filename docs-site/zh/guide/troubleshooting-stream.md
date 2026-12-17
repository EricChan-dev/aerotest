# 投屏黑屏、卡顿与局域网/HTTPS 反代排障

当设备在线但画面持续黑屏、延迟偏高、或在公司内网通过 Nginx / Caddy 反代访问时无法建立远控流，请按本页逐项排查。

---

## 1. 先区分「密码/支付页黑屏」还是「推流故障黑屏」

| 对比特征 | 密码/支付页防截屏黑屏（`FLAG_SECURE`） | 推流/编码/网络故障黑屏 |
| :--- | :--- | :--- |
| **出现范围** | 仅在登录、密码键盘、银行转账等敏感页面变黑，切回桌面或普通页面立刻恢复 | 进入桌面或任何普通页面均一直黑屏 |
| **控件与触控** | 控件树正常获取，点击滑动生效；AeroTest 自动弹出 **1:1 模拟交互盖板** | 画面无帧率波动，可能伴随重连提示 |
| **快速验证** | `adb -s <serial> exec-out screencap -p > test.png` 截出同样为黑图 | `screencap` 可截出正常画面 |

### 密码黑屏页的 1:1 模拟盖板说明
当检测到 Android `FLAG_SECURE` 安全窗口时，AeroTest 会自动读取实时控件树，在黑屏画布上方生成 **1:1 透明可点击模拟控件盖板**（含数字键盘与确认按钮）并显示醒目状态栏，避免误判为推流故障。
- 可在 **工作台设置** 中按需开关该模拟盖板；
- 如遇极严格金融页连无障碍控件树也被屏蔽，界面会提示需在真机现场点击；长期测试建议在 SIT/UAT 测试构建变体中关闭 `FLAG_SECURE`，详见 [金融与高安全测试](/zh/guide/financial-security)。

---

## 2. 浏览器自动播放策略与前端黑屏看门狗

现代浏览器（Chrome / Edge / Safari）在标签页后台切换或首次无手势交互时，可能会暂停视频解码器的自动播放，表现为「数据流正常在跑，但画面定格或黑屏」。

- **AeroTest 前端黑屏看门狗**：客户端内置看门狗持续监测解码帧率与渲染时间戳。一旦发现长时间只收流不出画面或播放被浏览器挂起，会自动尝试唤醒播放并无感重建解码器、请求服务端下发新关键帧（IDR）。
- **手动快速排查**：
  1. 轻点一下画布区域（向浏览器提供用户交互手势）或点击画布右上角 **刷新画面**。
  2. 确认浏览器开启了硬件加速（Chrome 访问 `chrome://settings/system`）。
  3. 排查浏览器扩展（如部分广告拦截/隐私插件）是否拦截了 WebSocket 或二进制 Blob。

---

## 3. 局域网明文 HTTP 兼容流自动回退

在局域网 `Team` 共享模式下，如果通过 `http://<局域网IP>:8080`（非 `localhost` 且非 HTTPS）访问工作台：
- 浏览器的 **WebCodecs API**（`VideoDecoder`）仅在安全上下文（`https://` 或 `http://localhost` / `http://127.0.0.1`）中可用；
- **AeroTest 自动兼容回退**：当检测到局域网明文 HTTP 非安全上下文时，前端会自动无缝回退至兼容解码流，确保局域网内任意成员开箱即可看到实时画面，无需强制配置自签名证书；
- **追求极致低延迟与高帧率（60fps 硬件解码）**：推荐通过 Nginx / Caddy 配置 HTTPS 域名访问，自动启用完整的 WebCodecs 硬件加速与 WebRTC 通道。

---

## 4. Nginx 与 Caddy HTTPS 反向代理配置

如果通过 HTTPS 域名访问工作台时出现 **远控连接失败**、**控制台报 `Mixed Content`** 或 **WebSocket 握手返回 `400`/`502`/`504`**，通常是反向代理未正确透传 `Upgrade` / `Connection` 头部或超时时间过短。

### Nginx 标准反代配置示例

```nginx
map $http_upgrade $connection_upgrade {
    default upgrade;
    ''      close;
}

server {
    listen 443 ssl http2;
    server_name aerotest.internal.example.com;

    ssl_certificate     /etc/nginx/certs/aerotest.crt;
    ssl_certificate_key /etc/nginx/certs/aerotest.key;

    # 允许上传大型 APK / IPA / HAP 安装包
    client_max_body_size 2048m;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;

        # 必须：透传 WebSocket 升级头（远控流、日志、终端、隧道、事件总线）
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;

        # 透传真实 Host 与协议，避免重定向或鉴权异常
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        # 关闭缓冲，保证 60fps 二进制流与 SSE 事件零积压
        proxy_buffering off;
        proxy_request_buffering off;

        # 长连接超时调大，避免远控或诊断实验室静默断开
        proxy_read_timeout 3600s;
        proxy_send_timeout 3600s;
    }
}
```

### Caddy 标准反代配置示例

Caddy 原生自动透传 WebSocket 与 SSE 并且默认禁用流缓冲，配置极为简洁：

```text
aerotest.internal.example.com {
    reverse_proxy 127.0.0.1:8080 {
        flush_interval -1
    }
}
```

### 反代连通性自检清单
1. 打开浏览器 DevTools → **Network → WS**，进入真机远控页，确认 `/api/v1/sessions/{id}/stream` 与 `/api/v1/events` 的 HTTP 状态码为 **`101 Switching Protocols`**。
2. 确认没有网关/WAF 截断长连接或限制单连接二进制帧大小。
3. 企业多节点部署时，确认负载均衡器已开启 WebSocket 支持，且静态资源与 API 共用同一域名与协议（`https://` + `wss://`）。

---

## 5. 画面卡顿、掉帧与清晰度优化

| 常见原因 | 排查与优化方式 |
| :--- | :--- |
| **局域网 Wi-Fi 抖动或带宽受限** | 宿主机（连接真机的电脑/机柜）优先使用 **千兆有线网口**；在远控工具栏适当调低码率或分辨率档位。 |
| **单主机挂载过多真机导致 USB 带宽拥堵** | 单个 USB 控制器建议挂载不超过 6~8 台高帧率推流真机；超过规模请拆分到多块 PCIe USB 扩展卡或采用分布式多节点架构。 |
| **老旧 Android 4.4–6.0 设备** | 部分极老旧机型缺少稳定的硬件 H.264 编码器，AeroTest 会自动降级为兼容截屏流模式以保障可用性。 |
| **设备机身过热降频** | 在设备矩阵观察电池温度，当温度接近 `42°C` 时设备 CPU/编码器会触发热降频；请改善散热或开启超温保护策略。 |
