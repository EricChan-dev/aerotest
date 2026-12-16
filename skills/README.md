# AeroTest Dual-Habitat Skills (`SKILL.md` & Patrol Templates)

AeroTest bridges external AI coding agents and internal mobile QA engineering workflows through two complementary skill formats:

## 1. External Coding Agent Skill (`skills/aerotest-cli-mcp/SKILL.md`)

Install [`aerotest-cli-mcp/SKILL.md`](./aerotest-cli-mcp/SKILL.md) into **Claude Code, OpenAI Codex, Cursor, Trae, or Google Antigravity** so your coding agent knows how to:
- Prefer **deterministic UI hierarchy handles (`#E1` / `@e1`)** over fragile blind coordinate clicks;
- Always pass `--snapshot-id <snapshotId>` to prevent mis-clicking unexpected popups or permission dialogs;
- Inspect tri-platform device logs (`Logcat`, iOS `syslog`, HarmonyOS `hilog`), MITM HTTP traffic, and 3-state test suite verdicts via `aerotest --json` CLI or MCP.

### Quick Install

```bash
# Automatic installation via AeroTest CLI
aerotest skill install aerotest-cli-mcp

# Or copy manually into your agent's skill directory:
mkdir -p ~/.agents/skills/aerotest-cli-mcp
cp skills/aerotest-cli-mcp/SKILL.md ~/.agents/skills/aerotest-cli-mcp/SKILL.md
```

## 2. Internal Co-Built Patrol & Exploratory Templates (`skills/patrol-templates/`)

Reusable declarative templates imported directly into **AeroTest Studio -> AI Workbench / Test Engineering Studio**:
- [`pre-release-multi-persona.yaml`](./patrol-templates/pre-release-multi-persona.yaml): Pre-release exploratory matrix testing dark mode, system large font scaling, locale switching, and weak-network jitter across Android, iOS, and HarmonyOS real devices.
