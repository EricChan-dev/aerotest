# AeroTest M1-A（Monorepo 基建与跨语言协议契约层）实施计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 初始化 AeroTest Monorepo 工程底座（`go.work` + `pnpm-workspace` + Apache-2.0 合规声明 + `Makefile`），并完成 `packages/protocol` 跨语言（Go 与 TypeScript）控制信令模型、传输层抽象接口及 12 字节二进制媒体/触控帧编解码器的 TDD 开发与跨语言字节级一致性测试。

**Architecture:** 采用 `go.work` 组织 `packages/protocol/go`、`apps/agent`、`apps/server` 三个独立 Go 模块，同时使用 `pnpm-workspace.yaml`（锁定 `pnpm@9.15.9` 兼容 Node 20/22/24）组织 `packages/protocol/ts` 与前端工作区。协议层保持零外部业务依赖，通过统一的 12-Byte Big-Endian 二进制帧头与 Golden Hex Vectors 保证 Go 后端与浏览器 TypeScript 解码器字节级 100% 互通。

**Tech Stack:** Go 1.23+ (`go.work`, `encoding/binary`, `encoding/json`), Node.js 20+ (`pnpm@9.15.9`), TypeScript 5.7+, Vitest 2.1+, GNU Make.

---

## 文件结构映射（File Structure）

| 文件路径 | 职责说明 |
| :--- | :--- |
| `.gitignore` | 忽略构建产物、`node_modules`、本地 SQLite 数据、前端 `dist` 与临时缓存 |
| `LICENSE` | Apache License 2.0 标准开源协议文本 |
| `THIRD_PARTY_LICENSES.md` | 第三方底层工具与开源组件（`scrcpy-server`、`adb`、`modernc.org/sqlite`、`jmuxer` 等）合规声明 |
| `package.json` | 前端根 Workspace 配置，固定 `packageManager: pnpm@9.15.9` 与全仓构建/测试脚本 |
| `pnpm-workspace.yaml` | 声明 `packages/protocol/ts` 与 `apps/web` 工作区包 |
| `go.work` | 声明 `./packages/protocol/go`、`./apps/agent`、`./apps/server` 三个 Go 模块工作区 |
| `packages/protocol/go/go.mod` | Go 协议层模块定义（零第三方依赖） |
| `apps/agent/go.mod` | Go Agent 模块初始化骨架 |
| `apps/server/go.mod` | Go Server 模块初始化骨架 |
| `Makefile` | 全仓统一命令入口（`make test`、`make test-go`、`make test-ts`、`make typecheck`） |
| `packages/protocol/go/device.go` | 设备快照、Agent 节点信息、会话租约结构与三档画质预设解析 |
| `packages/protocol/go/device_test.go` | 画质预设与设备状态模型单元测试 |
| `packages/protocol/go/control.go` | Server ↔ Agent 控制信令 JSON Envelope 与强类型 Payload 编解码 |
| `packages/protocol/go/control_test.go` | 控制信令序列化与泛型解包单元测试 |
| `packages/protocol/go/transport.go` | `StreamSession`、`AgentBridge`（支持单二进制合体与独立 WS）、`StreamTransport` 接口契约 |
| `packages/protocol/go/frame.go` | 12-Byte Big-Endian 二进制上行媒体帧（`0x01..0x06`）与下行控制帧（`0x10..0x17`）编解码器 |
| `packages/protocol/go/frame_test.go` | 全帧类型编解码、异常残包拦截与跨语言 Golden Hex Vectors 单元测试 |
| `packages/protocol/ts/package.json` | `@aerotest/protocol` 包配置（含 `vitest` 与 `typescript`） |
| `packages/protocol/ts/tsconfig.json` | TypeScript 严格模式编译配置 |
| `packages/protocol/ts/src/types.ts` | 前端与协议共用的设备、鉴权模式、全局事件流与帧类型枚举/接口定义 |
| `packages/protocol/ts/src/frameCodec.ts` | 基于 `DataView` 的 12-Byte Big-Endian 二进制帧编解码实现 |
| `packages/protocol/ts/src/frameCodec.test.ts` | 与 Go 端完全对齐的 Golden Hex Vectors 测试及全帧类型双向测试 |
| `packages/protocol/ts/src/index.ts` | `@aerotest/protocol` 统一导出入口 |

---

### Task 1: 初始化 Monorepo 工程骨架与 Apache-2.0 合规基建

**Files:**
- Create: `.gitignore`
- Create: `LICENSE`
- Create: `THIRD_PARTY_LICENSES.md`
- Create: `package.json`
- Create: `pnpm-workspace.yaml`
- Create: `packages/protocol/go/go.mod`
- Create: `apps/agent/go.mod`
- Create: `apps/server/go.mod`
- Create: `go.work`
- Create: `Makefile`

- [ ] **Step 1: 创建 `.gitignore`、Apache-2.0 `LICENSE` 与 `THIRD_PARTY_LICENSES.md`**

创建 `.gitignore`：
```gitignore
# Binaries & Build Outputs
bin/
dist/
*.exe
*.dll
*.so
*.dylib
*.test
*.out
coverage.txt

# Node / Frontend
node_modules/
.pnpm-store/
apps/web/dist/
packages/protocol/ts/dist/

# Runtime Data & Local Cache
.aerotest/
data/
*.db
*.db-shm
*.db-wal

# OS & Editor
.DS_Store
.idea/
.vscode/
```

创建 `LICENSE`（Apache-2.0 标准全文）：
```text
                                 Apache License
                           Version 2.0, January 2004
                        http://www.apache.org/licenses/

   TERMS AND CONDITIONS FOR USE, REPRODUCTION, AND DISTRIBUTION

   1. Definitions.

      "License" shall mean the terms and conditions for use, reproduction,
      and distribution as defined by Sections 1 through 9 of this document.

      "Licensor" shall mean the copyright owner or entity authorized by
      the copyright owner that is granting the License.

      "Legal Entity" shall mean the union of the acting entity and all
      other entities that control, are controlled by, or are under common
      control with that entity. For the purposes of this definition,
      "control" means (i) the power, direct or indirect, to cause the
      direction or management of such entity, whether by contract or
      otherwise, or (ii) ownership of fifty percent (50%) or more of the
      outstanding shares, or (iii) beneficial ownership of such entity.

      "You" (or "Your") shall mean an individual or Legal Entity
      exercising permissions granted by this License.

      "Source" form shall mean the preferred form for making modifications,
      including but not limited to software source code, documentation
      source, and configuration files.

      "Object" form shall mean any form resulting from mechanical
      transformation or translation of a Source form, including but
      not limited to compiled object code, generated documentation,
      and conversions to other media types.

      "Work" shall mean the work of authorship, whether in Source or
      Object form, made available under the License, as indicated by a
      copyright notice that is included in or attached to the work
      (an example is provided in the Appendix below).

      "Derivative Works" shall mean any work, whether in Source or Object
      form, that is based on (or derived from) the Work and for which the
      editorial revisions, annotations, elaborations, or other modifications
      represent, as a whole, an original work of authorship. For the purposes
      of this License, Derivative Works shall not include works that remain
      separable from, or merely link (or bind by name) to the interfaces of,
      the Work and Derivative Works thereof.

      "Contribution" shall mean any work of authorship, including
      the original version of the Work and any modifications or additions
      to that Work or Derivative Works thereof, that is intentionally
      submitted to Licensor for inclusion in the Work by the copyright owner
      or by an individual or Legal Entity authorized to submit on behalf of
      the copyright owner. For the purposes of this definition, "submitted"
      means any form of electronic, verbal, or written communication sent
      to the Licensor or its representatives, including but not limited to
      communication on electronic mailing lists, source code control systems,
      and issue tracking systems that are managed by, or on behalf of, the
      Licensor for the purpose of discussing and improving the Work, but
      excluding communication that is conspicuously marked or otherwise
      designated in writing by the copyright owner as "Not a Contribution."

      "Contributor" shall mean Licensor and any individual or Legal Entity
      on behalf of whom a Contribution has been received by Licensor and
      subsequently incorporated within the Work.

   2. Grant of Copyright License. Subject to the terms and conditions of
      this License, each Contributor hereby grants to You a perpetual,
      worldwide, non-exclusive, no-charge, royalty-free, irrevocable
      copyright license to reproduce, prepare Derivative Works of,
      publicly display, publicly perform, sublicense, and distribute the
      Work and such Derivative Works in Source or Object form.

   3. Grant of Patent License. Subject to the terms and conditions of
      this License, each Contributor hereby grants to You a perpetual,
      worldwide, non-exclusive, no-charge, royalty-free, irrevocable
      (except as stated in this section) patent license to make, have made,
      use, offer to sell, sell, import, and otherwise transfer the Work,
      where such license applies only to those patent claims licensable
      by such Contributor that are necessarily infringed by their
      Contribution(s) alone or by combination of their Contribution(s)
      with the Work to which such Contribution(s) was submitted. If You
      institute patent litigation against any entity (including a
      cross-claim or counterclaim in a lawsuit) alleging that the Work
      or a Contribution incorporated within the Work constitutes direct
      or contributory patent infringement, then any patent licenses
      granted to You under this License for that Work shall terminate
      as of the date such litigation is filed.

   4. Redistribution. You may reproduce and distribute copies of the
      Work or Derivative Works thereof in any medium, with or without
      modifications, and in Source or Object form, provided that You
      meet the following conditions:

      (a) You must give any other recipients of the Work or
          Derivative Works a copy of this License; and

      (b) You must cause any modified files to carry prominent notices
          stating that You changed the files; and

      (c) You must retain, in the Source form of any Derivative Works
          that You distribute, all copyright, patent, trademark, and
          attribution notices from the Source form of the Work,
          excluding those notices that do not pertain to any part of
          the Derivative Works; and

      (d) If the Work includes a "NOTICE" text file as part of its
          distribution, then any Derivative Works that You distribute must
          include a readable copy of the attribution notices contained
          within such NOTICE file, excluding those notices that do not
          pertain to any part of the Derivative Works, in at least one
          of the following places: within a NOTICE text file distributed
          as part of the Derivative Works; within the Source form or
          documentation, if provided along with the Derivative Works; or,
          within a display generated by the Derivative Works, if and
          wherever such third-party notices normally appear. The contents
          of the NOTICE file are for informational purposes only and
          do not modify the License. You may add Your own attribution
          notices within Derivative Works that You distribute, alongside
          or as an addendum to the NOTICE text from the Work, provided
          that such additional attribution notices cannot be construed
          as modifying the License.

      You may add Your own copyright statement to Your modifications and
      may provide additional or different license terms and conditions
      for use, reproduction, or distribution of Your modifications, or
      for any such Derivative Works as a whole, provided Your use,
      reproduction, and distribution of the Work otherwise complies with
      the conditions stated in this License.

   5. Submission of Contributions. Unless You explicitly state otherwise,
      any Contribution intentionally submitted for inclusion in the Work
      by You to the Licensor shall be under the terms and conditions of
      this License, without any additional terms or conditions.
      Notwithstanding the above, nothing herein shall supersede or modify
      the terms of any separate license agreement you may have executed
      with Licensor regarding such Contributions.

   6. Trademarks. This License does not grant permission to use the trade
      names, trademarks, service marks, or product names of the Licensor,
      except as required for reasonable and customary use in describing the
      origin of the Work and reproducing the content of the NOTICE file.

   7. Disclaimer of Warranty. Unless required by applicable law or
      agreed to in writing, Licensor provides the Work (and each
      Contributor provides its Contributions) on an "AS IS" BASIS,
      WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or
      implied, including, without limitation, any warranties or conditions
      of TITLE, NON-INFRINGEMENT, MERCHANTABILITY, or FITNESS FOR A
      PARTICULAR PURPOSE. You are responsible for determining the
      appropriateness of using or redistributing the Work and assume any
      risks associated with Your exercise of permissions under this License.

   8. Limitation of Liability. In no event and under no legal theory,
      whether in tort (including negligence), contract, or otherwise,
      unless required by applicable law (such as deliberate and grossly
      negligent acts) or agreed to in writing, shall any Contributor be
      liable to You for damages, including any direct, indirect, special,
      incidental, or consequential damages of any character arising as a
      result of this License or out of the use or inability to use the
      Work (including but not limited to damages for loss of goodwill,
      work stoppage, computer failure or malfunction, or any and all
      other commercial damages or losses), even if such Contributor
      has been advised of the possibility of such damages.

   9. Accepting Warranty or Additional Liability. While redistributing
      the Work or Derivative Works thereof, You may choose to offer,
      and charge a fee for, acceptance of support, warranty, indemnity,
      or other liability obligations and/or rights consistent with this
      License. However, in accepting such obligations, You may act only
      on Your own behalf and on Your sole responsibility, not on behalf
      of any other Contributor, and only if You agree to indemnify,
      defend, and hold each Contributor harmless for any liability
      incurred by, or claims asserted against, such Contributor by reason
      of your accepting any such warranty or additional liability.

   END OF TERMS AND CONDITIONS

   Copyright 2026 AeroTest Contributors

   Licensed under the Apache License, Version 2.0 (the "License");
   you may not use this file except in compliance with the License.
   You may obtain a copy of the License at

       http://www.apache.org/licenses/LICENSE-2.0

   Unless required by applicable law or agreed to in writing, software
   distributed under the License is distributed on an "AS IS" BASIS,
   WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
   See the License for the specific language governing permissions and
   limitations under the License.
```

创建 `THIRD_PARTY_LICENSES.md`：
```markdown
# Third-Party Open Source Licenses

AeroTest Core is licensed under the **Apache License 2.0**. All core scheduling, device agent runtime, protocol codecs, server relay, and web UI are written independently from scratch with **zero AGPL/GPL dependencies**.

AeroTest interacts with or embeds the following permissive open-source components:

| Component | Upstream Repository | License | Usage in AeroTest |
| :--- | :--- | :--- | :--- |
| **scrcpy (`scrcpy-server`)** | https://github.com/Genymobile/scrcpy | Apache-2.0 | Pushed to Android device `/data/local/tmp` for H.264 screen encoding and input injection |
| **Android Platform Tools (`adb`)** | https://developer.android.com/tools/releases/platform-tools | Apache-2.0 | Host Android Debug Bridge daemon (`127.0.0.1:5037`) |
| **modernc.org/sqlite** | https://gitlab.com/cznic/sqlite | BSD-3-Clause | Pure-Go CGO-free SQLite database driver |
| **coder/websocket** | https://github.com/coder/websocket | ISC | Go WebSocket client and server transport |
| **JMuxer** | https://github.com/samirkumardas/jmuxer | MIT | Fallback MSE H.264 video player on non-secure HTTP origins |
| **React / Tailwind CSS / Lucide** | Various | MIT / ISC | Web studio frontend framework and UI primitives |
```

- [ ] **Step 2: 创建 Go Workspace (`go.work`) 及三个模块的 `go.mod`**

创建 `packages/protocol/go/go.mod`：
```gomod
module github.com/EricChan-dev/aerotest/packages/protocol

go 1.23.0
```

创建 `apps/agent/go.mod`：
```gomod
module github.com/EricChan-dev/aerotest/apps/agent

go 1.23.0
```

创建 `apps/server/go.mod`：
```gomod
module github.com/EricChan-dev/aerotest/apps/server

go 1.23.0
```

创建 `go.work`：
```gowork
go 1.23.0

use (
	./apps/agent
	./apps/server
	./packages/protocol/go
)
```

- [ ] **Step 3: 创建前端 Workspace (`package.json`、`pnpm-workspace.yaml`) 与 `Makefile`**

创建 `package.json`：
```json
{
  "name": "aerotest-monorepo",
  "private": true,
  "packageManager": "pnpm@9.15.9",
  "engines": {
    "node": ">=20.0.0"
  },
  "scripts": {
    "test": "pnpm -r test",
    "typecheck": "pnpm -r typecheck",
    "build": "pnpm -r build"
  }
}
```

创建 `pnpm-workspace.yaml`：
```yaml
packages:
  - "packages/protocol/ts"
  - "apps/web"
```

创建 `Makefile`：
```makefile
.PHONY: test test-go test-ts typecheck clean

test: test-go test-ts typecheck

test-go:
	go test -race -v ./packages/protocol/go/...

test-ts:
	pnpm --filter @aerotest/protocol test

typecheck:
	pnpm --filter @aerotest/protocol typecheck

clean:
	rm -rf bin dist packages/protocol/ts/dist apps/web/dist
```

- [ ] **Step 4: 验证 Go Workspace 与 Corepack `pnpm@9.15.9` 环境正常识别**

Run: `go env GOWORK && pnpm --version`
Expected: 输出路径指向当前仓库的 `go.work`，且 `pnpm --version` 输出 `9.15.9`（无 Node 版本报错）。

- [ ] **Step 5: 提交基建初始化 Commit**

```bash
git add .gitignore LICENSE THIRD_PARTY_LICENSES.md package.json pnpm-workspace.yaml go.work packages/protocol/go/go.mod apps/agent/go.mod apps/server/go.mod Makefile
git commit -m "chore: initialize AeroTest monorepo workspace and Apache-2.0 licensing"
```

---

### Task 2: 实现 Go 协议层设备模型、控制信令与双模传输接口 (`packages/protocol/go`)

**Files:**
- Create: `packages/protocol/go/device_test.go`
- Create: `packages/protocol/go/control_test.go`
- Create: `packages/protocol/go/device.go`
- Create: `packages/protocol/go/control.go`
- Create: `packages/protocol/go/transport.go`

- [ ] **Step 1: 编写设备模型与画质预设的失败单测 (`packages/protocol/go/device_test.go`)**

```go
package protocol_test

import (
	"testing"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

func TestResolveQualityPreset(t *testing.T) {
	tests := []struct {
		name        string
		preset      protocol.QualityPresetName
		wantMaxSize uint16
		wantBitRate uint32
		wantMaxFPS  uint16
	}{
		{
			name:        "fluent 540p",
			preset:      protocol.QualityFluent,
			wantMaxSize: 544, // 16-pixel macroblock aligned near 540p
			wantBitRate: 1_500_000,
			wantMaxFPS:  30,
		},
		{
			name:        "hd 720p",
			preset:      protocol.QualityHD,
			wantMaxSize: 720, // 720 % 16 == 0
			wantBitRate: 3_000_000,
			wantMaxFPS:  60,
		},
		{
			name:        "original 1080p",
			preset:      protocol.QualityOriginal,
			wantMaxSize: 1088, // 16-pixel macroblock aligned near 1080p
			wantBitRate: 6_000_000,
			wantMaxFPS:  60,
		},
		{
			name:        "unknown defaults to hd",
			preset:      protocol.QualityPresetName("invalid"),
			wantMaxSize: 720,
			wantBitRate: 3_000_000,
			wantMaxFPS:  60,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := protocol.ResolveQualityPreset(tc.preset)
			if cfg.MaxSize != tc.wantMaxSize || cfg.BitRate != tc.wantBitRate || cfg.MaxFPS != tc.wantMaxFPS {
				t.Fatalf("ResolveQualityPreset(%q) = %+v, want maxSize=%d bitRate=%d maxFPS=%d",
					tc.preset, cfg, tc.wantMaxSize, tc.wantBitRate, tc.wantMaxFPS)
			}
			if cfg.MaxSize%16 != 0 {
				t.Fatalf("MaxSize %d must be divisible by 16 for hardware H.264 macroblock alignment", cfg.MaxSize)
			}
		})
	}
}

func TestAlignMacroblock16(t *testing.T) {
	if got := protocol.AlignMacroblock16(1080); got != 1072 {
		t.Fatalf("AlignMacroblock16(1080) = %d, want 1072", got)
	}
	if got := protocol.AlignMacroblock16(1440); got != 1440 {
		t.Fatalf("AlignMacroblock16(1440) = %d, want 1440", got)
	}
	if got := protocol.AlignMacroblock16(100); got != 128 {
		t.Fatalf("AlignMacroblock16(100) = %d, want minimum 128", got)
	}
}
```

- [ ] **Step 2: 编写控制信令 Envelope 的失败单测 (`packages/protocol/go/control_test.go`)**

```go
package protocol_test

import (
	"encoding/json"
	"testing"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

func TestControlEnvelopeRoundTrip(t *testing.T) {
	startReq := protocol.SessionStartPayload{
		SessionID: "ses_01JTEST",
		Serial:    "Qin2Pro1911000823",
		MaxSize:   720,
		BitRate:   3_000_000,
		MaxFPS:    60,
	}

	env, err := protocol.NewControlEnvelope(protocol.CtrlSessionStart, "req_1001", 1765363200000, startReq)
	if err != nil {
		t.Fatalf("NewControlEnvelope failed: %v", err)
	}

	raw, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	var decodedEnv protocol.ControlEnvelope
	if err := json.Unmarshal(raw, &decodedEnv); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}

	if decodedEnv.Type != protocol.CtrlSessionStart || decodedEnv.ReqID != "req_1001" {
		t.Fatalf("unexpected envelope metadata: %+v", decodedEnv)
	}

	gotPayload, err := protocol.DecodeControlPayload[protocol.SessionStartPayload](decodedEnv)
	if err != nil {
		t.Fatalf("DecodeControlPayload failed: %v", err)
	}
	if gotPayload != startReq {
		t.Fatalf("decoded payload = %+v, want %+v", gotPayload, startReq)
	}
}
```

- [ ] **Step 3: 运行测试确认失败（Red）**

Run: `go test -v ./packages/protocol/go/...`
Expected: 编译失败，提示 `undefined: protocol.ResolveQualityPreset` 与 `undefined: protocol.NewControlEnvelope`。

- [ ] **Step 4: 实现 `device.go`、`control.go` 与 `transport.go`**

创建 `packages/protocol/go/device.go`：
```go
package protocol

// DefaultWorkspaceID 是开源社区版单工作区默认标识；企业版通过 AuthProvider 注入多租户 WorkspaceID。
const DefaultWorkspaceID = "default"

type DeviceState string

const (
	DeviceStateOffline DeviceState = "OFFLINE"
	DeviceStateIdle    DeviceState = "IDLE"
	DeviceStateBusy    DeviceState = "BUSY"
)

type LeaseInfo struct {
	SessionID    string `json:"sessionId"`
	LeaseID      string `json:"leaseId"`
	OwnerUserID  string `json:"ownerUserId"`
	OwnerName    string `json:"ownerName"`
	AcquiredAt   int64  `json:"acquiredAt"`
	LastActiveAt int64  `json:"lastActiveAt"`
}

type DeviceSnapshot struct {
	Serial         string      `json:"serial"`
	WorkspaceID    string      `json:"workspaceId"`
	AgentID        string      `json:"agentId"`
	Alias          string      `json:"alias"`
	Brand          string      `json:"brand"`
	Model          string      `json:"model"`
	AndroidVersion string      `json:"androidVersion"`
	SDKInt         int         `json:"sdkInt"`
	ABI            string      `json:"abi"`
	Width          int         `json:"width"`
	Height         int         `json:"height"`
	Battery        int         `json:"battery"`
	State          DeviceState `json:"state"`
	Lease          *LeaseInfo  `json:"lease,omitempty"`
	LastOnlineAt   int64       `json:"lastOnlineAt"`
}

type AgentInfo struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspaceId"`
	Name        string `json:"name"`
	Host        string `json:"host"`
	OS          string `json:"os"`
	Arch        string `json:"arch"`
	Version     string `json:"version"`
	Embedded    bool   `json:"embedded"`
	LastSeenAt  int64  `json:"lastSeenAt"`
}

type QualityPresetName string

const (
	QualityFluent   QualityPresetName = "fluent"
	QualityHD       QualityPresetName = "hd"
	QualityOriginal QualityPresetName = "original"
)

type QualityConfig struct {
	MaxSize uint16 `json:"maxSize"`
	BitRate uint32 `json:"bitRate"`
	MaxFPS  uint16 `json:"maxFps"`
}

func ResolveQualityPreset(preset QualityPresetName) QualityConfig {
	switch preset {
	case QualityFluent:
		return QualityConfig{MaxSize: 544, BitRate: 1_500_000, MaxFPS: 30}
	case QualityOriginal:
		return QualityConfig{MaxSize: 1088, BitRate: 6_000_000, MaxFPS: 60}
	case QualityHD:
		fallthrough
	default:
		return QualityConfig{MaxSize: 720, BitRate: 3_000_000, MaxFPS: 60}
	}
}

// AlignMacroblock16 将分辨率向下对齐至 16 的整数倍（下限 128），避免展锐等硬件 H.264 编码器报宏块尺寸异常。
func AlignMacroblock16(size uint16) uint16 {
	if size < 128 {
		return 128
	}
	return size &^ 15
}
```

创建 `packages/protocol/go/control.go`：
```go
package protocol

import (
	"encoding/json"
	"fmt"
)

type ControlType string

const (
	// Agent -> Server
	CtrlAgentRegister  ControlType = "agent.register"
	CtrlAgentHeartbeat ControlType = "agent.heartbeat"
	CtrlDeviceUpsert   ControlType = "device.upsert"
	CtrlDeviceOffline  ControlType = "device.offline"
	CtrlSessionStopped ControlType = "session.stopped"

	// Server -> Agent
	CtrlSessionStart    ControlType = "session.start"
	CtrlSessionStop     ControlType = "session.stop"
	CtrlSessionKeyframe ControlType = "session.keyframe"
	CtrlSessionQuality  ControlType = "session.quality"

	// Bidirectional response
	CtrlAck ControlType = "control.ack"
)

type ControlEnvelope struct {
	Type      ControlType     `json:"type"`
	ReqID     string          `json:"reqId,omitempty"`
	Timestamp int64           `json:"ts"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

func NewControlEnvelope(ctrlType ControlType, reqID string, tsMillis int64, payload any) (ControlEnvelope, error) {
	var raw json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return ControlEnvelope{}, fmt.Errorf("marshal control payload: %w", err)
		}
		raw = b
	}
	return ControlEnvelope{
		Type:      ctrlType,
		ReqID:     reqID,
		Timestamp: tsMillis,
		Payload:   raw,
	}, nil
}

func DecodeControlPayload[T any](env ControlEnvelope) (T, error) {
	var out T
	if len(env.Payload) == 0 {
		return out, fmt.Errorf("empty payload for control type %q", env.Type)
	}
	if err := json.Unmarshal(env.Payload, &out); err != nil {
		return out, fmt.Errorf("decode payload for %q: %w", env.Type, err)
	}
	return out, nil
}

type AgentRegisterPayload struct {
	Agent   AgentInfo        `json:"agent"`
	Devices []DeviceSnapshot `json:"devices"`
}

type AgentHeartbeatPayload struct {
	AgentID string `json:"agentId"`
}

type DeviceOfflinePayload struct {
	AgentID string `json:"agentId"`
	Serial  string `json:"serial"`
}

type SessionStartPayload struct {
	SessionID   string `json:"sessionId"`
	Serial      string `json:"serial"`
	MaxSize     uint16 `json:"maxSize"`
	BitRate     uint32 `json:"bitRate"`
	MaxFPS      uint16 `json:"maxFps"`
	SyncGroupID string `json:"syncGroupId,omitempty"` // 预留后续语义级 1控N 多真机同步测试会话分组钩子
}

type SessionStopPayload struct {
	SessionID string `json:"sessionId"`
	Reason    string `json:"reason,omitempty"`
}

type SessionStoppedPayload struct {
	SessionID string `json:"sessionId"`
	Serial    string `json:"serial"`
	ErrMsg    string `json:"errMsg,omitempty"`
}

type SessionKeyframePayload struct {
	SessionID string `json:"sessionId"`
}

type SessionQualityPayload struct {
	SessionID string `json:"sessionId"`
	MaxSize   uint16 `json:"maxSize"`
	BitRate   uint32 `json:"bitRate"`
	MaxFPS    uint16 `json:"maxFps"`
}

type ControlAckPayload struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}
```

创建 `packages/protocol/go/transport.go`：
```go
package protocol

import "context"

// StreamPipe 表示单路活跃远控会话（Agent <-> Server 或 Server <-> Web）的双向二进制帧流。
type StreamPipe interface {
	SessionID() string
	SendBinaryFrame(ctx context.Context, frame []byte) error
	RecvBinaryFrame(ctx context.Context) ([]byte, error)
	Close() error
}

// ControlHandler 由 agentcore 实现，用于处理来自 Server 的控制信令。
type ControlHandler interface {
	HandleControl(ctx context.Context, env ControlEnvelope) (ControlAckPayload, error)
}

// AgentBridge 隔离 agentcore 与底层传输：
// - 单二进制合体模式注入 LocalMemoryBridge（零本地 TCP 开销）
// - 独立分布式模式注入 WSAgentBridge（反向 Control WS + Per-Session Stream WS）
type AgentBridge interface {
	SendControl(ctx context.Context, env ControlEnvelope) error
	OpenSessionStream(ctx context.Context, sessionID string) (StreamPipe, error)
	Run(ctx context.Context, handler ControlHandler) error
	Close() error
}

// StreamTransport 预留媒体流传输抽象：M1 实现 BinaryWSRelayTransport，后续 Cloud 版无缝扩展 WebRTCTransport。
type StreamTransport interface {
	Name() string
	AttachViewer(ctx context.Context, sessionID string, pipe StreamPipe) error
}
```

- [ ] **Step 5: 运行测试确认通过（Green）并提交**

Run: `go test -race -v ./packages/protocol/go/...`
Expected: `PASS`（`TestResolveQualityPreset`、`TestAlignMacroblock16`、`TestControlEnvelopeRoundTrip` 全部通过）。

```bash
git add packages/protocol/go/device.go packages/protocol/go/device_test.go packages/protocol/go/control.go packages/protocol/go/control_test.go packages/protocol/go/transport.go
git commit -m "feat(protocol): add Go device models, control envelope, and transport interfaces"
```

---

### Task 3: 实现 Go 12-Byte 二进制媒体与控制帧编解码器 (`packages/protocol/go/frame.go`)

**Files:**
- Create: `packages/protocol/go/frame_test.go`
- Create: `packages/protocol/go/frame.go`

- [ ] **Step 1: 编写覆盖全部上行/下行帧与 Golden Hex Vectors 的失败单测 (`packages/protocol/go/frame_test.go`)**

```go
package protocol_test

import (
	"bytes"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

func TestGoldenHexScreenMetaAndTouch(t *testing.T) {
	// Golden Vector 1: SCREEN_META (Qin 2 Pro 576x1440 rotated 90 deg at ts=1,000,000 us)
	metaFrame := protocol.EncodeScreenMetaFrame(1_000_000, protocol.ScreenMeta{
		Rotation:       90,
		CodedWidth:     576,
		CodedHeight:    1440,
		PhysicalWidth:  576,
		PhysicalHeight: 1440,
	})
	const wantMetaHex = "0104005a00000000000f4240024005a0024005a0"
	if gotHex := hex.EncodeToString(metaFrame); gotHex != wantMetaHex {
		t.Fatalf("ScreenMeta hex = %s, want %s", gotHex, wantMetaHex)
	}

	hdr, payload, err := protocol.DecodeFrame(metaFrame)
	if err != nil {
		t.Fatalf("DecodeFrame(metaFrame) error: %v", err)
	}
	gotMeta, err := protocol.DecodeScreenMeta(hdr, payload)
	if err != nil {
		t.Fatalf("DecodeScreenMeta error: %v", err)
	}
	if gotMeta.Rotation != 90 || gotMeta.CodedWidth != 576 || gotMeta.CodedHeight != 1440 {
		t.Fatalf("unexpected decoded ScreenMeta: %+v", gotMeta)
	}

	// Golden Vector 2: TOUCH_EVENT (DOWN at 288,720 on 576x1440, pointerId=1, pressure=65535, ts=2,000,000 us)
	touchFrame := protocol.EncodeTouchFrame(2_000_000, protocol.TouchEvent{
		Action:       protocol.TouchActionDown,
		PointerID:    1,
		X:            288,
		Y:            720,
		ScreenWidth:  576,
		ScreenHeight: 1440,
		Pressure:     65535,
	})
	const wantTouchHex = "0110000000000000001e848000000001012002d0024005a0ffff"
	if gotHex := hex.EncodeToString(touchFrame); gotHex != wantTouchHex {
		t.Fatalf("TouchEvent hex = %s, want %s", gotHex, wantTouchHex)
	}

	tHdr, tPayload, err := protocol.DecodeFrame(touchFrame)
	if err != nil {
		t.Fatalf("DecodeFrame(touchFrame) error: %v", err)
	}
	gotTouch, err := protocol.DecodeTouchEvent(tHdr, tPayload)
	if err != nil {
		t.Fatalf("DecodeTouchEvent error: %v", err)
	}
	if gotTouch.Action != protocol.TouchActionDown || gotTouch.X != 288 || gotTouch.Y != 720 || gotTouch.Pressure != 65535 {
		t.Fatalf("unexpected decoded TouchEvent: %+v", gotTouch)
	}
}

func TestAllBinaryFrameTypesRoundTrip(t *testing.T) {
	// 1. Video frames (Config / Keyframe / PFrame)
	nalu := []byte{0x00, 0x00, 0x00, 0x01, 0x67, 0x42, 0x00, 0x1f}
	vf := protocol.EncodeVideoFrame(protocol.FrameVideoConfig, 0, 123456, nalu)
	hdr, pl, err := protocol.DecodeFrame(vf)
	if err != nil || hdr.Type != protocol.FrameVideoConfig || hdr.TimestampUs != 123456 || !bytes.Equal(pl, nalu) {
		t.Fatalf("video frame mismatch: hdr=%+v err=%v", hdr, err)
	}

	// 2. Scroll with negative signed int32 values
	sf := protocol.EncodeScrollFrame(300, protocol.ScrollEvent{
		X: 100, Y: 200, ScreenWidth: 576, ScreenHeight: 1440, HScroll: -15, VScroll: -120,
	})
	hdr, pl, err = protocol.DecodeFrame(sf)
	if err != nil {
		t.Fatalf("DecodeFrame(scroll) failed: %v", err)
	}
	gotScroll, err := protocol.DecodeScrollEvent(hdr, pl)
	if err != nil || gotScroll.HScroll != -15 || gotScroll.VScroll != -120 {
		t.Fatalf("DecodeScrollEvent mismatch: %+v err=%v", gotScroll, err)
	}

	// 3. Key event
	kf := protocol.EncodeKeyFrame(400, protocol.KeyEvent{
		Action: protocol.KeyActionClick, KeyCode: 3, MetaState: 0,
	})
	hdr, pl, _ = protocol.DecodeFrame(kf)
	gotKey, err := protocol.DecodeKeyEvent(hdr, pl)
	if err != nil || gotKey.Action != protocol.KeyActionClick || gotKey.KeyCode != 3 {
		t.Fatalf("DecodeKeyEvent mismatch: %+v err=%v", gotKey, err)
	}

	// 4. Text & Clipboard UTF-8 (including Chinese)
	cf := protocol.EncodeSetClipboardFrame(500, true, "轻测 AeroTest 🚀")
	hdr, pl, _ = protocol.DecodeFrame(cf)
	paste, text, err := protocol.DecodeSetClipboard(hdr, pl)
	if err != nil || !paste || text != "轻测 AeroTest 🚀" {
		t.Fatalf("DecodeSetClipboard mismatch: paste=%v text=%q err=%v", paste, text, err)
	}

	// 5. Quality switch
	qf := protocol.EncodeSetQualityFrame(600, protocol.QualityConfig{MaxSize: 1088, BitRate: 6_000_000, MaxFPS: 60})
	hdr, pl, _ = protocol.DecodeFrame(qf)
	gotQ, err := protocol.DecodeSetQuality(hdr, pl)
	if err != nil || gotQ.MaxSize != 1088 || gotQ.BitRate != 6_000_000 || gotQ.MaxFPS != 60 {
		t.Fatalf("DecodeSetQuality mismatch: %+v err=%v", gotQ, err)
	}

	// 6. Ping / Pong & DeviceCommand
	ping := protocol.EncodePingFrame(999_888)
	hdr, _, _ = protocol.DecodeFrame(ping)
	if hdr.Type != protocol.FramePing || hdr.TimestampUs != 999_888 {
		t.Fatalf("Ping mismatch: %+v", hdr)
	}
	pong := protocol.EncodePongFrame(hdr.TimestampUs)
	hdr, _, _ = protocol.DecodeFrame(pong)
	if hdr.Type != protocol.FramePong || hdr.TimestampUs != 999_888 {
		t.Fatalf("Pong mismatch: %+v", hdr)
	}

	cmdFrame := protocol.EncodeDeviceCommandFrame(777, protocol.DeviceCmdRotate)
	hdr, pl, _ = protocol.DecodeFrame(cmdFrame)
	gotCmd, err := protocol.DecodeDeviceCommand(hdr, pl)
	if err != nil || gotCmd != protocol.DeviceCmdRotate {
		t.Fatalf("DecodeDeviceCommand mismatch: %v err=%v", gotCmd, err)
	}
}

func TestDecodeFrameValidationErrors(t *testing.T) {
	if _, _, err := protocol.DecodeFrame([]byte{0x01, 0x02}); !errors.Is(err, protocol.ErrFrameTooShort) {
		t.Fatalf("expected ErrFrameTooShort, got %v", err)
	}
	badVer := make([]byte, protocol.FrameHeaderSize)
	badVer[0] = 99
	if _, _, err := protocol.DecodeFrame(badVer); !errors.Is(err, protocol.ErrUnsupportedVersion) {
		t.Fatalf("expected ErrUnsupportedVersion, got %v", err)
	}
}
```

- [ ] **Step 2: 运行测试确认失败（Red）**

Run: `go test -v ./packages/protocol/go/...`
Expected: 编译失败，提示 `undefined: protocol.EncodeScreenMetaFrame`。

- [ ] **Step 3: 实现 `packages/protocol/go/frame.go`**

```go
package protocol

import (
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	ProtocolVersion uint8 = 1
	FrameHeaderSize int   = 12
)

var (
	ErrFrameTooShort      = errors.New("binary frame shorter than 12-byte header")
	ErrUnsupportedVersion = errors.New("unsupported binary frame protocol version")
	ErrInvalidPayloadSize = errors.New("invalid payload byte length for frame type")
	ErrUnexpectedFrame    = errors.New("unexpected binary frame type")
)

type FrameType uint8

const (
	// Upstream: Agent -> Server -> Web
	FrameVideoConfig    FrameType = 0x01
	FrameVideoKeyframe  FrameType = 0x02
	FrameVideoPFrame    FrameType = 0x03
	FrameScreenMeta     FrameType = 0x04
	FrameClipboardEvent FrameType = 0x05
	FramePong           FrameType = 0x06

	// Downstream: Web -> Server -> Agent
	FrameTouchEvent    FrameType = 0x10
	FrameScrollEvent   FrameType = 0x11
	FrameKeyEvent      FrameType = 0x12
	FrameTextInject    FrameType = 0x13
	FrameSetClipboard  FrameType = 0x14
	FrameSetQuality    FrameType = 0x15
	FramePing          FrameType = 0x16
	FrameDeviceCommand FrameType = 0x17
)

type FrameHeader struct {
	Version     uint8
	Type        FrameType
	Flags       uint16
	TimestampUs uint64
}

func EncodeFrame(frameType FrameType, flags uint16, timestampUs uint64, payload []byte) []byte {
	buf := make([]byte, FrameHeaderSize+len(payload))
	buf[0] = ProtocolVersion
	buf[1] = uint8(frameType)
	binary.BigEndian.PutUint16(buf[2:4], flags)
	binary.BigEndian.PutUint64(buf[4:12], timestampUs)
	copy(buf[FrameHeaderSize:], payload)
	return buf
}

func DecodeFrame(raw []byte) (FrameHeader, []byte, error) {
	if len(raw) < FrameHeaderSize {
		return FrameHeader{}, nil, ErrFrameTooShort
	}
	if raw[0] != ProtocolVersion {
		return FrameHeader{}, nil, fmt.Errorf("%w: got %d", ErrUnsupportedVersion, raw[0])
	}
	hdr := FrameHeader{
		Version:     raw[0],
		Type:        FrameType(raw[1]),
		Flags:       binary.BigEndian.Uint16(raw[2:4]),
		TimestampUs: binary.BigEndian.Uint64(raw[4:12]),
	}
	return hdr, raw[FrameHeaderSize:], nil
}

func EncodeVideoFrame(frameType FrameType, flags uint16, ptsUs uint64, annexBNALU []byte) []byte {
	return EncodeFrame(frameType, flags, ptsUs, annexBNALU)
}

type ScreenMeta struct {
	Rotation       uint16
	CodedWidth     uint16
	CodedHeight    uint16
	PhysicalWidth  uint16
	PhysicalHeight uint16
}

func EncodeScreenMetaFrame(tsUs uint64, meta ScreenMeta) []byte {
	var pl [8]byte
	binary.BigEndian.PutUint16(pl[0:2], meta.CodedWidth)
	binary.BigEndian.PutUint16(pl[2:4], meta.CodedHeight)
	binary.BigEndian.PutUint16(pl[4:6], meta.PhysicalWidth)
	binary.BigEndian.PutUint16(pl[6:8], meta.PhysicalHeight)
	return EncodeFrame(FrameScreenMeta, meta.Rotation, tsUs, pl[:])
}

func DecodeScreenMeta(hdr FrameHeader, payload []byte) (ScreenMeta, error) {
	if hdr.Type != FrameScreenMeta {
		return ScreenMeta{}, ErrUnexpectedFrame
	}
	if len(payload) != 8 {
		return ScreenMeta{}, ErrInvalidPayloadSize
	}
	return ScreenMeta{
		Rotation:       hdr.Flags,
		CodedWidth:     binary.BigEndian.Uint16(payload[0:2]),
		CodedHeight:    binary.BigEndian.Uint16(payload[2:4]),
		PhysicalWidth:  binary.BigEndian.Uint16(payload[4:6]),
		PhysicalHeight: binary.BigEndian.Uint16(payload[6:8]),
	}, nil
}

func EncodeClipboardEventFrame(tsUs uint64, text string) []byte {
	return EncodeFrame(FrameClipboardEvent, 0, tsUs, []byte(text))
}

func EncodePingFrame(tsUs uint64) []byte {
	return EncodeFrame(FramePing, 0, tsUs, nil)
}

func EncodePongFrame(echoTsUs uint64) []byte {
	return EncodeFrame(FramePong, 0, echoTsUs, nil)
}

type TouchAction uint16

const (
	TouchActionDown   TouchAction = 0
	TouchActionUp     TouchAction = 1
	TouchActionMove   TouchAction = 2
	TouchActionCancel TouchAction = 3
)

type TouchEvent struct {
	Action       TouchAction
	PointerID    uint32
	X            uint16
	Y            uint16
	ScreenWidth  uint16
	ScreenHeight uint16
	Pressure     uint16
}

func EncodeTouchFrame(tsUs uint64, ev TouchEvent) []byte {
	var pl [14]byte
	binary.BigEndian.PutUint32(pl[0:4], ev.PointerID)
	binary.BigEndian.PutUint16(pl[4:6], ev.X)
	binary.BigEndian.PutUint16(pl[6:8], ev.Y)
	binary.BigEndian.PutUint16(pl[8:10], ev.ScreenWidth)
	binary.BigEndian.PutUint16(pl[10:12], ev.ScreenHeight)
	binary.BigEndian.PutUint16(pl[12:14], ev.Pressure)
	return EncodeFrame(FrameTouchEvent, uint16(ev.Action), tsUs, pl[:])
}

func DecodeTouchEvent(hdr FrameHeader, payload []byte) (TouchEvent, error) {
	if hdr.Type != FrameTouchEvent {
		return TouchEvent{}, ErrUnexpectedFrame
	}
	if len(payload) != 14 {
		return TouchEvent{}, ErrInvalidPayloadSize
	}
	return TouchEvent{
		Action:       TouchAction(hdr.Flags),
		PointerID:    binary.BigEndian.Uint32(payload[0:4]),
		X:            binary.BigEndian.Uint16(payload[4:6]),
		Y:            binary.BigEndian.Uint16(payload[6:8]),
		ScreenWidth:  binary.BigEndian.Uint16(payload[8:10]),
		ScreenHeight: binary.BigEndian.Uint16(payload[10:12]),
		Pressure:     binary.BigEndian.Uint16(payload[12:14]),
	}, nil
}

type ScrollEvent struct {
	X            uint16
	Y            uint16
	ScreenWidth  uint16
	ScreenHeight uint16
	HScroll      int32
	VScroll      int32
}

func EncodeScrollFrame(tsUs uint64, ev ScrollEvent) []byte {
	var pl [16]byte
	binary.BigEndian.PutUint16(pl[0:2], ev.X)
	binary.BigEndian.PutUint16(pl[2:4], ev.Y)
	binary.BigEndian.PutUint16(pl[4:6], ev.ScreenWidth)
	binary.BigEndian.PutUint16(pl[6:8], ev.ScreenHeight)
	binary.BigEndian.PutUint32(pl[8:12], uint32(ev.HScroll))
	binary.BigEndian.PutUint32(pl[12:16], uint32(ev.VScroll))
	return EncodeFrame(FrameScrollEvent, 0, tsUs, pl[:])
}

func DecodeScrollEvent(hdr FrameHeader, payload []byte) (ScrollEvent, error) {
	if hdr.Type != FrameScrollEvent {
		return ScrollEvent{}, ErrUnexpectedFrame
	}
	if len(payload) != 16 {
		return ScrollEvent{}, ErrInvalidPayloadSize
	}
	return ScrollEvent{
		X:            binary.BigEndian.Uint16(payload[0:2]),
		Y:            binary.BigEndian.Uint16(payload[2:4]),
		ScreenWidth:  binary.BigEndian.Uint16(payload[4:6]),
		ScreenHeight: binary.BigEndian.Uint16(payload[6:8]),
		HScroll:      int32(binary.BigEndian.Uint32(payload[8:12])),
		VScroll:      int32(binary.BigEndian.Uint32(payload[12:16])),
	}, nil
}

type KeyAction uint16

const (
	KeyActionDown  KeyAction = 0
	KeyActionUp    KeyAction = 1
	KeyActionClick KeyAction = 2
)

type KeyEvent struct {
	Action    KeyAction
	KeyCode   uint32
	MetaState uint32
}

func EncodeKeyFrame(tsUs uint64, ev KeyEvent) []byte {
	var pl [8]byte
	binary.BigEndian.PutUint32(pl[0:4], ev.KeyCode)
	binary.BigEndian.PutUint32(pl[4:8], ev.MetaState)
	return EncodeFrame(FrameKeyEvent, uint16(ev.Action), tsUs, pl[:])
}

func DecodeKeyEvent(hdr FrameHeader, payload []byte) (KeyEvent, error) {
	if hdr.Type != FrameKeyEvent {
		return KeyEvent{}, ErrUnexpectedFrame
	}
	if len(payload) != 8 {
		return KeyEvent{}, ErrInvalidPayloadSize
	}
	return KeyEvent{
		Action:    KeyAction(hdr.Flags),
		KeyCode:   binary.BigEndian.Uint32(payload[0:4]),
		MetaState: binary.BigEndian.Uint32(payload[4:8]),
	}, nil
}

func EncodeTextInjectFrame(tsUs uint64, text string) []byte {
	return EncodeFrame(FrameTextInject, 0, tsUs, []byte(text))
}

func EncodeSetClipboardFrame(tsUs uint64, paste bool, text string) []byte {
	var flags uint16
	if paste {
		flags = 1
	}
	return EncodeFrame(FrameSetClipboard, flags, tsUs, []byte(text))
}

func DecodeSetClipboard(hdr FrameHeader, payload []byte) (bool, string, error) {
	if hdr.Type != FrameSetClipboard {
		return false, "", ErrUnexpectedFrame
	}
	return hdr.Flags == 1, string(payload), nil
}

func EncodeSetQualityFrame(tsUs uint64, cfg QualityConfig) []byte {
	var pl [6]byte
	binary.BigEndian.PutUint16(pl[0:2], cfg.MaxSize)
	binary.BigEndian.PutUint32(pl[2:6], cfg.BitRate)
	return EncodeFrame(FrameSetQuality, cfg.MaxFPS, tsUs, pl[:])
}

func DecodeSetQuality(hdr FrameHeader, payload []byte) (QualityConfig, error) {
	if hdr.Type != FrameSetQuality {
		return QualityConfig{}, ErrUnexpectedFrame
	}
	if len(payload) != 6 {
		return QualityConfig{}, ErrInvalidPayloadSize
	}
	return QualityConfig{
		MaxSize: binary.BigEndian.Uint16(payload[0:2]),
		BitRate: binary.BigEndian.Uint32(payload[2:6]),
		MaxFPS:  hdr.Flags,
	}, nil
}

type DeviceCommandType uint16

const (
	DeviceCmdRotate              DeviceCommandType = 1
	DeviceCmdScreenPowerOff      DeviceCommandType = 2
	DeviceCmdScreenPowerOn       DeviceCommandType = 3
	DeviceCmdExpandNotifications DeviceCommandType = 4
)

func EncodeDeviceCommandFrame(tsUs uint64, cmd DeviceCommandType) []byte {
	return EncodeFrame(FrameDeviceCommand, uint16(cmd), tsUs, nil)
}

func DecodeDeviceCommand(hdr FrameHeader, payload []byte) (DeviceCommandType, error) {
	if hdr.Type != FrameDeviceCommand {
		return 0, ErrUnexpectedFrame
	}
	if len(payload) != 0 {
		return 0, ErrInvalidPayloadSize
	}
	return DeviceCommandType(hdr.Flags), nil
}
```

- [ ] **Step 4: 运行测试确认通过（Green）并提交**

Run: `go test -race -v ./packages/protocol/go/...`
Expected: 全部测试 `PASS`，包含 Golden Hex Vectors 校验。

```bash
git add packages/protocol/go/frame.go packages/protocol/go/frame_test.go
git commit -m "feat(protocol): implement Go 12-byte binary media and control frame codec"
```

---

### Task 4: 实现 TypeScript 协议包 (`@aerotest/protocol`) 与跨语言 Golden Hex 字节对齐测试

**Files:**
- Create: `packages/protocol/ts/package.json`
- Create: `packages/protocol/ts/tsconfig.json`
- Create: `packages/protocol/ts/src/types.ts`
- Create: `packages/protocol/ts/src/frameCodec.test.ts`
- Create: `packages/protocol/ts/src/frameCodec.ts`
- Create: `packages/protocol/ts/src/index.ts`

- [ ] **Step 1: 创建 `@aerotest/protocol` 包配置并安装依赖**

创建 `packages/protocol/ts/package.json`：
```json
{
  "name": "@aerotest/protocol",
  "version": "0.1.0",
  "private": true,
  "type": "module",
  "exports": {
    ".": "./src/index.ts"
  },
  "scripts": {
    "test": "vitest run",
    "typecheck": "tsc --noEmit",
    "build": "tsc -p tsconfig.json"
  },
  "devDependencies": {
    "typescript": "^5.7.2",
    "vitest": "^2.1.8"
  }
}
```

创建 `packages/protocol/ts/tsconfig.json`：
```json
{
  "compilerOptions": {
    "target": "ES2022",
    "module": "ESNext",
    "moduleResolution": "Bundler",
    "strict": true,
    "noUncheckedIndexedAccess": true,
    "declaration": true,
    "outDir": "./dist",
    "skipLibCheck": true
  },
  "include": ["src/**/*"]
}
```

Run: `pnpm install`
Expected: 依赖安装成功并生成 `pnpm-lock.yaml`。

- [ ] **Step 2: 创建共享领域类型定义 (`packages/protocol/ts/src/types.ts`)**

```typescript
export type DeviceState = "OFFLINE" | "IDLE" | "BUSY";

export interface LeaseInfo {
  sessionId: string;
  leaseId: string;
  ownerUserId: string;
  ownerName: string;
  acquiredAt: number;
  lastActiveAt: number;
}

export interface DeviceSnapshot {
  serial: string;
  workspaceId: string;
  agentId: string;
  alias: string;
  brand: string;
  model: string;
  androidVersion: string;
  sdkInt: number;
  abi: string;
  width: number;
  height: number;
  battery: number;
  state: DeviceState;
  lease?: LeaseInfo;
  lastOnlineAt: number;
}

export type QualityPresetName = "fluent" | "hd" | "original";

export interface QualityConfig {
  maxSize: number;
  bitRate: number;
  maxFps: number;
}

export const QUALITY_PRESETS: Record<QualityPresetName, QualityConfig> = {
  fluent: { maxSize: 544, bitRate: 1_500_000, maxFps: 30 },
  hd: { maxSize: 720, bitRate: 3_000_000, maxFps: 60 },
  original: { maxSize: 1088, bitRate: 6_000_000, maxFps: 60 },
};

export interface AuthUser {
  id: string;
  name: string;
  role: string;
  workspaceId: string;
}

export interface AuthModeResponse {
  mode: "loopback" | "password";
  setupRequired?: boolean;
  authenticated: boolean;
  user?: AuthUser;
}

export type HubEventType = "devices.snapshot" | "device.updated" | "device.offline";

export interface HubEvent {
  type: HubEventType;
  ts: number;
  devices?: DeviceSnapshot[];
  device?: DeviceSnapshot;
  serial?: string;
}

export const PROTOCOL_VERSION = 1;
export const FRAME_HEADER_SIZE = 12;

export enum FrameType {
  VideoConfig = 0x01,
  VideoKeyframe = 0x02,
  VideoPFrame = 0x03,
  ScreenMeta = 0x04,
  ClipboardEvent = 0x05,
  Pong = 0x06,

  TouchEvent = 0x10,
  ScrollEvent = 0x11,
  KeyEvent = 0x12,
  TextInject = 0x13,
  SetClipboard = 0x14,
  SetQuality = 0x15,
  Ping = 0x16,
  DeviceCommand = 0x17,
}

export enum TouchAction {
  Down = 0,
  Up = 1,
  Move = 2,
  Cancel = 3,
}

export enum KeyAction {
  Down = 0,
  Up = 1,
  Click = 2,
}

export enum DeviceCommandType {
  Rotate = 1,
  ScreenPowerOff = 2,
  ScreenPowerOn = 3,
  ExpandNotifications = 4,
}

export enum AndroidKeyCode {
  Home = 3,
  Back = 4,
  VolumeUp = 24,
  VolumeDown = 25,
  Power = 26,
  Enter = 66,
  Backspace = 67,
  VolumeMute = 164,
  AppSwitch = 187,
  Wakeup = 224,
}

export interface FrameHeader {
  version: number;
  type: FrameType;
  flags: number;
  timestampUs: number;
}

export interface ScreenMeta {
  rotation: number;
  codedWidth: number;
  codedHeight: number;
  physicalWidth: number;
  physicalHeight: number;
}

export interface TouchEventPayload {
  action: TouchAction;
  pointerId: number;
  x: number;
  y: number;
  screenWidth: number;
  screenHeight: number;
  pressure: number;
}

export interface ScrollEventPayload {
  x: number;
  y: number;
  screenWidth: number;
  screenHeight: number;
  hScroll: number;
  vScroll: number;
}

export interface KeyEventPayload {
  action: KeyAction;
  keyCode: number;
  metaState?: number;
}
```

- [ ] **Step 3: 编写与 Go 字节级完全对齐的失败单测 (`packages/protocol/ts/src/frameCodec.test.ts`)**

```typescript
import { describe, expect, it } from "vitest";
import {
  decodeClipboardEvent,
  decodeFrame,
  decodeScreenMeta,
  encodeDeviceCommandFrame,
  encodeKeyFrame,
  encodePingFrame,
  encodeScrollFrame,
  encodeSetClipboardFrame,
  encodeSetQualityFrame,
  encodeTextInjectFrame,
  encodeTouchFrame,
} from "./frameCodec";
import {
  AndroidKeyCode,
  DeviceCommandType,
  FrameType,
  KeyAction,
  QUALITY_PRESETS,
  TouchAction,
} from "./types";

function toHex(bytes: Uint8Array): string {
  return Array.from(bytes)
    .map((b) => b.toString(16).padStart(2, "0"))
    .join("");
}

function fromHex(hex: string): Uint8Array {
  const out = new Uint8Array(hex.length / 2);
  for (let i = 0; i < out.length; i++) {
    out[i] = parseInt(hex.slice(i * 2, i * 2 + 2), 16);
  }
  return out;
}

describe("12-byte binary protocol cross-language compatibility", () => {
  it("decodes exact Go Golden Vector 1 (SCREEN_META Qin 2 Pro 576x1440 rot 90)", () => {
    const raw = fromHex("0104005a00000000000f4240024005a0024005a0");
    const { header, payload } = decodeFrame(raw);
    expect(header.type).toBe(FrameType.ScreenMeta);
    expect(header.timestampUs).toBe(1_000_000);

    const meta = decodeScreenMeta(header, payload);
    expect(meta).toEqual({
      rotation: 90,
      codedWidth: 576,
      codedHeight: 1440,
      physicalWidth: 576,
      physicalHeight: 1440,
    });
  });

  it("encodes exact Go Golden Vector 2 (TOUCH_EVENT DOWN 288,720 on 576x1440)", () => {
    const encoded = encodeTouchFrame(2_000_000, {
      action: TouchAction.Down,
      pointerId: 1,
      x: 288,
      y: 720,
      screenWidth: 576,
      screenHeight: 1440,
      pressure: 65535,
    });
    expect(toHex(encoded)).toBe("0110000000000000001e848000000001012002d0024005a0ffff");
  });

  it("encodes downstream control frames and decodes upstream clipboard UTF-8", () => {
    const scroll = encodeScrollFrame(1000, {
      x: 100,
      y: 200,
      screenWidth: 576,
      screenHeight: 1440,
      hScroll: -15,
      vScroll: -120,
    });
    const scrollDecoded = decodeFrame(scroll);
    expect(scrollDecoded.header.type).toBe(FrameType.ScrollEvent);
    const dv = new DataView(
      scrollDecoded.payload.buffer,
      scrollDecoded.payload.byteOffset,
      scrollDecoded.payload.byteLength
    );
    expect(dv.getInt32(8, false)).toBe(-15);
    expect(dv.getInt32(12, false)).toBe(-120);

    const key = encodeKeyFrame(2000, {
      action: KeyAction.Click,
      keyCode: AndroidKeyCode.Home,
    });
    expect(decodeFrame(key).header.type).toBe(FrameType.KeyEvent);

    const txt = encodeTextInjectFrame(3000, "hello");
    expect(decodeFrame(txt).header.type).toBe(FrameType.TextInject);

    const clip = encodeSetClipboardFrame(4000, true, "轻测 AeroTest 🚀");
    const clipDecoded = decodeFrame(clip);
    expect(clipDecoded.header.flags).toBe(1);
    expect(
      decodeClipboardEvent(
        { ...clipDecoded.header, type: FrameType.ClipboardEvent },
        clipDecoded.payload
      )
    ).toBe("轻测 AeroTest 🚀");

    const quality = encodeSetQualityFrame(5000, QUALITY_PRESETS.original);
    expect(decodeFrame(quality).header.flags).toBe(60);

    const ping = encodePingFrame(999_888);
    expect(decodeFrame(ping).header.timestampUs).toBe(999_888);

    const cmd = encodeDeviceCommandFrame(777, DeviceCommandType.Rotate);
    expect(decodeFrame(cmd).header.flags).toBe(DeviceCommandType.Rotate);
  });

  it("rejects short frames and unsupported protocol versions", () => {
    expect(() => decodeFrame(new Uint8Array([1, 2, 3]))).toThrow(/shorter than 12-byte/);
    const badVer = new Uint8Array(12);
    badVer[0] = 9;
    expect(() => decodeFrame(badVer)).toThrow(/unsupported protocol version/);
  });
});
```

- [ ] **Step 4: 运行 Vitest 确认失败（Red）**

Run: `pnpm --filter @aerotest/protocol test`
Expected: 失败，提示找不到 `./frameCodec` 模块。

- [ ] **Step 5: 实现 `frameCodec.ts` 与 `index.ts`**

创建 `packages/protocol/ts/src/frameCodec.ts`：
```typescript
import {
  DeviceCommandType,
  FRAME_HEADER_SIZE,
  FrameHeader,
  FrameType,
  KeyEventPayload,
  PROTOCOL_VERSION,
  QualityConfig,
  ScreenMeta,
  ScrollEventPayload,
  TouchEventPayload,
} from "./types";

const textEncoder = new TextEncoder();
const textDecoder = new TextDecoder();

export function encodeFrame(
  type: FrameType,
  flags: number,
  timestampUs: number,
  payload?: Uint8Array
): Uint8Array {
  const payloadLen = payload ? payload.byteLength : 0;
  const out = new Uint8Array(FRAME_HEADER_SIZE + payloadLen);
  const view = new DataView(out.buffer, out.byteOffset, out.byteLength);

  view.setUint8(0, PROTOCOL_VERSION);
  view.setUint8(1, type);
  view.setUint16(2, flags & 0xffff, false);
  view.setBigUint64(4, BigInt(Math.max(0, Math.trunc(timestampUs))), false);

  if (payload && payloadLen > 0) {
    out.set(payload, FRAME_HEADER_SIZE);
  }
  return out;
}

export function decodeFrame(raw: ArrayBuffer | Uint8Array): {
  header: FrameHeader;
  payload: Uint8Array;
} {
  const bytes = raw instanceof Uint8Array ? raw : new Uint8Array(raw);
  if (bytes.byteLength < FRAME_HEADER_SIZE) {
    throw new Error(`binary frame shorter than 12-byte header: ${bytes.byteLength}`);
  }
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  const version = view.getUint8(0);
  if (version !== PROTOCOL_VERSION) {
    throw new Error(`unsupported protocol version: ${version}`);
  }

  const header: FrameHeader = {
    version,
    type: view.getUint8(1) as FrameType,
    flags: view.getUint16(2, false),
    timestampUs: Number(view.getBigUint64(4, false)),
  };
  const payload = bytes.subarray(FRAME_HEADER_SIZE);
  return { header, payload };
}

export function decodeScreenMeta(header: FrameHeader, payload: Uint8Array): ScreenMeta {
  if (header.type !== FrameType.ScreenMeta || payload.byteLength !== 8) {
    throw new Error("invalid SCREEN_META frame");
  }
  const view = new DataView(payload.buffer, payload.byteOffset, payload.byteLength);
  return {
    rotation: header.flags,
    codedWidth: view.getUint16(0, false),
    codedHeight: view.getUint16(2, false),
    physicalWidth: view.getUint16(4, false),
    physicalHeight: view.getUint16(6, false),
  };
}

export function decodeClipboardEvent(header: FrameHeader, payload: Uint8Array): string {
  if (header.type !== FrameType.ClipboardEvent) {
    throw new Error("invalid CLIPBOARD_EVENT frame");
  }
  return textDecoder.decode(payload);
}

export function encodeTouchFrame(tsUs: number, ev: TouchEventPayload): Uint8Array {
  const pl = new Uint8Array(14);
  const view = new DataView(pl.buffer);
  view.setUint32(0, ev.pointerId >>> 0, false);
  view.setUint16(4, ev.x & 0xffff, false);
  view.setUint16(6, ev.y & 0xffff, false);
  view.setUint16(8, ev.screenWidth & 0xffff, false);
  view.setUint16(10, ev.screenHeight & 0xffff, false);
  view.setUint16(12, ev.pressure & 0xffff, false);
  return encodeFrame(FrameType.TouchEvent, ev.action, tsUs, pl);
}

export function encodeScrollFrame(tsUs: number, ev: ScrollEventPayload): Uint8Array {
  const pl = new Uint8Array(16);
  const view = new DataView(pl.buffer);
  view.setUint16(0, ev.x & 0xffff, false);
  view.setUint16(2, ev.y & 0xffff, false);
  view.setUint16(4, ev.screenWidth & 0xffff, false);
  view.setUint16(6, ev.screenHeight & 0xffff, false);
  view.setInt32(8, Math.trunc(ev.hScroll), false);
  view.setInt32(12, Math.trunc(ev.vScroll), false);
  return encodeFrame(FrameType.ScrollEvent, 0, tsUs, pl);
}

export function encodeKeyFrame(tsUs: number, ev: KeyEventPayload): Uint8Array {
  const pl = new Uint8Array(8);
  const view = new DataView(pl.buffer);
  view.setUint32(0, ev.keyCode >>> 0, false);
  view.setUint32(4, (ev.metaState ?? 0) >>> 0, false);
  return encodeFrame(FrameType.KeyEvent, ev.action, tsUs, pl);
}

export function encodeTextInjectFrame(tsUs: number, text: string): Uint8Array {
  return encodeFrame(FrameType.TextInject, 0, tsUs, textEncoder.encode(text));
}

export function encodeSetClipboardFrame(tsUs: number, paste: boolean, text: string): Uint8Array {
  return encodeFrame(FrameType.SetClipboard, paste ? 1 : 0, tsUs, textEncoder.encode(text));
}

export function encodeSetQualityFrame(tsUs: number, cfg: QualityConfig): Uint8Array {
  const pl = new Uint8Array(6);
  const view = new DataView(pl.buffer);
  view.setUint16(0, cfg.maxSize & 0xffff, false);
  view.setUint32(2, cfg.bitRate >>> 0, false);
  return encodeFrame(FrameType.SetQuality, cfg.maxFps, tsUs, pl);
}

export function encodePingFrame(tsUs: number): Uint8Array {
  return encodeFrame(FrameType.Ping, 0, tsUs);
}

export function encodeDeviceCommandFrame(tsUs: number, cmd: DeviceCommandType): Uint8Array {
  return encodeFrame(FrameType.DeviceCommand, cmd, tsUs);
}
```

创建 `packages/protocol/ts/src/index.ts`：
```typescript
export * from "./types";
export * from "./frameCodec";
```

- [ ] **Step 6: 运行全仓 `make test`（Go `-race` + Vitest + TypeScript 类型检查）并提交**

Run: `make test`
Expected:
- `go test -race -v ./packages/protocol/go/...` 全部 `PASS`
- `pnpm --filter @aerotest/protocol test` 全部 `PASS`
- `pnpm --filter @aerotest/protocol typecheck` 零报错退出（Exit Code 0）

```bash
git add pnpm-lock.yaml packages/protocol/ts/
git commit -m "feat(protocol): implement TypeScript @aerotest/protocol package with golden vector tests"
```
