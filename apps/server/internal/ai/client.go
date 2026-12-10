package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	// LLMRequestTimeout enforces a hard 30-second upper bound on every outbound LLM HTTP request.
	LLMRequestTimeout = 30 * time.Second
	// MaxLLMResponseBytes caps LLM HTTP response bodies at 4 MiB.
	MaxLLMResponseBytes = 4 << 20
)

// DefaultBaseURL returns the canonical OpenAI-compatible v1 endpoint for known providers.
func DefaultBaseURL(provider protocol.AIProviderType) string {
	switch provider {
	case protocol.AIProviderOpenAI, "":
		return "https://api.openai.com/v1"
	case protocol.AIProviderDeepSeek:
		return "https://api.deepseek.com/v1"
	case protocol.AIProviderQwen:
		return "https://dashscope.aliyuncs.com/compatible-mode/v1"
	case protocol.AIProviderGemini:
		return "https://generativelanguage.googleapis.com/v1beta/openai"
	default:
		return ""
	}
}

// DefaultModel returns a sensible default text/reasoning model identifier for known providers.
func DefaultModel(provider protocol.AIProviderType) string {
	switch provider {
	case protocol.AIProviderOpenAI, "":
		return "gpt-4o-mini"
	case protocol.AIProviderDeepSeek:
		return "deepseek-chat"
	case protocol.AIProviderQwen:
		return "qwen-plus"
	case protocol.AIProviderGemini:
		return "gemini-2.5-flash"
	default:
		return "default"
	}
}

// ValidateProviderAndBaseURL validates the provider enum and enforces SSRF protections (blocking 169.254.0.0/16, fe80::/10, metadata hosts).
func ValidateProviderAndBaseURL(provider protocol.AIProviderType, rawBaseURL string) (protocol.AIProviderType, string, error) {
	p := protocol.AIProviderType(strings.ToLower(strings.TrimSpace(string(provider))))
	if p == "" {
		p = protocol.AIProviderOpenAI
	}
	switch p {
	case protocol.AIProviderOpenAI,
		protocol.AIProviderDeepSeek,
		protocol.AIProviderQwen,
		protocol.AIProviderGemini,
		protocol.AIProviderCustom:
	default:
		return "", "", fmt.Errorf("ai: unsupported provider %q", provider)
	}

	baseURL := strings.TrimRight(strings.TrimSpace(rawBaseURL), "/")
	if baseURL == "" {
		baseURL = DefaultBaseURL(p)
	}
	if baseURL == "" {
		return "", "", errors.New("ai: baseUrl is required for custom provider")
	}
	if _, err := protocol.ValidateCustomEndpointURL(baseURL); err != nil {
		return "", "", fmt.Errorf("ai: invalid baseUrl: %w", err)
	}
	return p, baseURL, nil
}

// ChatRequest describes a single bounded non-streaming OpenAI-compatible chat completion call.
type ChatRequest struct {
	Provider         protocol.AIProviderType
	BaseURL          string
	APIKey           string
	Model            string
	VisionModel      string
	SystemPrompt     string
	UserPrompt       string
	ScreenshotBase64 string
	Temperature      *float64
}

// Client is a zero-retry, timeout-bounded OpenAI-compatible `/chat/completions` HTTP client with SSRF link-local protection.
type Client struct {
	httpClient *http.Client
}

// NewClient constructs an LLM HTTP Client. If httpClient is nil, a safe SSRF-guarded client is created.
func NewClient(httpClient *http.Client) *Client {
	if httpClient == nil {
		dialer := &net.Dialer{Timeout: 10 * time.Second}
		transport := &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				host, port, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, err
				}
				ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
				if err != nil {
					return nil, err
				}
				if len(ips) == 0 {
					return nil, fmt.Errorf("ai: no IP addresses resolved for %q", host)
				}
				var safeAddr netip.Addr
				for _, ip := range ips {
					if protocol.IsBlockedSSRFAddr(ip) {
						return nil, fmt.Errorf("ai: target address %s (%s) blocked by SSRF policy", host, ip.String())
					}
					if !safeAddr.IsValid() {
						safeAddr = ip
					}
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(safeAddr.String(), port))
			},
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: LLMRequestTimeout,
			IdleConnTimeout:       60 * time.Second,
		}
		httpClient = &http.Client{
			Transport: transport,
			Timeout:   LLMRequestTimeout,
		}
	}
	return &Client{httpClient: httpClient}
}

type openAIChatRequestPayload struct {
	Model       string              `json:"model"`
	Messages    []openAIChatMessage `json:"messages"`
	Temperature float64             `json:"temperature"`
}

type openAIChatMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type openAIContentPart struct {
	Type     string          `json:"type"`
	Text     string          `json:"text,omitempty"`
	ImageURL *openAIImageURL `json:"image_url,omitempty"`
}

type openAIImageURL struct {
	URL string `json:"url"`
}

type openAIChatResponsePayload struct {
	Choices []struct {
		Message struct {
			Content any `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error,omitempty"`
}

// CompleteJSON sends a single chat completion request bounded by a mandatory 30s timeout and 4 MiB response limit,
// strips any markdown code fences from the model's reply, and unmarshals the extracted JSON into dst.
func (c *Client) CompleteJSON(ctx context.Context, req ChatRequest, dst any) error {
	rawContent, err := c.Complete(ctx, req)
	if err != nil {
		return err
	}
	jsonText, err := ExtractJSON(rawContent)
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(jsonText), dst); err != nil {
		return fmt.Errorf("ai: decode structured JSON output: %w", err)
	}
	return nil
}

// Complete executes a single non-streaming `/chat/completions` call with mandatory 30s context timeout and 4 MiB body limit.
func (c *Client) Complete(ctx context.Context, req ChatRequest) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	// Mandatory 30-second upper bound on all LLM requests (zero unbounded retries).
	callCtx, cancel := context.WithTimeout(ctx, LLMRequestTimeout)
	defer cancel()

	_, baseURL, err := ValidateProviderAndBaseURL(req.Provider, req.BaseURL)
	if err != nil {
		return "", err
	}

	model := strings.TrimSpace(req.Model)
	visionModel := strings.TrimSpace(req.VisionModel)
	shot := strings.TrimSpace(req.ScreenshotBase64)
	useVision := shot != "" && visionModel != ""
	if useVision {
		model = visionModel
	}
	if model == "" {
		model = DefaultModel(req.Provider)
	}

	var messages []openAIChatMessage
	if sys := strings.TrimSpace(req.SystemPrompt); sys != "" {
		messages = append(messages, openAIChatMessage{
			Role:    "system",
			Content: sys,
		})
	}

	if useVision {
		dataURI := shot
		if !strings.HasPrefix(dataURI, "data:image/") {
			dataURI = "data:image/png;base64," + dataURI
		}
		messages = append(messages, openAIChatMessage{
			Role: "user",
			Content: []openAIContentPart{
				{
					Type: "text",
					Text: req.UserPrompt,
				},
				{
					Type:     "image_url",
					ImageURL: &openAIImageURL{URL: dataURI},
				},
			},
		})
	} else {
		messages = append(messages, openAIChatMessage{
			Role:    "user",
			Content: req.UserPrompt,
		})
	}

	temp := 0.1
	if req.Temperature != nil {
		temp = *req.Temperature
	}

	payloadBytes, err := json.Marshal(openAIChatRequestPayload{
		Model:       model,
		Messages:    messages,
		Temperature: temp,
	})
	if err != nil {
		return "", fmt.Errorf("ai: encode chat completion request: %w", err)
	}

	endpoint := baseURL + "/chat/completions"
	if strings.HasSuffix(baseURL, "/chat/completions") {
		endpoint = baseURL
	}

	httpReq, err := http.NewRequestWithContext(callCtx, http.MethodPost, endpoint, bytes.NewReader(payloadBytes))
	if err != nil {
		return "", fmt.Errorf("ai: build http request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	if apiKey := strings.TrimSpace(req.APIKey); apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("ai: request chat completions: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, MaxLLMResponseBytes+1))
	if err != nil {
		return "", fmt.Errorf("ai: read chat completions response: %w", err)
	}
	if len(bodyBytes) > MaxLLMResponseBytes {
		return "", errors.New("ai: LLM response exceeds 4 MiB limit")
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var errEnv openAIChatResponsePayload
		if json.Unmarshal(bodyBytes, &errEnv) == nil && errEnv.Error != nil && strings.TrimSpace(errEnv.Error.Message) != "" {
			return "", fmt.Errorf("ai: upstream HTTP %d: %s", resp.StatusCode, strings.TrimSpace(errEnv.Error.Message))
		}
		snippet := strings.TrimSpace(string(bodyBytes))
		if len(snippet) > 256 {
			snippet = snippet[:256]
		}
		return "", fmt.Errorf("ai: upstream HTTP %d: %s", resp.StatusCode, snippet)
	}

	var parsed openAIChatResponsePayload
	if err := json.Unmarshal(bodyBytes, &parsed); err != nil {
		return "", fmt.Errorf("ai: parse chat completions envelope: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return "", errors.New("ai: upstream returned zero completion choices")
	}

	content := extractAssistantText(parsed.Choices[0].Message.Content)
	if strings.TrimSpace(content) == "" {
		return "", errors.New("ai: upstream returned empty assistant message content")
	}
	return content, nil
}

func extractAssistantText(raw any) string {
	switch v := raw.(type) {
	case string:
		return v
	case []any:
		var sb strings.Builder
		for _, item := range v {
			if m, ok := item.(map[string]any); ok {
				if txt, ok := m["text"].(string); ok {
					sb.WriteString(txt)
				}
			}
		}
		return sb.String()
	default:
		return ""
	}
}

// ExtractJSON strips markdown ```json ... ``` fences and extracts the first valid JSON object or array.
func ExtractJSON(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("ai: empty response text")
	}

	// 1. Strip markdown fenced code block if present (```json ... ``` or ``` ... ```)
	if fenceStart := strings.Index(trimmed, "```"); fenceStart >= 0 {
		rest := trimmed[fenceStart+3:]
		if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
			firstLine := strings.ToLower(strings.TrimSpace(rest[:nl]))
			if firstLine == "" || firstLine == "json" || firstLine == "jsonc" {
				rest = rest[nl+1:]
			}
		}
		if fenceEnd := strings.Index(rest, "```"); fenceEnd >= 0 {
			candidate := strings.TrimSpace(rest[:fenceEnd])
			if json.Valid([]byte(candidate)) {
				return candidate, nil
			}
			trimmed = candidate
		}
	}

	if json.Valid([]byte(trimmed)) && (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) {
		return trimmed, nil
	}

	// 2. Scan for outermost balanced `{...}` or `[...]`
	for i := 0; i < len(trimmed); i++ {
		ch := trimmed[i]
		if ch != '{' && ch != '[' {
			continue
		}
		if end := findBalancedJSONEnd(trimmed, i); end > i {
			candidate := trimmed[i : end+1]
			if json.Valid([]byte(candidate)) {
				return candidate, nil
			}
		}
	}
	return "", errors.New("ai: response did not contain valid JSON")
}

func findBalancedJSONEnd(s string, start int) int {
	openCh := s[start]
	closeCh := byte('}')
	if openCh == '[' {
		closeCh = ']'
	}
	depth := 0
	inString := false
	escaped := false

	for i := start; i < len(s); i++ {
		c := s[i]
		if inString {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case openCh:
			depth++
		case closeCh:
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// MaskAPIKey masks an API key for safe read responses (e.g. "sk-proj-abcdef1234" -> "sk-****1234"), never echoing raw secrets.
func MaskAPIKey(raw string) string {
	k := strings.TrimSpace(raw)
	if k == "" {
		return ""
	}
	if strings.HasPrefix(k, "sk-") && len(k) > 7 {
		return "sk-****" + k[len(k)-4:]
	}
	if len(k) >= 8 {
		return k[:3] + "****" + k[len(k)-4:]
	}
	return "****"
}
