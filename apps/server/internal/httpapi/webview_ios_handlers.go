package httpapi

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/ee"
	"github.com/EricChan-dev/aerotest/apps/server/internal/relay"
	"github.com/EricChan-dev/aerotest/packages/protocol"
	"github.com/coder/websocket"
)

const (
	phase2WebViewListTimeout = 15 * time.Second
	phase2WebViewEvalTimeout = 15 * time.Second
	phase2IOSWDATimeout      = 12 * time.Second
	phase2IOSDDITimeout      = 5 * time.Minute
)

func (s *Server) registerWebViewAndIOSRoutes() {
	// Android CDP & iOS WebKit WebView Remote Inspector
	s.apiMux.HandleFunc("GET /api/v1/devices/{serial}/webviews", s.handleListDeviceWebViews)
	s.apiMux.HandleFunc("POST /api/v1/devices/{serial}/webviews/eval", s.handleEvalDeviceWebView)
	s.apiMux.HandleFunc("GET /api/v1/devices/{serial}/webview/cdp", s.handleDeviceWebViewCDPWS)

	// iOS WDA Configuration/Probing & On-Demand DDI Readiness
	s.apiMux.HandleFunc("POST /api/v1/devices/{serial}/ios/wda", s.handleConfigureDeviceIOSWDA)
	s.apiMux.HandleFunc("GET /api/v1/devices/{serial}/ios/ddi", s.handleGetDeviceIOSDDI)
	s.apiMux.HandleFunc("POST /api/v1/devices/{serial}/ios/ddi", s.handleEnsureDeviceIOSDDI)
}

func (s *Server) handleListDeviceWebViews(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	dev, ctrlSender, ok := s.authorizeDeviceControl(w, r, principal, r.PathValue("serial"))
	if !ok {
		return
	}

	ack, err := s.sendDeviceControlCommand(
		r.Context(),
		ctrlSender,
		phase2WebViewListTimeout,
		protocol.CtrlWebViewList,
		protocol.WebViewListPayload{Serial: dev.Serial},
	)
	if err != nil || !ack.OK {
		writeAgentCommandError(w, ack, err, "failed to list device WebView targets")
		return
	}

	targets, decErr := protocol.DecodeControlAckData[[]protocol.WebViewTarget](ack)
	if decErr != nil {
		writeError(w, http.StatusBadGateway, "invalid WebView targets payload returned by agent")
		return
	}
	if targets == nil {
		targets = []protocol.WebViewTarget{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"targets": targets,
	})
}

type webviewEvalRequest struct {
	SocketName string `json:"socketName"`
	TargetID   string `json:"targetId"`
	Expression string `json:"expression"`
}

func (s *Server) handleEvalDeviceWebView(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}

	var req webviewEvalRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.SocketName = strings.TrimSpace(req.SocketName)
	req.TargetID = strings.TrimSpace(req.TargetID)
	if req.TargetID == "" || strings.TrimSpace(req.Expression) == "" {
		writeError(w, http.StatusBadRequest, "targetId and expression are required")
		return
	}
	if err := protocol.ValidateWebViewTargetID(req.TargetID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	dev, ctrlSender, ok := s.authorizeDeviceControl(w, r, principal, r.PathValue("serial"))
	if !ok {
		return
	}
	if req.SocketName == "" {
		if dev.EffectivePlatform() == protocol.PlatformIOS {
			req.SocketName = "ios_webkit_proxy"
		} else {
			writeError(w, http.StatusBadRequest, "socketName is required for Android WebView evaluation")
			return
		}
	}
	if err := protocol.ValidateWebViewSocketNameForPlatform(dev.EffectivePlatform(), req.SocketName); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ack, err := s.sendDeviceControlCommand(
		r.Context(),
		ctrlSender,
		phase2WebViewEvalTimeout,
		protocol.CtrlWebViewEval,
		protocol.WebViewEvalPayload{
			Serial:     dev.Serial,
			SocketName: req.SocketName,
			TargetID:   req.TargetID,
			Expression: req.Expression,
		},
	)
	if err != nil || !ack.OK {
		writeAgentCommandError(w, ack, err, "failed to evaluate JavaScript on device WebView")
		return
	}

	res, decErr := protocol.DecodeControlAckData[protocol.WebViewEvalResult](ack)
	if decErr != nil {
		writeError(w, http.StatusBadGateway, "invalid WebView eval payload returned by agent")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDeviceWebViewCDPWS(w http.ResponseWriter, r *http.Request) {
	socketName := strings.TrimSpace(r.URL.Query().Get("socket"))
	if socketName == "" {
		socketName = strings.TrimSpace(r.URL.Query().Get("socketName"))
	}
	targetID := strings.TrimSpace(r.URL.Query().Get("targetId"))
	if targetID == "" {
		writeError(w, http.StatusBadRequest, "query parameter 'targetId' is required")
		return
	}
	if err := protocol.ValidateWebViewTargetID(targetID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	principal, ok := s.authenticateViewerWS(w, r)
	if !ok {
		return
	}
	dev, ctrlSender, ok := s.authorizeDeviceControl(w, r, principal, r.PathValue("serial"))
	if !ok {
		return
	}
	if socketName == "" {
		if dev.EffectivePlatform() == protocol.PlatformIOS {
			socketName = "ios_webkit_proxy"
		} else {
			writeError(w, http.StatusBadRequest, "query parameter 'socket' is required")
			return
		}
	}
	if err := protocol.ValidateWebViewSocketNameForPlatform(dev.EffectivePlatform(), socketName); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	streamID, err := randomHexID("raw_cdp_", 10)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to allocate CDP stream identifier")
		return
	}

	var touchFn func()
	if dev.Lease != nil && dev.Lease.SessionID != "" {
		sessID := dev.Lease.SessionID
		touchFn = func() {
			s.hub.TouchLease(sessID)
		}
	}

	rawSess := s.relay.GetOrCreateRawStreamWithOptions(streamID, relay.RawStreamOptions{
		Serial:      dev.Serial,
		OwnerUserID: principal.UserID,
		OnActivity:  touchFn,
	})

	ack, sendErr := s.sendDeviceControlCommand(
		r.Context(),
		ctrlSender,
		m2StreamStartTimeout,
		protocol.CtrlWebViewCDPStart,
		protocol.WebViewCDPStartPayload{
			StreamID:   streamID,
			Serial:     dev.Serial,
			SocketName: socketName,
			TargetID:   targetID,
		},
	)
	if sendErr != nil || !ack.OK {
		s.relay.CloseRawStream(streamID)
		writeAgentCommandError(w, ack, sendErr, "failed to open WebView CDP stream on device")
		return
	}

	wsCtx, leaveWS, wsOK := s.enterWS(r.Context())
	if !wsOK {
		s.relay.CloseRawStream(streamID)
		s.stopAgentRawStream(ctrlSender, streamID)
		writeError(w, http.StatusServiceUnavailable, "server is shutting down")
		return
	}
	defer leaveWS()

	defer func() {
		s.relay.CloseRawStream(streamID)
		s.stopAgentRawStream(ctrlSender, streamID)
	}()

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}

	viewerPipe := relay.NewTextWSStreamPipe(streamID, conn, s.wsPingInterval)
	defer viewerPipe.Close()

	_ = rawSess.ServeViewer(wsCtx, viewerPipe)
}

type iosWDAConfigRequest struct {
	WDAURL    *string `json:"wdaUrl"`
	MJPEGPort int     `json:"mjpegPort"`
}

func (s *Server) handleConfigureDeviceIOSWDA(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}

	var req iosWDAConfigRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeJSONBody(w, r, &req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	probeOnly := req.WDAURL == nil && req.MJPEGPort <= 0
	wdaURL := ""
	if req.WDAURL != nil {
		wdaURL = strings.TrimSpace(*req.WDAURL)
	}
	if wdaURL != "" {
		isLoopback, err := protocol.ValidateCustomEndpointURL(wdaURL)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid wdaUrl: "+err.Error())
			return
		}
		if !isLoopback && s.auth.Mode() == auth.ModeServer && !ee.IsSystemAdminRole(principal.Role) {
			writeError(w, http.StatusForbidden, "forbidden: administrator role required for non-loopback wdaUrl in server mode")
			return
		}
	}

	dev, ctrlSender, ok := s.authorizeDeviceControl(w, r, principal, r.PathValue("serial"))
	if !ok {
		return
	}

	ack, err := s.sendDeviceControlCommand(
		r.Context(),
		ctrlSender,
		phase2IOSWDATimeout,
		protocol.CtrlIOSConfigureWDA,
		protocol.IOSConfigureWDAPayload{
			Serial:    dev.Serial,
			WDAURL:    wdaURL,
			MJPEGPort: req.MJPEGPort,
			ProbeOnly: probeOnly,
		},
	)
	if err != nil || !ack.OK {
		writeAgentCommandError(w, ack, err, "failed to configure or probe iOS WDA endpoint")
		return
	}

	status, decErr := protocol.DecodeControlAckData[protocol.IOSWDAStatus](ack)
	if decErr != nil {
		writeError(w, http.StatusBadGateway, "invalid iOS WDA status payload returned by agent")
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleGetDeviceIOSDDI(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	s.serveIOSDDIStatusWithPrincipal(w, r, principal, protocol.IOSDDIStatusPayload{})
}

type iosDDIEnsureRequest struct {
	DownloadURL string `json:"downloadUrl"`
	SHA256      string `json:"sha256"`
}

func (s *Server) handleEnsureDeviceIOSDDI(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	var req iosDDIEnsureRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.DownloadURL = strings.TrimSpace(req.DownloadURL)
	if req.DownloadURL != "" {
		if _, err := protocol.ValidateCustomEndpointURL(req.DownloadURL); err != nil {
			writeError(w, http.StatusBadRequest, "invalid downloadUrl: "+err.Error())
			return
		}
		if s.auth.Mode() == auth.ModeServer && !ee.IsSystemAdminRole(principal.Role) {
			writeError(w, http.StatusForbidden, "forbidden: administrator role required for custom DDI downloadUrl in server mode")
			return
		}
	}
	s.serveIOSDDIStatusWithPrincipal(w, r, principal, protocol.IOSDDIStatusPayload{
		DownloadURL: req.DownloadURL,
		SHA256:      strings.TrimSpace(req.SHA256),
	})
}

func (s *Server) serveIOSDDIStatusWithPrincipal(
	w http.ResponseWriter,
	r *http.Request,
	principal auth.Principal,
	pl protocol.IOSDDIStatusPayload,
) {
	dev, ctrlSender, ok := s.authorizeDeviceControl(w, r, principal, r.PathValue("serial"))
	if !ok {
		return
	}
	pl.Serial = dev.Serial

	timeout := phase2IOSWDATimeout
	if pl.DownloadURL != "" {
		timeout = phase2IOSDDITimeout
	}

	ack, err := s.sendDeviceControlCommand(
		r.Context(),
		ctrlSender,
		timeout,
		protocol.CtrlIOSDDIStatus,
		pl,
	)
	if err != nil || !ack.OK {
		writeAgentCommandError(w, ack, err, "failed to query iOS DeveloperDiskImage readiness")
		return
	}

	status, decErr := protocol.DecodeControlAckData[protocol.IOSDDIStatus](ack)
	if decErr != nil {
		writeError(w, http.StatusBadGateway, "invalid iOS DDI status payload returned by agent")
		return
	}
	writeJSON(w, http.StatusOK, status)
}
