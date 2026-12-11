package ios

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/EricChan-dev/aerotest/apps/agent/internal/adb"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	DefaultWDAPort              = 8100
	DefaultWDAMJPEGPort         = 9100
	defaultWDARequestTimeout    = 8 * time.Second
	defaultWDAScreenshotTimeout = 5 * time.Second
	maxMJPEGFrameBytes          = 16 << 20 // 16 MiB
	touchTapMaxDispPx           = 12.0
	touchLongPressMinDur        = 500 * time.Millisecond
)

// WDAEndpoint describes user-configured or auto-discovered WDA HTTP & MJPEG endpoints for an iOS device.
type WDAEndpoint struct {
	WDAURL    string
	MJPEGPort int
	MJPEGURL  string
}

// EndpointRegistry stores per-UDID WDA endpoint overrides thread-safely.
type EndpointRegistry struct {
	mu        sync.RWMutex
	endpoints map[string]WDAEndpoint
}

// NewEndpointRegistry creates an empty WDA EndpointRegistry.
func NewEndpointRegistry() *EndpointRegistry {
	return &EndpointRegistry{
		endpoints: make(map[string]WDAEndpoint),
	}
}

// Set stores or updates the configured WDA endpoint for serial.
func (r *EndpointRegistry) Set(serial string, ep WDAEndpoint) WDAEndpoint {
	key := strings.ToLower(strings.TrimSpace(serial))
	ep.WDAURL = strings.TrimRight(strings.TrimSpace(ep.WDAURL), "/")
	if ep.MJPEGPort <= 0 {
		ep.MJPEGPort = DefaultWDAMJPEGPort
	}
	r.mu.Lock()
	r.endpoints[key] = ep
	r.mu.Unlock()
	return ep
}

// Delete removes any user-configured WDA endpoint override for serial, reverting back to automatic usbmuxd mode.
func (r *EndpointRegistry) Delete(serial string) {
	if r == nil {
		return
	}
	key := strings.ToLower(strings.TrimSpace(serial))
	r.mu.Lock()
	delete(r.endpoints, key)
	r.mu.Unlock()
}

// Get retrieves any user-configured WDA endpoint for serial.
func (r *EndpointRegistry) Get(serial string) (WDAEndpoint, bool) {
	if r == nil {
		return WDAEndpoint{}, false
	}
	r.mu.RLock()
	ep, ok := r.endpoints[strings.ToLower(strings.TrimSpace(serial))]
	r.mu.RUnlock()
	return ep, ok
}

// ValidateWDAURL validates a custom WDA HTTP(S) endpoint URL and rejects link-local / cloud metadata SSRF targets.
func ValidateWDAURL(rawURL string) error {
	_, err := protocol.ValidateCustomEndpointURL(rawURL)
	if err != nil {
		return fmt.Errorf("wda: invalid wdaUrl: %w", err)
	}
	return nil
}

func newSSRFSafeTransport() *http.Transport {
	var dialer net.Dialer
	return &http.Transport{
		MaxIdleConnsPerHost: 4,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if ip, parseErr := netip.ParseAddr(host); parseErr == nil {
				if protocol.IsBlockedSSRFAddr(ip) {
					return nil, fmt.Errorf("ssrf guard: dial to link-local / metadata IP %s is blocked", host)
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			}
			addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			if len(addrs) == 0 {
				return nil, fmt.Errorf("no IP addresses resolved for %s", host)
			}
			for _, ip := range addrs {
				if protocol.IsBlockedSSRFAddr(ip) {
					return nil, fmt.Errorf("ssrf guard: host %s resolved to blocked link-local / metadata IP %s", host, ip.String())
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(addrs[0].String(), port))
		},
	}
}

func ssrfSafeCheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("stopped after 5 redirects")
	}
	if _, err := protocol.ValidateCustomEndpointURL(req.URL.String()); err != nil {
		return fmt.Errorf("ssrf guard: redirect blocked: %w", err)
	}
	return nil
}

// WDAClient talks to WebDriverAgent over explicit HTTP URL, direct usbmuxd port 8100/9100, or localhost:8100.
type WDAClient struct {
	serial      string
	usbmux      *USBMuxClient
	endpoint    WDAEndpoint
	cmdClient   *http.Client
	streamTrans http.RoundTripper
	baseURL     string
	viaUSBMux   bool

	mu             sync.RWMutex
	wdaSessionID   string
	windowWidthPt  float64
	windowHeightPt float64
}

// NewWDAClient creates a WDA client for `serial`, automatically wiring usbmuxd port dialing when no explicit WDAURL is provided.
func NewWDAClient(serial string, usbmux *USBMuxClient, ep WDAEndpoint) *WDAClient {
	ep.WDAURL = strings.TrimRight(strings.TrimSpace(ep.WDAURL), "/")
	if ep.MJPEGPort <= 0 {
		ep.MJPEGPort = DefaultWDAMJPEGPort
	}

	c := &WDAClient{
		serial:   strings.TrimSpace(serial),
		usbmux:   usbmux,
		endpoint: ep,
	}

	if ep.WDAURL != "" {
		c.baseURL = ep.WDAURL
		safeTrans := newSSRFSafeTransport()
		c.cmdClient = &http.Client{
			Transport:     safeTrans,
			Timeout:       defaultWDARequestTimeout,
			CheckRedirect: ssrfSafeCheckRedirect,
		}
		c.streamTrans = safeTrans
		return c
	}

	// Smart hybrid dialer: attempts direct usbmuxd port tunnel on the USB iPhone first (zero iproxy required!),
	// falling back transparently to host TCP 127.0.0.1:<port>.
	dialFn := func(ctx context.Context, network, addr string) (net.Conn, error) {
		_, portStr, err := net.SplitHostPort(addr)
		portNum := DefaultWDAPort
		if err == nil {
			if p, pErr := strconv.Atoi(portStr); pErr == nil && p > 0 && p <= 65535 {
				portNum = p
			}
		}
		if usbmux != nil && c.serial != "" {
			if conn, muxErr := usbmux.DialSerialPort(ctx, c.serial, uint16(portNum)); muxErr == nil {
				return conn, nil
			}
		}
		var d net.Dialer
		return d.DialContext(ctx, network, addr)
	}

	trans := &http.Transport{
		DialContext:         dialFn,
		MaxIdleConnsPerHost: 4,
	}
	c.baseURL = fmt.Sprintf("http://127.0.0.1:%d", DefaultWDAPort)
	c.viaUSBMux = usbmux != nil
	c.cmdClient = &http.Client{
		Transport: trans,
		Timeout:   defaultWDARequestTimeout,
	}
	c.streamTrans = trans
	return c
}

// BaseURL returns the effective WDA HTTP endpoint URL.
func (c *WDAClient) BaseURL() string {
	return c.baseURL
}

// CloseIdleConnections releases any pooled keep-alive HTTP or usbmuxd connections held by this client.
func (c *WDAClient) CloseIdleConnections() {
	if c == nil {
		return
	}
	if c.cmdClient != nil {
		c.cmdClient.CloseIdleConnections()
	}
	if tr, ok := c.streamTrans.(interface{ CloseIdleConnections() }); ok && tr != nil {
		tr.CloseIdleConnections()
	}
}

// ResolveMJPEGURL computes the candidate MJPEG stream URL (explicit MJPEGURL, or WDA host on MJPEGPort).
func (c *WDAClient) ResolveMJPEGURL() string {
	if explicit := strings.TrimSpace(c.endpoint.MJPEGURL); explicit != "" {
		return explicit
	}
	parsed, err := url.Parse(c.baseURL)
	if err != nil || parsed.Host == "" {
		return fmt.Sprintf("http://127.0.0.1:%d", c.endpoint.MJPEGPort)
	}
	host := parsed.Hostname()
	if host == "" {
		host = "127.0.0.1"
	}
	parsed.Host = net.JoinHostPort(host, strconv.Itoa(c.endpoint.MJPEGPort))
	parsed.Path = "/"
	parsed.RawQuery = ""
	return parsed.String()
}

// ProbeStatus queries WDA GET /status and returns structured readiness diagnostics.
func (c *WDAClient) ProbeStatus(ctx context.Context) (protocol.IOSWDAStatus, error) {
	st := protocol.IOSWDAStatus{
		Serial:    c.serial,
		WDAURL:    c.baseURL,
		MJPEGPort: c.endpoint.MJPEGPort,
	}
	var raw struct {
		SessionID string `json:"sessionId"`
		Value     struct {
			SessionID string `json:"sessionId"`
			Ready     bool   `json:"ready"`
			Message   string `json:"message"`
			OS        struct {
				Version string `json:"version"`
			} `json:"os"`
		} `json:"value"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/status", nil, &raw); err != nil {
		st.Reachable = false
		st.Message = err.Error()
		return st, err
	}
	sessID := strings.TrimSpace(raw.SessionID)
	if sessID == "" {
		sessID = strings.TrimSpace(raw.Value.SessionID)
	}
	if sessID != "" {
		c.mu.Lock()
		c.wdaSessionID = sessID
		c.mu.Unlock()
	}
	st.Reachable = true
	st.SessionID = sessID
	st.OSVersion = strings.TrimSpace(raw.Value.OS.Version)
	st.Message = strings.TrimSpace(raw.Value.Message)
	return st, nil
}

// EnsureSession reuses an active WDA session from /status or creates a new one via POST /session,
// and caches logical UIKit window dimensions from GET /session/{id}/window/size.
func (c *WDAClient) EnsureSession(ctx context.Context) (string, error) {
	st, err := c.ProbeStatus(ctx)
	if err != nil {
		return "", fmt.Errorf("wda unreachable at %s: %w", c.baseURL, err)
	}
	sessID := st.SessionID
	if sessID == "" {
		reqBody := map[string]any{
			"capabilities": map[string]any{
				"alwaysMatch": map[string]any{},
				"firstMatch":  []any{map[string]any{}},
			},
		}
		var createResp struct {
			SessionID string `json:"sessionId"`
			Value     struct {
				SessionID string `json:"sessionId"`
			} `json:"value"`
		}
		if err := c.doJSON(ctx, http.MethodPost, "/session", reqBody, &createResp); err != nil {
			return "", fmt.Errorf("wda create session: %w", err)
		}
		sessID = strings.TrimSpace(createResp.SessionID)
		if sessID == "" {
			sessID = strings.TrimSpace(createResp.Value.SessionID)
		}
		if sessID == "" {
			sessID = "default"
		}
		c.mu.Lock()
		c.wdaSessionID = sessID
		c.mu.Unlock()
	}

	// Best-effort logical window size discovery for Retina point scaling
	var winResp struct {
		Value struct {
			Width  float64 `json:"width"`
			Height float64 `json:"height"`
		} `json:"value"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/session/"+url.PathEscape(sessID)+"/window/size", nil, &winResp); err == nil {
		if winResp.Value.Width > 0 && winResp.Value.Height > 0 {
			c.mu.Lock()
			c.windowWidthPt = winResp.Value.Width
			c.windowHeightPt = winResp.Value.Height
			c.mu.Unlock()
		}
	}
	return sessID, nil
}

func (c *WDAClient) sessionID(ctx context.Context) string {
	c.mu.RLock()
	id := c.wdaSessionID
	c.mu.RUnlock()
	if id != "" {
		return id
	}
	id, _ = c.EnsureSession(ctx)
	if id == "" {
		return "default"
	}
	return id
}

func (c *WDAClient) scaleToLogicalPoints(x, y, screenW, screenH uint16) (float64, float64) {
	c.mu.RLock()
	winW := c.windowWidthPt
	winH := c.windowHeightPt
	c.mu.RUnlock()

	if winW > 0 && winH > 0 && screenW > 0 && screenH > 0 {
		// Handle landscape rotation if frame ScreenWidth/ScreenHeight orientation is transposed vs portrait window size.
		if (screenW > screenH) != (winW > winH) {
			winW, winH = winH, winW
		}
		px := math.Round((float64(x)*winW/float64(screenW))*10) / 10
		py := math.Round((float64(y)*winH/float64(screenH))*10) / 10
		return px, py
	}
	return float64(x), float64(y)
}

func (c *WDAClient) doJSON(ctx context.Context, method, path string, reqPayload any, respOut any) error {
	var bodyReader io.Reader
	if reqPayload != nil {
		b, err := json.Marshal(reqPayload)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(b)
	}
	fullURL := c.baseURL + path
	req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return err
	}
	if reqPayload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.cmdClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("wda %s %s HTTP %d: %s", method, path, resp.StatusCode, summarizeText(string(respBytes)))
	}
	if respOut != nil && len(bytes.TrimSpace(respBytes)) > 0 {
		if err := json.Unmarshal(respBytes, respOut); err != nil {
			return fmt.Errorf("wda decode %s response: %w", path, err)
		}
	}
	return nil
}

// Tap executes an immediate tap at logical point (ptX, ptY) via /session/{id}/wda/tap/0 (fallback W3C /actions).
func (c *WDAClient) Tap(ctx context.Context, ptX, ptY float64) error {
	sid := url.PathEscape(c.sessionID(ctx))
	err := c.doJSON(ctx, http.MethodPost, "/session/"+sid+"/wda/tap/0", map[string]any{
		"x": ptX,
		"y": ptY,
	}, nil)
	if err == nil {
		return nil
	}
	return c.doJSON(ctx, http.MethodPost, "/session/"+sid+"/actions", buildW3CTapActions(ptX, ptY), nil)
}

// TouchAndHold executes a long-press gesture via /session/{id}/wda/touchAndHold.
func (c *WDAClient) TouchAndHold(ctx context.Context, ptX, ptY, durationSec float64) error {
	if durationSec < 0.5 {
		durationSec = 0.5
	}
	sid := url.PathEscape(c.sessionID(ctx))
	return c.doJSON(ctx, http.MethodPost, "/session/"+sid+"/wda/touchAndHold", map[string]any{
		"x":        ptX,
		"y":        ptY,
		"duration": math.Round(durationSec*100) / 100,
	}, nil)
}

// Drag executes a swipe/drag gesture via /session/{id}/wda/dragfromtoforduration.
func (c *WDAClient) Drag(ctx context.Context, fromX, fromY, toX, toY, durationSec float64) error {
	if durationSec < 0.05 {
		durationSec = 0.15
	} else if durationSec > 3.0 {
		durationSec = 3.0
	}
	sid := url.PathEscape(c.sessionID(ctx))
	return c.doJSON(ctx, http.MethodPost, "/session/"+sid+"/wda/dragfromtoforduration", map[string]any{
		"fromX":    fromX,
		"fromY":    fromY,
		"toX":      toX,
		"toY":      toY,
		"duration": math.Round(durationSec*100) / 100,
	}, nil)
}

// Scroll performs a W3C pointer scroll gesture around (ptX, ptY).
func (c *WDAClient) Scroll(ctx context.Context, ptX, ptY, deltaX, deltaY float64) error {
	toX := math.Max(10, ptX+deltaX)
	toY := math.Max(10, ptY+deltaY)
	sid := url.PathEscape(c.sessionID(ctx))
	actions := map[string]any{
		"actions": []any{
			map[string]any{
				"type":       "pointer",
				"id":         "finger1",
				"parameters": map[string]any{"pointerType": "touch"},
				"actions": []any{
					map[string]any{"type": "pointerMove", "duration": 0, "x": ptX, "y": ptY},
					map[string]any{"type": "pointerDown", "button": 0},
					map[string]any{"type": "pointerMove", "duration": 160, "x": toX, "y": toY},
					map[string]any{"type": "pointerUp", "button": 0},
				},
			},
		},
	}
	if err := c.doJSON(ctx, http.MethodPost, "/session/"+sid+"/actions", actions, nil); err == nil {
		return nil
	}
	return c.Drag(ctx, ptX, ptY, toX, toY, 0.18)
}

// Homescreen navigates to the iOS SpringBoard home screen via POST /wda/homescreen.
func (c *WDAClient) Homescreen(ctx context.Context) error {
	return c.doJSON(ctx, http.MethodPost, "/wda/homescreen", map[string]any{}, nil)
}

// PressButton presses a hardware button ("home", "volumeUp", "volumeDown") via WDA.
func (c *WDAClient) PressButton(ctx context.Context, name string) error {
	sid := url.PathEscape(c.sessionID(ctx))
	body := map[string]any{"name": name}
	if err := c.doJSON(ctx, http.MethodPost, "/session/"+sid+"/wda/pressButton", body, nil); err == nil {
		return nil
	}
	return c.doJSON(ctx, http.MethodPost, "/wda/pressButton", body, nil)
}

// Lock locks the iOS device screen.
func (c *WDAClient) Lock(ctx context.Context) error {
	return c.doJSON(ctx, http.MethodPost, "/wda/lock", map[string]any{}, nil)
}

// Unlock wakes and unlocks the iOS device screen.
func (c *WDAClient) Unlock(ctx context.Context) error {
	return c.doJSON(ctx, http.MethodPost, "/wda/unlock", map[string]any{}, nil)
}

// ToggleLock locks an unlocked screen or unlocks a locked screen via /wda/locked + /wda/lock|/wda/unlock.
func (c *WDAClient) ToggleLock(ctx context.Context) error {
	var resp struct {
		Value bool `json:"value"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/wda/locked", nil, &resp); err == nil && resp.Value {
		return c.Unlock(ctx)
	}
	return c.Lock(ctx)
}

// SendKeys injects UTF-8 text via POST /session/{id}/wda/keys.
func (c *WDAClient) SendKeys(ctx context.Context, text string) error {
	if text == "" {
		return nil
	}
	chars := make([]string, 0, len(text))
	for _, r := range text {
		chars = append(chars, string(r))
	}
	sid := url.PathEscape(c.sessionID(ctx))
	return c.doJSON(ctx, http.MethodPost, "/session/"+sid+"/wda/keys", map[string]any{
		"value": chars,
	}, nil)
}

// SetClipboard writes plaintext UTF-8 to the iOS pasteboard via POST /wda/setPasteboard.
func (c *WDAClient) SetClipboard(ctx context.Context, text string) error {
	encoded := base64.StdEncoding.EncodeToString([]byte(text))
	payload := map[string]any{
		"content":     encoded,
		"contentType": "plaintext",
	}
	sid := url.PathEscape(c.sessionID(ctx))
	if err := c.doJSON(ctx, http.MethodPost, "/session/"+sid+"/wda/setPasteboard", payload, nil); err == nil {
		return nil
	}
	return c.doJSON(ctx, http.MethodPost, "/wda/setPasteboard", payload, nil)
}

// CaptureScreenshotJPEG fetches GET /screenshot (falling back to /session/{id}/screenshot on legacy WDA)
// and guarantees valid JPEG bytes (transcoding PNG -> JPEG if required).
func (c *WDAClient) CaptureScreenshotJPEG(ctx context.Context) ([]byte, error) {
	sCtx, cancel := context.WithTimeout(ctx, defaultWDAScreenshotTimeout)
	defer cancel()

	var resp struct {
		Value string `json:"value"`
	}
	if err := c.doJSON(sCtx, http.MethodGet, "/screenshot", nil, &resp); err != nil {
		if sCtx.Err() != nil {
			return nil, err
		}
		sid := url.PathEscape(c.sessionID(sCtx))
		if err2 := c.doJSON(sCtx, http.MethodGet, "/session/"+sid+"/screenshot", nil, &resp); err2 != nil {
			return nil, err
		}
	}
	cleanB64 := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, resp.Value)
	rawBytes, err := base64.StdEncoding.DecodeString(cleanB64)
	if err != nil {
		return nil, fmt.Errorf("wda decode base64 screenshot: %w", err)
	}
	if len(rawBytes) >= 2 && rawBytes[0] == 0xff && rawBytes[1] == 0xd8 {
		return rawBytes, nil
	}
	if bytes.HasPrefix(rawBytes, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		img, err := png.Decode(bytes.NewReader(rawBytes))
		if err != nil {
			return nil, fmt.Errorf("wda decode png screenshot: %w", err)
		}
		var out bytes.Buffer
		if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 80}); err != nil {
			return nil, fmt.Errorf("wda transcode png screenshot to jpeg: %w", err)
		}
		return out.Bytes(), nil
	}
	return nil, errors.New("wda screenshot payload is neither JPEG nor PNG")
}

// --- iOS WDA UI Hierarchy Inspector ---

type wdaSourceEnvelope struct {
	Value json.RawMessage `json:"value"`
}

type wdaRawNode struct {
	Type         string       `json:"type"`
	Name         *string      `json:"name"`
	Label        *string      `json:"label"`
	Value        any          `json:"value"`
	RawID        string       `json:"rawIdentifier"`
	BundleID     string       `json:"bundleId"`
	IsEnabled    any          `json:"isEnabled"`
	IsVisible    any          `json:"isVisible"`
	IsFocused    any          `json:"isFocused"`
	IsSelected   any          `json:"isSelected"`
	IsAccessible any          `json:"isAccessible"`
	Rect         wdaRect      `json:"rect"`
	Children     []wdaRawNode `json:"children"`
}

type wdaRect struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// DumpUIHierarchy fetches WDA `GET /source?format=json` and converts the XCUITest hierarchy into
// our unified protocol.UIHierarchyResult with XCUIElementType* classes, safe XPaths, and semanticFingerprints.
func (c *WDAClient) DumpUIHierarchy(ctx context.Context, fallbackWidth, fallbackHeight int) (protocol.UIHierarchyResult, error) {
	var rawBody json.RawMessage
	if err := c.doJSON(ctx, http.MethodGet, "/source?format=json", nil, &rawBody); err != nil {
		sid := url.PathEscape(c.sessionID(ctx))
		if err2 := c.doJSON(ctx, http.MethodGet, "/session/"+sid+"/source?format=json", nil, &rawBody); err2 != nil {
			return protocol.UIHierarchyResult{}, err
		}
	}
	return ParseWDAJSONSource(c.serial, rawBody, fallbackWidth, fallbackHeight)
}

// ParseWDAJSONSource converts a raw WDA `/source?format=json` response into a locator-enriched UIHierarchyResult.
func ParseWDAJSONSource(serial string, rawJSON []byte, fallbackWidth, fallbackHeight int) (protocol.UIHierarchyResult, error) {
	trimmed := bytes.TrimSpace(rawJSON)
	if len(trimmed) == 0 {
		return protocol.UIHierarchyResult{}, errors.New("wda source JSON is empty")
	}

	nodePayload := trimmed
	var env wdaSourceEnvelope
	if err := json.Unmarshal(trimmed, &env); err == nil && len(bytes.TrimSpace(env.Value)) > 0 {
		valTrim := bytes.TrimSpace(env.Value)
		if valTrim[0] == '{' {
			nodePayload = valTrim
		} else if valTrim[0] == '"' {
			// Some WDA builds double-encode `value` as a JSON string containing JSON.
			var innerStr string
			if err := json.Unmarshal(valTrim, &innerStr); err == nil && strings.HasPrefix(strings.TrimSpace(innerStr), "{") {
				nodePayload = []byte(innerStr)
			}
		}
	}

	var wdaRoot wdaRawNode
	if err := json.Unmarshal(nodePayload, &wdaRoot); err != nil {
		return protocol.UIHierarchyResult{}, fmt.Errorf("parse wda JSON hierarchy: %w", err)
	}
	if strings.TrimSpace(wdaRoot.Type) == "" && len(wdaRoot.Children) == 0 {
		return protocol.UIHierarchyResult{}, errors.New("wda JSON hierarchy contains empty root node")
	}

	if wdaRoot.Rect.Width > 0 && wdaRoot.Rect.Height > 0 && fallbackWidth > 0 && fallbackHeight > 0 {
		if (wdaRoot.Rect.Width > wdaRoot.Rect.Height) != (fallbackWidth > fallbackHeight) {
			fallbackWidth, fallbackHeight = fallbackHeight, fallbackWidth
		}
	}

	scale := 1.0
	if wdaRoot.Rect.Width > 0 && fallbackWidth > 0 {
		ratio := float64(fallbackWidth) / wdaRoot.Rect.Width
		if ratio >= 1.75 {
			scale = math.Round(ratio)
		}
	}

	pkg := strings.TrimSpace(wdaRoot.BundleID)
	if pkg == "" && wdaRoot.Name != nil {
		pkg = strings.TrimSpace(*wdaRoot.Name)
	}

	root := convertWDANode(wdaRoot, pkg, scale, "0", 0)
	adb.PopulateNodeLocators(&root)

	width := fallbackWidth
	height := fallbackHeight
	if root.Bounds.Right > width {
		width = root.Bounds.Right
	}
	if root.Bounds.Bottom > height {
		height = root.Bounds.Bottom
	}
	if width <= 0 {
		width = 750
	}
	if height <= 0 {
		height = 1334
	}

	winTitle := pkg
	if wdaRoot.Label != nil && strings.TrimSpace(*wdaRoot.Label) != "" {
		winTitle = strings.TrimSpace(*wdaRoot.Label)
	}

	return protocol.UIHierarchyResult{
		Serial:      serial,
		WindowTitle: winTitle,
		Width:       width,
		Height:      height,
		DumpSource:  protocol.UIDumpSourceWDA,
		CapturedAt:  time.Now().UnixMilli(),
		Root:        root,
	}, nil
}

func convertWDANode(wn wdaRawNode, pkg string, scale float64, id string, idx int) protocol.UINode {
	cls := normalizeXCUIElementType(wn.Type)
	if strings.TrimSpace(wn.BundleID) != "" {
		pkg = strings.TrimSpace(wn.BundleID)
	}

	nameStr := derefTrim(wn.Name)
	if wn.RawID != "" && nameStr == "" {
		nameStr = strings.TrimSpace(wn.RawID)
	}
	labelStr := derefTrim(wn.Label)
	valStr := stringifyWDAValue(wn.Value)

	text := labelStr
	if valStr != "" && isValueBearingXCUIType(cls) {
		text = valStr
	} else if text == "" {
		text = valStr
	}

	contentDesc := labelStr
	if contentDesc == "" {
		contentDesc = nameStr
	}

	enabled := parseWDABool(wn.IsEnabled, true)
	focused := parseWDABool(wn.IsFocused, false)
	selected := parseWDABool(wn.IsSelected, false)

	left := int(math.Round(wn.Rect.X * scale))
	top := int(math.Round(wn.Rect.Y * scale))
	right := int(math.Round((wn.Rect.X + wn.Rect.Width) * scale))
	bottom := int(math.Round((wn.Rect.Y + wn.Rect.Height) * scale))

	isSwitch := cls == "XCUIElementTypeSwitch"
	checked := isSwitch && (valStr == "1" || strings.EqualFold(valStr, "true"))

	node := protocol.UINode{
		ID:          id,
		Index:       idx,
		ClassName:   cls,
		PackageName: pkg,
		ResourceID:  nameStr,
		Text:        text,
		ContentDesc: contentDesc,
		Checkable:   isSwitch,
		Checked:     checked,
		Clickable:   enabled && isInteractiveXCUIType(cls),
		Enabled:     enabled,
		Focusable:   enabled && isFocusableXCUIType(cls),
		Scrollable:  isScrollableXCUIType(cls),
		Selected:    selected || focused,
		Bounds: protocol.UIBounds{
			Left:   left,
			Top:    top,
			Right:  right,
			Bottom: bottom,
		},
	}

	if len(wn.Children) > 0 {
		node.Children = make([]protocol.UINode, 0, len(wn.Children))
		for i, child := range wn.Children {
			childID := fmt.Sprintf("%s.%d", id, len(node.Children))
			node.Children = append(node.Children, convertWDANode(child, pkg, scale, childID, len(node.Children)))
			_ = i
		}
	}
	return node
}

func normalizeXCUIElementType(raw string) string {
	t := strings.TrimSpace(raw)
	if t == "" {
		return "XCUIElementTypeOther"
	}
	if strings.HasPrefix(t, "XCUIElementType") {
		return t
	}
	return "XCUIElementType" + t
}

func isInteractiveXCUIType(cls string) bool {
	switch cls {
	case "XCUIElementTypeButton",
		"XCUIElementTypeCell",
		"XCUIElementTypeLink",
		"XCUIElementTypeSwitch",
		"XCUIElementTypeTextField",
		"XCUIElementTypeSecureTextField",
		"XCUIElementTypeSearchField",
		"XCUIElementTypeTextView",
		"XCUIElementTypeTab",
		"XCUIElementTypeSegmentedControl",
		"XCUIElementTypeSlider",
		"XCUIElementTypeStepper",
		"XCUIElementTypeMenuItem",
		"XCUIElementTypeIcon":
		return true
	default:
		return false
	}
}

func isFocusableXCUIType(cls string) bool {
	switch cls {
	case "XCUIElementTypeTextField",
		"XCUIElementTypeSecureTextField",
		"XCUIElementTypeSearchField",
		"XCUIElementTypeTextView":
		return true
	default:
		return false
	}
}

func isValueBearingXCUIType(cls string) bool {
	return isFocusableXCUIType(cls)
}

func isScrollableXCUIType(cls string) bool {
	switch cls {
	case "XCUIElementTypeScrollView",
		"XCUIElementTypeTable",
		"XCUIElementTypeCollectionView",
		"XCUIElementTypeWebView":
		return true
	default:
		return false
	}
}

func parseWDABool(v any, defaultVal bool) bool {
	switch b := v.(type) {
	case nil:
		return defaultVal
	case bool:
		return b
	case string:
		s := strings.TrimSpace(b)
		if s == "1" || strings.EqualFold(s, "true") {
			return true
		}
		if s == "0" || strings.EqualFold(s, "false") {
			return false
		}
		return defaultVal
	case float64:
		return b != 0
	default:
		return defaultVal
	}
}

func stringifyWDAValue(v any) string {
	switch val := v.(type) {
	case nil:
		return ""
	case string:
		return val
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64)
	case bool:
		if val {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

func derefTrim(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

func buildW3CTapActions(ptX, ptY float64) map[string]any {
	return map[string]any{
		"actions": []any{
			map[string]any{
				"type":       "pointer",
				"id":         "finger1",
				"parameters": map[string]any{"pointerType": "touch"},
				"actions": []any{
					map[string]any{"type": "pointerMove", "duration": 0, "x": ptX, "y": ptY},
					map[string]any{"type": "pointerDown", "button": 0},
					map[string]any{"type": "pause", "duration": 40},
					map[string]any{"type": "pointerUp", "button": 0},
				},
			},
		},
	}
}

// --- Active iOS WDA Remote Streaming & Control Session ---

// SessionConfig configures an active iOS WDA streaming & remote control session.
type SessionConfig struct {
	SessionID      string
	Serial         string
	PhysicalWidth  uint16
	PhysicalHeight uint16
	Quality        protocol.QualityConfig
	Client         *WDAClient
	Pipe           protocol.StreamPipe
	OnExit         func(err error)
}

// Session implements agentcore.ActiveSession for iOS physical devices via WebDriverAgent (MJPEG + W3C/WDA control).
type Session struct {
	id         string
	serial     string
	physWidth  uint16
	physHeight uint16
	client     *WDAClient
	pipe       protocol.StreamPipe
	onExit     func(err error)

	ctx             context.Context
	cancel          context.CancelFunc
	stoppedByCaller atomic.Bool
	closeOnce       sync.Once
	wg              sync.WaitGroup

	pipeWriteMu   sync.Mutex
	mu            sync.RWMutex
	quality       protocol.QualityConfig
	lastMeta      protocol.ScreenMeta
	lastJPEGBytes []byte

	actionCh chan func(context.Context)
}

type touchTracker struct {
	active  bool
	downX   uint16
	downY   uint16
	lastX   uint16
	lastY   uint16
	screenW uint16
	screenH uint16
	downAt  time.Time
}

// StartSession establishes a WDA control session and launches upstream MJPEG (with /screenshot fallback)
// and downstream 12-byte binary frame translation goroutines.
func StartSession(ctx context.Context, cfg SessionConfig) (*Session, error) {
	if cfg.Client == nil {
		return nil, errors.New("ios wda: Client must not be nil")
	}
	if cfg.Pipe == nil {
		return nil, errors.New("ios wda: StreamPipe must not be nil")
	}

	initCtx, initCancel := context.WithTimeout(ctx, defaultWDARequestTimeout)
	_, err := cfg.Client.EnsureSession(initCtx)
	initCancel()
	if err != nil {
		return nil, fmt.Errorf("ios wda session start failed for %s (%s): %w", cfg.Serial, cfg.Client.BaseURL(), err)
	}

	physW := cfg.PhysicalWidth
	physH := cfg.PhysicalHeight
	if physW == 0 {
		physW = 750
	}
	if physH == 0 {
		physH = 1334
	}

	sCtx, sCancel := context.WithCancel(context.Background())
	s := &Session{
		id:         strings.TrimSpace(cfg.SessionID),
		serial:     strings.TrimSpace(cfg.Serial),
		physWidth:  physW,
		physHeight: physH,
		client:     cfg.Client,
		pipe:       cfg.Pipe,
		onExit:     cfg.OnExit,
		ctx:        sCtx,
		cancel:     sCancel,
		quality:    cfg.Quality,
		actionCh:   make(chan func(context.Context), 64),
	}

	_ = s.applyWDAMJPEGSettings(ctx, cfg.Quality)

	s.wg.Add(3)
	go s.runActionWorker()
	go s.runVideoLoop()
	go s.runControlLoop()

	return s, nil
}

func (s *Session) ID() string     { return s.id }
func (s *Session) Serial() string { return s.serial }

// UpdateQuality dynamically tunes WDA MJPEG framerate / scaling / JPEG quality settings.
func (s *Session) UpdateQuality(ctx context.Context, q protocol.QualityConfig) error {
	s.mu.Lock()
	s.quality = q
	s.mu.Unlock()
	_ = s.applyWDAMJPEGSettings(ctx, q)
	return nil
}

func (s *Session) sendPipeFrame(ctx context.Context, frame []byte) error {
	s.pipeWriteMu.Lock()
	defer s.pipeWriteMu.Unlock()
	return s.pipe.SendBinaryFrame(ctx, frame)
}

// RequestKeyframe replays the most recent ScreenMeta + self-contained 0x07 JPEG frame immediately.
func (s *Session) RequestKeyframe(ctx context.Context) error {
	s.mu.RLock()
	meta := s.lastMeta
	jpegBytes := s.lastJPEGBytes
	s.mu.RUnlock()

	if len(jpegBytes) == 0 {
		return nil
	}
	nowUs := uint64(time.Now().UnixMicro())
	if meta.CodedWidth > 0 && meta.CodedHeight > 0 {
		if err := s.sendPipeFrame(ctx, protocol.EncodeScreenMetaFrame(nowUs, meta)); err != nil {
			return err
		}
	}
	return s.sendPipeFrame(ctx, protocol.EncodeJPEGFrame(nowUs, jpegBytes))
}

func (s *Session) shutdown(unexpectedErr error) {
	s.closeOnce.Do(func() {
		s.cancel()
		_ = s.pipe.Close()
		if s.client != nil {
			s.client.CloseIdleConnections()
		}
		if !s.stoppedByCaller.Load() && s.onExit != nil {
			go s.onExit(unexpectedErr)
		}
	})
}

// Stop terminates the WDA streaming and control loops cleanly.
func (s *Session) Stop() error {
	s.stoppedByCaller.Store(true)
	s.shutdown(nil)
	s.wg.Wait()
	return nil
}

func resolveWDAMJPEGSettings(q protocol.QualityConfig) (fps, jpegQual, scale int) {
	fps = int(q.MaxFPS)
	if fps <= 0 || fps > 60 {
		fps = 30
	}
	switch {
	case q.MaxSize > 0 && q.MaxSize <= 560:
		// QualityFluent (~540p): ultra-light bandwidth & CPU
		scale = 35
		jpegQual = 55
	case q.MaxSize > 750:
		// QualityOriginal: high-detail Retina inspection
		scale = 75
		jpegQual = 80
	default:
		// QualityHD (default): 50% Retina scale cuts pixel encoding load by 75% so @3x iPhones sustain 30-40fps
		scale = 50
		jpegQual = 68
	}
	return fps, jpegQual, scale
}

func (s *Session) applyWDAMJPEGSettings(ctx context.Context, q protocol.QualityConfig) error {
	fps, jpegQual, scale := resolveWDAMJPEGSettings(q)
	sid := url.PathEscape(s.client.sessionID(ctx))
	sCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return s.client.doJSON(sCtx, http.MethodPost, "/session/"+sid+"/appium/settings", map[string]any{
		"settings": map[string]any{
			"waitForIdleTimeout":           0,
			"animationCoolOffTimeout":      0,
			"mjpegServerFramerate":         fps,
			"mjpegServerScreenshotQuality": jpegQual,
			"mjpegScalingFactor":           scale,
		},
	}, nil)
}

func (s *Session) emitJPEGFrame(jpegBytes []byte) error {
	if len(jpegBytes) < 4 {
		return nil
	}
	codedW := s.physWidth
	codedH := s.physHeight
	if cfg, err := jpeg.DecodeConfig(bytes.NewReader(jpegBytes)); err == nil && cfg.Width > 0 && cfg.Height > 0 {
		codedW = uint16(cfg.Width)
		codedH = uint16(cfg.Height)
	}

	rot := uint16(0)
	if codedW > codedH && s.physHeight > s.physWidth {
		rot = 90
	}
	meta := protocol.ScreenMeta{
		Rotation:       rot,
		CodedWidth:     codedW,
		CodedHeight:    codedH,
		PhysicalWidth:  s.physWidth,
		PhysicalHeight: s.physHeight,
	}

	s.mu.Lock()
	metaChanged := s.lastMeta != meta
	s.lastMeta = meta
	s.lastJPEGBytes = bytes.Clone(jpegBytes)
	s.mu.Unlock()

	nowUs := uint64(time.Now().UnixMicro())
	if metaChanged {
		if err := s.sendPipeFrame(s.ctx, protocol.EncodeScreenMetaFrame(nowUs, meta)); err != nil {
			return err
		}
	}
	return s.sendPipeFrame(s.ctx, protocol.EncodeJPEGFrame(nowUs, jpegBytes))
}

func (s *Session) runVideoLoop() {
	defer s.wg.Done()

	mjpegClient := &http.Client{
		Transport:     s.client.streamTrans,
		CheckRedirect: ssrfSafeCheckRedirect,
	}

	for {
		if s.ctx.Err() != nil {
			return
		}

		// Primary Engine: WDA MJPEG multipart stream (port 9100 or configured MJPEGURL)
		err := s.streamFromMJPEG(mjpegClient)
		if s.ctx.Err() != nil {
			return
		}

		// Automatic Fallback Engine: WDA GET /screenshot base64 polling
		if fbErr := s.pollScreenshotsFallback(err); fbErr != nil && s.ctx.Err() == nil {
			s.shutdown(fbErr)
			return
		}
	}
}

func (s *Session) streamFromMJPEG(hc *http.Client) error {
	mjpegURL := s.client.ResolveMJPEGURL()
	mjpegCtx, cancelMJPEG := context.WithCancel(s.ctx)
	defer cancelMJPEG()

	// Bound TCP connect + HTTP response headers so a blackholed or hung MJPEG port falls back quickly to /screenshot.
	connectTimer := time.AfterFunc(2500*time.Millisecond, cancelMJPEG)

	req, err := http.NewRequestWithContext(mjpegCtx, http.MethodGet, mjpegURL, nil)
	if err != nil {
		connectTimer.Stop()
		return err
	}

	resp, err := hc.Do(req)
	connectTimer.Stop()
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("mjpeg HTTP %d", resp.StatusCode)
	}

	// Guard against legacy WDA builds that accept port 9100 and send 200 OK headers but stall before emitting a single JPEG frame.
	// Only cancel mjpegCtx here so the owning goroutine's defer closes resp.Body without concurrent Read/Close races.
	var gotFirstFrame atomic.Bool
	firstFrameTimer := time.AfterFunc(2500*time.Millisecond, func() {
		if !gotFirstFrame.Load() {
			cancelMJPEG()
		}
	})
	defer firstFrameTimer.Stop()

	return ReadMJPEGMultipartStream(mjpegCtx, resp.Header.Get("Content-Type"), resp.Body, func(jpegBytes []byte) error {
		if gotFirstFrame.CompareAndSwap(false, true) {
			firstFrameTimer.Stop()
		}
		return s.emitJPEGFrame(jpegBytes)
	})
}

func (s *Session) pollScreenshotsFallback(_ error) error {
	consecutiveFailures := 0
	for i := 0; i < 100; i++ {
		if s.ctx.Err() != nil {
			return nil
		}
		t0 := time.Now()
		jpegBytes, err := s.client.CaptureScreenshotJPEG(s.ctx)
		if err != nil {
			if s.ctx.Err() != nil {
				return nil
			}
			consecutiveFailures++
			if consecutiveFailures >= 5 {
				return fmt.Errorf("wda screenshot stream lost: %w", err)
			}
		} else {
			consecutiveFailures = 0
			if emitErr := s.emitJPEGFrame(jpegBytes); emitErr != nil {
				return emitErr
			}
		}

		s.mu.RLock()
		fps := int(s.quality.MaxFPS)
		s.mu.RUnlock()
		if fps <= 0 || fps > 10 {
			fps = 10
		}
		interval := time.Second / time.Duration(fps)
		wait := interval - time.Since(t0)
		if wait < 15*time.Millisecond {
			wait = 15 * time.Millisecond
		}

		timer := time.NewTimer(wait)
		select {
		case <-s.ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
	return nil
}

func (s *Session) runActionWorker() {
	defer s.wg.Done()
	for {
		select {
		case <-s.ctx.Done():
			return
		case fn := <-s.actionCh:
			if fn != nil {
				aCtx, cancel := context.WithTimeout(s.ctx, defaultWDARequestTimeout)
				fn(aCtx)
				cancel()
			}
		}
	}
}

func (s *Session) enqueueAction(fn func(context.Context)) {
	select {
	case <-s.ctx.Done():
	case s.actionCh <- fn:
	default:
		// Drop oldest backlog only under extreme saturation to keep live remote input responsive
	}
}

func (s *Session) runControlLoop() {
	defer s.wg.Done()

	var touch touchTracker

	for {
		raw, err := s.pipe.RecvBinaryFrame(s.ctx)
		if err != nil {
			if s.ctx.Err() == nil {
				s.shutdown(err)
			}
			return
		}
		hdr, payload, decErr := protocol.DecodeFrame(raw)
		if decErr != nil {
			continue
		}

		switch hdr.Type {
		case protocol.FramePing:
			// Immediate sub-millisecond Pong echo without waiting behind WDA HTTP requests!
			_ = s.sendPipeFrame(s.ctx, protocol.EncodePongFrame(hdr.TimestampUs))

		case protocol.FrameTouchEvent:
			ev, err := protocol.DecodeTouchEvent(hdr, payload)
			if err != nil {
				continue
			}
			s.handleTouchEvent(&touch, ev)

		case protocol.FrameScrollEvent:
			ev, err := protocol.DecodeScrollEvent(hdr, payload)
			if err != nil {
				continue
			}
			s.handleScrollEvent(ev)

		case protocol.FrameKeyEvent:
			ev, err := protocol.DecodeKeyEvent(hdr, payload)
			if err != nil {
				continue
			}
			s.handleKeyEvent(ev)

		case protocol.FrameTextInject:
			text, err := protocol.DecodeTextInject(hdr, payload)
			if err != nil || text == "" {
				continue
			}
			s.enqueueAction(func(aCtx context.Context) {
				_ = s.client.SendKeys(aCtx, text)
			})

		case protocol.FrameSetClipboard:
			_, text, err := protocol.DecodeSetClipboard(hdr, payload)
			if err != nil {
				continue
			}
			s.enqueueAction(func(aCtx context.Context) {
				_ = s.client.SetClipboard(aCtx, text)
			})

		case protocol.FrameSetQuality:
			q, err := protocol.DecodeSetQuality(hdr, payload)
			if err != nil {
				continue
			}
			s.enqueueAction(func(aCtx context.Context) {
				_ = s.UpdateQuality(aCtx, q)
			})

		case protocol.FrameDeviceCommand:
			cmd, err := protocol.DecodeDeviceCommand(hdr, payload)
			if err != nil {
				continue
			}
			s.handleDeviceCommand(cmd)
		}
	}
}

func (s *Session) handleTouchEvent(tr *touchTracker, ev protocol.TouchEvent) {
	switch ev.Action {
	case protocol.TouchActionDown:
		tr.active = true
		tr.downX = ev.X
		tr.downY = ev.Y
		tr.lastX = ev.X
		tr.lastY = ev.Y
		tr.screenW = ev.ScreenWidth
		tr.screenH = ev.ScreenHeight
		tr.downAt = time.Now()

	case protocol.TouchActionMove:
		if tr.active {
			tr.lastX = ev.X
			tr.lastY = ev.Y
			if ev.ScreenWidth > 0 {
				tr.screenW = ev.ScreenWidth
			}
			if ev.ScreenHeight > 0 {
				tr.screenH = ev.ScreenHeight
			}
		}

	case protocol.TouchActionCancel:
		tr.active = false

	case protocol.TouchActionUp:
		upX := ev.X
		upY := ev.Y
		sw := ev.ScreenWidth
		sh := ev.ScreenHeight
		downX := upX
		downY := upY
		dur := time.Duration(0)

		if tr.active {
			downX = tr.downX
			downY = tr.downY
			if sw == 0 {
				sw = tr.screenW
			}
			if sh == 0 {
				sh = tr.screenH
			}
			dur = time.Since(tr.downAt)
			tr.active = false
		}

		dx := float64(int(upX) - int(downX))
		dy := float64(int(upY) - int(downY))
		disp := math.Hypot(dx, dy)

		fromPtX, fromPtY := s.client.scaleToLogicalPoints(downX, downY, sw, sh)
		toPtX, toPtY := s.client.scaleToLogicalPoints(upX, upY, sw, sh)

		if disp < touchTapMaxDispPx {
			if dur >= touchLongPressMinDur {
				durSec := dur.Seconds()
				s.enqueueAction(func(aCtx context.Context) {
					_ = s.client.TouchAndHold(aCtx, fromPtX, fromPtY, durSec)
				})
			} else {
				s.enqueueAction(func(aCtx context.Context) {
					_ = s.client.Tap(aCtx, toPtX, toPtY)
				})
			}
			return
		}

		durSec := dur.Seconds()
		s.enqueueAction(func(aCtx context.Context) {
			_ = s.client.Drag(aCtx, fromPtX, fromPtY, toPtX, toPtY, durSec)
		})
	}
}

func (s *Session) handleScrollEvent(ev protocol.ScrollEvent) {
	ptX, ptY := s.client.scaleToLogicalPoints(ev.X, ev.Y, ev.ScreenWidth, ev.ScreenHeight)
	// Map wheel scroll ticks / deltas into natural UIKit drag displacement
	deltaX := clampFloat(float64(ev.HScroll)*2.0, -240, 240)
	deltaY := clampFloat(float64(ev.VScroll)*2.0, -300, 300)
	if deltaX == 0 && deltaY == 0 {
		return
	}
	s.enqueueAction(func(aCtx context.Context) {
		_ = s.client.Scroll(aCtx, ptX, ptY, deltaX, deltaY)
	})
}

func (s *Session) handleKeyEvent(ev protocol.KeyEvent) {
	// Only act on Click or Down so paired Down+Up keyboard strokes don't double-fire hardware buttons.
	if ev.Action == protocol.KeyActionUp {
		return
	}
	switch ev.KeyCode {
	case 3: // AndroidKeyCode.Home
		s.enqueueAction(func(aCtx context.Context) {
			_ = s.client.Homescreen(aCtx)
		})
	case 24: // AndroidKeyCode.VolumeUp
		s.enqueueAction(func(aCtx context.Context) {
			_ = s.client.PressButton(aCtx, "volumeUp")
		})
	case 25: // AndroidKeyCode.VolumeDown
		s.enqueueAction(func(aCtx context.Context) {
			_ = s.client.PressButton(aCtx, "volumeDown")
		})
	case 26: // AndroidKeyCode.Power
		s.enqueueAction(func(aCtx context.Context) {
			_ = s.client.ToggleLock(aCtx)
		})
	case 224: // AndroidKeyCode.Wakeup
		s.enqueueAction(func(aCtx context.Context) {
			_ = s.client.Unlock(aCtx)
		})
	case 66: // Enter
		s.enqueueAction(func(aCtx context.Context) {
			_ = s.client.SendKeys(aCtx, "\n")
		})
	case 67: // Backspace
		s.enqueueAction(func(aCtx context.Context) {
			_ = s.client.SendKeys(aCtx, "\b")
		})
	}
}

func (s *Session) handleDeviceCommand(cmd protocol.DeviceCommandType) {
	switch cmd {
	case protocol.DeviceCmdScreenPowerOff:
		s.enqueueAction(func(aCtx context.Context) {
			_ = s.client.Lock(aCtx)
		})
	case protocol.DeviceCmdScreenPowerOn:
		s.enqueueAction(func(aCtx context.Context) {
			_ = s.client.Unlock(aCtx)
		})
	case protocol.DeviceCmdVolumeUp:
		s.enqueueAction(func(aCtx context.Context) {
			_ = s.client.PressButton(aCtx, "volumeUp")
		})
	case protocol.DeviceCmdVolumeDown:
		s.enqueueAction(func(aCtx context.Context) {
			_ = s.client.PressButton(aCtx, "volumeDown")
		})
	}
}

// --- Multipart MJPEG Stream Reader (Supports WDA FBWebServer `boundary=--BoundaryString` & SOI..EOI scanning) ---

// ReadMJPEGMultipartStream parses a WDA `multipart/x-mixed-replace` MJPEG stream (both Content-Length
// framed parts and raw FFD8..FFD9 JPEG marker scanning) and invokes onFrame for each complete JPEG image.
func ReadMJPEGMultipartStream(
	ctx context.Context,
	contentType string,
	r io.Reader,
	onFrame func(jpegBytes []byte) error,
) error {
	boundary := extractMJPEGBoundary(contentType)
	br := bufio.NewReaderSize(r, 64*1024)
	tp := textproto.NewReader(br)

	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		line, err := br.ReadString('\n')
		if err != nil {
			return err
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if !isMJPEGBoundaryLine(trimmed, boundary) {
			continue
		}
		if isMJPEGClosingBoundary(trimmed, boundary) {
			return io.EOF
		}

		hdrs, err := tp.ReadMIMEHeader()
		if err != nil {
			return err
		}

		if clStr := strings.TrimSpace(hdrs.Get("Content-Length")); clStr != "" {
			n, parseErr := strconv.Atoi(clStr)
			if parseErr != nil || n <= 0 || n > maxMJPEGFrameBytes {
				return fmt.Errorf("mjpeg invalid Content-Length %q", clStr)
			}
			frame := make([]byte, n)
			if _, err := io.ReadFull(br, frame); err != nil {
				return err
			}
			if len(frame) >= 2 && frame[0] == 0xff && frame[1] == 0xd8 {
				if err := onFrame(frame); err != nil {
					return err
				}
			}
			continue
		}

		// Fallback when Content-Length header is omitted: scan JPEG SOI (FF D8) .. EOI (FF D9)
		frame, err := scanSingleJPEGMakerStream(br)
		if err != nil {
			return err
		}
		if err := onFrame(frame); err != nil {
			return err
		}
	}
}

func extractMJPEGBoundary(contentType string) string {
	for _, part := range strings.Split(contentType, ";") {
		kv := strings.TrimSpace(part)
		if len(kv) >= 9 && strings.EqualFold(kv[:9], "boundary=") {
			val := strings.Trim(strings.TrimSpace(kv[9:]), `"`)
			return strings.TrimPrefix(val, "--")
		}
	}
	return "BoundaryString"
}

func isMJPEGBoundaryLine(line, coreBoundary string) bool {
	if !strings.HasPrefix(line, "--") {
		return false
	}
	stripped := strings.TrimLeft(line, "-")
	stripped = strings.TrimSuffix(stripped, "--")
	return strings.EqualFold(stripped, coreBoundary)
}

func isMJPEGClosingBoundary(line, coreBoundary string) bool {
	// e.g. "--BoundaryString--" or "----BoundaryString--"
	return strings.HasPrefix(line, "--") &&
		strings.HasSuffix(line, "--") &&
		strings.EqualFold(strings.Trim(line, "-"), coreBoundary)
}

func scanSingleJPEGMakerStream(br *bufio.Reader) ([]byte, error) {
	var out bytes.Buffer
	inJPEG := false
	var prev byte

	for out.Len() < maxMJPEGFrameBytes {
		b, err := br.ReadByte()
		if err != nil {
			return nil, err
		}
		if !inJPEG {
			if prev == 0xff && b == 0xd8 {
				inJPEG = true
				out.WriteByte(0xff)
				out.WriteByte(0xd8)
				prev = 0
				continue
			}
			prev = b
			continue
		}
		out.WriteByte(b)
		if prev == 0xff && b == 0xd9 {
			return out.Bytes(), nil
		}
		prev = b
	}
	return nil, errors.New("mjpeg frame exceeded maximum 16 MiB size without EOI marker")
}

func clampFloat(v, minV, maxV float64) float64 {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func summarizeText(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 160 {
		return s[:160] + "..."
	}
	return s
}

// --- Headless Automation Helpers for WDAClient ---

// ScalePixelsToPoints ensures an active WDA session (warming logical window size if needed)
// and scales physical pixel coordinates (x, y) on a (screenW x screenH) display into logical UIKit points.
func (c *WDAClient) ScalePixelsToPoints(ctx context.Context, x, y, screenW, screenH int) (float64, float64) {
	_ = c.sessionID(ctx)
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	var sw, sh uint16
	if screenW > 0 && screenW <= 65535 {
		sw = uint16(screenW)
	}
	if screenH > 0 && screenH <= 65535 {
		sh = uint16(screenH)
	}
	return c.scaleToLogicalPoints(uint16(min(x, 65535)), uint16(min(y, 65535)), sw, sh)
}

// DoubleTap performs a double-tap gesture at logical point (ptX, ptY) via /session/{id}/wda/doubleTap (fallback two Taps).
func (c *WDAClient) DoubleTap(ctx context.Context, ptX, ptY float64) error {
	sid := url.PathEscape(c.sessionID(ctx))
	err := c.doJSON(ctx, http.MethodPost, "/session/"+sid+"/wda/doubleTap", map[string]any{
		"x": ptX,
		"y": ptY,
	}, nil)
	if err == nil {
		return nil
	}
	if tapErr := c.Tap(ctx, ptX, ptY); tapErr != nil {
		return tapErr
	}
	time.Sleep(60 * time.Millisecond)
	return c.Tap(ctx, ptX, ptY)
}

// ClearText clears text in the currently focused iOS input field via repeated backspace strokes.
func (c *WDAClient) ClearText(ctx context.Context) error {
	return c.SendKeys(ctx, strings.Repeat("\b", 32))
}

// PressKey maps AeroTest / Android keyCodes onto iOS WDA hardware button & keyboard actions.
func (c *WDAClient) PressKey(ctx context.Context, keyCode int) error {
	switch keyCode {
	case 3: // Home
		return c.Homescreen(ctx)
	case 24: // VolumeUp
		return c.PressButton(ctx, "volumeUp")
	case 25: // VolumeDown
		return c.PressButton(ctx, "volumeDown")
	case 26: // Power
		return c.ToggleLock(ctx)
	case 224: // Wakeup
		return c.Unlock(ctx)
	case 66: // Enter
		return c.SendKeys(ctx, "\n")
	case 67: // Backspace
		return c.SendKeys(ctx, "\b")
	default:
		return nil
	}
}

// Screenshot retrieves a live screenshot from WDA and returns base64-encoded image bytes.
func (c *WDAClient) Screenshot(ctx context.Context) (string, error) {
	jpegBytes, err := c.CaptureScreenshotJPEG(ctx)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(jpegBytes), nil
}

// LaunchApp launches an iOS app bundle via POST /session/{id}/wda/apps/launch.
func (c *WDAClient) LaunchApp(ctx context.Context, bundleID string) error {
	sid := url.PathEscape(c.sessionID(ctx))
	return c.doJSON(ctx, http.MethodPost, "/session/"+sid+"/wda/apps/launch", map[string]any{
		"bundleId": strings.TrimSpace(bundleID),
	}, nil)
}

// TerminateApp terminates an iOS app bundle via POST /session/{id}/wda/apps/terminate.
func (c *WDAClient) TerminateApp(ctx context.Context, bundleID string) error {
	sid := url.PathEscape(c.sessionID(ctx))
	return c.doJSON(ctx, http.MethodPost, "/session/"+sid+"/wda/apps/terminate", map[string]any{
		"bundleId": strings.TrimSpace(bundleID),
	}, nil)
}
