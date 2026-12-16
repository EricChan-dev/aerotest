# AeroTest Dual-Habitat Skills (`SKILL.md` Catalog)

AeroTest unifies external AI coding agents (**Claude Code, OpenAI Codex, Cursor, Trae, Google Antigravity**) and internal mobile QA engineering workflows (**AeroTest AI Workbench & Test Engineering Studio**) under a single lossless `SKILL.md` specification.

Every Dual-Habitat `SKILL.md` in this directory can be:
1. Installed directly into external coding agents via `aerotest skill install <slug>` (or copied into `~/.agents/skills/<slug>/SKILL.md`, `.claude/skills/`, `.cursor/skills/`, or `.trae/skills/`);
2. Executed, forked, customized, imported (`POST /api/v1/skills/import-md`), and exported (`GET /api/v1/skills/{id}/export-md`) inside AeroTest Studio with workspace isolation and automatic `secret: true` parameter redaction (`***REDACTED***`).

---

## 1. External Coding Agent Master Skill

| Slug | Path | Purpose |
| :--- | :--- | :--- |
| `aerotest-cli-mcp` | [`aerotest-cli-mcp/SKILL.md`](./aerotest-cli-mcp/SKILL.md) | Master operating guide teaching external AI coding agents `#E1/@e1` + `snapshotId` stale-page protection, `--json` CLI commands, MCP tool tiers, and 3-state suite quality verdicts across Android, iOS (15-18+), and HarmonyOS NEXT real devices. |

---

## 2. Official Built-In Dual-Habitat QA Skills (5 Templates)

| Slug | Title | Mode | Path | Key Capabilities |
| :--- | :--- | :--- | :--- | :--- |
| `pre-release-multi-persona-patrol` | 发版前多真机多人设探索巡检 | `ai_goal` | [`pre-release-multi-persona-patrol/SKILL.md`](./pre-release-multi-persona-patrol/SKILL.md) | Concurrent exploratory patrol across `dark_mode` (contrast/bleed), `large_font` (1.3x truncation/overlap), `multi_lang_i18n` (raw keys/overflow), and `weak_net_jitter` personas with `snapshotId` guardrails. |
| `first-screen-popup-cleaner` | 首屏开屏广告与系统权限弹窗清理 | `steps_yaml` | [`first-screen-popup-cleaner/SKILL.md`](./first-screen-popup-cleaner/SKILL.md) | Deterministic `ifExistsTap` UI-tree cleaner dismissing splash countdown ads, privacy consent dialogs, onboarding tooltips, and Android/iOS/HarmonyOS runtime permission prompts. |
| `weak-net-502-fault-walkthrough` | 弱网与 502/超时容错体验走查 | `ai_goal` | [`weak-net-502-fault-walkthrough/SKILL.md`](./weak-net-502-fault-walkthrough/SKILL.md) | Combines weak-network throttling and HTTP `502/503/504` mock fault injection to verify loading states, zero blank-screen crashes, and in-place retry recovery. |
| `crash-network-root-cause-triage` | 崩溃堆栈与异常网络报文联合定责 | `ai_goal` | [`crash-network-root-cause-triage/SKILL.md`](./crash-network-root-cause-triage/SKILL.md) | Cross-correlates device crash/ANR logs (`Logcat` / iOS `syslog` / HarmonyOS `hilog`) with HTTP 4xx/5xx and slow-API timelines to produce actionable frontend vs. backend root-cause attribution. |
| `universal-login-env-switch` | 通用测试环境切换与账号登录模板 | `steps_yaml` | [`universal-login-env-switch/SKILL.md`](./universal-login-env-switch/SKILL.md) | Parameterized environment switch (`dev`/`sit`/`staging`/`uat`) and account login template with `secret: true` password masking (`***REDACTED***`), ready for one-click team `fork` customization. |

---

## 3. Quick Installation & Team Customization

### Install into External Coding Agents

```bash
# Install master skill or any official Dual-Habitat skill via AeroTest CLI
aerotest skill install aerotest-cli-mcp
aerotest skill install pre-release-multi-persona-patrol

# Or copy manually into your coding agent's skill directory
mkdir -p ~/.agents/skills/aerotest-cli-mcp
cp skills/aerotest-cli-mcp/SKILL.md ~/.agents/skills/aerotest-cli-mcp/SKILL.md
```

### Run or Fork in AeroTest CLI / MCP / REST

```bash
# List all built-in and workspace custom skills
aerotest skill list --json

# Fork universal-login-env-switch into a team-specific login skill via REST
curl -X POST http://127.0.0.1:8080/api/v1/skills/universal-login-env-switch/fork \
  -H "Content-Type: application/json" \
  -d '{"slug":"team-staging-login","name":"团队测试环境统一登录"}'
```
