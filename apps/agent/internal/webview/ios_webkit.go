package webview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/EricChan-dev/aerotest/packages/protocol"
	"github.com/coder/websocket"
)

const (
	DefaultIOSWebKitProxyURL = "http://127.0.0.1:9222"
	IOSWebKitSocketName      = "ios_webkit_proxy"
)

func resolveIOSWebKitProxyURL(explicit string) string {
	if s := strings.TrimRight(strings.TrimSpace(explicit), "/"); s != "" {
		return s
	}
	if env := strings.TrimRight(strings.TrimSpace(os.Getenv("AEROTEST_IOS_WEBKIT_PROXY_URL")), "/"); env != "" {
		return env
	}
	return DefaultIOSWebKitProxyURL
}

// ListIOSWebViews queries a local iOS WebKit Debug Proxy (`ios_webkit_debug_proxy` / WebKit CDP bridge)
// for inspectable WKWebView / Safari pages on `serial`. If no proxy is running on the host, an empty slice
// is returned cleanly rather than an error so the UI can display setup guidance.
func ListIOSWebViews(ctx context.Context, serial string, proxyBaseURL string) ([]protocol.WebViewTarget, error) {
	base := resolveIOSWebKitProxyURL(proxyBaseURL)
	qCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	hc := &http.Client{Timeout: 2 * time.Second}
	req, err := http.NewRequestWithContext(qCtx, http.MethodGet, base+"/json", nil)
	if err != nil {
		return []protocol.WebViewTarget{}, nil
	}
	resp, err := hc.Do(req)
	if err != nil {
		// Graceful empty result when ios_webkit_debug_proxy is not running on host
		return []protocol.WebViewTarget{}, nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return []protocol.WebViewTarget{}, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return []protocol.WebViewTarget{}, nil
	}

	var raw []struct {
		ID                   string `json:"id"`
		AppID                string `json:"appId"`
		DeviceID             string `json:"deviceId"`
		Type                 string `json:"type"`
		Title                string `json:"title"`
		URL                  string `json:"url"`
		DevToolsFrontendURL  string `json:"devtoolsFrontendUrl"`
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return []protocol.WebViewTarget{}, nil
	}

	serialTrim := strings.TrimSpace(serial)
	targets := make([]protocol.WebViewTarget, 0, len(raw))
	for _, rt := range raw {
		if rt.DeviceID != "" && serialTrim != "" && !strings.EqualFold(rt.DeviceID, serialTrim) {
			continue
		}
		id := strings.TrimSpace(rt.ID)
		if id == "" && rt.WebSocketDebuggerURL != "" {
			if slash := strings.LastIndexByte(rt.WebSocketDebuggerURL, '/'); slash >= 0 {
				id = strings.TrimSpace(rt.WebSocketDebuggerURL[slash+1:])
			}
		}
		if id == "" {
			continue
		}
		typ := strings.TrimSpace(rt.Type)
		if typ == "" {
			typ = "page"
		}
		targets = append(targets, protocol.WebViewTarget{
			ID:                   id,
			SocketName:           IOSWebKitSocketName,
			PackageName:          strings.TrimSpace(rt.AppID),
			Type:                 typ,
			Title:                rt.Title,
			URL:                  rt.URL,
			DevToolsFrontendURL:  rt.DevToolsFrontendURL,
			WebSocketDebuggerURL: rt.WebSocketDebuggerURL,
			Inspectable:          true,
		})
	}
	return targets, nil
}

// DialIOSCDPTarget dials an iOS WebKit Debug Proxy WebSocket endpoint (`ws://<proxyHost>/devtools/page/<targetID>`).
func DialIOSCDPTarget(ctx context.Context, proxyBaseURL string, targetID string) (*websocket.Conn, error) {
	if err := ValidateTargetID(targetID); err != nil {
		return nil, err
	}
	base := resolveIOSWebKitProxyURL(proxyBaseURL)
	parsed, err := url.Parse(base)
	if err != nil || parsed.Host == "" {
		return nil, errors.New("webview: invalid iOS WebKit proxy URL")
	}
	wsScheme := "ws"
	if parsed.Scheme == "https" || parsed.Scheme == "wss" {
		wsScheme = "wss"
	}
	wsURL := fmt.Sprintf("%s://%s/devtools/page/%s", wsScheme, parsed.Host, strings.TrimSpace(targetID))
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		return nil, fmt.Errorf("webview: dial iOS WebKit proxy %s: %w", wsURL, err)
	}
	conn.SetReadLimit(maxCDPFrameBytes)
	return conn, nil
}

// EvaluateIOSJavaScript evaluates JavaScript on an iOS WebKit target exposed via WebKit Debug Proxy.
func EvaluateIOSJavaScript(
	ctx context.Context,
	proxyBaseURL string,
	targetID string,
	expression string,
) (protocol.WebViewEvalResult, error) {
	eCtx, cancel := context.WithTimeout(ctx, defaultCDPEvalTimeout)
	defer cancel()

	conn, err := DialIOSCDPTarget(eCtx, proxyBaseURL, targetID)
	if err != nil {
		return protocol.WebViewEvalResult{}, err
	}
	defer conn.Close(websocket.StatusNormalClosure, "")
	return evaluateOverCDPConn(eCtx, conn, expression)
}
