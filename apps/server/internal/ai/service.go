package ai

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/automation"
	"github.com/EricChan-dev/aerotest/apps/server/internal/hub"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

var (
	ErrInvalidInput        = errors.New("ai: invalid input")
	ErrSelfHealingDisabled = errors.New("ai: locator self-healing is disabled")
	ErrRunStillRunning     = errors.New("ai: cannot analyze test run while it is still running")
)

const (
	aiConfigSettingPrefix = "ai_config:"
	maxPromptUINodes      = 60
	maxPromptLogBytes     = 24 * 1024
	minLLMHealConfidence  = 0.70
	minHeuristicHealScore = 0.58
)

// CreditMeter is the optional Cloud / Enterprise quota metering hook invoked before AI operations.
type CreditMeter interface {
	ConsumeAICredit(ctx context.Context, workspaceID, feature string) error
}

// ServiceConfig configures the dual-engine AI Service.
type ServiceConfig struct {
	Store       store.Store
	Controller  automation.DeviceController
	Client      *Client
	CreditMeter CreditMeter
}

// Service implements AeroTest's 4-part AI Suite (Case Generation, LocatorHealer Self-Healing,
// TestRun Root-Cause Analysis, and Log Diagnostics) with OpenAI-compatible BYOK/Intranet LLM support
// and deterministic high-IQ offline heuristic fallback.
type Service struct {
	store  store.Store
	ctrl   automation.DeviceController
	client *Client

	mu          sync.RWMutex
	creditMeter CreditMeter
}

var _ automation.LocatorHealer = (*Service)(nil)

// NewService constructs a dual-engine AI Service.
func NewService(cfg ServiceConfig) *Service {
	cl := cfg.Client
	if cl == nil {
		cl = NewClient(nil)
	}
	return &Service{
		store:       cfg.Store,
		ctrl:        cfg.Controller,
		client:      cl,
		creditMeter: cfg.CreditMeter,
	}
}

// SetCreditMeter attaches or updates the optional Cloud / Enterprise AI quota CreditMeter.
func (s *Service) SetCreditMeter(m CreditMeter) {
	s.mu.Lock()
	s.creditMeter = m
	s.mu.Unlock()
}

// HasCreditMeter reports whether a non-nil CreditMeter is currently configured on Service.
func (s *Service) HasCreditMeter() bool {
	return s.getCreditMeter() != nil
}

func (s *Service) getCreditMeter() CreditMeter {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.creditMeter
}

func (s *Service) consumeCredit(ctx context.Context, workspaceID, feature string) error {
	m := s.getCreditMeter()
	if m == nil {
		return nil
	}
	return m.ConsumeAICredit(ctx, normalizeWorkspaceID(workspaceID), feature)
}

type persistedAIConfig struct {
	WorkspaceID       string                  `json:"workspaceId"`
	Provider          protocol.AIProviderType `json:"provider"`
	BaseURL           string                  `json:"baseUrl"`
	Model             string                  `json:"model"`
	VisionModel       string                  `json:"visionModel"`
	APIKey            string                  `json:"apiKey,omitempty"`
	EnableSelfHealing bool                    `json:"enableSelfHealing"`
	UpdatedAt         int64                   `json:"updatedAt"`
}

func defaultPersistedConfig(workspaceID string) persistedAIConfig {
	ws := normalizeWorkspaceID(workspaceID)
	return persistedAIConfig{
		WorkspaceID:       ws,
		Provider:          protocol.AIProviderOpenAI,
		BaseURL:           DefaultBaseURL(protocol.AIProviderOpenAI),
		Model:             DefaultModel(protocol.AIProviderOpenAI),
		VisionModel:       "",
		APIKey:            "",
		EnableSelfHealing: true,
		UpdatedAt:         0,
	}
}

func toPublicConfig(p persistedAIConfig) protocol.AIConfig {
	hasKey := strings.TrimSpace(p.APIKey) != ""
	return protocol.AIConfig{
		WorkspaceID:       p.WorkspaceID,
		Provider:          p.Provider,
		BaseURL:           p.BaseURL,
		Model:             p.Model,
		VisionModel:       p.VisionModel,
		APIKeyMasked:      MaskAPIKey(p.APIKey),
		HasAPIKey:         hasKey,
		EnableSelfHealing: p.EnableSelfHealing,
		UpdatedAt:         p.UpdatedAt,
	}
}

func canUseLLM(cfg persistedAIConfig) bool {
	if strings.TrimSpace(cfg.BaseURL) == "" {
		return false
	}
	if strings.TrimSpace(cfg.APIKey) != "" {
		return true
	}
	// Enterprise / local intranet gateways (Ollama, vLLM, internal proxy) may run keyless under "custom".
	return cfg.Provider == protocol.AIProviderCustom
}

func (s *Service) loadPersistedConfig(ctx context.Context, workspaceID string) persistedAIConfig {
	ws := normalizeWorkspaceID(workspaceID)
	def := defaultPersistedConfig(ws)
	if s.store == nil {
		return def
	}
	raw, err := s.store.GetSetting(ctx, aiConfigSettingPrefix+ws)
	if err != nil || strings.TrimSpace(raw) == "" {
		return def
	}
	var loaded persistedAIConfig
	if err := json.Unmarshal([]byte(raw), &loaded); err != nil {
		return def
	}
	loaded.WorkspaceID = ws
	if loaded.Provider == "" {
		loaded.Provider = protocol.AIProviderOpenAI
	}
	if strings.TrimSpace(loaded.BaseURL) == "" {
		loaded.BaseURL = DefaultBaseURL(loaded.Provider)
	}
	if strings.TrimSpace(loaded.Model) == "" {
		loaded.Model = DefaultModel(loaded.Provider)
	}
	return loaded
}

// GetConfig returns the workspace's masked AIConfig (never exposing the raw API key).
func (s *Service) GetConfig(ctx context.Context, workspaceID string) (protocol.AIConfig, error) {
	return toPublicConfig(s.loadPersistedConfig(ctx, workspaceID)), nil
}

// UpdateConfig validates and persists the workspace's AI configuration, masking the API key in the returned AIConfig.
func (s *Service) UpdateConfig(
	ctx context.Context,
	workspaceID string,
	req protocol.AIConfigUpdateRequest,
) (protocol.AIConfig, error) {
	if s.store == nil {
		return protocol.AIConfig{}, errors.New("ai: persistence store is not configured")
	}
	ws := normalizeWorkspaceID(workspaceID)
	existing := s.loadPersistedConfig(ctx, ws)

	prov, baseURL, err := ValidateProviderAndBaseURL(req.Provider, req.BaseURL)
	if err != nil {
		return protocol.AIConfig{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}

	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = DefaultModel(prov)
	}

	apiKey := existing.APIKey
	incomingKey := strings.TrimSpace(req.APIKey)
	switch {
	case incomingKey == "":
		// Empty keeps existing stored key
	case incomingKey == protocol.AIClearAPIKeySentinel:
		apiKey = ""
	case existing.APIKey != "" && incomingKey == MaskAPIKey(existing.APIKey):
		// Guard against clients accidentally re-submitting the masked display placeholder
	default:
		apiKey = incomingKey
	}

	updated := persistedAIConfig{
		WorkspaceID:       ws,
		Provider:          prov,
		BaseURL:           baseURL,
		Model:             model,
		VisionModel:       strings.TrimSpace(req.VisionModel),
		APIKey:            apiKey,
		EnableSelfHealing: req.EnableSelfHealing,
		UpdatedAt:         time.Now().UnixMilli(),
	}

	raw, err := json.Marshal(updated)
	if err != nil {
		return protocol.AIConfig{}, fmt.Errorf("ai: encode config: %w", err)
	}
	if err := s.store.SetSetting(ctx, aiConfigSettingPrefix+ws, string(raw)); err != nil {
		return protocol.AIConfig{}, err
	}
	return toPublicConfig(updated), nil
}

// --- 1) AI Natural-Language + Live UI Tree TestCase Generation ---

type uiElementSummary struct {
	Index               int               `json:"index"`
	ClassName           string            `json:"className"`
	PackageName         string            `json:"packageName,omitempty"`
	ResourceID          string            `json:"resourceId,omitempty"`
	ResourceIDTail      string            `json:"resourceIdTail,omitempty"`
	Text                string            `json:"text,omitempty"`
	ContentDesc         string            `json:"contentDesc,omitempty"`
	Clickable           bool              `json:"clickable"`
	Editable            bool              `json:"editable,omitempty"`
	Scrollable          bool              `json:"scrollable,omitempty"`
	Bounds              protocol.UIBounds `json:"bounds"`
	XPath               string            `json:"xpath,omitempty"`
	SemanticFingerprint string            `json:"semanticFingerprint,omitempty"`
	node                protocol.UINode
}

// GenerateTestCase generates a runnable protocol.TestCase from natural-language intent and optional live device UI hierarchy.
func (s *Service) GenerateTestCase(
	ctx context.Context,
	workspaceID string,
	req protocol.AIGenerateCaseRequest,
) (protocol.AIGenerateCaseResponse, error) {
	ws := normalizeWorkspaceID(workspaceID)
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return protocol.AIGenerateCaseResponse{}, fmt.Errorf("%w: prompt must not be empty", ErrInvalidInput)
	}

	if err := s.consumeCredit(ctx, ws, "generate_case"); err != nil {
		return protocol.AIGenerateCaseResponse{}, err
	}

	projectID := strings.TrimSpace(req.ProjectID)
	if projectID == "" {
		projectID = protocol.DefaultProjectID
	}
	platform := strings.ToLower(strings.TrimSpace(req.Platform))
	serial := strings.TrimSpace(req.Serial)

	var (
		liveTree    protocol.UIHierarchyResult
		hasLiveTree bool
		uiCatalog   []uiElementSummary
		notes       []string
	)

	if serial != "" && s.ctrl != nil {
		dev, devErr := s.ctrl.GetDevice(ctx, ws, serial)
		if devErr != nil {
			if errors.Is(devErr, hub.ErrDeviceBusy) {
				return protocol.AIGenerateCaseResponse{}, devErr
			}
			notes = append(notes, fmt.Sprintf("设备 %s 当前不可达，已基于纯语义意图生成步骤", serial))
		} else {
			if platform == "" {
				platform = dev.EffectivePlatform()
			}
			if tree, dumpErr := s.ctrl.DumpUIHierarchy(ctx, ws, serial); dumpErr == nil {
				liveTree = tree
				hasLiveTree = true
				uiCatalog = extractInteractiveElements(tree)
				notes = append(notes, fmt.Sprintf("已结合真机 %s 实时 UI 树（提取 %d 个交互控件）完成定位绑定", serial, len(uiCatalog)))
			} else if errors.Is(dumpErr, hub.ErrDeviceBusy) {
				return protocol.AIGenerateCaseResponse{}, dumpErr
			}
		}
	}
	if platform == "" {
		platform = protocol.PlatformAndroid
	}

	cfg := s.loadPersistedConfig(ctx, ws)
	caseName := strings.TrimSpace(req.Name)
	var (
		steps      []protocol.TestStep
		desc       string
		engineUsed = protocol.AIEngineHeuristicDOM
	)

	if canUseLLM(cfg) {
		llmName, llmDesc, llmSteps, llmErr := s.generateCaseViaLLM(ctx, cfg, platform, prompt, uiCatalog)
		if llmErr == nil && len(llmSteps) > 0 {
			steps = normalizeGeneratedSteps(llmSteps, liveTree, hasLiveTree, uiCatalog)
			if caseName == "" {
				caseName = llmName
			}
			desc = llmDesc
			engineUsed = protocol.AIEngineLLM
		} else if llmErr != nil {
			notes = append(notes, "LLM 网关响应异常，已自动回退至离线启发式 DOM 引擎: "+llmErr.Error())
		}
	}

	if len(steps) == 0 {
		steps = generateStepsHeuristicDOM(prompt, platform, liveTree, hasLiveTree, uiCatalog)
		steps = normalizeGeneratedSteps(steps, liveTree, hasLiveTree, uiCatalog)
		engineUsed = protocol.AIEngineHeuristicDOM
		if !canUseLLM(cfg) {
			notes = append(notes, "当前使用离线启发式 DOM 语义引擎（配置 AI API Key 或内网网关可启用大模型深度生成）")
		}
	}

	if caseName == "" {
		caseName = deriveCaseNameFromPrompt(prompt)
	}
	if desc == "" {
		desc = "AI 自动生成用例：" + truncateRunes(prompt, 120)
	}

	caseID, err := randomPrefixedID("tc_", 8)
	if err != nil {
		return protocol.AIGenerateCaseResponse{}, err
	}
	now := time.Now().UnixMilli()
	tc := protocol.TestCase{
		ID:          caseID,
		WorkspaceID: ws,
		ProjectID:   projectID,
		Name:        caseName,
		Description: desc,
		Platform:    platform,
		Steps:       steps,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	if s.store != nil {
		if err := s.store.CreateOrUpdateTestCase(ctx, tc); err != nil {
			return protocol.AIGenerateCaseResponse{}, err
		}
	}

	return protocol.AIGenerateCaseResponse{
		TestCase:   tc,
		EngineUsed: engineUsed,
		Notes:      strings.Join(notes, "；"),
	}, nil
}

func (s *Service) generateCaseViaLLM(
	ctx context.Context,
	cfg persistedAIConfig,
	platform, prompt string,
	uiCatalog []uiElementSummary,
) (string, string, []protocol.TestStep, error) {
	sysPrompt := `你是 AeroTest 移动自动化测试架构师。请将用户的自然语言测试意图转化为严格合法的 JSON 测试用例对象。
不要输出任何解释文字，只输出单个 JSON 对象，格式如下：
{
  "name": "用例名称",
  "description": "用例说明",
  "steps": [
    {
      "name": "步骤说明",
      "type": "tap | doubleTap | longPress | swipe | inputText | clearText | keyEvent | launchApp | stopApp | waitMs | assertExists | assertTextContains | screenshot",
      "strategy": "id | accessibilityId | text | xpath | semantic | coordinates",
      "selector": "优先使用实时控件树中的 resourceId / text / contentDesc / xpath",
      "text": "输入文本或断言文本(可选)",
      "keyCode": 0,
      "packageName": "包名(仅 launchApp/stopApp)",
      "durationMs": 0,
      "endNormX": 0,
      "endNormY": 0,
      "timeoutMs": 5000,
      "onError": "abort"
    }
  ]
}`

	var userPrompt strings.Builder
	fmt.Fprintf(&userPrompt, "目标平台: %s\n测试需求: %s\n", platform, prompt)
	if len(uiCatalog) > 0 {
		catJSON, _ := json.Marshal(uiCatalog)
		fmt.Fprintf(&userPrompt, "\n当前真机屏幕交互控件树摘要 (JSON):\n%s\n请优先绑定真实存在的控件定位符！", string(catJSON))
	}

	rawText, err := s.client.Complete(ctx, ChatRequest{
		Provider:     cfg.Provider,
		BaseURL:      cfg.BaseURL,
		APIKey:       cfg.APIKey,
		Model:        cfg.Model,
		SystemPrompt: sysPrompt,
		UserPrompt:   userPrompt.String(),
	})
	if err != nil {
		return "", "", nil, err
	}

	jsonStr, err := ExtractJSON(rawText)
	if err != nil {
		return "", "", nil, err
	}

	trimmed := strings.TrimSpace(jsonStr)
	if strings.HasPrefix(trimmed, "[") {
		var steps []protocol.TestStep
		if err := json.Unmarshal([]byte(trimmed), &steps); err != nil {
			return "", "", nil, err
		}
		return "", "", steps, nil
	}

	var wrapper struct {
		Name        string              `json:"name"`
		Description string              `json:"description"`
		Steps       []protocol.TestStep `json:"steps"`
	}
	if err := json.Unmarshal([]byte(trimmed), &wrapper); err != nil {
		return "", "", nil, err
	}
	return strings.TrimSpace(wrapper.Name), strings.TrimSpace(wrapper.Description), wrapper.Steps, nil
}

// --- 2) AI Visual / Semantic Locator Self-Healing (implements automation.LocatorHealer) ---

type healerCandidate struct {
	Index           int
	Node            protocol.UINode
	PromotedParent  *protocol.UINode
	HasClickableAnc bool
}

// HealLocator implements automation.LocatorHealer, automatically healing broken UI selectors during Runner playback.
func (s *Service) HealLocator(
	ctx context.Context,
	step protocol.TestStep,
	tree protocol.UIHierarchyResult,
	screenshotBase64 string,
) (*protocol.UINode, string, error) {
	ws := protocol.DefaultWorkspaceID
	if p, ok := auth.PrincipalFromContext(ctx); ok && strings.TrimSpace(p.WorkspaceID) != "" {
		ws = strings.TrimSpace(p.WorkspaceID)
	}

	cfg := s.loadPersistedConfig(ctx, ws)
	if !cfg.EnableSelfHealing {
		return nil, "", ErrSelfHealingDisabled
	}

	if err := s.consumeCredit(ctx, ws, "self_heal"); err != nil {
		return nil, "", err
	}

	candidates := collectHealerCandidates(tree)
	if len(candidates) == 0 {
		return nil, "", automation.ErrElementNotFound
	}

	if canUseLLM(cfg) {
		healedNode, reason, decided, llmErr := s.healViaLLM(ctx, cfg, step, candidates, screenshotBase64)
		if llmErr == nil && decided {
			if healedNode == nil {
				return nil, "", automation.ErrElementNotFound
			}
			return healedNode, reason, nil
		}
	}

	return healViaHeuristic(step, tree, candidates)
}

func (s *Service) healViaLLM(
	ctx context.Context,
	cfg persistedAIConfig,
	step protocol.TestStep,
	candidates []healerCandidate,
	screenshotBase64 string,
) (*protocol.UINode, string, bool, error) {
	type promptCand struct {
		Index       int               `json:"index"`
		ClassName   string            `json:"className"`
		ResourceID  string            `json:"resourceId,omitempty"`
		Text        string            `json:"text,omitempty"`
		ContentDesc string            `json:"contentDesc,omitempty"`
		Clickable   bool              `json:"clickable"`
		Bounds      protocol.UIBounds `json:"bounds"`
	}

	limit := len(candidates)
	if limit > maxPromptUINodes {
		limit = maxPromptUINodes
	}
	list := make([]promptCand, 0, limit)
	for i := 0; i < limit; i++ {
		n := candidates[i].Node
		list = append(list, promptCand{
			Index:       i,
			ClassName:   n.ClassName,
			ResourceID:  n.ResourceID,
			Text:        n.Text,
			ContentDesc: n.ContentDesc,
			Clickable:   n.Clickable || candidates[i].HasClickableAnc,
			Bounds:      n.Bounds,
		})
	}

	stepJSON, _ := json.Marshal(step)
	candsJSON, _ := json.Marshal(list)

	sysPrompt := `你是 AeroTest AI 视觉与语义定位自愈引擎。原测试步骤的定位符因 App 改版而失效，请从当前屏幕候选控件列表中找出语义等价的目标控件。
只允许返回如下 JSON 对象（若无匹配控件，设 candidateIndex 为 -1，confidence 为 0）：
{"candidateIndex": 0, "confidence": 0.92, "reason": "简明中文自愈原因"}`

	userPrompt := fmt.Sprintf("失效步骤:\n%s\n\n当前屏幕候选控件列表:\n%s", string(stepJSON), string(candsJSON))

	var reply struct {
		CandidateIndex int     `json:"candidateIndex"`
		Confidence     float64 `json:"confidence"`
		Reason         string  `json:"reason"`
	}
	if err := s.client.CompleteJSON(ctx, ChatRequest{
		Provider:         cfg.Provider,
		BaseURL:          cfg.BaseURL,
		APIKey:           cfg.APIKey,
		Model:            cfg.Model,
		VisionModel:      cfg.VisionModel,
		SystemPrompt:     sysPrompt,
		UserPrompt:       userPrompt,
		ScreenshotBase64: screenshotBase64,
	}, &reply); err != nil {
		return nil, "", false, err
	}

	if reply.CandidateIndex < 0 || reply.CandidateIndex >= limit || reply.Confidence < minLLMHealConfidence {
		return nil, "", true, nil
	}

	chosen := resolveCandidateActionNode(candidates[reply.CandidateIndex], step.Type)
	reason := strings.TrimSpace(reply.Reason)
	if reason == "" {
		reason = fmt.Sprintf("匹配候选控件 #%d (%s)", reply.CandidateIndex, describeNodeBrief(chosen))
	}
	return &chosen, fmt.Sprintf("[llm %.0f%%] %s", reply.Confidence*100, reason), true, nil
}

// --- 3) AI TestRun Report Deep Root-Cause Analysis ---

// AnalyzeTestRun inspects a persisted TestRun, generates structured root-cause diagnosis and fix recommendations,
// and updates TestRun.AISummary in SQLite.
func (s *Service) AnalyzeTestRun(
	ctx context.Context,
	workspaceID, runID string,
) (protocol.AIRunAnalysisResponse, error) {
	if s.store == nil {
		return protocol.AIRunAnalysisResponse{}, errors.New("ai: persistence store is not configured")
	}
	ws := normalizeWorkspaceID(workspaceID)
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return protocol.AIRunAnalysisResponse{}, fmt.Errorf("%w: runId is required", ErrInvalidInput)
	}

	run, err := s.store.GetTestRun(ctx, ws, runID)
	if err != nil {
		return protocol.AIRunAnalysisResponse{}, err
	}
	if run.Status == protocol.TestRunStatusRunning {
		return protocol.AIRunAnalysisResponse{}, ErrRunStillRunning
	}

	if err := s.consumeCredit(ctx, ws, "analyze_run"); err != nil {
		return protocol.AIRunAnalysisResponse{}, err
	}

	devOSInfo := s.lookupDeviceOSContext(ctx, ws, run.DeviceSerial)
	cfg := s.loadPersistedConfig(ctx, ws)

	var (
		resp    protocol.AIRunAnalysisResponse
		llmDone bool
	)

	if canUseLLM(cfg) {
		if llmResp, llmErr := s.analyzeRunViaLLM(ctx, cfg, run, devOSInfo); llmErr == nil && strings.TrimSpace(llmResp.Summary) != "" {
			resp = llmResp
			resp.RunID = run.ID
			resp.EngineUsed = protocol.AIEngineLLM
			llmDone = true
		}
	}

	if !llmDone {
		resp = analyzeRunHeuristic(run, devOSInfo)
		resp.RunID = run.ID
		resp.EngineUsed = protocol.AIEngineHeuristicRules
	}
	if len(resp.Recommendations) == 0 {
		resp.Recommendations = []string{"建议结合真机实时 UI 树核对步骤定位策略，并为关键步骤开启语义指纹定位。"}
	}

	aiSummary := resp.Summary
	if strings.TrimSpace(resp.RootCause) != "" && !strings.Contains(aiSummary, resp.RootCause) {
		aiSummary = resp.Summary + "｜根因：" + resp.RootCause
	}
	// Re-fetch latest TestRun right before persisting AISummary so concurrent updates are never overwritten.
	latestRun, err := s.store.GetTestRun(ctx, ws, runID)
	if err != nil {
		return protocol.AIRunAnalysisResponse{}, err
	}
	latestRun.AISummary = aiSummary
	if err := s.store.UpdateTestRun(ctx, latestRun); err != nil {
		return protocol.AIRunAnalysisResponse{}, err
	}

	return resp, nil
}

func (s *Service) lookupDeviceOSContext(ctx context.Context, workspaceID, serial string) string {
	serial = strings.TrimSpace(serial)
	if serial == "" {
		return ""
	}
	if s.ctrl != nil {
		if d, err := s.ctrl.GetDevice(ctx, workspaceID, serial); err == nil {
			return fmt.Sprintf("%s %s (Platform=%s, OS=%s, SDK=%d, %dx%d)",
				d.Brand, d.Model, d.EffectivePlatform(), d.AndroidVersion, d.SDKInt, d.Width, d.Height)
		}
	}
	if s.store != nil {
		if devs, err := s.store.ListDevices(ctx, workspaceID); err == nil {
			for _, d := range devs {
				if d.Serial == serial {
					return fmt.Sprintf("%s %s (OS=%s, SDK=%d, %dx%d)",
						d.Brand, d.Model, d.AndroidVersion, d.SDKInt, d.Width, d.Height)
				}
			}
		}
	}
	return ""
}

func (s *Service) analyzeRunViaLLM(
	ctx context.Context,
	cfg persistedAIConfig,
	run protocol.TestRun,
	devOSInfo string,
) (protocol.AIRunAnalysisResponse, error) {
	compact := run
	var failedShot string
	if len(run.Steps) > 0 {
		compact.Steps = make([]protocol.StepRunResult, len(run.Steps))
		for i, st := range run.Steps {
			cp := st
			if cp.Status == protocol.StepStatusFail && failedShot == "" && cp.ScreenshotBase64 != "" {
				failedShot = cp.ScreenshotBase64
			}
			cp.ScreenshotBase64 = ""
			compact.Steps[i] = cp
		}
	}

	runJSON, _ := json.Marshal(compact)
	sysPrompt := `你是 AeroTest 自动化测试报告诊断专家。请分析给定的 TestRun 执行记录（含失败步骤、自愈记录与设备系统信息），输出严格的中文 JSON 对象：
{"summary": "一句话总结执行结论", "rootCause": "深层失败或变更根因分析", "recommendations": ["可落地的修复建议1", "修复建议2"]}`

	userPrompt := fmt.Sprintf("设备环境: %s\nTestRun 详情:\n%s", devOSInfo, string(runJSON))

	var out struct {
		Summary         string   `json:"summary"`
		RootCause       string   `json:"rootCause"`
		Recommendations []string `json:"recommendations"`
	}
	if err := s.client.CompleteJSON(ctx, ChatRequest{
		Provider:         cfg.Provider,
		BaseURL:          cfg.BaseURL,
		APIKey:           cfg.APIKey,
		Model:            cfg.Model,
		VisionModel:      cfg.VisionModel,
		SystemPrompt:     sysPrompt,
		UserPrompt:       userPrompt,
		ScreenshotBase64: failedShot,
	}, &out); err != nil {
		return protocol.AIRunAnalysisResponse{}, err
	}

	return protocol.AIRunAnalysisResponse{
		RunID:           run.ID,
		Summary:         strings.TrimSpace(out.Summary),
		RootCause:       strings.TrimSpace(out.RootCause),
		Recommendations: cleanStringSlice(out.Recommendations),
		EngineUsed:      protocol.AIEngineLLM,
	}, nil
}

// --- 4) AI Logcat & Sidecar Log Troubleshooting Assistant ---

// DiagnoseLogs analyzes Android Logcat, iOS WDA/usbmuxd, desktop sidecar, or server logs and returns root-cause & fix guidance.
func (s *Service) DiagnoseLogs(
	ctx context.Context,
	workspaceID string,
	req protocol.AILogDiagnosisRequest,
) (protocol.AILogDiagnosisResponse, error) {
	ws := normalizeWorkspaceID(workspaceID)
	rawLogs := strings.TrimSpace(req.Logs)
	if rawLogs == "" {
		return protocol.AILogDiagnosisResponse{}, fmt.Errorf("%w: logs must not be empty", ErrInvalidInput)
	}

	if err := s.consumeCredit(ctx, ws, "diagnose_logs"); err != nil {
		return protocol.AILogDiagnosisResponse{}, err
	}

	source := strings.ToLower(strings.TrimSpace(req.Source))
	if source == "" {
		source = protocol.AILogSourceLogcat
	}

	now := time.Now().UnixMilli()
	cfg := s.loadPersistedConfig(ctx, ws)

	if canUseLLM(cfg) {
		if llmResp, llmErr := s.diagnoseLogsViaLLM(ctx, cfg, source, strings.TrimSpace(req.DeviceModel), rawLogs); llmErr == nil && strings.TrimSpace(llmResp.Summary) != "" {
			llmResp.EngineUsed = protocol.AIEngineLLM
			llmResp.AnalyzedAt = now
			return llmResp, nil
		}
	}

	heur := diagnoseLogsHeuristic(source, strings.TrimSpace(req.DeviceModel), rawLogs)
	heur.EngineUsed = protocol.AIEngineHeuristicRules
	heur.AnalyzedAt = now
	return heur, nil
}

func (s *Service) diagnoseLogsViaLLM(
	ctx context.Context,
	cfg persistedAIConfig,
	source, deviceModel, rawLogs string,
) (protocol.AILogDiagnosisResponse, error) {
	excerpt := boundLogsForPrompt(rawLogs, maxPromptLogBytes)
	sysPrompt := `你是 AeroTest 移动端系统与真机云控排障专家（精通 Android Logcat/ADB/Scrcpy MediaCodec 与 iOS usbmuxd/WDA）。
请对输入的日志片段进行根因诊断，只输出严格合法的中文 JSON 对象：
{
  "summary": "简明故障摘要",
  "rootCause": "精准技术根因与关键异常栈解释",
  "severity": "info | warning | critical",
  "category": "APP_CRASH | ANR_FREEZE | MEMORY_OOM | MEDIA_CODEC | APK_INSTALL | PERMISSION_DENIAL | ADB_AUTH | IOS_WDA_USBMUX | GENERAL",
  "recommendations": ["具体可执行的排查或修复命令/步骤1", "修复步骤2"]
}`
	userPrompt := fmt.Sprintf("日志来源: %s\n设备型号: %s\n日志内容:\n%s", source, deviceModel, excerpt)

	var out protocol.AILogDiagnosisResponse
	if err := s.client.CompleteJSON(ctx, ChatRequest{
		Provider:     cfg.Provider,
		BaseURL:      cfg.BaseURL,
		APIKey:       cfg.APIKey,
		Model:        cfg.Model,
		SystemPrompt: sysPrompt,
		UserPrompt:   userPrompt,
	}, &out); err != nil {
		return protocol.AILogDiagnosisResponse{}, err
	}

	out.Summary = strings.TrimSpace(out.Summary)
	out.RootCause = strings.TrimSpace(out.RootCause)
	out.Severity = normalizeSeverity(out.Severity)
	if strings.TrimSpace(out.Category) == "" {
		out.Category = "GENERAL"
	}
	out.Recommendations = cleanStringSlice(out.Recommendations)
	if len(out.Recommendations) == 0 {
		out.Recommendations = []string{"建议抓取完整复现时间窗口的日志及诊断包进一步比对。"}
	}
	return out, nil
}

// ============================================================================
// Deterministic High-IQ Offline Heuristic Engines
// ============================================================================

var (
	packageIDPattern   = regexp.MustCompile(`\b([a-zA-Z][a-zA-Z0-9_]*(?:\.[a-zA-Z0-9_]+){1,6})\b`)
	resourceIDFullPat  = regexp.MustCompile(`\b([a-zA-Z][a-zA-Z0-9_.]*:id/[a-zA-Z0-9_.-]+)\b`)
	waitDurationPat    = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*(ms|毫秒|s|sec|seconds?|秒)?`)
	quotedSpanPat      = regexp.MustCompile(`["'“”‘’「」『』《》]([^"'“”‘’「」『』《》]+)["'“”‘’「」『』《》]`)
	numberedPrefixPat  = regexp.MustCompile(`^\s*\d+[.)、]\s*`)
	installFailedPat   = regexp.MustCompile(`INSTALL_[A-Z0-9_]+`)
	javaExceptionPat   = regexp.MustCompile(`([a-zA-Z0-9_.$]+(?:Exception|Error))(?::\s*([^\r\n]+))?`)
	anrProcessPat      = regexp.MustCompile(`ANR in ([^\r\n(]+)(?:\s*\(([^)]+)\))?`)
	clauseSeparatorPat = regexp.MustCompile(`[\r\n;；。，]+|\s+(?:然后|接着|随后|再|并且|最后|then|and then)\s+`)
)

func extractInteractiveElements(tree protocol.UIHierarchyResult) []uiElementSummary {
	var list []uiElementSummary
	var walk func(n *protocol.UINode)
	walk = func(n *protocol.UINode) {
		if n == nil || len(list) >= maxPromptUINodes {
			return
		}
		if n.Enabled && n.ClassName != "hierarchy" && hasValidBounds(n.Bounds) {
			editable := isEditableClass(n.ClassName)
			hasLabel := strings.TrimSpace(n.ResourceID) != "" ||
				strings.TrimSpace(n.Text) != "" ||
				strings.TrimSpace(n.ContentDesc) != ""
			if n.Clickable || editable || n.Scrollable || hasLabel {
				list = append(list, uiElementSummary{
					Index:               len(list),
					ClassName:           n.ClassName,
					PackageName:         n.PackageName,
					ResourceID:          n.ResourceID,
					ResourceIDTail:      extractTailOrRaw(n.ResourceID),
					Text:                n.Text,
					ContentDesc:         n.ContentDesc,
					Clickable:           n.Clickable,
					Editable:            editable,
					Scrollable:          n.Scrollable,
					Bounds:              n.Bounds,
					XPath:               n.Locators.XPath,
					SemanticFingerprint: n.Locators.SemanticFingerprint,
					node:                *n,
				})
			}
		}
		for i := range n.Children {
			walk(&n.Children[i])
		}
	}
	walk(&tree.Root)
	return list
}

func generateStepsHeuristicDOM(
	prompt, platform string,
	tree protocol.UIHierarchyResult,
	hasTree bool,
	catalog []uiElementSummary,
) []protocol.TestStep {
	rawClauses := clauseSeparatorPat.Split(prompt, -1)
	var steps []protocol.TestStep

	for _, raw := range rawClauses {
		clause := strings.TrimSpace(numberedPrefixPat.ReplaceAllString(strings.TrimSpace(raw), ""))
		if clause == "" {
			continue
		}
		// Further split compound Chinese clauses like "启动 com.app 然后点击登录" without breaking "com.app"
		for _, sub := range splitInlineCompoundClause(clause) {
			if st, ok := parseSingleClauseToStep(sub, platform, tree, hasTree, catalog); ok {
				steps = append(steps, st)
			}
		}
	}

	if len(steps) == 0 {
		// Fallback: try binding prompt directly against live UI controls, or assert/screenshot
		if matched, ok := matchBestCatalogElement(prompt, catalog, false); ok {
			steps = append(steps, buildElementBoundStep(protocol.StepTap, "点击 "+describeElementLabel(matched), matched, tree))
		} else {
			steps = append(steps, protocol.TestStep{
				Name: "捕获屏幕状态截图",
				Type: protocol.StepScreenshot,
			})
		}
	}
	return steps
}

func splitInlineCompoundClause(clause string) []string {
	for _, conj := range []string{"然后", "接着", "随后", "最后"} {
		if idx := strings.Index(clause, conj); idx > 0 {
			left := strings.TrimSpace(clause[:idx])
			right := strings.TrimSpace(clause[idx+len(conj):])
			var out []string
			if left != "" {
				out = append(out, left)
			}
			if right != "" {
				out = append(out, splitInlineCompoundClause(right)...)
			}
			return out
		}
	}
	return []string{clause}
}

func parseSingleClauseToStep(
	clause, _ string,
	tree protocol.UIHierarchyResult,
	hasTree bool,
	catalog []uiElementSummary,
) (protocol.TestStep, bool) {
	lower := strings.ToLower(clause)

	// 1. KeyEvents: Wakeup / Home / Back / Enter
	switch {
	case containsAny(lower, "唤醒", "亮屏", "wakeup", "wake up"):
		return protocol.TestStep{Name: "唤醒屏幕", Type: protocol.StepKeyEvent, KeyCode: 224}, true
	case containsAny(lower, "回到主页", "回主页", "回桌面", "按主页", "home键", "press home", "go home"):
		return protocol.TestStep{Name: "返回系统主页", Type: protocol.StepKeyEvent, KeyCode: 3}, true
	case containsAny(lower, "返回上一页", "按返回", "返回键", "后退", "press back", "go back") || lower == "返回" || lower == "back":
		return protocol.TestStep{Name: "点击系统返回键", Type: protocol.StepKeyEvent, KeyCode: 4}, true
	case containsAny(lower, "按回车", "回车键", "press enter"):
		return protocol.TestStep{Name: "发送回车键", Type: protocol.StepKeyEvent, KeyCode: 66}, true
	}

	// 2. Screenshot
	if containsAny(lower, "截图", "截屏", "screenshot", "capture screen") {
		return protocol.TestStep{Name: "保存屏幕截图", Type: protocol.StepScreenshot}, true
	}

	// 3. Wait / Sleep
	if containsAny(lower, "等待", "停留", "wait", "sleep") {
		ms := parseWaitDurationMs(clause)
		return protocol.TestStep{
			Name:       fmt.Sprintf("等待 %d ms", ms),
			Type:       protocol.StepWaitMs,
			DurationMs: ms,
		}, true
	}

	// 4. Swipe / Scroll
	if containsAny(lower, "上滑", "向上滑", "下滑", "向下滑", "左滑", "向左滑", "右滑", "向右滑", "滑动", "swipe", "scroll") {
		sx, sy, ex, ey, label := 0.5, 0.78, 0.5, 0.24, "向上滑动屏幕"
		switch {
		case containsAny(lower, "下滑", "向下滑", "swipe down", "scroll up"):
			sx, sy, ex, ey, label = 0.5, 0.24, 0.5, 0.78, "向下滑动屏幕"
		case containsAny(lower, "左滑", "向左滑", "swipe left"):
			sx, sy, ex, ey, label = 0.84, 0.5, 0.16, 0.5, "向左滑动屏幕"
		case containsAny(lower, "右滑", "向右滑", "swipe right"):
			sx, sy, ex, ey, label = 0.16, 0.5, 0.84, 0.5, "向右滑动屏幕"
		}
		return protocol.TestStep{
			Name:       label,
			Type:       protocol.StepSwipe,
			Target:     &protocol.SemanticTarget{NormX: sx, NormY: sy},
			EndNormX:   ex,
			EndNormY:   ey,
			DurationMs: 350,
		}, true
	}

	// 5. Stop App
	if containsAny(lower, "停止应用", "关闭应用", "杀掉", "强制停止", "stop app", "force stop", "close app") {
		if pkg := extractPackageName(clause, tree); pkg != "" {
			return protocol.TestStep{
				Name:        "停止应用 " + pkg,
				Type:        protocol.StepStopApp,
				PackageName: pkg,
			}, true
		}
	}

	// 6. Launch / Open App (when package identifier is present)
	if containsAny(lower, "启动", "打开", "launch", "open", "start") {
		if pkg := extractExplicitPackageName(clause); pkg != "" {
			return protocol.TestStep{
				Name:        "启动应用 " + pkg,
				Type:        protocol.StepLaunchApp,
				PackageName: pkg,
			}, true
		}
		if containsAny(lower, "启动应用", "打开应用", "launch app") {
			if pkg := extractPackageName(clause, tree); pkg != "" {
				return protocol.TestStep{
					Name:        "启动应用 " + pkg,
					Type:        protocol.StepLaunchApp,
					PackageName: pkg,
				}, true
			}
		}
	}

	// 7. Input Text / Type
	if containsAny(lower, "输入", "填写", "键入", "input", "type ", "enter ", "fill ") {
		val, fieldHint := extractInputValueAndFieldHint(clause)
		if val != "" {
			if hasTree && len(catalog) > 0 {
				if matched, ok := matchEditableCatalogElement(fieldHint, clause, catalog); ok {
					st := buildElementBoundStep(protocol.StepInputText, fmt.Sprintf("在 %s 输入 %q", describeElementLabel(matched), val), matched, tree)
					st.Text = val
					return st, true
				}
			}
			st := protocol.TestStep{
				Name: fmt.Sprintf("输入文本 %q", val),
				Type: protocol.StepInputText,
				Text: val,
			}
			if fieldHint != "" {
				applyFallbackLocator(&st, fieldHint)
			}
			return st, true
		}
	}

	// 8. Clear Text
	if containsAny(lower, "清空", "清除输入", "clear") {
		if hasTree && len(catalog) > 0 {
			if matched, ok := matchEditableCatalogElement(clause, clause, catalog); ok {
				return buildElementBoundStep(protocol.StepClearText, "清空 "+describeElementLabel(matched), matched, tree), true
			}
		}
		return protocol.TestStep{Name: "清空输入框", Type: protocol.StepClearText}, true
	}

	// 9. Assertions (断言 / 检查 / 验证 / assert / verify / check)
	if containsAny(lower, "断言", "检查", "验证", "确认包含", "确认存在", "assert", "verify", "check", "expect") {
		targetHint := extractActionTargetPhrase(clause, []string{
			"断言页面包含", "断言包含", "断言存在", "断言", "检查页面包含", "检查是否存在", "检查", "验证页面显示", "验证包含", "验证", "确认包含", "确认存在",
			"assert text", "assert exists", "assert", "verify", "check", "expect",
		})
		if hasTree && len(catalog) > 0 && targetHint != "" {
			if matched, ok := matchBestCatalogElement(targetHint, catalog, false); ok {
				if containsAny(lower, "存在", "exists") && matched.ResourceID != "" {
					return buildElementBoundStep(protocol.StepAssertExists, "断言控件存在: "+describeElementLabel(matched), matched, tree), true
				}
				assertText := firstNonEmptyStr(matched.Text, matched.ContentDesc, targetHint)
				st := buildElementBoundStep(protocol.StepAssertTextContains, fmt.Sprintf("断言包含文本 %q", assertText), matched, tree)
				st.Strategy = protocol.LocatorText
				st.Selector = assertText
				st.Text = assertText
				return st, true
			}
		}
		if targetHint == "" {
			targetHint = clause
		}
		if strings.HasPrefix(targetHint, "/") || strings.Contains(targetHint, ":id/") {
			st := protocol.TestStep{
				Name: "断言元素存在: " + targetHint,
				Type: protocol.StepAssertExists,
			}
			applyFallbackLocator(&st, targetHint)
			return st, true
		}
		return protocol.TestStep{
			Name:     fmt.Sprintf("断言页面包含 %q", targetHint),
			Type:     protocol.StepAssertTextContains,
			Strategy: protocol.LocatorText,
			Selector: targetHint,
			Text:     targetHint,
		}, true
	}

	// 10. Tap / DoubleTap / LongPress (including "打开<按钮/入口>")
	stepType := protocol.StepTap
	actionLabel := "点击"
	switch {
	case containsAny(lower, "双击", "double tap", "doubletap", "double-tap"):
		stepType = protocol.StepDoubleTap
		actionLabel = "双击"
	case containsAny(lower, "长按", "long press", "longpress", "long-press"):
		stepType = protocol.StepLongPress
		actionLabel = "长按"
	}

	if containsAny(lower, "点击", "点按", "轻触", "双击", "长按", "打开", "进入", "选择", "tap", "click", "press") {
		targetHint := extractActionTargetPhrase(clause, []string{
			"双击", "长按", "点击", "点按", "轻触", "打开", "进入", "选择",
			"double tap", "double-tap", "long press", "long-press", "tap on", "click on", "tap", "click", "press",
		})
		if targetHint != "" {
			if hasTree && len(catalog) > 0 {
				if matched, ok := matchBestCatalogElement(targetHint, catalog, false); ok {
					return buildElementBoundStep(stepType, actionLabel+" "+describeElementLabel(matched), matched, tree), true
				}
			}
			st := protocol.TestStep{
				Name: actionLabel + " " + targetHint,
				Type: stepType,
			}
			applyFallbackLocator(&st, targetHint)
			return st, true
		}
	}

	// If live UI tree has a direct match for the bare clause (e.g. "登录按钮")
	if hasTree && len(catalog) > 0 {
		if matched, ok := matchBestCatalogElement(clause, catalog, false); ok {
			return buildElementBoundStep(protocol.StepTap, "点击 "+describeElementLabel(matched), matched, tree), true
		}
	}

	return protocol.TestStep{}, false
}

func buildElementBoundStep(
	stepType protocol.StepType,
	name string,
	el uiElementSummary,
	tree protocol.UIHierarchyResult,
) protocol.TestStep {
	sem := buildSemanticTargetFromNode(el.node, tree.Width, tree.Height)
	st := protocol.TestStep{
		Name:      name,
		Type:      stepType,
		Target:    &sem,
		TimeoutMs: 5000,
		OnError:   protocol.StepErrorAbort,
	}
	switch {
	case strings.TrimSpace(el.ResourceID) != "":
		st.Strategy = protocol.LocatorID
		st.Selector = el.ResourceID
	case strings.TrimSpace(el.Text) != "":
		st.Strategy = protocol.LocatorText
		st.Selector = el.Text
	case strings.TrimSpace(el.ContentDesc) != "":
		st.Strategy = protocol.LocatorAccessibilityID
		st.Selector = el.ContentDesc
	case strings.TrimSpace(el.XPath) != "":
		st.Strategy = protocol.LocatorXPath
		st.Selector = el.XPath
	default:
		st.Strategy = protocol.LocatorSemantic
		st.Selector = el.SemanticFingerprint
	}
	return st
}

func applyFallbackLocator(st *protocol.TestStep, hint string) {
	hint = strings.TrimSpace(hint)
	switch {
	case strings.HasPrefix(hint, "/"):
		st.Strategy = protocol.LocatorXPath
		st.Selector = hint
	case strings.Contains(hint, ":id/") || strings.Contains(hint, "_"):
		st.Strategy = protocol.LocatorID
		st.Selector = hint
		st.Target = &protocol.SemanticTarget{
			ResourceID:     hint,
			ResourceIDTail: extractTailOrRaw(hint),
		}
	default:
		cleaned := cleanControlNounSuffix(hint)
		if cleaned == "" {
			cleaned = hint
		}
		st.Strategy = protocol.LocatorText
		st.Selector = cleaned
		st.Target = &protocol.SemanticTarget{Text: cleaned}
	}
}

func normalizeGeneratedSteps(
	steps []protocol.TestStep,
	tree protocol.UIHierarchyResult,
	hasTree bool,
	catalog []uiElementSummary,
) []protocol.TestStep {
	out := make([]protocol.TestStep, 0, len(steps))
	for i, st := range steps {
		st.Order = i + 1
		if strings.TrimSpace(st.ID) == "" {
			st.ID = fmt.Sprintf("step_%d", i+1)
		}
		if st.Type == "" {
			st.Type = protocol.StepTap
		}
		if strings.TrimSpace(st.Name) == "" {
			st.Name = fmt.Sprintf("Step %d (%s)", i+1, st.Type)
		}
		if st.OnError == "" {
			st.OnError = protocol.StepErrorAbort
		}
		// Enrich with live UINode SemanticTarget if LLM provided selector without Target
		if hasTree && st.Target == nil && strings.TrimSpace(st.Selector) != "" {
			for _, el := range catalog {
				if el.ResourceID == st.Selector ||
					el.ResourceIDTail == st.Selector ||
					el.Text == st.Selector ||
					el.ContentDesc == st.Selector ||
					el.XPath == st.Selector {
					sem := buildSemanticTargetFromNode(el.node, tree.Width, tree.Height)
					st.Target = &sem
					break
				}
			}
		}
		if st.Target != nil && st.Target.ResourceIDTail == "" && st.Target.ResourceID != "" {
			st.Target.ResourceIDTail = protocol.ExtractResourceIDTail(st.Target.ResourceID)
		}
		out = append(out, st)
	}
	return out
}

func buildSemanticTargetFromNode(n protocol.UINode, screenW, screenH int) protocol.SemanticTarget {
	if screenW <= 0 {
		screenW = 1080
	}
	if screenH <= 0 {
		screenH = 2400
	}
	cx := float64(n.Bounds.Left+n.Bounds.Right) / 2.0
	cy := float64(n.Bounds.Top+n.Bounds.Bottom) / 2.0
	return protocol.SemanticTarget{
		PackageName:         n.PackageName,
		ResourceID:          n.ResourceID,
		ResourceIDTail:      protocol.ExtractResourceIDTail(n.ResourceID),
		Text:                n.Text,
		ContentDesc:         n.ContentDesc,
		ClassName:           n.ClassName,
		SemanticFingerprint: n.Locators.SemanticFingerprint,
		NormX:               clampFloat01(cx / float64(screenW)),
		NormY:               clampFloat01(cy / float64(screenH)),
	}
}

func matchBestCatalogElement(query string, catalog []uiElementSummary, requireEditable bool) (uiElementSummary, bool) {
	if m := resourceIDFullPat.FindString(query); m != "" {
		for _, el := range catalog {
			if strings.EqualFold(el.ResourceID, m) {
				return el, true
			}
		}
	}

	cleaned := cleanControlNounSuffix(extractQuotedOrRaw(query))
	if cleaned == "" {
		cleaned = strings.TrimSpace(query)
	}
	qLower := strings.ToLower(cleaned)
	qTokens := tokenizeSemanticIdentifier(cleaned)

	var (
		best      uiElementSummary
		bestScore float64
	)
	for _, el := range catalog {
		if requireEditable && !el.Editable {
			continue
		}
		var score float64
		for _, field := range []string{el.Text, el.ContentDesc, el.ResourceIDTail, el.ResourceID} {
			f := strings.TrimSpace(field)
			if f == "" {
				continue
			}
			fl := strings.ToLower(f)
			switch {
			case fl == qLower:
				score = math.Max(score, 1.0)
			case strings.Contains(fl, qLower) || (len(fl) >= 2 && strings.Contains(qLower, fl)):
				score = math.Max(score, 0.82)
			}
			fTokens := tokenizeSemanticIdentifier(f)
			if synScore := tokenAndSynonymOverlap(qTokens, fTokens); synScore > score {
				score = synScore
			}
		}
		if el.Clickable && !requireEditable && score > 0 {
			score += 0.08
		}
		if el.Editable && requireEditable && score > 0 {
			score += 0.12
		}
		if score > bestScore {
			bestScore = score
			best = el
		}
	}
	if bestScore < 0.45 {
		return uiElementSummary{}, false
	}
	return best, true
}

func matchEditableCatalogElement(fieldHint, fullClause string, catalog []uiElementSummary) (uiElementSummary, bool) {
	if strings.TrimSpace(fieldHint) != "" {
		if el, ok := matchBestCatalogElement(fieldHint, catalog, true); ok {
			return el, true
		}
	}
	if el, ok := matchBestCatalogElement(fullClause, catalog, true); ok {
		return el, true
	}
	// If there is exactly one editable field on screen (e.g. search box or single-step login), bind directly to it
	var editables []uiElementSummary
	for _, el := range catalog {
		if el.Editable {
			editables = append(editables, el)
		}
	}
	if len(editables) == 1 {
		return editables[0], true
	}
	return uiElementSummary{}, false
}

// --- Heuristic Self-Healing Scorer ---

var bilingualSynonymGroups = [][]string{
	{"login", "signin", "auth", "logon", "登录", "立即登录", "登入", "账号登录", "去登录"},
	{"ok", "confirm", "yes", "accept", "agree", "done", "apply", "submit", "确定", "确认", "好的", "同意", "完成", "提交"},
	{"pay", "payment", "checkout", "buy", "purchase", "order", "settle", "支付", "付款", "立即支付", "确认付款", "去结算", "结算", "立即购买", "下单"},
	{"cancel", "close", "dismiss", "back", "skip", "取消", "关闭", "跳过", "暂不"},
	{"next", "continue", "forward", "proceed", "下一步", "继续", "前往"},
	{"search", "query", "find", "lookup", "搜索", "查找", "查询"},
	{"user", "username", "account", "email", "phone", "mobile", "用户名", "账号", "手机号", "邮箱"},
	{"pass", "password", "passwd", "pwd", "pin", "密码", "口令"},
	{"register", "signup", "enroll", "注册", "立即注册", "创建账号"},
	{"cart", "bag", "basket", "购物车", "加入购物车"},
	{"setting", "settings", "config", "preference", "设置", "配置"},
	{"delete", "remove", "trash", "clear", "删除", "移除", "清空"},
}

var noiseIdentifierTokens = map[string]struct{}{
	"btn": {}, "button": {}, "tv": {}, "text": {}, "textview": {}, "iv": {}, "img": {}, "image": {}, "imageview": {},
	"et": {}, "edit": {}, "edittext": {}, "field": {}, "input": {}, "view": {}, "layout": {}, "container": {}, "card": {},
	"id": {}, "com": {}, "net": {}, "org": {}, "app": {}, "android": {}, "widget": {}, "xcuielementtype": {},
	"old": {}, "new": {}, "legacy": {}, "v1": {}, "v2": {}, "v3": {}, "v4": {}, "primary": {}, "main": {}, "action": {},
}

func collectHealerCandidates(tree protocol.UIHierarchyResult) []healerCandidate {
	w, h := tree.Width, tree.Height
	if w <= 0 {
		w = 1080
	}
	if h <= 0 {
		h = 2400
	}
	screenArea := float64(w * h)

	var out []healerCandidate
	var walk func(n *protocol.UINode, ancestors []*protocol.UINode)
	walk = func(n *protocol.UINode, ancestors []*protocol.UINode) {
		if n == nil {
			return
		}
		if n.Enabled && n.ClassName != "hierarchy" && hasValidBounds(n.Bounds) {
			hasClickAnc, promParent := findCompactClickableParent(ancestors, screenArea)
			meaningful := n.Clickable || n.Focusable || n.Checkable ||
				strings.TrimSpace(n.ResourceID) != "" ||
				strings.TrimSpace(n.Text) != "" ||
				strings.TrimSpace(n.ContentDesc) != ""
			if meaningful {
				out = append(out, healerCandidate{
					Index:           len(out),
					Node:            *n,
					PromotedParent:  promParent,
					HasClickableAnc: hasClickAnc,
				})
			}
		}
		nextAnc := append(ancestors, n)
		for i := range n.Children {
			walk(&n.Children[i], nextAnc)
		}
	}
	walk(&tree.Root, nil)
	return out
}

func findCompactClickableParent(ancestors []*protocol.UINode, screenArea float64) (bool, *protocol.UINode) {
	hasClickable := false
	var promoted *protocol.UINode
	for i := len(ancestors) - 1; i >= 0; i-- {
		anc := ancestors[i]
		if !anc.Clickable || !anc.Enabled {
			continue
		}
		hasClickable = true
		if promoted == nil && hasValidBounds(anc.Bounds) {
			area := float64((anc.Bounds.Right - anc.Bounds.Left) * (anc.Bounds.Bottom - anc.Bounds.Top))
			if screenArea <= 0 || (area/screenArea) <= 0.35 {
				cp := *anc
				promoted = &cp
			}
		}
	}
	return hasClickable, promoted
}

func resolveCandidateActionNode(c healerCandidate, stepType protocol.StepType) protocol.UINode {
	if (stepType == protocol.StepTap || stepType == protocol.StepDoubleTap || stepType == protocol.StepLongPress) &&
		!c.Node.Clickable && len(c.Node.Children) == 0 && c.PromotedParent != nil {
		return *c.PromotedParent
	}
	return c.Node
}

func healViaHeuristic(
	step protocol.TestStep,
	tree protocol.UIHierarchyResult,
	candidates []healerCandidate,
) (*protocol.UINode, string, error) {
	wantTail := extractTailOrRaw(step.Selector)
	if step.Target != nil {
		if step.Target.ResourceIDTail != "" {
			wantTail = step.Target.ResourceIDTail
		} else if step.Target.ResourceID != "" && wantTail == "" {
			wantTail = extractTailOrRaw(step.Target.ResourceID)
		}
	}

	var clueStrings []string
	for _, s := range []string{wantTail, step.Selector} {
		if t := strings.TrimSpace(s); t != "" {
			clueStrings = append(clueStrings, t)
		}
	}
	if step.Target != nil {
		for _, s := range []string{step.Target.Text, step.Target.ContentDesc, step.Target.ResourceIDTail} {
			if t := strings.TrimSpace(s); t != "" {
				clueStrings = append(clueStrings, t)
			}
		}
	}
	if step.Type == protocol.StepAssertTextContains && strings.TrimSpace(step.Text) != "" {
		clueStrings = append(clueStrings, strings.TrimSpace(step.Text))
	}

	var wantTokens []string
	for _, c := range clueStrings {
		wantTokens = mergeUniqueTokens(wantTokens, tokenizeSemanticIdentifier(c))
	}
	if len(wantTokens) == 0 && strings.TrimSpace(step.Name) != "" {
		wantTokens = tokenizeSemanticIdentifier(step.Name)
	}
	if len(wantTokens) == 0 && len(clueStrings) == 0 {
		return nil, "", automation.ErrElementNotFound
	}

	wantInput := step.Type == protocol.StepInputText || step.Type == protocol.StepClearText
	wantClick := step.Type == protocol.StepTap || step.Type == protocol.StepDoubleTap || step.Type == protocol.StepLongPress

	w, h := tree.Width, tree.Height
	if w <= 0 {
		w = 1080
	}
	if h <= 0 {
		h = 2400
	}

	var (
		bestIdx    = -1
		bestScore  float64
		bestDetail string
	)

	for i, cand := range candidates {
		n := cand.Node
		candEditable := isEditableClass(n.ClassName)
		if wantInput && !candEditable && !n.Focusable {
			continue
		}

		candTail := extractTailOrRaw(n.ResourceID)
		var candTokens []string
		for _, f := range []string{candTail, n.Text, n.ContentDesc} {
			if strings.TrimSpace(f) != "" {
				candTokens = mergeUniqueTokens(candTokens, tokenizeSemanticIdentifier(f))
			}
		}
		if len(candTokens) == 0 {
			continue
		}

		semOverlap := tokenAndSynonymOverlap(wantTokens, candTokens)

		var strSim float64
		if wantTail != "" && candTail != "" {
			strSim = math.Max(strSim, normalizedStringSimilarity(cleanIDForDistance(wantTail), cleanIDForDistance(candTail)))
		}
		if step.Target != nil && step.Target.Text != "" && n.Text != "" {
			strSim = math.Max(strSim, normalizedStringSimilarity(strings.ToLower(step.Target.Text), strings.ToLower(n.Text)))
		}
		if step.Strategy == protocol.LocatorText && step.Selector != "" && (n.Text != "" || n.ContentDesc != "") {
			lbl := firstNonEmptyStr(n.Text, n.ContentDesc)
			strSim = math.Max(strSim, normalizedStringSimilarity(strings.ToLower(step.Selector), strings.ToLower(lbl)))
		}

		baseSim := math.Max(semOverlap, strSim*0.92)
		if semOverlap > 0 && strSim > 0 {
			baseSim = math.Min(1.0, baseSim+0.08*math.Min(semOverlap, strSim))
		}
		if baseSim < 0.35 {
			continue
		}

		score := baseSim
		if wantInput && candEditable {
			score += 0.14
		} else if wantClick {
			if n.Clickable || cand.HasClickableAnc {
				score += 0.10
			} else {
				score -= 0.12
			}
		}

		if step.Target != nil && (step.Target.NormX > 0 || step.Target.NormY > 0) {
			nx := (float64(n.Bounds.Left+n.Bounds.Right) / 2.0) / float64(w)
			ny := (float64(n.Bounds.Top+n.Bounds.Bottom) / 2.0) / float64(h)
			dist := math.Hypot(nx-step.Target.NormX, ny-step.Target.NormY)
			if dist < 0.25 {
				score += (0.25 - dist) * 0.24
			}
		}

		if score > 1.0 {
			score = 1.0
		}

		if score > bestScore {
			bestScore = score
			bestIdx = i
			bestDetail = fmt.Sprintf("原定位符 %q 语义自愈匹配至 %s", firstNonEmptyStr(step.Selector, step.Name), describeNodeBrief(n))
		}
	}

	if bestIdx < 0 || bestScore < minHeuristicHealScore {
		return nil, "", automation.ErrElementNotFound
	}

	chosen := resolveCandidateActionNode(candidates[bestIdx], step.Type)
	return &chosen, fmt.Sprintf("[%s %.0f%%] %s", protocol.AIEngineHeuristicSelfHeal, bestScore*100, bestDetail), nil
}

// --- Heuristic TestRun Analyzer ---

func analyzeRunHeuristic(run protocol.TestRun, devOSInfo string) protocol.AIRunAnalysisResponse {
	var recs []string
	devLabel := firstNonEmptyStr(run.DeviceModel, run.DeviceSerial)
	if devOSInfo != "" {
		devLabel = devOSInfo
	}

	if run.Status == protocol.TestRunStatusPassed {
		summary := fmt.Sprintf("用例《%s》在 %s 上全部通过（共 %d 步，通过 %d 步，AI 自愈 %d 步）。",
			run.CaseName, devLabel, run.TotalSteps, run.PassedSteps, run.HealedSteps)
		rootCause := "所有自动化交互与断言步骤均满足预期。"
		if run.HealedSteps > 0 {
			var healedItems []string
			for _, st := range run.Steps {
				if st.Status == protocol.StepStatusHealed {
					healedItems = append(healedItems, fmt.Sprintf("第 %d 步《%s》(%s)", st.Order, st.Name, st.HealingReason))
				}
			}
			rootCause = "回放成功，但存在控件属性改版触发了 AI 定位自愈：" + strings.Join(healedItems, "；")
			recs = append(recs, "建议根据自愈报告更新元素库中的旧 resource-id / XPath，消除每次回放的超时等待开销。")
		} else {
			recs = append(recs, "当前用例定位符稳定性良好，可加入多机回归套件持续巡检。")
		}
		return protocol.AIRunAnalysisResponse{
			RunID:           run.ID,
			Summary:         summary,
			RootCause:       rootCause,
			Recommendations: recs,
		}
	}

	// Failed or interrupted run diagnosis
	var firstFail *protocol.StepRunResult
	for i := range run.Steps {
		if run.Steps[i].Status == protocol.StepStatusFail {
			firstFail = &run.Steps[i]
			break
		}
	}

	if firstFail == nil {
		return protocol.AIRunAnalysisResponse{
			RunID:     run.ID,
			Summary:   fmt.Sprintf("用例《%s》在 %s 上未完成全部步骤即被中断（已完成 %d/%d 步）。", run.CaseName, devLabel, run.PassedSteps+run.HealedSteps, run.TotalSteps),
			RootCause: "回放任务在完成前被主动取消、服务重启或设备租约中断。",
			Recommendations: []string{
				"检查执行期间设备 USB/Wi-Fi 连接是否断开或被高优会话抢占（Takeover）。",
				"确认设备处于亮屏解锁状态后重新发起回放。",
			},
		}
	}

	errLower := strings.ToLower(firstFail.Error)
	summary := fmt.Sprintf("用例《%s》在 %s 执行至第 %d 步《%s》(%s) 时失败。",
		run.CaseName, devLabel, firstFail.Order, firstFail.Name, firstFail.Type)

	var rootCause string
	switch {
	case strings.Contains(errLower, "target element not found") || strings.Contains(errLower, "not found"):
		rootCause = fmt.Sprintf("第 %d 步《%s》等待超时未找到目标控件（%s），常见于页面跳转延迟、弹窗遮挡（权限/广告弹窗）或新版 App 控件 ID 变更。",
			firstFail.Order, firstFail.Name, firstFail.Error)
		recs = append(recs,
			"查看该失败步骤自动附带的现场截图，确认是否被系统权限框、升级弹窗或登录态拦截。",
			"将该步骤的 timeoutMs 从默认 5000ms 调大至 10000ms~15000ms，或改用语义指纹（semantic）定位策略并开启 AI 自愈。",
		)
	case strings.Contains(errLower, "offline") || strings.Contains(errLower, "disconnected"):
		rootCause = fmt.Sprintf("执行第 %d 步期间设备与 Agent 控制通道断连（%s）。", firstFail.Order, firstFail.Error)
		recs = append(recs,
			"排查 USB 线材供电稳定性或无线 ADB Wi-Fi 信号抖动。",
			"在桌面宿主面板或 Agent 日志中检查 adb track-devices 重连记录。",
		)
	case strings.Contains(errLower, "busy") || strings.Contains(errLower, "in use"):
		rootCause = fmt.Sprintf("目标设备当前正被其他用户的独占远控会话占用（%s）。", firstFail.Error)
		recs = append(recs, "等待当前持锁用户释放设备，或以管理员身份释放空闲租约后重试。")
	case strings.Contains(errLower, "package") || strings.Contains(errLower, "bundleid"):
		rootCause = fmt.Sprintf("应用启动/停止命令参数或包名校验失败（%s）。", firstFail.Error)
		recs = append(recs, "在远控台【应用管理】标签页确认目标 APK / IPA 已安装且包名拼写完全一致。")
	default:
		rootCause = fmt.Sprintf("步骤 #%d 执行指令异常：%s。", firstFail.Order, firstNonEmptyStr(firstFail.Error, "未知设备侧执行错误"))
		recs = append(recs,
			"对照失败截图与底部 Logcat 日志面板，使用【AI 日志排障】进一步检查同时间点是否存在 App 崩溃或 SecurityException（例如国产 ROM 未开启“USB 调试（安全设置）”禁止模拟点击）。",
		)
	}

	if run.HealedSteps > 0 {
		recs = append(recs, fmt.Sprintf("本次回放另有 %d 个步骤触发了 AI 自愈，建议一并同步更新元素库定位符。", run.HealedSteps))
	}

	return protocol.AIRunAnalysisResponse{
		RunID:           run.ID,
		Summary:         summary,
		RootCause:       rootCause,
		Recommendations: recs,
	}
}

// --- Heuristic Logcat / Sidecar / Server Expert Analyzer ---

func diagnoseLogsHeuristic(source, deviceModel, rawLogs string) protocol.AILogDiagnosisResponse {
	lower := strings.ToLower(rawLogs)
	devPrefix := ""
	if deviceModel != "" {
		devPrefix = fmt.Sprintf("【%s】", deviceModel)
	}

	// 1. OutOfMemoryError (check before generic FATAL EXCEPTION since OOM often triggers FATAL EXCEPTION)
	if strings.Contains(rawLogs, "OutOfMemoryError") || strings.Contains(lower, "failed: out of memory") {
		excDetail := extractFirstMatchingLine(rawLogs, "OutOfMemoryError", "Out of memory")
		return protocol.AILogDiagnosisResponse{
			Summary:   devPrefix + "检测到 JVM / Native 内存耗尽崩溃（OutOfMemoryError）",
			RootCause: "进程堆内存或线程数超出系统上限：" + excDetail,
			Severity:  protocol.AISeverityCritical,
			Category:  "MEMORY_OOM",
			Recommendations: []string{
				"使用 Android Studio Profiler 或 LeakCanary 抓取 HPROF 堆快照，排查未释放的 Activity/Fragment 引用或超大图解码（Bitmap）。",
				"对列表大图启用降采样（inSampleSize / Glide 尺寸限制），避免一次性加载原始分辨率图像。",
				"若属于线程创建 OOM（pthread_create failed），检查线程池复用是否失控或 FD 句柄泄漏。",
			},
		}
	}

	// 2. Android FATAL EXCEPTION / Native Crash (SIGSEGV / SIGABRT)
	if strings.Contains(rawLogs, "FATAL EXCEPTION") || strings.Contains(rawLogs, "Fatal signal ") {
		excLine := ""
		if m := javaExceptionPat.FindString(rawLogs); m != "" {
			excLine = m
		} else {
			excLine = extractFirstMatchingLine(rawLogs, "FATAL EXCEPTION", "Fatal signal ")
		}
		frame := extractFirstAppStackFrame(rawLogs)
		rc := "捕获到未处理的致命崩溃异常：" + excLine
		if frame != "" {
			rc += "（首个业务调用栈：" + frame + "）"
		}
		return protocol.AILogDiagnosisResponse{
			Summary:   devPrefix + "检测到应用致命崩溃（FATAL EXCEPTION / Native Crash）",
			RootCause: rc,
			Severity:  protocol.AISeverityCritical,
			Category:  "APP_CRASH",
			Recommendations: []string{
				"定位崩溃栈顶业务类与行号，增加空指针/越界防御校验或异步生命周期判空（isAdded / lifecycleScope）。",
				"若是混淆包堆栈，使用对应构建版本的 mapping.txt（retrace）或 NDK addr2line 还原符号表。",
				"可在 AeroTest 自动化套件中将该复现路径保存为回归用例，验证修复版本稳定性。",
			},
		}
	}

	// 3. Android ANR (Application Not Responding)
	if strings.Contains(rawLogs, "ANR in ") || strings.Contains(lower, "application not responding") || strings.Contains(rawLogs, "Input dispatching timed out") {
		proc := extractFirstMatchingLine(rawLogs, "ANR in ", "Input dispatching timed out", "Reason:")
		if m := anrProcessPat.FindString(rawLogs); m != "" {
			proc = m
		}
		return protocol.AILogDiagnosisResponse{
			Summary:   devPrefix + "检测到应用主线程无响应卡死（ANR）",
			RootCause: "UI 主线程阻塞超过输入事件分发阈值（5s）或广播阈值：" + proc,
			Severity:  protocol.AISeverityCritical,
			Category:  "ANR_FREEZE",
			Recommendations: []string{
				"通过 adb bugreport 或导出 /data/anr/ 进行主线程锁等待与同步磁盘/网络 I/O 排查。",
				"将 SharedPreferences.commit()、SQLite 大事务及同步 HTTP 调用迁移至后台协程/IO 线程池。",
				"检查主线程与子线程之间是否存在 synchronized / CountDownLatch 死锁竞争。",
			},
		}
	}

	// 4. Scrcpy / Android MediaCodec Hardware H.264 Encoder Exception
	if strings.Contains(rawLogs, "MediaCodec$CodecException") || strings.Contains(rawLogs, "CodecException") ||
		(strings.Contains(lower, "mediacodec") && strings.Contains(lower, "error")) {
		line := extractFirstMatchingLine(rawLogs, "CodecException", "MediaCodec")
		return protocol.AILogDiagnosisResponse{
			Summary:   devPrefix + "检测到设备硬件视频编码器异常（MediaCodec CodecException）",
			RootCause: "部分低端芯片或高分屏机型在过高编码分辨率/码率下触发硬件 H.264 DSP 报错：" + line,
			Severity:  protocol.AISeverityWarning,
			Category:  "MEDIA_CODEC",
			Recommendations: []string{
				"在远控台顶部 HUD 胶囊将画质档位从 Original (1088p) 切换至 HD (720p) 或 Fluent (544p) 后重连。",
				"关闭真机后台占用硬件编解码器（如录屏软件、相机预览或悬浮窗直播）的应用以释放编码通道。",
			},
		}
	}

	// 5. APK Installation Failure (INSTALL_FAILED_* / INSTALL_PARSE_FAILED_*)
	if code := installFailedPat.FindString(rawLogs); code != "" {
		advice := "检查 APK 包完整性、设备剩余存储空间及签名一致性后重新上传安装。"
		switch {
		case strings.Contains(code, "UPDATE_INCOMPATIBLE"):
			advice = "设备上已安装同包名但不同签名的旧应用，请先在【应用管理】卸载已有包后再安装。"
		case strings.Contains(code, "VERSION_DOWNGRADE"):
			advice = "目标 APK versionCode 低于设备已安装版本，请先卸载高版本应用或使用更高版本号构建。"
		case strings.Contains(code, "NO_MATCHING_ABIS"):
			advice = "APK 内置 Native (.so) 架构与真机 CPU ABI（如 arm64-v8a / armeabi-v7a）不匹配，请打包通用或对应 ABI 包。"
		case strings.Contains(code, "INSUFFICIENT_STORAGE"):
			advice = "真机 /data 分区剩余空间不足，请清理无用测试应用与缓存文件后重试。"
		case strings.Contains(code, "OLDER_SDK"):
			advice = "APK minSdkVersion 高于当前真机 Android SDK 版本，需更换高版本系统真机或调低 minSdk。"
		}
		return protocol.AILogDiagnosisResponse{
			Summary:   devPrefix + "检测到 APK 安装失败（" + code + "）",
			RootCause: "Android PackageManager 拒绝安装请求，错误码：" + code,
			Severity:  protocol.AISeverityWarning,
			Category:  "APK_INSTALL",
			Recommendations: []string{
				advice,
				"可通过远控底部 ADB Shell 执行 `df -h /data` 与 `pm list packages` 核查磁盘及现有包状态。",
			},
		}
	}

	// 6. SecurityException / Permission Denial (including Xiaomi/OPPO/vivo USB debugging security setting)
	if strings.Contains(rawLogs, "SecurityException") || strings.Contains(rawLogs, "Permission Denial") {
		line := extractFirstMatchingLine(rawLogs, "SecurityException", "Permission Denial")
		return protocol.AILogDiagnosisResponse{
			Summary:   devPrefix + "检测到 Android 权限拦截（SecurityException / Permission Denial）",
			RootCause: "系统安全沙箱拒绝跨进程调用、敏感权限访问或模拟触控注入：" + line,
			Severity:  protocol.AISeverityWarning,
			Category:  "PERMISSION_DENIAL",
			Recommendations: []string{
				"若发生于远控触控/按键注入（INJECT_EVENTS），请在小米 MIUI/HyperOS、OPPO/vivo 开发者选项中开启【USB 调试（安全设置）】或【禁止权限监控】。",
				"若发生于被测 App 内部，请检查 AndroidManifest.xml 权限声明及 Android 6.0+ 动态运行时授权（adb shell pm grant <pkg> <perm>）。",
			},
		}
	}

	// 7. ADB Unauthorized / Offline
	if strings.Contains(lower, "device unauthorized") || strings.Contains(lower, "adb_vendor_keys") || strings.Contains(lower, "device offline") {
		line := extractFirstMatchingLine(rawLogs, "unauthorized", "ADB_VENDOR_KEYS", "device offline")
		return protocol.AILogDiagnosisResponse{
			Summary:   devPrefix + "检测到 ADB 调试未授权或连接离线",
			RootCause: "真机尚未信任当前宿主机 RSA 调试密钥，或 USB 协议握手处于离线态：" + line,
			Severity:  protocol.AISeverityCritical,
			Category:  "ADB_AUTH",
			Recommendations: []string{
				"解锁真机屏幕，勾选弹窗中的【始终允许使用这台计算机进行调试】并点击确定。",
				"重新插拔 USB 数据线（确保使用支持数据传输的线材并切换至“传输文件/MTP”模式），必要时执行 `adb reconnect offline`。",
			},
		}
	}

	// 8. iOS usbmuxd / WebDriverAgent (WDA) / DeveloperDiskImage Errors
	if containsAny(lower, "usbmuxd", "webdriveragent", "wda", "lockdownd", "developerdiskimage", ":8100") &&
		containsAny(lower, "error", "fail", "refused", "timeout", "unreachable", "missing", "denied") {
		line := extractFirstMatchingLine(rawLogs, "usbmuxd", "WebDriverAgent", "wda", "DeveloperDiskImage", "8100", "lockdownd")
		return protocol.AILogDiagnosisResponse{
			Summary:   devPrefix + "检测到 iOS 真机通信或 WebDriverAgent 通道异常",
			RootCause: "usbmuxd 配对锁、DeveloperDiskImage 镜像挂载或 WDA 8100 端口转发不可达：" + line,
			Severity:  protocol.AISeverityCritical,
			Category:  "IOS_WDA_USBMUX",
			Recommendations: []string{
				"解锁 iPhone/iPad 并在屏幕弹窗点击【信任此电脑】输入锁屏密码。",
				"在 iOS 17+ 设备上确认【设置 -> 隐私与安全性 -> 开发者模式】已启用，并通过 DDI 检测接口确认驱动就绪。",
				"确认 WebDriverAgentRunner 已使用有效开发者证书签名启动且本地端口（默认 8100 / MJPEG 9100）未被防火墙阻断。",
			},
		}
	}

	// 9. General Error / Clean Log Summary
	errLine := extractFirstMatchingLine(rawLogs, " E/", " ERROR ", "level=ERROR", "Exception:", "Error:", "FAILED")
	if errLine != "" {
		return protocol.AILogDiagnosisResponse{
			Summary:   fmt.Sprintf("%s在 %s 日志中发现异常告警记录", devPrefix, source),
			RootCause: "捕获到关键错误行：" + errLine,
			Severity:  protocol.AISeverityWarning,
			Category:  "GENERAL_ERROR",
			Recommendations: []string{
				"结合错误时间戳前后 50 行上下文核查上游网络请求、数据库状态或设备连接变更。",
				"配置 OpenAI / DeepSeek / 通义千问或企业内网大模型网关后可获得跨多行上下文的深度推理分析。",
			},
		}
	}

	lineCount := strings.Count(rawLogs, "\n") + 1
	return protocol.AILogDiagnosisResponse{
		Summary:   fmt.Sprintf("%s已完成 %d 行 %s 日志扫描，未发现崩溃、ANR 或致命系统错误。", devPrefix, lineCount, source),
		RootCause: "当前采样窗口内运行指标正常，未匹配到异常堆栈或权限拒绝信号。",
		Severity:  protocol.AISeverityInfo,
		Category:  "HEALTHY",
		Recommendations: []string{
			"若正在复现偶发问题，建议清空日志缓冲区后重新执行操作并立即点击【AI 排障】捕获现场日志。",
		},
	}
}

// ============================================================================
// Internal String, Tokenization & Similarity Helpers
// ============================================================================

func normalizeWorkspaceID(ws string) string {
	ws = strings.TrimSpace(ws)
	if ws == "" {
		return protocol.DefaultWorkspaceID
	}
	return ws
}

func normalizeSeverity(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case protocol.AISeverityCritical, "high", "fatal", "error":
		return protocol.AISeverityCritical
	case protocol.AISeverityWarning, "warn", "medium":
		return protocol.AISeverityWarning
	default:
		return protocol.AISeverityInfo
	}
}

func hasValidBounds(b protocol.UIBounds) bool {
	return b.Right > b.Left && b.Bottom > b.Top
}

func isEditableClass(cls string) bool {
	lower := strings.ToLower(cls)
	return strings.Contains(lower, "edittext") ||
		strings.Contains(lower, "textfield") ||
		strings.Contains(lower, "securetextfield") ||
		strings.Contains(lower, "searchview") ||
		strings.Contains(lower, "autocompletetextview")
}

func extractTailOrRaw(resourceID string) string {
	trimmed := strings.TrimSpace(resourceID)
	if tail := protocol.ExtractResourceIDTail(trimmed); tail != "" {
		return tail
	}
	return trimmed
}

func tokenizeSemanticIdentifier(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	// strip package prefix before `:id/` if present
	if tail := protocol.ExtractResourceIDTail(raw); tail != "" {
		raw = tail
	}

	// Split camelCase (`submitLogin` -> `submit Login`) and delimiters (`_`, `-`, `/`, `.`, `:`)
	var buf strings.Builder
	runes := []rune(raw)
	for i, r := range runes {
		if r == '_' || r == '-' || r == '/' || r == ':' || r == '.' || unicode.IsSpace(r) || unicode.IsPunct(r) {
			buf.WriteRune(' ')
			continue
		}
		if i > 0 && unicode.IsUpper(r) && unicode.IsLower(runes[i-1]) {
			buf.WriteRune(' ')
		}
		buf.WriteRune(unicode.ToLower(r))
	}

	parts := strings.Fields(buf.String())
	var tokens []string
	for _, p := range parts {
		if _, noisy := noiseIdentifierTokens[p]; noisy {
			continue
		}
		tokens = mergeUniqueTokens(tokens, []string{p})
	}
	if len(tokens) == 0 && len(parts) > 0 {
		return parts
	}
	return tokens
}

func mergeUniqueTokens(dst []string, add []string) []string {
	for _, t := range add {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		dup := false
		for _, existing := range dst {
			if existing == t {
				dup = true
				break
			}
		}
		if !dup {
			dst = append(dst, t)
		}
	}
	return dst
}

func areTokensSynonymous(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	for _, grp := range bilingualSynonymGroups {
		hasA, hasB := false, false
		for _, item := range grp {
			if item == a || (len([]rune(item)) >= 2 && len([]rune(a)) >= 2 && (strings.Contains(a, item) || strings.Contains(item, a))) {
				hasA = true
			}
			if item == b || (len([]rune(item)) >= 2 && len([]rune(b)) >= 2 && (strings.Contains(b, item) || strings.Contains(item, b))) {
				hasB = true
			}
		}
		if hasA && hasB {
			return true
		}
	}
	return false
}

func tokenAndSynonymOverlap(wantTokens, candTokens []string) float64 {
	if len(wantTokens) == 0 || len(candTokens) == 0 {
		return 0
	}
	var matched float64
	for _, wt := range wantTokens {
		bestForToken := 0.0
		for _, ct := range candTokens {
			switch {
			case wt == ct:
				bestForToken = 1.0
			case areTokensSynonymous(wt, ct):
				bestForToken = math.Max(bestForToken, 0.90)
			case len([]rune(wt)) >= 2 && len([]rune(ct)) >= 2 && (strings.Contains(wt, ct) || strings.Contains(ct, wt)):
				bestForToken = math.Max(bestForToken, 0.78)
			default:
				if sim := normalizedStringSimilarity(wt, ct); sim >= 0.72 {
					bestForToken = math.Max(bestForToken, sim*0.85)
				}
			}
		}
		matched += bestForToken
	}
	denom := float64(len(wantTokens))
	if len(candTokens) > 6 {
		denom *= 1.15
	}
	return math.Min(1.0, matched/denom)
}

func cleanIDForDistance(s string) string {
	toks := tokenizeSemanticIdentifier(s)
	if len(toks) == 0 {
		return strings.ToLower(strings.TrimSpace(s))
	}
	return strings.Join(toks, "_")
}

func normalizedStringSimilarity(a, b string) float64 {
	ar := []rune(strings.TrimSpace(a))
	br := []rune(strings.TrimSpace(b))
	if len(ar) == 0 || len(br) == 0 {
		return 0
	}
	if string(ar) == string(br) {
		return 1.0
	}
	if len(ar) >= 2 && len(br) >= 2 && (strings.Contains(string(ar), string(br)) || strings.Contains(string(br), string(ar))) {
		shorter := math.Min(float64(len(ar)), float64(len(br)))
		longer := math.Max(float64(len(ar)), float64(len(br)))
		return 0.75 + 0.25*(shorter/longer)
	}
	dist := levenshteinRunes(ar, br)
	maxLen := len(ar)
	if len(br) > maxLen {
		maxLen = len(br)
	}
	return math.Max(0, 1.0-float64(dist)/float64(maxLen))
}

func levenshteinRunes(a, b []rune) int {
	if len(a) == 0 {
		return len(b)
	}
	if len(b) == 0 {
		return len(a)
	}
	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	for j := 0; j <= len(b); j++ {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		curr[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost
			m := del
			if ins < m {
				m = ins
			}
			if sub < m {
				m = sub
			}
			curr[j] = m
		}
		prev, curr = curr, prev
	}
	return prev[len(b)]
}

func describeNodeBrief(n protocol.UINode) string {
	var parts []string
	if n.ResourceID != "" {
		parts = append(parts, "#"+extractTailOrRaw(n.ResourceID))
	}
	if n.Text != "" {
		parts = append(parts, fmt.Sprintf("text=%q", truncateRunes(n.Text, 24)))
	} else if n.ContentDesc != "" {
		parts = append(parts, fmt.Sprintf("desc=%q", truncateRunes(n.ContentDesc, 24)))
	}
	if len(parts) == 0 {
		return n.ClassName
	}
	return strings.Join(parts, " ")
}

func describeElementLabel(el uiElementSummary) string {
	if t := strings.TrimSpace(el.Text); t != "" {
		return fmt.Sprintf("「%s」", truncateRunes(t, 24))
	}
	if d := strings.TrimSpace(el.ContentDesc); d != "" {
		return fmt.Sprintf("「%s」", truncateRunes(d, 24))
	}
	if el.ResourceIDTail != "" {
		return "#" + el.ResourceIDTail
	}
	return el.ClassName
}

func parseWaitDurationMs(clause string) int {
	m := waitDurationPat.FindStringSubmatch(clause)
	if len(m) < 2 {
		return 1000
	}
	val, err := strconv.ParseFloat(m[1], 64)
	if err != nil || val <= 0 {
		return 1000
	}
	unit := strings.ToLower(strings.TrimSpace(m[2]))
	switch unit {
	case "s", "sec", "second", "seconds", "秒":
		ms := int(math.Round(val * 1000))
		if ms > 30000 {
			ms = 30000
		}
		return ms
	case "ms", "毫秒":
		ms := int(math.Round(val))
		if ms > 30000 {
			ms = 30000
		}
		return ms
	default:
		if val <= 30 {
			return int(math.Round(val * 1000))
		}
		ms := int(math.Round(val))
		if ms > 30000 {
			ms = 30000
		}
		return ms
	}
}

func extractExplicitPackageName(clause string) string {
	matches := packageIDPattern.FindAllString(clause, -1)
	for _, m := range matches {
		lower := strings.ToLower(m)
		if strings.HasPrefix(lower, "android.widget.") || strings.HasPrefix(lower, "java.") || strings.HasPrefix(lower, "kotlin.") {
			continue
		}
		if strings.Contains(clause, m+":id/") {
			continue
		}
		return m
	}
	return ""
}

func extractPackageName(clause string, tree protocol.UIHierarchyResult) string {
	if explicit := extractExplicitPackageName(clause); explicit != "" {
		return explicit
	}
	return strings.TrimSpace(tree.Root.PackageName)
}

func extractQuotedOrRaw(s string) string {
	if m := quotedSpanPat.FindStringSubmatch(s); len(m) >= 2 {
		return strings.TrimSpace(m[1])
	}
	return strings.TrimSpace(s)
}

func extractInputValueAndFieldHint(clause string) (value string, fieldHint string) {
	if m := quotedSpanPat.FindAllStringSubmatch(clause, -1); len(m) > 0 {
		// Last quoted string is typically the text to input, earlier text/quote is field hint
		value = strings.TrimSpace(m[len(m)-1][1])
		fieldHint = strings.TrimSpace(strings.Replace(clause, m[len(m)-1][0], "", 1))
		return value, cleanFieldHint(fieldHint)
	}

	// Handle English `type <val> into <field>`
	for _, kw := range []string{"type ", "input ", "enter ", "fill "} {
		if idx := indexCaseInsensitiveASCII(clause, kw); idx >= 0 {
			rest := strings.TrimSpace(clause[idx+len(kw):])
			for _, sep := range []string{" into ", " in "} {
				if sIdx := lastIndexCaseInsensitiveASCII(rest, sep); sIdx > 0 {
					return strings.TrimSpace(rest[:sIdx]), cleanFieldHint(rest[sIdx+len(sep):])
				}
			}
			return rest, cleanFieldHint(clause[:idx])
		}
	}

	// Handle Chinese `在用户名框输入 admin` or `输入密码 123456`
	for _, kw := range []string{"输入", "填写", "键入"} {
		if idx := strings.Index(clause, kw); idx >= 0 {
			before := strings.TrimSpace(clause[:idx])
			after := strings.TrimSpace(clause[idx+len(kw):])
			if parts := strings.Fields(after); len(parts) >= 2 && before == "" {
				return strings.Join(parts[1:], " "), cleanFieldHint(parts[0])
			}
			return after, cleanFieldHint(before)
		}
	}
	return "", ""
}

func cleanFieldHint(s string) string {
	s = strings.TrimSpace(s)
	for _, noise := range []string{"在", "向", "往", "输入框中", "输入框", "文本框", "框内", "框中", "框", "字段", "栏"} {
		s = strings.ReplaceAll(s, noise, " ")
	}
	return strings.TrimSpace(s)
}

func extractActionTargetPhrase(clause string, prefixes []string) string {
	if m := quotedSpanPat.FindStringSubmatch(clause); len(m) >= 2 {
		return strings.TrimSpace(m[1])
	}
	if m := resourceIDFullPat.FindString(clause); m != "" {
		return m
	}
	trimmed := strings.TrimSpace(clause)
	for _, p := range prefixes {
		if idx := indexCaseInsensitiveASCII(trimmed, p); idx >= 0 {
			after := strings.TrimSpace(trimmed[idx+len(p):])
			if after != "" {
				return cleanControlNounSuffix(after)
			}
		}
	}
	return cleanControlNounSuffix(trimmed)
}

func cleanControlNounSuffix(s string) string {
	s = strings.TrimSpace(s)
	for _, suf := range []string{"按钮", "控件", "图标", "入口", "选项", "标签", "文本", "文字", " button", " icon", " tab", " link"} {
		if len(s) > len(suf) && strings.EqualFold(s[len(s)-len(suf):], suf) {
			s = strings.TrimSpace(s[:len(s)-len(suf)])
		}
	}
	return strings.Trim(s, ":：")
}

func indexCaseInsensitiveASCII(s, needle string) int {
	if needle == "" || len(s) < len(needle) {
		return -1
	}
	for i := 0; i <= len(s)-len(needle); i++ {
		if strings.EqualFold(s[i:i+len(needle)], needle) {
			return i
		}
	}
	return -1
}

func lastIndexCaseInsensitiveASCII(s, needle string) int {
	if needle == "" || len(s) < len(needle) {
		return -1
	}
	for i := len(s) - len(needle); i >= 0; i-- {
		if strings.EqualFold(s[i:i+len(needle)], needle) {
			return i
		}
	}
	return -1
}

func deriveCaseNameFromPrompt(prompt string) string {
	firstLine := strings.TrimSpace(strings.Split(prompt, "\n")[0])
	firstLine = truncateRunes(firstLine, 28)
	if firstLine == "" {
		return "AI 生成测试用例"
	}
	return "AI: " + firstLine
}

func truncateRunes(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes]) + "..."
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func cleanStringSlice(in []string) []string {
	var out []string
	for _, s := range in {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func clampFloat01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return math.Round(v*10000) / 10000
}

func boundLogsForPrompt(raw string, maxBytes int) string {
	if len(raw) <= maxBytes {
		return raw
	}
	half := maxBytes / 2
	return raw[:half] + "\n...[中间日志已折叠]...\n" + raw[len(raw)-half:]
}

func extractFirstMatchingLine(logs string, needles ...string) string {
	for _, line := range strings.Split(logs, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		lowerLine := strings.ToLower(trimmed)
		for _, nd := range needles {
			if strings.Contains(lowerLine, strings.ToLower(nd)) {
				return truncateRunes(trimmed, 180)
			}
		}
	}
	return ""
}

func extractFirstAppStackFrame(logs string) string {
	for _, line := range strings.Split(logs, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "at ") {
			continue
		}
		if strings.HasPrefix(trimmed, "at android.") ||
			strings.HasPrefix(trimmed, "at com.android.") ||
			strings.HasPrefix(trimmed, "at java.") ||
			strings.HasPrefix(trimmed, "at kotlin.") ||
			strings.HasPrefix(trimmed, "at dalvik.") ||
			strings.HasPrefix(trimmed, "at androidx.") {
			continue
		}
		return truncateRunes(trimmed, 140)
	}
	return ""
}

func randomPrefixedID(prefix string, numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(buf), nil
}
