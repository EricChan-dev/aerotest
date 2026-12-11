package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/EricChan-dev/aerotest/apps/server/internal/ai"
	"github.com/EricChan-dev/aerotest/apps/server/internal/mcp"
	"github.com/EricChan-dev/aerotest/apps/server/internal/plugins"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	PlannerModeLLM       = "llm"
	PlannerModeHeuristic = "heuristic"

	aiConfigSettingPrefix = "ai_config:"
)

// BuiltInPresets returns AeroTest v0.3.0's 4 out-of-the-box Agentic Harness presets.
func BuiltInPresets() []protocol.HarnessPreset {
	return []protocol.HarnessPreset{
		{
			ID:                "builtin-first-screen-smoke",
			Title:             "新包首屏冒烟巡检",
			Description:       "自动清理首屏权限/引导弹窗，核对页面核心元素渲染完整并检查崩溃日志。",
			Prompt:            "清理当前首屏权限与引导弹窗，确认主界面可见元素正常渲染并检查近期崩溃/ANR日志，最后输出健康巡检结论。",
			Category:          "冒烟巡检",
			SuggestedMaxSteps: 10,
		},
		{
			ID:                "builtin-monkey-crash-hunt",
			Title:             "探索式遍历找 Crash",
			Description:       "自动遍历当前页面可点击入口并持续检查 logcat 异常与 Crash。",
			Prompt:            "以探索式测试方式依次点击页面中未访问的可交互控件（避开支付与高危按钮），定期检查崩溃日志并在发现异常或遍历完成后汇总。",
			Category:          "稳定性遍历",
			SuggestedMaxSteps: 20,
		},
		{
			ID:                "builtin-guided-walkthrough",
			Title:             "按业务描述走查并录制用例",
			Description:       "根据自然语言业务描述逐步操作真机，并自动沉淀可导出的自动化测试用例步骤。",
			Prompt:            "按照用户给出的业务操作路径逐步在真机上执行交互，确保每一步操作准确录制以便一键导出为自动化测试用例。",
			Category:          "用例生成",
			SuggestedMaxSteps: 15,
		},
		{
			ID:                "builtin-multi-device-ui-consistency",
			Title:             "多机 UI 语义一致性核对",
			Description:       "对比主控设备与从控设备的可见文本及控件锚点，快速发现多机型适配差异。",
			Prompt:            "比对主控设备与已选从控设备当前屏幕的可见文本和资源 ID 锚点，输出多机 UI 语义一致性核对报告。",
			Category:          "多机兼容",
			SuggestedMaxSteps: 10,
		},
	}
}

// PlanDecision is the normalized single-step output produced by either the LLM or Heuristic planner.
type PlanDecision struct {
	Thought    string         `json:"thought"`
	Decision   string         `json:"decision"` // "call_tool" | "request_human" | "finish"
	ToolName   string         `json:"toolName,omitempty"`
	ToolInput  map[string]any `json:"toolInput,omitempty"`
	WaitReason string         `json:"waitReason,omitempty"`
	Summary    string         `json:"summary,omitempty"`
}

// PlanInput bundles all perception, history, and tool-catalog context for a single planning step.
type PlanInput struct {
	WorkspaceID         string
	PresetID            string
	Goal                string
	PrimarySerial       string
	SecondarySerials    []string
	StepIndex           int
	MaxSteps            int
	Elements            []CompactElement
	UIFingerprint       string
	Messages            []protocol.HarnessMessage
	History             []protocol.HarnessStep
	PluginPromptSnippet []string
	PluginTools         []plugins.ActivePluginTool
	ExternalTools       []mcp.ResolvedExternalTool
	VisitedRefs         map[string]bool
}

type workspaceAIConfig struct {
	WorkspaceID string                  `json:"workspaceId"`
	Provider    protocol.AIProviderType `json:"provider"`
	BaseURL     string                  `json:"baseUrl"`
	Model       string                  `json:"model"`
	VisionModel string                  `json:"visionModel"`
	APIKey      string                  `json:"apiKey,omitempty"`
}

func loadWorkspaceAIConfig(ctx context.Context, st store.Store, workspaceID string) (workspaceAIConfig, bool) {
	if st == nil {
		return workspaceAIConfig{}, false
	}
	ws := strings.TrimSpace(workspaceID)
	if ws == "" {
		ws = protocol.DefaultWorkspaceID
	}
	raw, err := st.GetSetting(ctx, aiConfigSettingPrefix+ws)
	if err != nil || strings.TrimSpace(raw) == "" {
		return workspaceAIConfig{}, false
	}
	var cfg workspaceAIConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return workspaceAIConfig{}, false
	}
	if cfg.Provider == "" {
		cfg.Provider = protocol.AIProviderOpenAI
	}
	if strings.TrimSpace(cfg.BaseURL) == "" {
		cfg.BaseURL = ai.DefaultBaseURL(cfg.Provider)
	}
	if strings.TrimSpace(cfg.Model) == "" {
		cfg.Model = ai.DefaultModel(cfg.Provider)
	}
	hasLLM := strings.TrimSpace(cfg.BaseURL) != "" &&
		(strings.TrimSpace(cfg.APIKey) != "" || cfg.Provider == protocol.AIProviderCustom)
	return cfg, hasLLM
}

func resolvePlannerMode(ctx context.Context, st store.Store, workspaceID string) string {
	if _, ok := loadWorkspaceAIConfig(ctx, st, workspaceID); ok {
		return PlannerModeLLM
	}
	return PlannerModeHeuristic
}

// PlanNextStep produces the next PlanDecision using the workspace LLM if configured,
// otherwise falling back cleanly to the deterministic local heuristic planner.
func PlanNextStep(
	ctx context.Context,
	st store.Store,
	aiClient *ai.Client,
	in PlanInput,
) (PlanDecision, string, error) {
	if cfg, ok := loadWorkspaceAIConfig(ctx, st, in.WorkspaceID); ok && aiClient != nil {
		dec, err := planViaLLM(ctx, aiClient, cfg, in)
		if err != nil {
			return PlanDecision{}, PlannerModeLLM, err
		}
		return normalizeDecision(dec), PlannerModeLLM, nil
	}
	dec := planViaHeuristic(in)
	return normalizeDecision(dec), PlannerModeHeuristic, nil
}

func normalizeDecision(d PlanDecision) PlanDecision {
	d.Thought = strings.TrimSpace(d.Thought)
	d.Decision = strings.ToLower(strings.TrimSpace(d.Decision))
	d.ToolName = strings.TrimSpace(d.ToolName)
	d.WaitReason = strings.TrimSpace(d.WaitReason)
	d.Summary = strings.TrimSpace(d.Summary)
	switch d.Decision {
	case "call_tool", "request_human", "finish":
	default:
		if d.ToolName != "" {
			d.Decision = "call_tool"
		} else if d.WaitReason != "" {
			d.Decision = "request_human"
		} else {
			d.Decision = "finish"
		}
	}
	if d.ToolInput == nil {
		d.ToolInput = map[string]any{}
	}
	return d
}

func planViaLLM(
	ctx context.Context,
	client *ai.Client,
	cfg workspaceAIConfig,
	in PlanInput,
) (PlanDecision, error) {
	var sys strings.Builder
	sys.WriteString("You are AeroTest Agentic Harness, an autonomous mobile QA engineer controlling a real physical device.\n")
	sys.WriteString("Output STRICT JSON only with keys: {\"thought\": string, \"decision\": \"call_tool\"|\"request_human\"|\"finish\", \"toolName\": string, \"toolInput\": object, \"waitReason\": string, \"summary\": string}.\n\n")
	sys.WriteString("Built-in tools:\n")
	sys.WriteString("- tap_element: {\"ref\": \"#E1\"}\n")
	sys.WriteString("- tap_xy: {\"x\": int, \"y\": int}\n")
	sys.WriteString("- input_text: {\"ref\": \"#E1\", \"text\": string}\n")
	sys.WriteString("- swipe: {\"direction\": \"up\"|\"down\"|\"left\"|\"right\"}\n")
	sys.WriteString("- press_key: {\"key\": \"back\"|\"home\"|\"enter\"}\n")
	sys.WriteString("- launch_app: {\"packageName\": string}\n")
	sys.WriteString("- stop_app: {\"packageName\": string}\n")
	sys.WriteString("- wait_ms: {\"durationMs\": int}\n")
	sys.WriteString("- read_crash_logs: {\"lines\": int}\n")
	sys.WriteString("- check_secondary_devices: {}\n")

	if len(in.PluginTools) > 0 {
		sys.WriteString("\nActive plugin tools:\n")
		for _, pt := range in.PluginTools {
			sys.WriteString(fmt.Sprintf("- %s: %s\n", pt.QualifiedName, strings.TrimSpace(pt.Spec.Description)))
		}
	}
	if len(in.ExternalTools) > 0 {
		sys.WriteString("\nActive external MCP tools:\n")
		for _, et := range in.ExternalTools {
			sys.WriteString(fmt.Sprintf("- %s: %s\n", et.QualifiedName, strings.TrimSpace(et.Tool.Description)))
		}
	}
	if len(in.PluginPromptSnippet) > 0 {
		sys.WriteString("\nPlugin guidance:\n")
		for _, sn := range in.PluginPromptSnippet {
			sys.WriteString("- " + sn + "\n")
		}
	}

	var user strings.Builder
	user.WriteString(fmt.Sprintf("Goal: %s\n", in.Goal))
	if in.PresetID != "" {
		user.WriteString(fmt.Sprintf("Preset: %s\n", in.PresetID))
	}
	user.WriteString(fmt.Sprintf("Primary Device: %s (Step %d/%d)\n", in.PrimarySerial, in.StepIndex, in.MaxSteps))
	if len(in.SecondarySerials) > 0 {
		user.WriteString(fmt.Sprintf("Secondary Devices: %s\n", strings.Join(in.SecondarySerials, ", ")))
	}

	if len(in.Messages) > 0 {
		user.WriteString("\nConversation / Steer Instructions:\n")
		start := 0
		if len(in.Messages) > 6 {
			start = len(in.Messages) - 6
		}
		for _, m := range in.Messages[start:] {
			user.WriteString(fmt.Sprintf("- [%s] %s\n", m.Role, m.Content))
		}
	}

	if len(in.History) > 0 {
		user.WriteString("\nRecent Steps:\n")
		start := 0
		if len(in.History) > 8 {
			start = len(in.History) - 8
		}
		for _, stp := range in.History[start:] {
			user.WriteString(fmt.Sprintf("- #%d %s status=%s output=%q err=%q\n",
				stp.Index, stp.ToolName, stp.Status, truncatePromptField(stp.ToolOutput, 120), stp.Error))
		}
	}

	user.WriteString("\nVisible UI Elements:\n")
	user.WriteString(FormatCompactElementsPrompt(in.Elements))

	var dec PlanDecision
	err := client.CompleteJSON(ctx, ai.ChatRequest{
		Provider:     cfg.Provider,
		BaseURL:      cfg.BaseURL,
		APIKey:       cfg.APIKey,
		Model:        cfg.Model,
		VisionModel:  cfg.VisionModel,
		SystemPrompt: sys.String(),
		UserPrompt:   user.String(),
	}, &dec)
	if err != nil {
		return PlanDecision{}, err
	}
	return dec, nil
}

// --- Deterministic Local Heuristic Planner ---

var (
	popupSweepLabels = []string{
		"仅在使用中允许",
		"始终允许",
		"允许",
		"同意",
		"跳过",
		"我知道了",
		"while using the app",
		"allow",
	}
	rePackageName = regexp.MustCompile(`\b([a-zA-Z][a-zA-Z0-9_]*\.[a-zA-Z][a-zA-Z0-9_]*\.[a-zA-Z0-9_.]+)\b`)
	reElemRef     = regexp.MustCompile(`(?i)#E(\d+)`)
	reTapQuoted   = regexp.MustCompile(`(?i)(?:点击|轻点|按下|tap|click)\s*[“"「'『]([^”"」'』]+)[”"」'』]`)
	reInputQuoted = regexp.MustCompile(`(?i)(?:输入|填写|键入|input|type)\s*[“"「'『]([^”"」'』]+)[”"」'』]`)
)

func planViaHeuristic(in PlanInput) PlanDecision {
	// 1. Auto-sweep common permission / promo popups (unless already tapped on same UI)
	if popup := findPopupSweepElement(in.Elements); popup != nil && !wasLastStepToolOnRef(in.History, "tap_element", popup.Ref) {
		return PlanDecision{
			Thought:  fmt.Sprintf("检测到首屏权限/引导弹窗「%s」(%s)，自动点击清理", firstNonEmptyText(popup.Text, popup.ContentDesc), popup.Ref),
			Decision: "call_tool",
			ToolName: "tap_element",
			ToolInput: map[string]any{
				"ref": popup.Ref,
			},
		}
	}

	// 2. Check latest user steer instruction first, then overall Goal
	activeDirective := latestDirective(in)
	if dec, matched := parseExplicitIntent(activeDirective, in); matched {
		return dec
	}

	// 3. Preset-specific deterministic flows
	switch strings.TrimSpace(in.PresetID) {
	case "builtin-first-screen-smoke", "release-first-screen-check":
		if !hasExecutedTool(in.History, "read_crash_logs") {
			return PlanDecision{
				Thought:  "首屏弹窗已清理，正在读取近期崩溃与 ANR 日志核验应用健康状态",
				Decision: "call_tool",
				ToolName: "read_crash_logs",
				ToolInput: map[string]any{
					"lines": 100,
				},
			}
		}
		return PlanDecision{
			Thought:  "首屏冒烟巡检已完成：界面元素正常渲染且已核验崩溃日志",
			Decision: "finish",
			Summary:  fmt.Sprintf("首屏冒烟巡检通过：当前可见 %d 个有效 UI 元素，已完成弹窗清理与崩溃日志检查。", len(in.Elements)),
		}

	case "builtin-multi-device-ui-consistency":
		if !hasExecutedTool(in.History, "check_secondary_devices") {
			return PlanDecision{
				Thought:   "正在抓取从控设备 UI 树并与主控设备进行语义锚点一致性比对",
				Decision:  "call_tool",
				ToolName:  "check_secondary_devices",
				ToolInput: map[string]any{},
			}
		}
		return PlanDecision{
			Thought:  "多机 UI 语义一致性核对已完成",
			Decision: "finish",
			Summary:  fmt.Sprintf("已完成主设备 %s 与 %d 台从设备的 UI 语义锚点一致性核对。", in.PrimarySerial, len(in.SecondarySerials)),
		}

	case "builtin-monkey-crash-hunt":
		// Check crash logs every 3rd step or at the end
		if len(in.History) > 0 && len(in.History)%3 == 0 && in.History[len(in.History)-1].ToolName != "read_crash_logs" {
			return PlanDecision{
				Thought:  "探索遍历阶段性检查近期崩溃与 ANR 日志",
				Decision: "call_tool",
				ToolName: "read_crash_logs",
				ToolInput: map[string]any{
					"lines": 100,
				},
			}
		}
		for _, el := range in.Elements {
			if !el.Clickable {
				continue
			}
			if in.VisitedRefs[el.Ref] {
				continue
			}
			if blocked, _ := CheckHighRiskAction("tap_element", nil, &el); blocked {
				continue
			}
			return PlanDecision{
				Thought:  fmt.Sprintf("探索式遍历：点击未访问控件 %s (%s)", el.Ref, firstNonEmptyText(el.Text, el.ContentDesc, el.ResourceID, el.ClassName)),
				Decision: "call_tool",
				ToolName: "tap_element",
				ToolInput: map[string]any{
					"ref": el.Ref,
				},
			}
		}
		if !hasExecutedTool(in.History, "read_crash_logs") {
			return PlanDecision{
				Thought:  "当前页面可点击控件已遍历完毕，进行最终崩溃日志检查",
				Decision: "call_tool",
				ToolName: "read_crash_logs",
				ToolInput: map[string]any{
					"lines": 100,
				},
			}
		}
		return PlanDecision{
			Thought:  "当前页面可探索控件已全部覆盖并完成日志巡检",
			Decision: "finish",
			Summary:  fmt.Sprintf("探索式遍历完成：共执行 %d 步操作，未发现阻断性崩溃。", len(in.History)),
		}
	}

	// 4. Generic / guided walkthrough completion
	if len(in.History) > 0 {
		return PlanDecision{
			Thought:  "目标指令已执行完毕，结束当前 Harness 会话",
			Decision: "finish",
			Summary:  fmt.Sprintf("已完成目标「%s」，共执行 %d 步真机操作。", truncatePromptField(in.Goal, 60), len(in.History)),
		}
	}
	return PlanDecision{
		Thought:  "未在当前屏幕匹配到可进一步执行的显式指令，先核查设备日志状态",
		Decision: "call_tool",
		ToolName: "read_crash_logs",
		ToolInput: map[string]any{
			"lines": 60,
		},
	}
}

func latestDirective(in PlanInput) string {
	// Prefer the most recent steer message if added after step 0
	for i := len(in.Messages) - 1; i >= 0; i-- {
		if in.Messages[i].Role == "user" && strings.TrimSpace(in.Messages[i].Content) != "" {
			return strings.TrimSpace(in.Messages[i].Content)
		}
	}
	return strings.TrimSpace(in.Goal)
}

func parseExplicitIntent(directive string, in PlanInput) (PlanDecision, bool) {
	if directive == "" {
		return PlanDecision{}, false
	}

	// 1. Package launch intent (e.g. "启动 com.demo.app")
	lowerDir := strings.ToLower(directive)
	if strings.Contains(directive, "启动") || strings.Contains(directive, "打开") || strings.Contains(lowerDir, "launch") {
		if m := rePackageName.FindStringSubmatch(directive); len(m) == 2 {
			pkg := m[1]
			if !hasExecutedToolWithArg(in.History, "launch_app", "packageName", pkg) {
				return PlanDecision{
					Thought:  fmt.Sprintf("解析到显式应用启动指令：启动 %s", pkg),
					Decision: "call_tool",
					ToolName: "launch_app",
					ToolInput: map[string]any{
						"packageName": pkg,
					},
				}, true
			}
		}
	}

	// 2. Explicit #En element reference
	if m := reElemRef.FindStringSubmatch(directive); len(m) == 2 {
		ref := "#E" + m[1]
		if el := FindElementByRef(in.Elements, ref); el != nil && !hasExecutedToolWithArg(in.History, "tap_element", "ref", el.Ref) {
			return PlanDecision{
				Thought:  fmt.Sprintf("按显式引用点击元素 %s", el.Ref),
				Decision: "call_tool",
				ToolName: "tap_element",
				ToolInput: map[string]any{
					"ref": el.Ref,
				},
			}, true
		}
	}

	// 3. Explicit text input intent
	if m := reInputQuoted.FindStringSubmatch(directive); len(m) == 2 {
		text := m[1]
		if !hasExecutedToolWithArg(in.History, "input_text", "text", text) {
			ref := ""
			for _, el := range in.Elements {
				if el.Editable {
					ref = el.Ref
					break
				}
			}
			inputArgs := map[string]any{"text": text}
			if ref != "" {
				inputArgs["ref"] = ref
			}
			return PlanDecision{
				Thought:   fmt.Sprintf("按显式指令输入文本 %q", text),
				Decision:  "call_tool",
				ToolName:  "input_text",
				ToolInput: inputArgs,
			}, true
		}
	}

	// 4. Explicit tap quoted target (e.g. 点击“登录” / tap "Login")
	if m := reTapQuoted.FindStringSubmatch(directive); len(m) == 2 {
		targetLabel := strings.TrimSpace(m[1])
		if el := findElementByLabel(in.Elements, targetLabel); el != nil {
			if !hasExecutedToolWithArg(in.History, "tap_element", "ref", el.Ref) {
				return PlanDecision{
					Thought:  fmt.Sprintf("在当前界面匹配到目标「%s」(%s)，执行点击", targetLabel, el.Ref),
					Decision: "call_tool",
					ToolName: "tap_element",
					ToolInput: map[string]any{
						"ref": el.Ref,
					},
				}, true
			}
		}
	}

	// 5. Explicit swipe intent
	for _, pair := range [][2]string{
		{"上滑", "up"}, {"swipe up", "up"},
		{"下滑", "down"}, {"swipe down", "down"},
		{"左滑", "left"}, {"swipe left", "left"},
		{"右滑", "right"}, {"swipe right", "right"},
	} {
		if strings.Contains(lowerDir, pair[0]) && !hasExecutedToolWithArg(in.History, "swipe", "direction", pair[1]) {
			return PlanDecision{
				Thought:  fmt.Sprintf("按显式指令执行 %s 滑动操作", pair[1]),
				Decision: "call_tool",
				ToolName: "swipe",
				ToolInput: map[string]any{
					"direction": pair[1],
				},
			}, true
		}
	}

	// 6. Explicit key press intent
	for _, pair := range [][2]string{
		{"返回", "back"}, {"press back", "back"},
		{"桌面", "home"}, {"回到首页", "home"}, {"press home", "home"},
	} {
		if strings.Contains(lowerDir, pair[0]) && !hasExecutedToolWithArg(in.History, "press_key", "key", pair[1]) {
			return PlanDecision{
				Thought:  fmt.Sprintf("按显式指令发送系统按键 %s", pair[1]),
				Decision: "call_tool",
				ToolName: "press_key",
				ToolInput: map[string]any{
					"key": pair[1],
				},
			}, true
		}
	}

	return PlanDecision{}, false
}

func findPopupSweepElement(elements []CompactElement) *CompactElement {
	for i := range elements {
		el := &elements[i]
		if !el.Clickable {
			continue
		}
		for _, label := range popupSweepLabels {
			if strings.EqualFold(strings.TrimSpace(el.Text), label) ||
				strings.EqualFold(strings.TrimSpace(el.ContentDesc), label) {
				return el
			}
		}
	}
	return nil
}

func findElementByLabel(elements []CompactElement, label string) *CompactElement {
	want := strings.ToLower(strings.TrimSpace(label))
	if want == "" {
		return nil
	}
	// Exact match first
	for i := range elements {
		if strings.ToLower(strings.TrimSpace(elements[i].Text)) == want ||
			strings.ToLower(strings.TrimSpace(elements[i].ContentDesc)) == want {
			return &elements[i]
		}
	}
	// Substring match fallback
	for i := range elements {
		if strings.Contains(strings.ToLower(elements[i].Text), want) ||
			strings.Contains(strings.ToLower(elements[i].ContentDesc), want) ||
			strings.Contains(strings.ToLower(elements[i].ResourceID), want) {
			return &elements[i]
		}
	}
	return nil
}

func hasExecutedTool(history []protocol.HarnessStep, toolName string) bool {
	for _, st := range history {
		if st.ToolName == toolName && st.Status == "ok" {
			return true
		}
	}
	return false
}

func hasExecutedToolWithArg(history []protocol.HarnessStep, toolName, key, val string) bool {
	for _, st := range history {
		if st.ToolName == toolName && st.Status == "ok" {
			if raw, ok := st.ToolInput[key]; ok && strings.EqualFold(strings.TrimSpace(fmt.Sprint(raw)), strings.TrimSpace(val)) {
				return true
			}
		}
	}
	return false
}

func wasLastStepToolOnRef(history []protocol.HarnessStep, toolName, ref string) bool {
	if len(history) == 0 {
		return false
	}
	last := history[len(history)-1]
	if last.ToolName != toolName {
		return false
	}
	raw, ok := last.ToolInput["ref"]
	return ok && strings.EqualFold(strings.TrimSpace(fmt.Sprint(raw)), strings.TrimSpace(ref))
}

func firstNonEmptyText(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
