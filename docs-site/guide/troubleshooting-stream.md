# Streaming, Black Screen & Reverse Proxy Troubleshooting

Use this guide if an online device displays a persistent black screen, lags over the network, or fails to open remote control streams behind an HTTPS reverse proxy (Nginx / Caddy).

---

## 1. Distinguish `FLAG_SECURE` Black Screens from Stream Failures

| Indicator | Protected Password / Payment Screen (`FLAG_SECURE`) | Video Stream / Network Failure |
| :--- | :--- | :--- |
| **Where it happens** | Only on login, PIN keypad, or payment pages; returns to normal immediately on the home screen | Black screen everywhere, including the launcher / home screen |
| **UI Tree & Touch** | UI hierarchy and touch events still work; AeroTest renders a **1:1 Interactive Overlay** | Frame rate stays at 0 fps; reconnect banner may appear |
| **Quick Verification** | `adb -s <serial> exec-out screencap -p > test.png` also produces a black image | `screencap` captures the normal screen |

### 1:1 Interactive Simulated Overlay for Protected Black Screens
When AeroTest detects an Android `FLAG_SECURE` window, it automatically inspects the live UI hierarchy and draws a **1:1 transparent clickable overlay** (including numeric keypads and confirm buttons) directly over the black canvas with a clear status indicator.
- You can toggle this overlay on or off in **Workbench Settings**.
- For ultra-strict banking pages that also block the accessibility tree, AeroTest displays a clear notice for physical confirmation. For SIT/UAT automation, disabling `FLAG_SECURE` in non-production test build variants is recommended (see [Financial App Testing](/guide/financial-security)).

---

## 2. Browser Autoplay Policy & Frontend Black-Screen Watchdog

Modern browsers (Chrome, Edge, Safari) may pause video decoding when a tab returns from background or loads without a user gesture, leaving bytes flowing while the canvas stays frozen or black.

- **Built-in Black-Screen Watchdog**: The AeroTest frontend continuously monitors decoded frame timestamps. If packets arrive without rendered frames or playback is suspended by the browser, the watchdog automatically resumes playback, rebuilds the decoder cleanly, and requests a fresh IDR keyframe from the server.
- **Quick Manual Checks**:
  1. Click once inside the canvas (satisfies browser user-gesture requirements) or click **Refresh Stream** in the top-right toolbar.
  2. Ensure browser hardware acceleration is enabled (`chrome://settings/system` in Chrome).
  3. Check whether ad-blocking or privacy extensions are blocking binary WebSockets or Blob URLs.

---

## 3. Automatic Compatible Stream Fallback on Plain HTTP LAN

In `Team` LAN sharing mode, accessing AeroTest via `http://<LAN-IP>:8080` (non-`localhost`, non-HTTPS) runs outside a browser Secure Context:
- The browser **WebCodecs API** (`VideoDecoder`) is only exposed in Secure Contexts (`https://`, `http://localhost`, or `http://127.0.0.1`).
- **Seamless Automatic Fallback**: When AeroTest detects a plain HTTP LAN origin, it automatically falls back to a compatible streaming decoder so teammates can view and control devices immediately without setting up self-signed certificates.
- **For Peak 60fps Hardware Decoding**: Put AeroTest behind an HTTPS reverse proxy (Nginx or Caddy) to unlock full WebCodecs hardware decoding and WebRTC P2P transport.

---

## 4. Nginx & Caddy HTTPS Reverse Proxy Configuration

If remote control fails behind HTTPS with **Mixed Content** errors in the browser Console or WebSocket handshakes returning `400` / `502` / `504`, verify that your proxy forwards `Upgrade` and `Connection` headers, disables buffering, and allows long-lived connections.

### Recommended Nginx Configuration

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

    # Allow large APK / IPA / HAP uploads
    client_max_body_size 2048m;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;

        # Required: WebSocket upgrade headers (stream, logs, shell, tunnel, events)
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;

        # Preserve original Host and scheme
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        # Disable buffering for sub-40ms binary streams and SSE
        proxy_buffering off;
        proxy_request_buffering off;

        # Keep long-lived remote control and diagnostics sessions open
        proxy_read_timeout 3600s;
        proxy_send_timeout 3600s;
    }
}
```

### Recommended Caddy Configuration

Caddy forwards WebSockets and SSE natively with minimal configuration:

```text
aerotest.internal.example.com {
    reverse_proxy 127.0.0.1:8080 {
        flush_interval -1
    }
}
```

### Proxy Verification Checklist
1. Open Browser DevTools → **Network → WS**, open a remote control session, and verify `/api/v1/sessions/{id}/stream` and `/api/v1/events` return **`101 Switching Protocols`**.
2. Confirm no corporate WAF or gateway truncates long-lived WebSocket connections or caps binary frame sizes.
3. Ensure static assets and API/WebSocket endpoints share the same `https://` origin.

---

## 5. Reducing Stream Lag & Frame Drops

| Common Cause | Recommended Fix |
| :--- | :--- |
| **Wi-Fi jitter on the device host** | Connect the machine hosting physical USB devices over **Gigabit Ethernet**; lower bitrate/resolution in the canvas toolbar if needed. |
| **USB controller saturation** | Limit each USB host controller to 6–8 high-fps streaming devices; expand with PCIe USB cards or distribute across multiple lab nodes. |
| **Legacy Android 4.4–6.0 devices** | Older chipsets without stable H.264 encoders automatically fall back to a compatible screenshot stream mode. |
| **Device thermal throttling** | Monitor battery temperature in Device Hub; approaching `42°C` triggers CPU/encoder throttling — improve airflow or enable over-temperature protection. |
