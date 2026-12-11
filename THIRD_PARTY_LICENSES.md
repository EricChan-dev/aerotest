# Third-Party Open Source Licenses

AeroTest Core is licensed under the **Apache License 2.0**. All core scheduling, device agent runtime, protocol codecs, server relay, and web UI are written independently from scratch with **zero AGPL/GPL dependencies**.

AeroTest interacts with or embeds the following permissive open-source components:

| Component | Upstream Repository | License | Usage in AeroTest |
| :--- | :--- | :--- | :--- |
| **scrcpy (`scrcpy-server`)** | https://github.com/Genymobile/scrcpy | Apache-2.0 | Pushed to Android device `/data/local/tmp` for H.264 screen encoding and input injection |
| **Android Platform Tools (`adb`)** | https://developer.android.com/tools/releases/platform-tools | Apache-2.0 | Host Android Debug Bridge daemon (`127.0.0.1:5037`) |
| **modernc.org/sqlite** | https://gitlab.com/cznic/sqlite | BSD-3-Clause | Pure-Go CGO-free SQLite database driver |
| **jackc/pgx/v5** | https://github.com/jackc/pgx | MIT | Pure-Go CGO-free PostgreSQL database driver for enterprise HA deployments |
| **redis/go-redis/v9** | https://github.com/redis/go-redis | BSD-2-Clause | Pure-Go Redis client for multi-replica distributed lease locks and cluster pub/sub |
| **gopkg.in/yaml.v3** | https://github.com/go-yaml/yaml | MIT / Apache-2.0 | Pure-Go YAML parser and encoder for automation project bundle import/export |
| **pion/webrtc/v4** | https://github.com/pion/webrtc | MIT | Pure-Go WebRTC H.264 and DataChannel low-latency media engine |
| **coder/websocket** | https://github.com/coder/websocket | ISC | Go WebSocket client and server transport |
| **JMuxer** | https://github.com/samirkumardas/jmuxer | MIT | Fallback MSE H.264 video player on non-secure HTTP origins |
| **React / Tailwind CSS / Lucide** | Various | MIT / ISC | Web studio frontend framework and UI primitives |
