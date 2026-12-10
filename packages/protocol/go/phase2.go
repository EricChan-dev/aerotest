package protocol

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
)

const (
	// Phase 2 WebView CDP / WebKit Inspector & iOS WDA/DDI control commands
	CtrlWebViewList     ControlType = "device.webview.list"
	CtrlWebViewEval     ControlType = "device.webview.eval"
	CtrlWebViewCDPStart ControlType = "device.webview.cdp.start"
	CtrlIOSConfigureWDA ControlType = "device.ios.wda"
	CtrlIOSDDIStatus    ControlType = "device.ios.ddi.status"
)

var (
	safeWebViewIdentifierPattern = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,128}$`)
	linkLocalIPv4Prefix          = netip.MustParsePrefix("169.254.0.0/16")
	linkLocalIPv6Prefix          = netip.MustParsePrefix("fe80::/10")
)

// ValidateWebViewTargetID validates a CDP / WebKit page targetId and rejects path traversal segments.
func ValidateWebViewTargetID(targetID string) error {
	t := strings.TrimSpace(targetID)
	if t == "" || t == "." || t == ".." || strings.Contains(t, "..") || !safeWebViewIdentifierPattern.MatchString(t) {
		return fmt.Errorf("webview: invalid CDP targetId %q", targetID)
	}
	return nil
}

// ValidateWebViewSocketNameForPlatform validates a DevTools socket identifier strictly against the device platform.
// Android devices reject `ios_webkit*` socket names and require `*_devtools_remote*`.
// iOS devices require `ios_webkit*`.
func ValidateWebViewSocketNameForPlatform(platform string, socketName string) error {
	s := strings.TrimSpace(socketName)
	if s == "" || s == "." || s == ".." || strings.Contains(s, "..") || !safeWebViewIdentifierPattern.MatchString(s) {
		return fmt.Errorf("webview: invalid devtools socketName %q", socketName)
	}
	if strings.EqualFold(strings.TrimSpace(platform), PlatformIOS) {
		if !strings.HasPrefix(s, "ios_webkit") {
			return fmt.Errorf("webview: socketName %q is not valid for iOS WebKit inspection", socketName)
		}
		return nil
	}
	if strings.HasPrefix(s, "ios_webkit") {
		return fmt.Errorf("webview: socketName %q is not allowed on Android devices", socketName)
	}
	if !strings.Contains(s, "devtools_remote") {
		return fmt.Errorf("webview: socketName %q is not a recognized *_devtools_remote socket", socketName)
	}
	return nil
}

// IsBlockedSSRFAddr reports whether an IP address falls within link-local / cloud metadata (`169.254.0.0/16`, `fe80::/10`)
// or unspecified (`0.0.0.0`, `::`) address ranges.
func IsBlockedSSRFAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	clean := addr.WithZone("").Unmap()
	if clean.IsUnspecified() || clean.IsLinkLocalUnicast() || clean.IsLinkLocalMulticast() {
		return true
	}
	if linkLocalIPv4Prefix.Contains(clean) || linkLocalIPv6Prefix.Contains(addr.WithZone("")) {
		return true
	}
	return false
}

// ValidateCustomEndpointURL validates a user-supplied HTTP(S) URL (`wdaUrl` or `downloadUrl`), blocking
// link-local / cloud metadata SSRF targets (`169.254.0.0/16`, `fe80::/10`, `metadata.google.internal`)
// and reporting whether the target host is loopback (`127.0.0.0/8`, `::1`, or `localhost`).
func ValidateCustomEndpointURL(rawURL string) (isLoopback bool, err error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return false, errors.New("url must not be empty")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return false, errors.New("url must be a valid http:// or https:// URL")
	}
	if parsed.User != nil {
		return false, errors.New("url must not contain userinfo credentials")
	}
	host := strings.TrimSpace(parsed.Hostname())
	if host == "" {
		return false, errors.New("url must specify a valid host")
	}

	lowerHost := strings.ToLower(strings.TrimSuffix(host, "."))
	switch lowerHost {
	case "metadata.google.internal", "metadata.goog", "metadata", "instance-data":
		return false, fmt.Errorf("url host %q is blocked by SSRF policy", host)
	}

	if addr, parseErr := netip.ParseAddr(host); parseErr == nil {
		if IsBlockedSSRFAddr(addr) {
			return false, fmt.Errorf("url address %q is blocked by SSRF policy (link-local / metadata IP)", host)
		}
		clean := addr.WithZone("").Unmap()
		return clean.IsLoopback(), nil
	}

	if lowerHost == "localhost" {
		return true, nil
	}
	return false, nil
}

// WebViewTarget describes an inspectable Android Chrome/WebView CDP target or iOS WebKit page target.
type WebViewTarget struct {
	ID                   string `json:"id"`
	SocketName           string `json:"socketName"`
	PackageName          string `json:"packageName,omitempty"`
	Type                 string `json:"type"`
	Title                string `json:"title"`
	URL                  string `json:"url"`
	DevToolsFrontendURL  string `json:"devtoolsFrontendUrl,omitempty"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl,omitempty"`
	Inspectable          bool   `json:"inspectable"`
}

type WebViewListPayload struct {
	Serial string `json:"serial"`
}

type WebViewEvalPayload struct {
	Serial     string `json:"serial"`
	SocketName string `json:"socketName"`
	TargetID   string `json:"targetId"`
	Expression string `json:"expression"`
}

type WebViewEvalResult struct {
	Result  string `json:"result"`
	Type    string `json:"type,omitempty"`
	IsError bool   `json:"isError"`
}

type WebViewCDPStartPayload struct {
	StreamID   string `json:"streamId"`
	Serial     string `json:"serial"`
	SocketName string `json:"socketName"`
	TargetID   string `json:"targetId"`
}

type IOSConfigureWDAPayload struct {
	Serial    string `json:"serial"`
	WDAURL    string `json:"wdaUrl"`
	MJPEGPort int    `json:"mjpegPort,omitempty"`
	ProbeOnly bool   `json:"probeOnly,omitempty"`
}

type IOSWDAStatus struct {
	Serial    string `json:"serial"`
	WDAURL    string `json:"wdaUrl"`
	MJPEGPort int    `json:"mjpegPort"`
	Reachable bool   `json:"reachable"`
	SessionID string `json:"sessionId,omitempty"`
	OSVersion string `json:"osVersion,omitempty"`
	Message   string `json:"message,omitempty"`
}

type IOSDDIStatusPayload struct {
	Serial      string `json:"serial"`
	DownloadURL string `json:"downloadUrl,omitempty"`
	SHA256      string `json:"sha256,omitempty"`
}

type IOSDDIStatus struct {
	Serial         string `json:"serial"`
	ProductVersion string `json:"productVersion"`
	Ready          bool   `json:"ready"`
	Source         string `json:"source,omitempty"`
	Path           string `json:"path,omitempty"`
	CoreDevice     bool   `json:"coreDevice,omitempty"`
	Message        string `json:"message,omitempty"`
}
