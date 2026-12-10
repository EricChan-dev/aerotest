package protocol

const (
	// Phase 2 WebView CDP / WebKit Inspector & iOS WDA/DDI control commands
	CtrlWebViewList     ControlType = "device.webview.list"
	CtrlWebViewEval     ControlType = "device.webview.eval"
	CtrlWebViewCDPStart ControlType = "device.webview.cdp.start"
	CtrlIOSConfigureWDA ControlType = "device.ios.wda"
	CtrlIOSDDIStatus    ControlType = "device.ios.ddi.status"
)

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
