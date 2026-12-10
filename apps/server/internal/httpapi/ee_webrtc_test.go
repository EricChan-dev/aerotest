package httpapi_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/ee"
	"github.com/EricChan-dev/aerotest/apps/server/internal/httpapi"
	"github.com/EricChan-dev/aerotest/apps/server/internal/hub"
	"github.com/EricChan-dev/aerotest/apps/server/internal/relay"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/apps/server/internal/webrtcbridge"
	"github.com/EricChan-dev/aerotest/packages/protocol"
	"github.com/coder/websocket"
	"github.com/pion/webrtc/v4"
)

func TestHTTPAPI_EnterpriseMultiTenantRBAC_SSO_Approvals_Audit_Billing_And_WebRTC(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	st, err := store.OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite() error: %v", err)
	}
	defer st.Close()

	authProv, err := auth.NewDefaultProvider(ctx, auth.Config{
		Store:      st,
		Mode:       auth.ModeServer,
		JWTSecret:  "phase3-ee-http-jwt-secret-0123456789",
		AgentToken: "agt_phase3_ee_token",
		BcryptCost: 4,
	})
	if err != nil {
		t.Fatalf("NewDefaultProvider() error: %v", err)
	}

	h, err := hub.NewHub(ctx, hub.Config{Store: st})
	if err != nil {
		t.Fatalf("NewHub() error: %v", err)
	}
	rMgr := relay.NewManager(relay.ManagerConfig{
		OnActivity: h.TouchLease,
		OnViewerChange: func(sessionID string, activeViewers int) {
			h.SetViewerAttached(sessionID, activeViewers > 0)
		},
	})
	defer rMgr.Close()

	wBridge := webrtcbridge.NewBridge(webrtcbridge.Config{
		DisableEnvICE:  true,
		GatherTimeout:  3 * time.Second,
		ConnectTimeout: 10 * time.Second,
		OnActivity:     h.TouchLease,
	})
	defer wBridge.Close()

	srv, err := httpapi.NewServer(httpapi.Config{
		Version: "0.3.0",
		Auth:    authProv,
		Hub:     h,
		Relay:   rMgr,
		Store:   st,
		WebRTC:  wBridge,
	})
	if err != nil {
		t.Fatalf("NewServer() error: %v", err)
	}
	defer srv.Close()

	ts := httptest.NewServer(srv)
	defer ts.Close()

	// Seed users: root admin, QA engineer, read-only viewer, and outsider user
	nowMs := time.Now().UnixMilli()
	for _, u := range []store.User{
		{ID: "usr_root", WorkspaceID: protocol.DefaultWorkspaceID, Username: "root", PasswordHash: "x", Role: "admin", CreatedAt: nowMs},
		{ID: "usr_qa", WorkspaceID: protocol.DefaultWorkspaceID, Username: "qa_lin", PasswordHash: "x", Role: "member", CreatedAt: nowMs},
		{ID: "usr_viewer", WorkspaceID: protocol.DefaultWorkspaceID, Username: "viewer_chen", PasswordHash: "x", Role: "member", CreatedAt: nowMs},
		{ID: "usr_outsider", WorkspaceID: protocol.DefaultWorkspaceID, Username: "outsider_wu", PasswordHash: "x", Role: "member", CreatedAt: nowMs},
	} {
		if err := st.CreateUser(ctx, u); err != nil {
			t.Fatalf("CreateUser(%s) error: %v", u.Username, err)
		}
	}

	issueTok := func(uid, uname, role, ws string) string {
		t.Helper()
		tok, tErr := authProv.IssueToken(auth.Principal{
			UserID:      uid,
			Username:    uname,
			Role:        role,
			WorkspaceID: ws,
		})
		if tErr != nil {
			t.Fatalf("IssueToken(%s) error: %v", uname, tErr)
		}
		return tok
	}

	rootTok := issueTok("usr_root", "root", "admin", protocol.DefaultWorkspaceID)
	qaTok := issueTok("usr_qa", "qa_lin", "member", protocol.DefaultWorkspaceID)
	viewerTok := issueTok("usr_viewer", "viewer_chen", "member", protocol.DefaultWorkspaceID)
	outsiderTok := issueTok("usr_outsider", "outsider_wu", "member", protocol.DefaultWorkspaceID)

	doReq := func(token, workspaceHdr, method, urlPath string, body any) (*http.Response, []byte) {
		t.Helper()
		var rdr io.Reader
		if body != nil {
			raw, mErr := json.Marshal(body)
			if mErr != nil {
				t.Fatalf("json.Marshal() error: %v", mErr)
			}
			rdr = bytes.NewReader(raw)
		}
		req, rErr := http.NewRequestWithContext(ctx, method, ts.URL+urlPath, rdr)
		if rErr != nil {
			t.Fatalf("NewRequest(%s %s) error: %v", method, urlPath, rErr)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if workspaceHdr != "" {
			req.Header.Set(ee.WorkspaceHeaderName, workspaceHdr)
		}
		resp, dErr := ts.Client().Do(req)
		if dErr != nil {
			t.Fatalf("HTTP %s %s error: %v", method, urlPath, dErr)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, b
	}

	// =========================================================================
	// 1. Create Isolated Tenant Workspaces & Bind Fine-Grained RBAC Members
	// =========================================================================
	resp, body := doReq(rootTok, "", http.MethodPost, "/api/v1/ee/workspaces", map[string]any{
		"id":   "ws_bank",
		"name": "数字银行测试中心",
		"plan": protocol.WorkspacePlanEnterprise,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/v1/ee/workspaces (ws_bank) status=%d body=%s", resp.StatusCode, string(body))
	}

	resp, body = doReq(rootTok, "", http.MethodPost, "/api/v1/ee/workspaces", map[string]any{
		"id":   "ws_game",
		"name": "手游工作室",
		"plan": protocol.WorkspacePlanCloudPro,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/v1/ee/workspaces (ws_game) status=%d body=%s", resp.StatusCode, string(body))
	}

	// Non-admin cannot create top-level workspaces
	resp, _ = doReq(qaTok, "", http.MethodPost, "/api/v1/ee/workspaces", map[string]any{
		"id":   "ws_unauthorized",
		"name": "Illegal",
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when non-admin creates workspace, got %d", resp.StatusCode)
	}

	// Bind qa_lin -> qa_engineer and viewer_chen -> viewer inside ws_bank
	resp, body = doReq(rootTok, "", http.MethodPost, "/api/v1/ee/workspaces/ws_bank/members", map[string]any{
		"userId":   "usr_qa",
		"username": "qa_lin",
		"role":     protocol.RoleQAEngineer,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("add qa_lin to ws_bank status=%d body=%s", resp.StatusCode, string(body))
	}
	resp, body = doReq(rootTok, "", http.MethodPost, "/api/v1/ee/workspaces/ws_bank/members", map[string]any{
		"userId":   "usr_viewer",
		"username": "viewer_chen",
		"role":     protocol.RoleViewer,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("add viewer_chen to ws_bank status=%d body=%s", resp.StatusCode, string(body))
	}

	// Register mock Agents & Devices in ws_bank and ws_game
	var activeAgentPipe protocol.StreamPipe
	agentCtrlFn := func(cCtx context.Context, env protocol.ControlEnvelope) (protocol.ControlAckPayload, error) {
		switch env.Type {
		case protocol.CtrlSessionStart:
			pl, _ := protocol.DecodeControlPayload[protocol.SessionStartPayload](env)
			aSide, sSide := relay.NewMemoryStreamPipePair(pl.SessionID, 64)
			activeAgentPipe = aSide
			rMgr.GetOrCreateSession(pl.SessionID).AttachAgentPipe(sSide)
			// Immediately push initial ScreenMeta + H.264 SPS/PPS + IDR Keyframe
			_ = aSide.SendBinaryFrame(cCtx, protocol.EncodeScreenMetaFrame(1000, protocol.ScreenMeta{
				CodedWidth: 720, CodedHeight: 1600, PhysicalWidth: 1080, PhysicalHeight: 2400,
			}))
			_ = aSide.SendBinaryFrame(cCtx, protocol.EncodeVideoFrame(protocol.FrameVideoConfig, 0, 2000, []byte{
				0x00, 0x00, 0x00, 0x01, 0x67, 0x42, 0xc0, 0x1f,
				0x00, 0x00, 0x00, 0x01, 0x68, 0xce, 0x3c, 0x80,
			}))
			_ = aSide.SendBinaryFrame(cCtx, protocol.EncodeVideoFrame(protocol.FrameVideoKeyframe, 1, 16000, []byte{
				0x00, 0x00, 0x00, 0x01, 0x65, 0x88, 0x84, 0x21, 0xaa, 0xbb, 0xcc, 0xdd,
			}))
			return protocol.ControlAckPayload{OK: true}, nil

		case protocol.CtrlShellStart:
			pl, _ := protocol.DecodeControlPayload[protocol.ShellStartPayload](env)
			aSide, sSide := relay.NewMemoryStreamPipePair(pl.StreamID, 32)
			rMgr.GetOrCreateRawStream(pl.StreamID).AttachAgentPipe(sSide)
			_ = aSide.SendBinaryFrame(cCtx, []byte("bank-device:/ $ "))
			return protocol.ControlAckPayload{OK: true}, nil

		default:
			return protocol.ControlAckPayload{OK: true}, nil
		}
	}

	if _, err := h.RegisterAgent(ctx, protocol.AgentInfo{
		ID: "ag_bank", WorkspaceID: "ws_bank", Name: "Bank Lab Node", Embedded: true,
	}, []protocol.DeviceSnapshot{
		{Serial: "BANK_PIXEL_9", WorkspaceID: "ws_bank", Brand: "Google", Model: "Pixel 9", Width: 1080, Height: 2400, Battery: 95},
	}, agentCtrlFn); err != nil {
		t.Fatalf("RegisterAgent(ag_bank) error: %v", err)
	}
	if _, err := h.RegisterAgent(ctx, protocol.AgentInfo{
		ID: "ag_game", WorkspaceID: "ws_game", Name: "Game Lab Node", Embedded: true,
	}, []protocol.DeviceSnapshot{
		{Serial: "GAME_ROG_8", WorkspaceID: "ws_game", Brand: "ASUS", Model: "ROG Phone 8", Width: 1080, Height: 2400, Battery: 88},
	}, agentCtrlFn); err != nil {
		t.Fatalf("RegisterAgent(ag_game) error: %v", err)
	}

	// Cross-tenant isolation: qa_lin and outsider_wu CANNOT access ws_game!
	resp, _ = doReq(qaTok, "ws_game", http.MethodGet, "/api/v1/devices", nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when qa_lin switches to unauthorized tenant ws_game, got %d", resp.StatusCode)
	}
	resp, _ = doReq(outsiderTok, "ws_bank", http.MethodGet, "/api/v1/devices", nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when outsider_wu switches to ws_bank, got %d", resp.StatusCode)
	}

	// Tenant visibility: viewer_chen in ws_bank sees ONLY BANK_PIXEL_9 (never GAME_ROG_8)
	resp, body = doReq(viewerTok, "ws_bank", http.MethodGet, "/api/v1/devices", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("viewer GET /api/v1/devices status=%d body=%s", resp.StatusCode, string(body))
	}
	var devList struct {
		Devices []protocol.DeviceSnapshot `json:"devices"`
	}
	if err := json.Unmarshal(body, &devList); err != nil || len(devList.Devices) != 1 || devList.Devices[0].Serial != "BANK_PIXEL_9" {
		t.Fatalf("unexpected ws_bank device list: %+v, err=%v", devList.Devices, err)
	}

	// Create a test case in ws_bank as qa_lin so we can verify viewer CANNOT delete it
	resp, body = doReq(qaTok, "ws_bank", http.MethodPost, "/api/v1/test-cases", map[string]any{
		"id":   "tc_bank_login",
		"name": "手机银行登录冒烟",
		"steps": []map[string]any{
			{"name": "等待首页", "type": "waitMs", "durationMs": 500},
		},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("qa_lin POST /api/v1/test-cases status=%d body=%s", resp.StatusCode, string(body))
	}

	// Viewer read-only enforcement: CANNOT uninstall/install apps, CANNOT open ADB shell, CANNOT delete test cases, CANNOT change configs!
	resp, _ = doReq(viewerTok, "ws_bank", http.MethodDelete, "/api/v1/devices/BANK_PIXEL_9/apps/com.bank.app", nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected viewer app uninstall 403, got %d", resp.StatusCode)
	}
	resp, _ = doReq(viewerTok, "ws_bank", http.MethodPost, "/api/v1/devices/BANK_PIXEL_9/apps/install", nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected viewer app install 403, got %d", resp.StatusCode)
	}
	resp, _ = doReq(viewerTok, "ws_bank", http.MethodDelete, "/api/v1/test-cases/tc_bank_login", nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected viewer test-case delete 403, got %d", resp.StatusCode)
	}
	resp, _ = doReq(viewerTok, "ws_bank", http.MethodPut, "/api/v1/ai/config", map[string]any{
		"provider": "openai", "model": "gpt-4o-mini",
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected viewer AI config update 403, got %d", resp.StatusCode)
	}
	// Viewer CANNOT open interactive ADB shell WebSocket!
	shellWSURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/devices/BANK_PIXEL_9/shell"
	_, shellHTTPResp, shellErr := websocket.Dial(ctx, shellWSURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization":        []string{"Bearer " + viewerTok},
			ee.WorkspaceHeaderName: []string{"ws_bank"},
		},
	})
	if shellErr == nil || shellHTTPResp == nil || shellHTTPResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected viewer ADB shell WS 403 Forbidden, got resp=%v err=%v", shellHTTPResp, shellErr)
	}

	// =========================================================================
	// 2. Enterprise SSO (OIDC Config Masking + SSRF Guard + Domain Check + Auto-Provisioning)
	// =========================================================================
	resp, _ = doReq(rootTok, "ws_bank", http.MethodPut, "/api/v1/ee/sso/config", map[string]any{
		"enabled":   true,
		"protocol":  "oidc",
		"issuerUrl": "http://169.254.169.254/latest/meta-data",
		"clientId":  "ssrf-probe",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for SSRF link-local SSO issuerUrl, got %d", resp.StatusCode)
	}

	oidcSecret := "bank-oidc-super-secret-key-2026"
	resp, body = doReq(rootTok, "ws_bank", http.MethodPut, "/api/v1/ee/sso/config", map[string]any{
		"enabled":        true,
		"protocol":       "oidc",
		"issuerUrl":      "https://sso.bank.corp",
		"clientId":       "aerotest-bank-portal",
		"clientSecret":   oidcSecret,
		"allowedDomains": []string{"bank.corp"},
		"defaultRole":    protocol.RoleDeveloper,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/v1/ee/sso/config status=%d body=%s", resp.StatusCode, string(body))
	}
	if strings.Contains(string(body), oidcSecret) {
		t.Fatalf("PUT /api/v1/ee/sso/config leaked raw clientSecret: %s", string(body))
	}

	resp, body = doReq(rootTok, "ws_bank", http.MethodGet, "/api/v1/ee/sso/config", nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), oidcSecret) {
		t.Fatalf("GET /api/v1/ee/sso/config failed or leaked secret: status=%d body=%s", resp.StatusCode, string(body))
	}

	signOIDC := func(email string) string {
		hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
		claims, _ := json.Marshal(map[string]any{
			"iss":   "https://sso.bank.corp",
			"aud":   "aerotest-bank-portal",
			"sub":   "oidc_" + email,
			"email": email,
			"exp":   time.Now().Add(15 * time.Minute).Unix(),
		})
		unsigned := hdr + "." + base64.RawURLEncoding.EncodeToString(claims)
		mac := hmac.New(sha256.New, []byte(oidcSecret))
		_, _ = mac.Write([]byte(unsigned))
		return unsigned + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	}

	// Disallowed domain -> 403
	resp, _ = doReq("", "", http.MethodPost, "/api/v1/ee/sso/login", map[string]any{
		"workspaceId": "ws_bank",
		"idToken":     signOIDC("intruder@external.org"),
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed SSO domain, got %d", resp.StatusCode)
	}

	// Valid SSO login -> 200 OK + session cookie + auto-provisioned member
	resp, body = doReq("", "", http.MethodPost, "/api/v1/ee/sso/login", map[string]any{
		"workspaceId": "ws_bank",
		"idToken":     signOIDC("sso.dev@bank.corp"),
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/ee/sso/login status=%d body=%s", resp.StatusCode, string(body))
	}
	var ssoOut struct {
		Token string         `json:"token"`
		User  auth.Principal `json:"user"`
	}
	if err := json.Unmarshal(body, &ssoOut); err != nil || ssoOut.Token == "" || ssoOut.User.Role != string(protocol.RoleDeveloper) {
		t.Fatalf("unexpected SSO login response: %+v, err=%v", ssoOut, err)
	}

	// =========================================================================
	// 3. Device Borrowing Approval Workflow + WebRTC H.264/DataChannel Signaling
	// =========================================================================
	resp, body = doReq(rootTok, "ws_bank", http.MethodPut, "/api/v1/ee/approvals/policy", map[string]any{
		"requireBorrowApproval": true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/v1/ee/approvals/policy status=%d body=%s", resp.StatusCode, string(body))
	}

	// QA engineer attempts to acquire session without approval -> 403 APPROVAL_REQUIRED
	resp, body = doReq(qaTok, "ws_bank", http.MethodPost, "/api/v1/sessions", map[string]any{
		"serial":        "BANK_PIXEL_9",
		"qualityPreset": "hd",
	})
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(string(body), "APPROVAL_REQUIRED") {
		t.Fatalf("expected 403 APPROVAL_REQUIRED, got status=%d body=%s", resp.StatusCode, string(body))
	}

	// Submit borrow request & approve
	resp, body = doReq(qaTok, "ws_bank", http.MethodPost, "/api/v1/ee/approvals", map[string]any{
		"serial":          "BANK_PIXEL_9",
		"durationMinutes": 30,
		"reason":          "支付安全控件专项验证",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/v1/ee/approvals status=%d body=%s", resp.StatusCode, string(body))
	}
	var createdAp protocol.DeviceApproval
	if err := json.Unmarshal(body, &createdAp); err != nil || createdAp.ID == "" {
		t.Fatalf("decode approval: %v", err)
	}

	resp, body = doReq(rootTok, "ws_bank", http.MethodPost, "/api/v1/ee/approvals/"+createdAp.ID+"/review", map[string]any{
		"status": "APPROVED",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("review approval status=%d body=%s", resp.StatusCode, string(body))
	}

	// Now QA engineer acquires remote session cleanly!
	resp, body = doReq(qaTok, "ws_bank", http.MethodPost, "/api/v1/sessions", map[string]any{
		"serial":        "BANK_PIXEL_9",
		"qualityPreset": "hd",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/v1/sessions after approval status=%d body=%s", resp.StatusCode, string(body))
	}
	var sessCreated struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(body, &sessCreated); err != nil || sessCreated.SessionID == "" {
		t.Fatalf("decode created session: %v", err)
	}

	// Negotiate WebRTC H.264 + DataChannel over POST /api/v1/sessions/{sessionId}/webrtc/offer!
	clientME := &webrtc.MediaEngine{}
	if err := clientME.RegisterDefaultCodecs(); err != nil {
		t.Fatalf("RegisterDefaultCodecs() error: %v", err)
	}
	clientPC, err := webrtc.NewAPI(webrtc.WithMediaEngine(clientME)).NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection() error: %v", err)
	}
	defer clientPC.Close()

	_, _ = clientPC.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{
		Direction: webrtc.RTPTransceiverDirectionRecvonly,
	})
	rtpCh := make(chan struct{}, 4)
	clientPC.OnTrack(func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		for {
			if _, _, rErr := tr.ReadRTP(); rErr != nil {
				return
			}
			select {
			case rtpCh <- struct{}{}:
			default:
			}
		}
	})
	dc, err := clientPC.CreateDataChannel("control", nil)
	if err != nil {
		t.Fatalf("CreateDataChannel() error: %v", err)
	}
	dcOpenCh := make(chan struct{})
	dc.OnOpen(func() { close(dcOpenCh) })

	offer, err := clientPC.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gather := webrtc.GatheringCompletePromise(clientPC)
	if err := clientPC.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	<-gather

	// Another user (sso.dev) who does not own qa_lin's session gets 403 on /webrtc/offer
	resp, _ = doReq(ssoOut.Token, "ws_bank", http.MethodPost, "/api/v1/sessions/"+sessCreated.SessionID+"/webrtc/offer", protocol.WebRTCOfferRequest{
		SDP:  clientPC.LocalDescription().SDP,
		Type: "offer",
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when non-owner calls /webrtc/offer, got %d", resp.StatusCode)
	}

	// Owner qa_lin negotiates WebRTC SDP Answer
	resp, body = doReq(qaTok, "ws_bank", http.MethodPost, "/api/v1/sessions/"+sessCreated.SessionID+"/webrtc/offer", protocol.WebRTCOfferRequest{
		SDP:  clientPC.LocalDescription().SDP,
		Type: "offer",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /webrtc/offer status=%d body=%s", resp.StatusCode, string(body))
	}
	var rtcAns protocol.WebRTCAnswerResponse
	if err := json.Unmarshal(body, &rtcAns); err != nil || rtcAns.Type != "answer" || rtcAns.SDP == "" {
		t.Fatalf("unexpected WebRTCAnswerResponse: %+v, err=%v", rtcAns, err)
	}
	if err := clientPC.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: rtcAns.SDP}); err != nil {
		t.Fatalf("SetRemoteDescription(answer) error: %v", err)
	}

	select {
	case <-dcOpenCh:
	case <-ctx.Done():
		t.Fatalf("timed out waiting for WebRTC control DataChannel open")
	}
	select {
	case <-rtpCh:
	case <-ctx.Done():
		t.Fatalf("timed out waiting for replayed H.264 RTP video packets over HTTP-signaled WebRTC")
	}

	if err := dc.Send(protocol.EncodePingFrame(123456)); err != nil {
		t.Fatalf("dc.Send(PING) error: %v", err)
	}
	if activeAgentPipe == nil {
		t.Fatalf("expected activeAgentPipe to be initialized")
	}
	gotDownstream, err := activeAgentPipe.RecvBinaryFrame(ctx)
	if err != nil {
		t.Fatalf("activeAgentPipe.RecvBinaryFrame() error: %v", err)
	}
	if hdr, _, dErr := protocol.DecodeFrame(gotDownstream); dErr != nil || hdr.Type != protocol.FramePing {
		t.Fatalf("unexpected downstream frame from WebRTC DataChannel: %+v, err=%v", hdr, dErr)
	}

	// Perform sensitive actions (APK install, uninstall, ADB shell, AI config, watermark) to verify full audit trail!
	var apkBuf bytes.Buffer
	mw := multipart.NewWriter(&apkBuf)
	fw, _ := mw.CreateFormFile("file", "bank-test.apk")
	_, _ = fw.Write([]byte("PK\x03\x04dummy-apk-binary"))
	_ = mw.Close()
	apkReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+"/api/v1/devices/BANK_PIXEL_9/apps/install", &apkBuf)
	apkReq.Header.Set("Content-Type", mw.FormDataContentType())
	apkReq.Header.Set("Authorization", "Bearer "+qaTok)
	apkReq.Header.Set(ee.WorkspaceHeaderName, "ws_bank")
	apkResp, err := ts.Client().Do(apkReq)
	if err != nil || apkResp.StatusCode != http.StatusOK {
		t.Fatalf("APK install failed: resp=%v err=%v", apkResp, err)
	}
	_ = apkResp.Body.Close()

	resp, _ = doReq(qaTok, "ws_bank", http.MethodDelete, "/api/v1/devices/BANK_PIXEL_9/apps/com.bank.demo", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("APK uninstall status=%d", resp.StatusCode)
	}

	shellConn, _, err := websocket.Dial(ctx, shellWSURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization":        []string{"Bearer " + qaTok},
			ee.WorkspaceHeaderName: []string{"ws_bank"},
		},
	})
	if err != nil {
		t.Fatalf("qa_lin ADB shell WS dial failed: %v", err)
	}
	_ = shellConn.Close(websocket.StatusNormalClosure, "")

	// Release remote session -> automatically settles elapsed device usage seconds!
	resp, body = doReq(qaTok, "ws_bank", http.MethodDelete, "/api/v1/sessions/"+sessCreated.SessionID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /api/v1/sessions status=%d body=%s", resp.StatusCode, string(body))
	}

	// =========================================================================
	// 4. Cloud Billing Usage, AI Credit Quota Enforcement & Plan Upgrade
	// =========================================================================
	resp, body = doReq(qaTok, "ws_bank", http.MethodGet, "/api/v1/ee/billing/usage", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/ee/billing/usage status=%d body=%s", resp.StatusCode, string(body))
	}
	var billing ee.BillingUsage
	if err := json.Unmarshal(body, &billing); err != nil {
		t.Fatalf("decode billing usage: %v", err)
	}
	if billing.UsedDeviceSeconds < 1 || billing.UsedDeviceMinutes < 1 {
		t.Fatalf("expected metered device usage >= 1s / 1m after session release, got %+v", billing)
	}

	// Cap ws_bank AI quota to 1 credit, consume 1 credit, confirm 2nd AI call returns 429 AI_QUOTA_EXCEEDED
	resp, body = doReq(rootTok, "ws_bank", http.MethodPut, "/api/v1/ee/billing/plan", map[string]any{
		"plan":             protocol.WorkspacePlanCommunity,
		"monthlyAiCredits": 1,
		"resetUsedCredits": true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/v1/ee/billing/plan(1 credit) status=%d body=%s", resp.StatusCode, string(body))
	}

	resp, body = doReq(qaTok, "ws_bank", http.MethodPost, "/api/v1/ai/diagnose-logs", map[string]any{
		"source": "logcat",
		"logs":   "E AndroidRuntime: FATAL EXCEPTION: main\njava.lang.NullPointerException: Attempt to invoke virtual method",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("1st POST /api/v1/ai/diagnose-logs status=%d body=%s", resp.StatusCode, string(body))
	}

	resp, body = doReq(qaTok, "ws_bank", http.MethodPost, "/api/v1/ai/diagnose-logs", map[string]any{
		"source": "logcat",
		"logs":   "E ActivityManager: ANR in com.bank.demo",
	})
	if resp.StatusCode != http.StatusTooManyRequests || !strings.Contains(string(body), "AI_QUOTA_EXCEEDED") {
		t.Fatalf("expected 429 AI_QUOTA_EXCEEDED when credits exhausted, got status=%d body=%s", resp.StatusCode, string(body))
	}

	// Upgrade plan to cloud_pro (5000 AI credits) -> AI call succeeds immediately!
	resp, body = doReq(rootTok, "ws_bank", http.MethodPut, "/api/v1/ee/billing/plan", map[string]any{
		"plan": protocol.WorkspacePlanCloudPro,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("upgrade plan status=%d body=%s", resp.StatusCode, string(body))
	}
	resp, body = doReq(qaTok, "ws_bank", http.MethodPost, "/api/v1/ai/diagnose-logs", map[string]any{
		"source": "logcat",
		"logs":   "E ActivityManager: ANR in com.bank.demo",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/ai/diagnose-logs after plan upgrade status=%d body=%s", resp.StatusCode, string(body))
	}

	// =========================================================================
	// 5. Dynamic Anti-Leakage Watermark & Security Audit Log Verification
	// =========================================================================
	resp, body = doReq(rootTok, "ws_bank", http.MethodPut, "/api/v1/ee/watermark", map[string]any{
		"enabled":       true,
		"showUsername":  true,
		"showIp":        true,
		"showTimestamp": true,
		"customText":    "数字银行机密严禁拍照",
		"opacity":       0.22,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/v1/ee/watermark status=%d body=%s", resp.StatusCode, string(body))
	}

	resp, body = doReq(viewerTok, "ws_bank", http.MethodGet, "/api/v1/ee/watermark", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/ee/watermark status=%d body=%s", resp.StatusCode, string(body))
	}
	var wm protocol.WatermarkPolicy
	if err := json.Unmarshal(body, &wm); err != nil || !wm.Enabled || wm.CustomText != "数字银行机密严禁拍照" {
		t.Fatalf("unexpected watermark policy: %+v, err=%v", wm, err)
	}

	// Update AI config to also trigger ai.config.update audit action
	resp, _ = doReq(rootTok, "ws_bank", http.MethodPut, "/api/v1/ai/config", map[string]any{
		"provider":          "openai",
		"model":             "gpt-4o-mini",
		"enableSelfHealing": true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/v1/ai/config status=%d", resp.StatusCode)
	}

	// Viewer cannot query security audit logs (403); admin queries full audit trail
	resp, _ = doReq(viewerTok, "ws_bank", http.MethodGet, "/api/v1/ee/audit-logs", nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when viewer queries security audit logs, got %d", resp.StatusCode)
	}

	resp, body = doReq(rootTok, "ws_bank", http.MethodGet, "/api/v1/ee/audit-logs?limit=100", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/ee/audit-logs status=%d body=%s", resp.StatusCode, string(body))
	}
	var auditOut struct {
		Logs []protocol.AuditLogEntry `json:"logs"`
	}
	if err := json.Unmarshal(body, &auditOut); err != nil {
		t.Fatalf("decode audit logs: %v", err)
	}

	seenActions := make(map[string]bool)
	for _, entry := range auditOut.Logs {
		seenActions[entry.Action] = true
	}
	for _, expectedAction := range []string{
		"sso.login",
		"approval.review",
		"session.acquire",
		"app.install",
		"app.uninstall",
		"shell.open",
		"session.release",
		"ai.config.update",
	} {
		if !seenActions[expectedAction] {
			t.Fatalf("expected audit log action %q in ws_bank logs; seen=%v", expectedAction, seenActions)
		}
	}

	// Also verify workspace.create was recorded in default workspace audit log
	resp, body = doReq(rootTok, protocol.DefaultWorkspaceID, http.MethodGet, "/api/v1/ee/audit-logs?action=workspace.create", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "ws_bank") {
		t.Fatalf("expected workspace.create audit log in default workspace, got status=%d body=%s", resp.StatusCode, string(body))
	}

	// Verify workspace members list & removal
	resp, body = doReq(rootTok, "", http.MethodGet, "/api/v1/ee/workspaces/ws_bank/members", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "sso.dev@bank.corp") {
		t.Fatalf("GET /api/v1/ee/workspaces/ws_bank/members status=%d body=%s", resp.StatusCode, string(body))
	}
	resp, _ = doReq(rootTok, "", http.MethodDelete, "/api/v1/ee/workspaces/ws_bank/members/usr_viewer", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /api/v1/ee/workspaces/ws_bank/members/usr_viewer status=%d", resp.StatusCode)
	}
	// After removal, viewer_chen can no longer access ws_bank!
	resp, _ = doReq(viewerTok, "ws_bank", http.MethodGet, "/api/v1/devices", nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 after viewer_chen was removed from ws_bank, got %d", resp.StatusCode)
	}
}

func TestHTTPAPI_Phase3SecurityHardening_Regressions(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	st, err := store.OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite() error: %v", err)
	}
	defer st.Close()

	authProv, err := auth.NewDefaultProvider(ctx, auth.Config{
		Store:      st,
		Mode:       auth.ModeServer,
		JWTSecret:  "phase3-hardening-jwt-secret-0123456789",
		AgentToken: "agt_phase3_hardening_token",
		BcryptCost: 4,
	})
	if err != nil {
		t.Fatalf("NewDefaultProvider() error: %v", err)
	}

	h, err := hub.NewHub(ctx, hub.Config{Store: st})
	if err != nil {
		t.Fatalf("NewHub() error: %v", err)
	}
	rMgr := relay.NewManager(relay.ManagerConfig{OnActivity: h.TouchLease})
	defer rMgr.Close()

	wBridge := webrtcbridge.NewBridge(webrtcbridge.Config{
		DisableEnvICE:  true,
		GatherTimeout:  3 * time.Second,
		ConnectTimeout: 8 * time.Second,
		OnActivity:     h.TouchLease,
	})
	defer wBridge.Close()

	srv, err := httpapi.NewServer(httpapi.Config{
		Version: "0.3.1",
		Auth:    authProv,
		Hub:     h,
		Relay:   rMgr,
		Store:   st,
		WebRTC:  wBridge,
	})
	if err != nil {
		t.Fatalf("NewServer() error: %v", err)
	}
	defer srv.Close()

	ts := httptest.NewServer(srv)
	defer ts.Close()

	doReq := func(token, workspaceHdr, method, urlPath string, body any) (*http.Response, []byte) {
		t.Helper()
		var rdr io.Reader
		if body != nil {
			raw, mErr := json.Marshal(body)
			if mErr != nil {
				t.Fatalf("json.Marshal() error: %v", mErr)
			}
			rdr = bytes.NewReader(raw)
		}
		req, rErr := http.NewRequestWithContext(ctx, method, ts.URL+urlPath, rdr)
		if rErr != nil {
			t.Fatalf("NewRequest(%s %s) error: %v", method, urlPath, rErr)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if workspaceHdr != "" {
			req.Header.Set(ee.WorkspaceHeaderName, workspaceHdr)
		}
		resp, dErr := ts.Client().Do(req)
		if dErr != nil {
			t.Fatalf("HTTP %s %s error: %v", method, urlPath, dErr)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, b
	}

	// Bootstrap local global "admin" user in "default" workspace via /api/v1/auth/setup
	resp, body := doReq("", "", http.MethodPost, "/api/v1/auth/setup", map[string]any{
		"username": "admin",
		"password": "LocalAdminPassword#2026",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/auth/setup status=%d body=%s", resp.StatusCode, string(body))
	}
	var setupOut struct {
		Token string         `json:"token"`
		User  auth.Principal `json:"user"`
	}
	if err := json.Unmarshal(body, &setupOut); err != nil || setupOut.Token == "" {
		t.Fatalf("decode setup response: %v", err)
	}
	localAdminTok := setupOut.Token
	localAdminID := setupOut.User.UserID

	// Seed local workspace_admin, qa_engineer, and a global super_admin user
	nowMs := time.Now().UnixMilli()
	for _, u := range []store.User{
		{ID: "usr_ws_mgr", WorkspaceID: protocol.DefaultWorkspaceID, Username: "ws_mgr", PasswordHash: "x", Role: "member", CreatedAt: nowMs},
		{ID: "usr_qa_sec", WorkspaceID: protocol.DefaultWorkspaceID, Username: "qa_sec", PasswordHash: "x", Role: "member", CreatedAt: nowMs},
		{ID: "usr_super_ peer", WorkspaceID: protocol.DefaultWorkspaceID, Username: "super_peer", PasswordHash: "x", Role: string(protocol.RoleSuperAdmin), CreatedAt: nowMs},
	} {
		u.ID = strings.ReplaceAll(u.ID, " ", "")
		if err := st.CreateUser(ctx, u); err != nil {
			t.Fatalf("CreateUser(%s) error: %v", u.Username, err)
		}
	}
	wsMgrTok, _ := authProv.IssueToken(auth.Principal{UserID: "usr_ws_mgr", Username: "ws_mgr", Role: "member", WorkspaceID: protocol.DefaultWorkspaceID})
	qaSecTok, _ := authProv.IssueToken(auth.Principal{UserID: "usr_qa_sec", Username: "qa_sec", Role: "member", WorkspaceID: protocol.DefaultWorkspaceID})
	superPeerTok, _ := authProv.IssueToken(auth.Principal{UserID: "usr_super_peer", Username: "super_peer", Role: string(protocol.RoleSuperAdmin), WorkspaceID: protocol.DefaultWorkspaceID})

	// Create Tenant A (ws_sec_a) and Tenant B (ws_sec_b)
	for _, wsID := range []string{"ws_sec_a", "ws_sec_b"} {
		resp, body = doReq(localAdminTok, "", http.MethodPost, "/api/v1/ee/workspaces", map[string]any{
			"id":   wsID,
			"name": "Tenant " + wsID,
			"plan": protocol.WorkspacePlanEnterprise,
		})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("create workspace %s status=%d body=%s", wsID, resp.StatusCode, string(body))
		}
	}

	// Bind ws_mgr -> workspace_admin, qa_sec -> qa_engineer, and usr_super_peer -> super_admin in ws_sec_a
	for _, m := range []map[string]any{
		{"userId": "usr_ws_mgr", "username": "ws_mgr", "role": protocol.RoleWorkspaceAdmin},
		{"userId": "usr_qa_sec", "username": "qa_sec", "role": protocol.RoleQAEngineer},
		{"userId": "usr_super_peer", "username": "super_peer", "role": protocol.RoleSuperAdmin},
	} {
		resp, body = doReq(localAdminTok, "", http.MethodPost, "/api/v1/ee/workspaces/ws_sec_a/members", m)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("seed member %v status=%d body=%s", m, resp.StatusCode, string(body))
		}
	}

	// =========================================================================
	// Regression #1: Block "SUPER_ADMIN" Case-Insensitive RBAC Privilege Escalation
	// =========================================================================
	for _, badRole := range []string{"SUPER_ADMIN", "Super_Admin", "  SUPER_ADMIN  "} {
		resp, body = doReq(wsMgrTok, "", http.MethodPost, "/api/v1/ee/workspaces/ws_sec_a/members", map[string]any{
			"userId":   "usr_ws_mgr",
			"username": "ws_mgr",
			"role":     badRole,
		})
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden when workspace_admin grants %q, got status=%d body=%s", badRole, resp.StatusCode, string(body))
		}
	}
	// workspace_admin also CANNOT demote or delete an existing super_admin member!
	resp, body = doReq(wsMgrTok, "", http.MethodPost, "/api/v1/ee/workspaces/ws_sec_a/members", map[string]any{
		"userId":   "usr_super_peer",
		"username": "super_peer",
		"role":     "viewer",
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden when workspace_admin modifies super_admin member, got %d body=%s", resp.StatusCode, string(body))
	}
	resp, body = doReq(wsMgrTok, "", http.MethodDelete, "/api/v1/ee/workspaces/ws_sec_a/members/usr_super_peer", nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden when workspace_admin deletes super_admin member, got %d body=%s", resp.StatusCode, string(body))
	}

	// =========================================================================
	// Regression #2 & #3: Block Multi-Tenant SSO Takeover of Local "admin" + Immediate Revocation
	// =========================================================================
	resp, body = doReq(localAdminTok, "ws_sec_b", http.MethodPut, "/api/v1/ee/sso/config", map[string]any{
		"enabled":        true,
		"protocol":       "ldap",
		"issuerUrl":      "ldap://directory.tenant-b.local",
		"clientId":       "tenant-b-portal",
		"clientSecret":   "tenant-b-hmac-secret-2026",
		"allowedDomains": []string{},
		"defaultRole":    protocol.RoleDeveloper,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT ws_sec_b SSO config status=%d body=%s", resp.StatusCode, string(body))
	}

	mac := hmac.New(sha256.New, []byte("tenant-b-hmac-secret-2026"))
	_, _ = mac.Write([]byte("admin"))
	resp, body = doReq("", "", http.MethodPost, "/api/v1/ee/sso/login", map[string]any{
		"workspaceId": "ws_sec_b",
		"username":    "admin",
		"assertion":   hex.EncodeToString(mac.Sum(nil)),
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/ee/sso/login (username=admin in ws_sec_b) status=%d body=%s", resp.StatusCode, string(body))
	}
	var ssoAdminLogin struct {
		Token string         `json:"token"`
		User  auth.Principal `json:"user"`
	}
	if err := json.Unmarshal(body, &ssoAdminLogin); err != nil {
		t.Fatalf("decode sso login: %v", err)
	}
	if ssoAdminLogin.User.UserID == localAdminID || !strings.HasPrefix(ssoAdminLogin.User.UserID, "usr_sso_") {
		t.Fatalf("Tenant B SSO asserting 'admin' bound to local admin! localID=%s ssoUser=%+v", localAdminID, ssoAdminLogin.User)
	}
	if ssoAdminLogin.User.Role != string(protocol.RoleDeveloper) || ssoAdminLogin.User.Username != "admin" {
		t.Fatalf("unexpected Tenant B SSO user role/username: %+v", ssoAdminLogin.User)
	}

	// Tenant B SSO "admin" CANNOT access Tenant A ("default" or "ws_sec_a") or system-admin endpoints!
	resp, _ = doReq(ssoAdminLogin.Token, protocol.DefaultWorkspaceID, http.MethodGet, "/api/v1/devices", nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when Tenant B SSO 'admin' accesses default workspace, got %d", resp.StatusCode)
	}
	resp, _ = doReq(ssoAdminLogin.Token, "ws_sec_a", http.MethodGet, "/api/v1/devices", nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when Tenant B SSO 'admin' accesses ws_sec_a, got %d", resp.StatusCode)
	}
	resp, _ = doReq(ssoAdminLogin.Token, "", http.MethodPost, "/api/v1/ee/workspaces", map[string]any{
		"id": "ws_pwned", "name": "Pwned",
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when Tenant B SSO 'admin' attempts workspace creation, got %d", resp.StatusCode)
	}

	// Before revocation, Tenant B SSO user can read ws_sec_b devices
	resp, _ = doReq(ssoAdminLogin.Token, "", http.MethodGet, "/api/v1/devices", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for active Tenant B SSO member in ws_sec_b, got %d", resp.StatusCode)
	}

	// Revoke Tenant B SSO user via DELETE /api/v1/ee/workspaces/ws_sec_b/members/{userId}
	resp, body = doReq(localAdminTok, "", http.MethodDelete, "/api/v1/ee/workspaces/ws_sec_b/members/"+ssoAdminLogin.User.UserID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE SSO member status=%d body=%s", resp.StatusCode, string(body))
	}

	// Subsequent requests with that SSO JWT immediately receive 403 Forbidden (both implicit homeWS and explicit header)!
	resp, body = doReq(ssoAdminLogin.Token, "", http.MethodGet, "/api/v1/devices", nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected immediate 403 after SSO member deletion (no header), got status=%d body=%s", resp.StatusCode, string(body))
	}
	resp, body = doReq(ssoAdminLogin.Token, "ws_sec_b", http.MethodGet, "/api/v1/devices", nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected immediate 403 after SSO member deletion (explicit header), got status=%d body=%s", resp.StatusCode, string(body))
	}

	// =========================================================================
	// Regression #6: Enforce CheckDeviceBorrowAllowed on Direct IDLE Device Control Endpoints
	// =========================================================================
	agentCtrlFn := func(cCtx context.Context, env protocol.ControlEnvelope) (protocol.ControlAckPayload, error) {
		switch env.Type {
		case protocol.CtrlSessionStart:
			pl, _ := protocol.DecodeControlPayload[protocol.SessionStartPayload](env)
			_, sSide := relay.NewMemoryStreamPipePair(pl.SessionID, 32)
			rMgr.GetOrCreateSession(pl.SessionID).AttachAgentPipe(sSide)
			return protocol.ControlAckPayload{OK: true}, nil
		case protocol.CtrlIOSConfigureWDA:
			raw, _ := json.Marshal(protocol.IOSWDAStatus{Serial: "SEC_IOS_1", WDAURL: "http://198.51.100.10:8100", Reachable: true})
			return protocol.ControlAckPayload{OK: true, Data: raw}, nil
		default:
			return protocol.ControlAckPayload{OK: true}, nil
		}
	}
	if _, err := h.RegisterAgent(ctx, protocol.AgentInfo{
		ID: "ag_sec_a", WorkspaceID: "ws_sec_a", Name: "Sec Lab", Embedded: true,
	}, []protocol.DeviceSnapshot{
		{Serial: "SEC_DEV_1", WorkspaceID: "ws_sec_a", Brand: "Google", Model: "Pixel 9 Pro", Width: 1080, Height: 2400, Battery: 90},
		{Serial: "SEC_DEV_2", WorkspaceID: "ws_sec_a", Brand: "Samsung", Model: "S24", Width: 1080, Height: 2400, Battery: 85},
		{Serial: "SEC_IOS_1", WorkspaceID: "ws_sec_a", Platform: protocol.PlatformIOS, Brand: "Apple", Model: "iPhone 16", Width: 1179, Height: 2556, Battery: 99},
	}, agentCtrlFn); err != nil {
		t.Fatalf("RegisterAgent(ag_sec_a) error: %v", err)
	}

	// Verify super_admin role satisfies IsSystemAdminRole on non-loopback iOS WDA URL in ModeServer
	resp, body = doReq(superPeerTok, "ws_sec_a", http.MethodPost, "/api/v1/devices/SEC_IOS_1/ios/wda", map[string]any{
		"wdaUrl": "http://198.51.100.10:8100",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected super_admin to pass IsSystemAdminRole on iOS WDA config, got status=%d body=%s", resp.StatusCode, string(body))
	}

	// Create a test case in ws_sec_a before enabling borrow approval
	resp, body = doReq(qaSecTok, "ws_sec_a", http.MethodPost, "/api/v1/test-cases", map[string]any{
		"id":   "tc_sec_idle_bypass",
		"name": "Borrow Bypass Check",
		"steps": []map[string]any{
			{"name": "wait", "type": "waitMs", "durationMs": 50},
		},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create test case status=%d body=%s", resp.StatusCode, string(body))
	}

	// Enable mandatory borrow approval on ws_sec_a
	resp, body = doReq(wsMgrTok, "ws_sec_a", http.MethodPut, "/api/v1/ee/approvals/policy", map[string]any{
		"requireBorrowApproval": true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("enable requireBorrowApproval status=%d body=%s", resp.StatusCode, string(body))
	}

	// Read-only GET /api/v1/devices MUST remain allowed so unapproved user can see devices to request approval!
	resp, body = doReq(qaSecTok, "ws_sec_a", http.MethodGet, "/api/v1/devices", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "SEC_DEV_1") {
		t.Fatalf("expected unapproved user GET /api/v1/devices 200 OK, got status=%d body=%s", resp.StatusCode, string(body))
	}

	assertApprovalRequired := func(label string, resp *http.Response, body []byte) {
		t.Helper()
		if resp.StatusCode != http.StatusForbidden || !strings.Contains(string(body), "APPROVAL_REQUIRED") {
			t.Fatalf("%s: expected 403 APPROVAL_REQUIRED, got status=%d body=%s", label, resp.StatusCode, string(body))
		}
	}

	// 1) POST /apps/install on IDLE device -> 403 APPROVAL_REQUIRED
	var apkBuf bytes.Buffer
	mw := multipart.NewWriter(&apkBuf)
	fw, _ := mw.CreateFormFile("file", "unapproved.apk")
	_, _ = fw.Write([]byte("PK\x03\x04dummy"))
	_ = mw.Close()
	installReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+"/api/v1/devices/SEC_DEV_1/apps/install", &apkBuf)
	installReq.Header.Set("Content-Type", mw.FormDataContentType())
	installReq.Header.Set("Authorization", "Bearer "+qaSecTok)
	installReq.Header.Set(ee.WorkspaceHeaderName, "ws_sec_a")
	installResp, err := ts.Client().Do(installReq)
	if err != nil {
		t.Fatalf("POST /apps/install error: %v", err)
	}
	installBody, _ := io.ReadAll(installResp.Body)
	_ = installResp.Body.Close()
	assertApprovalRequired("POST /apps/install", installResp, installBody)

	// 2) POST /apps/{pkg}/launch, /stop, DELETE /apps/{pkg} -> 403 APPROVAL_REQUIRED
	resp, body = doReq(qaSecTok, "ws_sec_a", http.MethodPost, "/api/v1/devices/SEC_DEV_1/apps/com.sec.app/launch", nil)
	assertApprovalRequired("POST /apps/launch", resp, body)
	resp, body = doReq(qaSecTok, "ws_sec_a", http.MethodPost, "/api/v1/devices/SEC_DEV_1/apps/com.sec.app/stop", nil)
	assertApprovalRequired("POST /apps/stop", resp, body)
	resp, body = doReq(qaSecTok, "ws_sec_a", http.MethodDelete, "/api/v1/devices/SEC_DEV_1/apps/com.sec.app", nil)
	assertApprovalRequired("DELETE /apps/{pkg}", resp, body)

	// 3) GET /shell WebSocket -> 403 Forbidden
	wsBase := "ws" + strings.TrimPrefix(ts.URL, "http")
	_, shellResp, shellErr := websocket.Dial(ctx, wsBase+"/api/v1/devices/SEC_DEV_1/shell", &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization":        []string{"Bearer " + qaSecTok},
			ee.WorkspaceHeaderName: []string{"ws_sec_a"},
		},
	})
	if shellErr == nil || shellResp == nil || shellResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden on unapproved IDLE /shell WS, got resp=%v err=%v", shellResp, shellErr)
	}

	// 4) POST /webviews/eval & GET /webview/cdp WebSocket -> 403 APPROVAL_REQUIRED
	resp, body = doReq(qaSecTok, "ws_sec_a", http.MethodPost, "/api/v1/devices/SEC_DEV_1/webviews/eval", map[string]any{
		"socketName": "chrome_devtools_remote",
		"targetId":   "page_1",
		"expression": "document.cookie",
	})
	assertApprovalRequired("POST /webviews/eval", resp, body)

	_, cdpResp, cdpErr := websocket.Dial(ctx, wsBase+"/api/v1/devices/SEC_DEV_1/webview/cdp?socket=chrome_devtools_remote&targetId=page_1", &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization":        []string{"Bearer " + qaSecTok},
			ee.WorkspaceHeaderName: []string{"ws_sec_a"},
		},
	})
	if cdpErr == nil || cdpResp == nil || cdpResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden on unapproved IDLE /webview/cdp WS, got resp=%v err=%v", cdpResp, cdpErr)
	}

	// 5) POST /test-cases/{id}/run -> 403 APPROVAL_REQUIRED
	resp, body = doReq(qaSecTok, "ws_sec_a", http.MethodPost, "/api/v1/test-cases/tc_sec_idle_bypass/run", map[string]any{
		"serials": []string{"SEC_DEV_1"},
	})
	assertApprovalRequired("POST /test-cases/{id}/run", resp, body)

	// 6) POST /sync-groups -> 403 APPROVAL_REQUIRED
	resp, body = doReq(qaSecTok, "ws_sec_a", http.MethodPost, "/api/v1/sync-groups", map[string]any{
		"masterSerial":    "SEC_DEV_1",
		"followerSerials": []string{"SEC_DEV_2"},
	})
	assertApprovalRequired("POST /sync-groups", resp, body)

	// =========================================================================
	// Regression #7: Demoted Viewer Cannot Stream or Offer WebRTC Touch Control
	// =========================================================================
	resp, body = doReq(qaSecTok, "ws_sec_a", http.MethodPost, "/api/v1/ee/approvals", map[string]any{
		"serial":          "SEC_DEV_1",
		"durationMinutes": 30,
		"reason":          "Regression test session",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("submit approval status=%d body=%s", resp.StatusCode, string(body))
	}
	var ap protocol.DeviceApproval
	_ = json.Unmarshal(body, &ap)
	resp, body = doReq(wsMgrTok, "ws_sec_a", http.MethodPost, "/api/v1/ee/approvals/"+ap.ID+"/review", map[string]any{
		"status": "APPROVED",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("approve request status=%d body=%s", resp.StatusCode, string(body))
	}

	resp, body = doReq(qaSecTok, "ws_sec_a", http.MethodPost, "/api/v1/sessions", map[string]any{
		"serial":        "SEC_DEV_1",
		"qualityPreset": "hd",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("acquire session status=%d body=%s", resp.StatusCode, string(body))
	}
	var acquired struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(body, &acquired)

	// Demote qa_sec to read-only viewer in ws_sec_a while qa_sec still owns acquired.SessionID
	resp, body = doReq(wsMgrTok, "", http.MethodPost, "/api/v1/ee/workspaces/ws_sec_a/members", map[string]any{
		"userId":   "usr_qa_sec",
		"username": "qa_sec",
		"role":     protocol.RoleViewer,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("demote qa_sec to viewer status=%d body=%s", resp.StatusCode, string(body))
	}

	// Demoted viewer CANNOT open /api/v1/sessions/{id}/stream WebSocket or POST /webrtc/offer!
	_, streamResp, streamErr := websocket.Dial(ctx, wsBase+"/api/v1/sessions/"+acquired.SessionID+"/stream", &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization":        []string{"Bearer " + qaSecTok},
			ee.WorkspaceHeaderName: []string{"ws_sec_a"},
		},
	})
	if streamErr == nil || streamResp == nil || streamResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden when demoted viewer opens /sessions/{id}/stream, got resp=%v err=%v", streamResp, streamErr)
	}

	resp, body = doReq(qaSecTok, "ws_sec_a", http.MethodPost, "/api/v1/sessions/"+acquired.SessionID+"/webrtc/offer", map[string]any{
		"sdp":  "v=0\r\n",
		"type": "offer",
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden when demoted viewer calls /webrtc/offer, got status=%d body=%s", resp.StatusCode, string(body))
	}
}
