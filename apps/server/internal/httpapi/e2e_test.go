package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/EricChan-dev/aerotest/apps/agent/pkg/agentcore"
	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/httpapi"
	"github.com/EricChan-dev/aerotest/apps/server/internal/hub"
	"github.com/EricChan-dev/aerotest/apps/server/internal/relay"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
	"github.com/coder/websocket"
)

// mockAgentADB provides an in-memory ADBProvider for deterministic distributed Agent <-> Server E2E tests.
type mockAgentADB struct {
	mu        sync.Mutex
	devices   map[string]string
	snapshots map[string]protocol.DeviceSnapshot
	trackCh   chan map[string]string
}

func newMockAgentADB() *mockAgentADB {
	return &mockAgentADB{
		devices:   make(map[string]string),
		snapshots: make(map[string]protocol.DeviceSnapshot),
		trackCh:   make(chan map[string]string, 8),
	}
}

func (m *mockAgentADB) ListDevices(ctx context.Context) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make(map[string]string, len(m.devices))
	for k, v := range m.devices {
		cp[k] = v
	}
	return cp, nil
}

func (m *mockAgentADB) TrackDevices(ctx context.Context, onChange func(devices map[string]string)) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case snap := <-m.trackCh:
			if onChange != nil {
				onChange(snap)
			}
		}
	}
}

func (m *mockAgentADB) InspectDevice(ctx context.Context, serial string) (protocol.DeviceSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	snap, ok := m.snapshots[serial]
	if !ok {
		return protocol.DeviceSnapshot{}, fmt.Errorf("unknown device %s", serial)
	}
	return snap, nil
}

func (m *mockAgentADB) ReadBattery(ctx context.Context, serial string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshots[serial].Battery, nil
}

func (m *mockAgentADB) PushFile(ctx context.Context, serial, localPath, remotePath string, perm uint32) error {
	return nil
}

func (m *mockAgentADB) ForwardLocalAbstract(ctx context.Context, serial string, localPort int, abstractName string) error {
	return nil
}

func (m *mockAgentADB) RemoveForward(ctx context.Context, serial string, localPort int) error {
	return nil
}

func (m *mockAgentADB) OpenShellStream(ctx context.Context, serial string, cmd string) (net.Conn, error) {
	c1, c2 := net.Pipe()
	_ = c2.Close()
	return c1, nil
}

// testWSAgentBridge implements protocol.AgentBridge + agentcore.ConnectObserver over outbound WebSockets
// to exercise /api/v1/agent/control and /api/v1/agent/stream/{sessionId} end-to-end.
type testWSAgentBridge struct {
	wsBaseURL   string
	token       string
	mu          sync.RWMutex
	conn        *websocket.Conn
	onConnected func(ctx context.Context)
	writeMu     sync.Mutex
	readyCh     chan struct{}
	closeOnce   sync.Once
	closeCh     chan struct{}
}

func newTestWSAgentBridge(httpServerURL, token string) *testWSAgentBridge {
	return &testWSAgentBridge{
		wsBaseURL: "ws" + strings.TrimPrefix(httpServerURL, "http"),
		token:     token,
		readyCh:   make(chan struct{}),
		closeCh:   make(chan struct{}),
	}
}

func (b *testWSAgentBridge) SetOnConnected(fn func(ctx context.Context)) {
	b.mu.Lock()
	b.onConnected = fn
	b.mu.Unlock()
}

func (b *testWSAgentBridge) authOpts() *websocket.DialOptions {
	return &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + b.token}},
	}
}

func (b *testWSAgentBridge) SendControl(ctx context.Context, env protocol.ControlEnvelope) error {
	b.mu.RLock()
	c := b.conn
	ready := b.readyCh
	b.mu.RUnlock()
	if c == nil {
		select {
		case <-ready:
			b.mu.RLock()
			c = b.conn
			b.mu.RUnlock()
		case <-b.closeCh:
			return errors.New("bridge closed")
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if c == nil {
		return errors.New("not connected")
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return err
	}
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	return c.Write(ctx, websocket.MessageText, raw)
}

func (b *testWSAgentBridge) OpenSessionStream(ctx context.Context, sessionID string) (protocol.StreamPipe, error) {
	u := b.wsBaseURL + "/api/v1/agent/stream/" + url.PathEscape(sessionID)
	conn, _, err := websocket.Dial(ctx, u, b.authOpts())
	if err != nil {
		return nil, err
	}
	return relay.NewWSStreamPipe(sessionID, conn, 80*time.Millisecond), nil
}

func (b *testWSAgentBridge) Run(ctx context.Context, handler protocol.ControlHandler) error {
	conn, _, err := websocket.Dial(ctx, b.wsBaseURL+"/api/v1/agent/control", b.authOpts())
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	conn.SetReadLimit(16 << 20)

	b.mu.Lock()
	b.conn = conn
	onConn := b.onConnected
	b.mu.Unlock()

	if onConn != nil {
		onConn(ctx)
	}
	b.mu.Lock()
	select {
	case <-b.readyCh:
	default:
		close(b.readyCh)
	}
	b.mu.Unlock()

	for {
		_, data, rErr := conn.Read(ctx)
		if rErr != nil {
			return nil
		}
		var env protocol.ControlEnvelope
		if json.Unmarshal(data, &env) != nil || env.Type == protocol.CtrlAck || handler == nil {
			continue
		}
		go func(e protocol.ControlEnvelope) {
			ack, cmdErr := handler.HandleControl(ctx, e)
			if cmdErr != nil && ack.OK {
				ack = protocol.ControlAckPayload{OK: false, Error: cmdErr.Error()}
			}
			if e.ReqID == "" {
				return
			}
			ackEnv, _ := protocol.NewControlEnvelope(protocol.CtrlAck, e.ReqID, time.Now().UnixMilli(), ack)
			rawAck, _ := json.Marshal(ackEnv)
			b.writeMu.Lock()
			_ = conn.Write(ctx, websocket.MessageText, rawAck)
			b.writeMu.Unlock()
		}(env)
	}
}

func (b *testWSAgentBridge) Close() error {
	b.closeOnce.Do(func() {
		close(b.closeCh)
		b.mu.Lock()
		c := b.conn
		b.conn = nil
		b.mu.Unlock()
		if c != nil {
			_ = c.Close(websocket.StatusNormalClosure, "closed")
		}
	})
	return nil
}

// mockStreamSession simulates an active Scrcpy session pushing SCREEN_META + SPS/PPS + IDR Keyframe
// and responding to PING / SET_QUALITY / Stop().
type mockStreamSession struct {
	id        string
	serial    string
	pipe      protocol.StreamPipe
	ctx       context.Context
	cancel    context.CancelFunc
	stoppedCh chan struct{}
	stopOnce  sync.Once
	wg        sync.WaitGroup
}

func startMockStreamSession(params agentcore.SessionStartParams) *mockStreamSession {
	ctx, cancel := context.WithCancel(context.Background())
	s := &mockStreamSession{
		id:        params.SessionID,
		serial:    params.Serial,
		pipe:      params.Pipe,
		ctx:       ctx,
		cancel:    cancel,
		stoppedCh: make(chan struct{}),
	}

	// Emit initial SCREEN_META, VIDEO_CONFIG (SPS/PPS), and VIDEO_KEYFRAME (IDR) immediately
	// so RelaySession caches them for instant first-frame replay!
	meta := protocol.EncodeScreenMetaFrame(1000, protocol.ScreenMeta{
		Rotation:       0,
		CodedWidth:     288,
		CodedHeight:    params.Quality.MaxSize,
		PhysicalWidth:  params.PhysicalWidth,
		PhysicalHeight: params.PhysicalHeight,
	})
	cfg := protocol.EncodeVideoFrame(protocol.FrameVideoConfig, 0, 1001, []byte{0x00, 0x00, 0x00, 0x01, 0x67, 0x42, 0x00, 0x1e})
	idr := protocol.EncodeVideoFrame(protocol.FrameVideoKeyframe, 1, 16666, []byte{0x00, 0x00, 0x00, 0x01, 0x65, 0x88, 0x99})
	_ = s.pipe.SendBinaryFrame(ctx, meta)
	_ = s.pipe.SendBinaryFrame(ctx, cfg)
	_ = s.pipe.SendBinaryFrame(ctx, idr)

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for {
			raw, err := s.pipe.RecvBinaryFrame(ctx)
			if err != nil {
				return
			}
			hdr, pl, decErr := protocol.DecodeFrame(raw)
			if decErr != nil {
				continue
			}
			switch hdr.Type {
			case protocol.FramePing:
				_ = s.pipe.SendBinaryFrame(ctx, protocol.EncodePongFrame(hdr.TimestampUs))
			case protocol.FrameSetQuality:
				if q, qErr := protocol.DecodeSetQuality(hdr, pl); qErr == nil {
					_ = s.pipe.SendBinaryFrame(ctx, protocol.EncodeScreenMetaFrame(2000, protocol.ScreenMeta{
						CodedWidth:     216,
						CodedHeight:    q.MaxSize,
						PhysicalWidth:  params.PhysicalWidth,
						PhysicalHeight: params.PhysicalHeight,
					}))
				}
			}
		}
	}()

	return s
}

func (s *mockStreamSession) ID() string     { return s.id }
func (s *mockStreamSession) Serial() string { return s.serial }
func (s *mockStreamSession) UpdateQuality(ctx context.Context, q protocol.QualityConfig) error {
	return s.pipe.SendBinaryFrame(ctx, protocol.EncodeScreenMetaFrame(3000, protocol.ScreenMeta{
		CodedWidth:  216,
		CodedHeight: q.MaxSize,
	}))
}
func (s *mockStreamSession) RequestKeyframe(ctx context.Context) error { return nil }
func (s *mockStreamSession) Stop() error {
	s.stopOnce.Do(func() {
		s.cancel()
		_ = s.pipe.Close()
		close(s.stoppedCh)
	})
	s.wg.Wait()
	return nil
}

func doJSON(t *testing.T, client *http.Client, method, targetURL, bearerToken string, reqBody any) (*http.Response, []byte) {
	t.Helper()
	var bodyReader io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, targetURL, bodyReader)
	if err != nil {
		t.Fatalf("NewRequest(%s %s): %v", method, targetURL, err)
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+bearerToken)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("HTTP %s %s failed: %v", method, targetURL, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	return resp, raw
}

func TestServer_LocalModeLoopbackAndStaticSPAFallback(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "local.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	authProv, err := auth.NewDefaultProvider(ctx, auth.Config{
		Store: st,
		Mode:  auth.ModeLocal,
	})
	if err != nil {
		t.Fatal(err)
	}

	h, err := hub.NewHub(ctx, hub.Config{Store: st})
	if err != nil {
		t.Fatal(err)
	}
	rMgr := relay.NewManager(relay.ManagerConfig{
		OnActivity:     h.TouchLease,
		OnViewerChange: func(id string, n int) { h.SetViewerAttached(id, n > 0) },
	})
	defer rMgr.Close()

	srvHandler, err := httpapi.NewServer(httpapi.Config{
		Version: "0.1.0",
		Auth:    authProv,
		Hub:     h,
		Relay:   rMgr,
	})
	if err != nil {
		t.Fatalf("NewServer() error: %v", err)
	}

	// Attach in-memory static WebFS to test SPA asset serving + index.html fallback + /api/ 404 isolation.
	srvHandler.SetWebFS(fstest.MapFS{
		"index.html":    &fstest.MapFile{Data: []byte("<!doctype html><title>AeroTest Studio</title>")},
		"assets/app.js": &fstest.MapFile{Data: []byte("console.log('aerotest');")},
	})

	ts := httptest.NewServer(srvHandler)
	defer ts.Close()
	client := ts.Client()

	// 1. GET /api/v1/health
	resp, raw := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/health", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status = %d, body = %s", resp.StatusCode, raw)
	}
	var health struct {
		OK      bool   `json:"ok"`
		Version string `json:"version"`
		Mode    string `json:"mode"`
	}
	if err := json.Unmarshal(raw, &health); err != nil || !health.OK || health.Mode != "local" {
		t.Fatalf("unexpected health response: %+v err=%v", health, err)
	}

	// 2. GET /api/v1/auth/mode on loopback -> auto-authenticated "loopback"
	resp, raw = doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/auth/mode", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("auth/mode status = %d", resp.StatusCode)
	}
	var modeStatus auth.AuthModeStatus
	if err := json.Unmarshal(raw, &modeStatus); err != nil || modeStatus.Mode != "loopback" || !modeStatus.Authenticated || modeStatus.User == nil {
		t.Fatalf("unexpected local auth/mode: %+v err=%v", modeStatus, err)
	}

	// 3. Forged X-Forwarded-For on loopback MUST deny passwordless bypass!
	forgedReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/devices", nil)
	forgedReq.Header.Set("X-Forwarded-For", "203.0.113.9")
	forgedResp, err := client.Do(forgedReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = forgedResp.Body.Close()
	if forgedResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("forged X-Forwarded-For status = %d, want 401", forgedResp.StatusCode)
	}

	// 4. Direct loopback GET /api/v1/devices succeeds with empty JSON array []
	resp, raw = doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/devices", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"devices":[]`) {
		t.Fatalf("local GET /api/v1/devices status=%d body=%s", resp.StatusCode, raw)
	}

	// 5. Static asset + SPA route fallback + unknown /api/ 404 isolation (including dot-segment paths)
	resp, raw = doJSON(t, client, http.MethodGet, ts.URL+"/assets/app.js", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "console.log('aerotest')") {
		t.Fatalf("GET /assets/app.js status=%d body=%s", resp.StatusCode, raw)
	}
	resp, raw = doJSON(t, client, http.MethodGet, ts.URL+"/remote/Qin2Pro1911000823", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "<title>AeroTest Studio</title>") {
		t.Fatalf("SPA fallback GET /remote/... status=%d body=%s", resp.StatusCode, raw)
	}
	resp, _ = doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/does-not-exist", "", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown API path status=%d, want 404", resp.StatusCode)
	}
	dotReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/x/../api/v1/does-not-exist", nil)
	dotRec := httptest.NewRecorder()
	srvHandler.ServeHTTP(dotRec, dotReq)
	if strings.Contains(dotRec.Body.String(), "<title>AeroTest Studio</title>") {
		t.Fatalf("dot-segment /x/../api/v1/... fell through to SPA index.html! status=%d body=%s", dotRec.Code, dotRec.Body.String())
	}

	// 6. ModeLocal WebSocket Origin hardening: cross-origin without ticket/bearer MUST return 403 Forbidden,
	// while loopback cross-port Origin (e.g. Vite dev server http://localhost:5173) is permitted.
	localEventsWSURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/events"
	if _, badOrigResp, badOrigErr := websocket.Dial(ctx, localEventsWSURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"https://evil.attacker.example"}},
	}); badOrigErr == nil {
		t.Fatal("expected ModeLocal cross-origin WS upgrade without ticket/bearer to fail")
	} else if badOrigResp != nil && badOrigResp.StatusCode != http.StatusForbidden {
		t.Fatalf("ModeLocal cross-origin WS status = %d, want 403", badOrigResp.StatusCode)
	}

	loopbackCrossPortConn, _, err := websocket.Dial(ctx, localEventsWSURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"http://localhost:5173"}},
	})
	if err != nil {
		t.Fatalf("expected loopback cross-port WS upgrade to succeed: %v", err)
	}
	_ = loopbackCrossPortConn.CloseNow()
}

func TestServer_ServerModeAuthRemoteWSAgentLeaseConflictReplayAndTabCloseRelease(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	const agentToken = "agt_e2e_distributed_secret"

	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "server.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	authProv, err := auth.NewDefaultProvider(ctx, auth.Config{
		Store:      st,
		Mode:       auth.ModeServer,
		AgentToken: agentToken,
		BcryptCost: 4, // fast test bcrypt cost
	})
	if err != nil {
		t.Fatal(err)
	}

	h, err := hub.NewHub(ctx, hub.Config{Store: st})
	if err != nil {
		t.Fatal(err)
	}
	go h.RunWatchdog(ctx, 2*time.Second, 12*time.Second)

	rMgr := relay.NewManager(relay.ManagerConfig{
		OnActivity:     h.TouchLease,
		OnViewerChange: func(id string, n int) { h.SetViewerAttached(id, n > 0) },
	})
	defer rMgr.Close()

	srvHandler, err := httpapi.NewServer(httpapi.Config{
		Version:         "0.1.0",
		Auth:            authProv,
		Hub:             h,
		Relay:           rMgr,
		WSPingInterval:  80 * time.Millisecond,
		AgentAckTimeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewServer() error: %v", err)
	}

	ts := httptest.NewServer(srvHandler)
	defer ts.Close()
	client := ts.Client()

	// 1. Unauthenticated GET /api/v1/devices -> 401; GET /api/v1/auth/mode -> setupRequired: true
	resp, _ := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/devices", "", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET /devices = %d, want 401", resp.StatusCode)
	}
	resp, raw := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/auth/mode", "", nil)
	var initMode auth.AuthModeStatus
	_ = json.Unmarshal(raw, &initMode)
	if initMode.Mode != "password" || !initMode.SetupRequired || initMode.Authenticated {
		t.Fatalf("unexpected initial auth/mode: %+v", initMode)
	}

	// 2. POST /api/v1/auth/setup -> creates admin "alice", returns JWT + sets HttpOnly cookie
	resp, raw = doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/setup", "", map[string]string{
		"username": "alice",
		"password": "StrongPassword123!",
	})
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		t.Fatalf("auth/setup status = %d body = %s", resp.StatusCode, raw)
	}
	var aliceAuth struct {
		Token string         `json:"token"`
		User  auth.Principal `json:"user"`
	}
	if err := json.Unmarshal(raw, &aliceAuth); err != nil || aliceAuth.Token == "" || aliceAuth.User.Username != "alice" {
		t.Fatalf("unexpected setup response: %+v err=%v", aliceAuth, err)
	}
	var hasSessionCookie bool
	for _, c := range resp.Cookies() {
		if c.Name == auth.SessionCookieName && c.HttpOnly && c.Value != "" {
			hasSessionCookie = true
		}
	}
	if !hasSessionCookie {
		t.Fatal("expected HttpOnly aerotest_session cookie on setup")
	}

	// Second setup attempt must fail with 409 Conflict!
	resp, _ = doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/setup", "", map[string]string{
		"username": "attacker",
		"password": "pw",
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("second setup status = %d, want 409", resp.StatusCode)
	}

	// Unauthenticated POST /api/v1/auth/logout MUST return 401 Unauthorized per spec §4.1!
	resp, _ = doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/logout", "", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated logout status = %d, want 401", resp.StatusCode)
	}

	// Verify login + authenticated logout cookie clearing
	resp, raw = doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/login", "", map[string]string{
		"username": "alice",
		"password": "StrongPassword123!",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d body = %s", resp.StatusCode, raw)
	}
	_ = json.Unmarshal(raw, &aliceAuth)

	resp, _ = doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/logout", aliceAuth.Token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("logout status = %d, want 200", resp.StatusCode)
	}

	// Create a second non-admin user "bob" in store to test 409 Lease Conflict & 403 Forbidden release isolation!
	if err := st.CreateUser(ctx, store.User{
		ID:           "usr_bob",
		WorkspaceID:  protocol.DefaultWorkspaceID,
		Username:     "bob",
		PasswordHash: "unused-direct-jwt",
		Role:         "member",
	}); err != nil {
		t.Fatal(err)
	}
	bobToken, err := authProv.IssueToken(auth.Principal{
		UserID:      "usr_bob",
		Username:    "Bob",
		Role:        "member",
		WorkspaceID: protocol.DefaultWorkspaceID,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 3. Reject unauthorized Agent control connection
	badWSURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/agent/control"
	if _, badResp, dialErr := websocket.Dial(ctx, badWSURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer wrong_token"}},
	}); dialErr == nil {
		t.Fatal("expected unauthorized agent control WS dial to fail")
	} else if badResp != nil && badResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad agent token status = %d, want 401", badResp.StatusCode)
	}

	// 4. Connect Alice to GET /api/v1/events via single-use ?ticket=...
	resp, raw = doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/ws-ticket", aliceAuth.Token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ws-ticket status = %d body = %s", resp.StatusCode, raw)
	}
	var ticketResp struct {
		Ticket string `json:"ticket"`
	}
	_ = json.Unmarshal(raw, &ticketResp)
	if ticketResp.Ticket == "" {
		t.Fatal("empty ws ticket")
	}

	eventsWSURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/events?ticket=" + ticketResp.Ticket
	eventsConn, _, err := websocket.Dial(ctx, eventsWSURL, nil)
	if err != nil {
		t.Fatalf("dial /api/v1/events with ticket failed: %v", err)
	}
	defer eventsConn.CloseNow()

	// Reusing the same single-use ticket MUST fail with 401!
	if _, reuseResp, reuseErr := websocket.Dial(ctx, eventsWSURL, nil); reuseErr == nil {
		t.Fatal("expected single-use ticket replay to be rejected")
	} else if reuseResp != nil && reuseResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("reused ticket status = %d, want 401", reuseResp.StatusCode)
	}

	readNextHubEvent := func() hub.HubEvent {
		t.Helper()
		rCtx, rCancel := context.WithTimeout(ctx, 3*time.Second)
		defer rCancel()
		_, data, err := eventsConn.Read(rCtx)
		if err != nil {
			t.Fatalf("read /api/v1/events: %v", err)
		}
		var ev hub.HubEvent
		if err := json.Unmarshal(data, &ev); err != nil {
			t.Fatalf("unmarshal HubEvent: %v", err)
		}
		return ev
	}

	// Initial event on /api/v1/events MUST be devices.snapshot
	if ev0 := readNextHubEvent(); ev0.Type != hub.EventDevicesSnapshot {
		t.Fatalf("first event on /api/v1/events = %q, want devices.snapshot", ev0.Type)
	}

	// 5. Connect remote distributed Agent via outbound WebSocket bridge + agentcore.Runtime!
	adbMock := newMockAgentADB()
	adbMock.devices["Qin2Pro1911000823"] = "device"
	adbMock.snapshots["Qin2Pro1911000823"] = protocol.DeviceSnapshot{
		Serial:         "Qin2Pro1911000823",
		Brand:          "Qin",
		Model:          "Qin 2 Pro",
		AndroidVersion: "9",
		SDKInt:         28,
		ABI:            "arm64-v8a",
		Width:          576,
		Height:         1440,
		Battery:        88,
	}

	var (
		failNextStart atomic.Bool
		sessMu        sync.Mutex
		activeMock    *mockStreamSession
	)

	bridge := newTestWSAgentBridge(ts.URL, agentToken)
	defer bridge.Close()

	agentRT, err := agentcore.NewRuntime(agentcore.Config{
		AgentID:   "agent-remote-lab",
		AgentName: "Remote Lab Node",
		Embedded:  false,
		Bridge:    bridge,
		ADB:       adbMock,
		SessionStarter: func(ctx context.Context, params agentcore.SessionStartParams) (agentcore.ActiveSession, error) {
			if failNextStart.Load() {
				return nil, fmt.Errorf("simulated MediaCodec hardware failure")
			}
			ms := startMockStreamSession(params)
			sessMu.Lock()
			activeMock = ms
			sessMu.Unlock()
			return ms, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	agentCtx, agentCancel := context.WithCancel(ctx)
	defer agentCancel()
	go func() { _ = agentRT.Run(agentCtx) }()

	// Wait for /api/v1/events to broadcast devices.snapshot with Qin2Pro1911000823 IDLE
	for {
		ev := readNextHubEvent()
		if ev.Type == hub.EventDevicesSnapshot && len(ev.Devices) == 1 && ev.Devices[0].Serial == "Qin2Pro1911000823" {
			if ev.Devices[0].State != protocol.DeviceStateIdle {
				t.Fatalf("registered device state = %s, want IDLE", ev.Devices[0].State)
			}
			break
		}
	}

	// 6. PATCH /api/v1/devices/{serial} to set custom alias
	resp, raw = doJSON(t, client, http.MethodPatch, ts.URL+"/api/v1/devices/Qin2Pro1911000823", aliceAuth.Token, map[string]string{
		"alias": "支付回归测试机-01",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH alias status = %d body = %s", resp.StatusCode, raw)
	}
	var patchedSnap protocol.DeviceSnapshot
	if err := json.Unmarshal(raw, &patchedSnap); err != nil || patchedSnap.Alias != "支付回归测试机-01" {
		t.Fatalf("unexpected PATCH device response: %+v err=%v", patchedSnap, err)
	}

	// 7. Verify Agent startup failure rolls back lease & returns 502 Bad Gateway!
	failNextStart.Store(true)
	resp, raw = doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/sessions", aliceAuth.Token, map[string]any{
		"serial":        "Qin2Pro1911000823",
		"qualityPreset": "hd",
	})
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("failed agent start status = %d, want 502 (body=%s)", resp.StatusCode, raw)
	}
	failNextStart.Store(false)

	// Device MUST have rolled back to IDLE after 502!
	resp, raw = doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/devices", aliceAuth.Token, nil)
	var devListResp struct {
		Devices []protocol.DeviceSnapshot `json:"devices"`
	}
	_ = json.Unmarshal(raw, &devListResp)
	if len(devListResp.Devices) != 1 || devListResp.Devices[0].State != protocol.DeviceStateIdle {
		t.Fatalf("device state after 502 rollback = %+v, want IDLE", devListResp.Devices)
	}

	// 8. Alice acquires lease via POST /api/v1/sessions -> 201 Created!
	resp, raw = doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/sessions", aliceAuth.Token, map[string]any{
		"serial":        "Qin2Pro1911000823",
		"qualityPreset": "hd",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/v1/sessions status = %d, want 201 (body=%s)", resp.StatusCode, raw)
	}
	var createdSess struct {
		SessionID string                  `json:"sessionId"`
		LeaseID   string                  `json:"leaseId"`
		Device    protocol.DeviceSnapshot `json:"device"`
		Quality   protocol.QualityConfig  `json:"quality"`
	}
	if err := json.Unmarshal(raw, &createdSess); err != nil || createdSess.SessionID == "" || createdSess.LeaseID == "" {
		t.Fatalf("unexpected 201 session payload: %s err=%v", raw, err)
	}
	if createdSess.Device.State != protocol.DeviceStateBusy || createdSess.Quality.MaxSize != 720 {
		t.Fatalf("unexpected device/quality in 201 payload: %+v", createdSess)
	}

	// 9. Bob tries to lock the same phone without takeover -> 409 Conflict with ownerName="alice",
	// AND Bob trying to DELETE Alice's session or connect to Alice's stream -> 403 Forbidden (Alice's lock stays intact!).
	resp, raw = doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/sessions", bobToken, map[string]any{
		"serial":        "Qin2Pro1911000823",
		"qualityPreset": "hd",
		"takeover":      false,
	})
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(raw), "alice") {
		t.Fatalf("Bob conflict status=%d body=%s, want 409 mentioning owner alice", resp.StatusCode, raw)
	}

	resp, _ = doJSON(t, client, http.MethodDelete, ts.URL+"/api/v1/sessions/"+createdSess.SessionID, bobToken, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("Bob DELETE Alice's session status=%d, want 403", resp.StatusCode)
	}

	bobStreamURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/sessions/" + createdSess.SessionID + "/stream"
	if _, bobWSResp, bobWSErr := websocket.Dial(ctx, bobStreamURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + bobToken}},
	}); bobWSErr == nil {
		t.Fatal("expected Bob connecting to Alice's stream WS to be forbidden")
	} else if bobWSResp != nil && bobWSResp.StatusCode != http.StatusForbidden {
		t.Fatalf("Bob stream WS status = %d, want 403", bobWSResp.StatusCode)
	}

	// Verify Alice's lease is STILL BUSY and untouched after Bob's failed attempts!
	decodeDevices := func() []protocol.DeviceSnapshot {
		t.Helper()
		_, body := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/devices", aliceAuth.Token, nil)
		var out struct {
			Devices []protocol.DeviceSnapshot `json:"devices"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatalf("unmarshal /devices: %v", err)
		}
		return out.Devices
	}

	devs := decodeDevices()
	if devs[0].State != protocol.DeviceStateBusy || devs[0].Lease == nil || devs[0].Lease.LeaseID != createdSess.LeaseID {
		t.Fatalf("Alice's lease was corrupted by Bob's failed lock/delete! device=%+v", devs[0])
	}

	// Verify CSWSH protection: cross-origin cookie-only WS upgrade in server mode MUST return 403 Forbidden!
	loginResp, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/login", "", map[string]string{
		"username": "alice",
		"password": "StrongPassword123!",
	})
	var sessionCookieHeader string
	for _, c := range loginResp.Cookies() {
		if c.Name == auth.SessionCookieName {
			sessionCookieHeader = c.Name + "=" + c.Value
		}
	}
	rawEventsWSURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/events"
	if _, cswshResp, cswshErr := websocket.Dial(ctx, rawEventsWSURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Cookie": []string{sessionCookieHeader},
			"Origin": []string{"https://evil.attacker.example"},
		},
	}); cswshErr == nil {
		t.Fatal("expected cross-origin cookie WS upgrade without ticket to be rejected")
	} else if cswshResp != nil && cswshResp.StatusCode != http.StatusForbidden {
		t.Fatalf("CSWSH check status = %d, want 403", cswshResp.StatusCode)
	}

	// 10. Wait briefly so RelaySession already cached the Agent's initial GOP before Alice opens /stream,
	// proving instant GOP replay!
	deadline := time.Now().Add(2 * time.Second)
	for {
		if rs, ok := rMgr.GetSession(createdSess.SessionID); ok && rs.CachedGOPFrameCount() >= 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for RelaySession to cache initial GOP from remote Agent")
		}
		time.Sleep(10 * time.Millisecond)
	}

	resp, raw = doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/ws-ticket", aliceAuth.Token, nil)
	_ = json.Unmarshal(raw, &ticketResp)
	aliceStreamURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/sessions/" + createdSess.SessionID + "/stream?ticket=" + ticketResp.Ticket
	streamConn, _, err := websocket.Dial(ctx, aliceStreamURL, nil)
	if err != nil {
		t.Fatalf("Alice dial /stream failed: %v", err)
	}

	readBinaryFrame := func() (protocol.FrameHeader, []byte) {
		t.Helper()
		fCtx, fCancel := context.WithTimeout(ctx, 2*time.Second)
		defer fCancel()
		typ, data, err := streamConn.Read(fCtx)
		if err != nil {
			t.Fatalf("read viewer stream frame: %v", err)
		}
		if typ != websocket.MessageBinary {
			t.Fatalf("expected binary WS frame, got %v", typ)
		}
		hdr, pl, err := protocol.DecodeFrame(data)
		if err != nil {
			t.Fatalf("DecodeFrame: %v", err)
		}
		return hdr, pl
	}

	// Expect strict instant replay order: 0x04 SCREEN_META -> 0x01 VIDEO_CONFIG -> 0x02 VIDEO_KEYFRAME!
	h1, pl1 := readBinaryFrame()
	h2, _ := readBinaryFrame()
	h3, _ := readBinaryFrame()
	if h1.Type != protocol.FrameScreenMeta || h2.Type != protocol.FrameVideoConfig || h3.Type != protocol.FrameVideoKeyframe {
		t.Fatalf("replayed frame sequence = [0x%02x, 0x%02x, 0x%02x], want [0x04, 0x01, 0x02]", h1.Type, h2.Type, h3.Type)
	}
	meta1, _ := protocol.DecodeScreenMeta(h1, pl1)
	if meta1.PhysicalWidth != 576 || meta1.PhysicalHeight != 1440 || meta1.CodedHeight != 720 {
		t.Fatalf("unexpected replayed SCREEN_META: %+v", meta1)
	}

	// Send 0x16 PING -> expect 0x06 PONG round-tripping through Server Relay <-> Remote WS Agent!
	pingFrame := protocol.EncodePingFrame(555666777)
	if err := streamConn.Write(ctx, websocket.MessageBinary, pingFrame); err != nil {
		t.Fatalf("write PING: %v", err)
	}
	pongHdr, _ := readBinaryFrame()
	if pongHdr.Type != protocol.FramePong || pongHdr.TimestampUs != 555666777 {
		t.Fatalf("unexpected PONG frame: %+v", pongHdr)
	}

	// Send 0x15 FrameSetQuality (544p) -> expect live 544p SCREEN_META back from Agent!
	setQualFrame := protocol.EncodeSetQualityFrame(555666888, protocol.QualityConfig{
		MaxSize: 544,
		BitRate: 1_500_000,
		MaxFPS:  30,
	})
	if err := streamConn.Write(ctx, websocket.MessageBinary, setQualFrame); err != nil {
		t.Fatalf("write SET_QUALITY: %v", err)
	}
	qHdr, qPl := readBinaryFrame()
	if qHdr.Type != protocol.FrameScreenMeta {
		t.Fatalf("expected SCREEN_META after SET_QUALITY, got 0x%02x", qHdr.Type)
	}
	if qMeta, _ := protocol.DecodeScreenMeta(qHdr, qPl); qMeta.CodedHeight != 544 {
		t.Fatalf("expected CodedHeight=544 after SET_QUALITY, got %+v", qMeta)
	}

	// 11. Simulate closing browser tab (closing viewer stream WebSocket WITHOUT calling DELETE)!
	sessMu.Lock()
	mockSess := activeMock
	sessMu.Unlock()

	closeStart := time.Now()
	_ = streamConn.Close(websocket.StatusNormalClosure, "tab closed")

	// Verify Agent receives session.stop and stops Scrcpy session within < 1s!
	select {
	case <-mockSess.stoppedCh:
	case <-time.After(time.Second):
		t.Fatal("Agent session was not stopped within 1s after viewer WS closed")
	}

	// Verify Hub device state returns to IDLE within < 1s!
	for {
		curDevs := decodeDevices()
		if len(curDevs) == 1 && curDevs[0].State == protocol.DeviceStateIdle && curDevs[0].Lease == nil {
			break
		}
		if time.Since(closeStart) > time.Second {
			t.Fatalf("device did not return to IDLE within 1s after viewer WS closed: %+v", curDevs)
		}
		time.Sleep(15 * time.Millisecond)
	}

	// 12. Also test POST /api/v1/sessions/{sessionId}/release (sendBeacon) AND DELETE /api/v1/sessions/{sessionId}!
	resp, raw = doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/sessions", aliceAuth.Token, map[string]any{
		"serial":        "Qin2Pro1911000823",
		"qualityPreset": "fluent",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("second POST /sessions status=%d body=%s", resp.StatusCode, raw)
	}
	_ = json.Unmarshal(raw, &createdSess)

	resp, raw = doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/"+createdSess.SessionID+"/release", aliceAuth.Token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /release status=%d body=%s", resp.StatusCode, raw)
	}
	if curDevs := decodeDevices(); curDevs[0].State != protocol.DeviceStateIdle || curDevs[0].Lease != nil {
		t.Fatalf("device state after POST /release = %+v, want IDLE", curDevs[0])
	}

	resp, raw = doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/sessions", aliceAuth.Token, map[string]any{
		"serial":        "Qin2Pro1911000823",
		"qualityPreset": "original",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("third POST /sessions status=%d body=%s", resp.StatusCode, raw)
	}
	_ = json.Unmarshal(raw, &createdSess)

	resp, raw = doJSON(t, client, http.MethodDelete, ts.URL+"/api/v1/sessions/"+createdSess.SessionID, aliceAuth.Token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /sessions status=%d body=%s", resp.StatusCode, raw)
	}
	if curDevs := decodeDevices(); curDevs[0].State != protocol.DeviceStateIdle || curDevs[0].Lease != nil {
		t.Fatalf("device state after DELETE /sessions = %+v, want IDLE", curDevs[0])
	}

	// 13. Verify multi-viewer / React 19 <StrictMode> double-mount guard:
	// closing the first viewer WS while a second viewer WS is attached MUST NOT prematurely release the lease!
	resp, raw = doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/sessions", aliceAuth.Token, map[string]any{
		"serial":        "Qin2Pro1911000823",
		"qualityPreset": "hd",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("fourth POST /sessions status=%d body=%s", resp.StatusCode, raw)
	}
	_ = json.Unmarshal(raw, &createdSess)

	resp, raw = doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/ws-ticket", aliceAuth.Token, nil)
	_ = json.Unmarshal(raw, &ticketResp)
	v1Conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/api/v1/sessions/"+createdSess.SessionID+"/stream?ticket="+ticketResp.Ticket, nil)
	if err != nil {
		t.Fatalf("viewer 1 dial failed: %v", err)
	}

	resp, raw = doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/ws-ticket", aliceAuth.Token, nil)
	_ = json.Unmarshal(raw, &ticketResp)
	v2Conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/api/v1/sessions/"+createdSess.SessionID+"/stream?ticket="+ticketResp.Ticket, nil)
	if err != nil {
		t.Fatalf("viewer 2 dial failed: %v", err)
	}

	// Wait until RelaySession reports 2 active viewers
	vDeadline := time.Now().Add(time.Second)
	for {
		if rs, ok := rMgr.GetSession(createdSess.SessionID); ok && rs.ViewerCount() == 2 {
			break
		}
		if time.Now().After(vDeadline) {
			t.Fatal("timed out waiting for RelaySession.ViewerCount() == 2")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Close viewer 1; viewer 2 must keep the session BUSY!
	_ = v1Conn.Close(websocket.StatusNormalClosure, "strictmode unmount")
	time.Sleep(80 * time.Millisecond)
	if curDevs := decodeDevices(); len(curDevs) != 1 || curDevs[0].State != protocol.DeviceStateBusy {
		t.Fatalf("closing first viewer killed active session while second viewer still attached! devs=%+v", curDevs)
	}

	// Closing viewer 2 (last viewer) releases lease back to IDLE!
	_ = v2Conn.Close(websocket.StatusNormalClosure, "viewer 2 closed")
	idleWait := time.Now().Add(time.Second)
	for {
		if curDevs := decodeDevices(); len(curDevs) == 1 && curDevs[0].State == protocol.DeviceStateIdle {
			break
		}
		if time.Now().After(idleWait) {
			t.Fatal("session did not release to IDLE after last viewer closed")
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func TestServer_NonLoopbackOriginPortNormalizationAndGracefulClose(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	const agentToken = "agt_close_test_secret"

	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "close.db"))
	if err != nil {
		t.Fatal(err)
	}

	authProv, err := auth.NewDefaultProvider(ctx, auth.Config{
		Store:      st,
		Mode:       auth.ModeServer,
		AgentToken: agentToken,
		BcryptCost: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	adminPrincipal, err := authProv.SetupAdmin(ctx, "admin", "AdminPass123!")
	if err != nil {
		t.Fatal(err)
	}
	adminToken, err := authProv.IssueToken(adminPrincipal)
	if err != nil {
		t.Fatal(err)
	}

	h, err := hub.NewHub(ctx, hub.Config{Store: st})
	if err != nil {
		t.Fatal(err)
	}
	rMgr := relay.NewManager(relay.ManagerConfig{
		OnActivity:     h.TouchLease,
		OnViewerChange: func(id string, n int) { h.SetViewerAttached(id, n > 0) },
	})

	srvHandler, err := httpapi.NewServer(httpapi.Config{
		Version:         "0.1.0",
		Auth:            authProv,
		Hub:             h,
		Relay:           rMgr,
		WSPingInterval:  100 * time.Millisecond,
		AgentAckTimeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Verify non-loopback cross-port Origin rejection (192.168.1.50:3000 vs Host 192.168.1.50:8080 -> 403)
	// and omitted default port :80 normalization (Origin http://lab.internal vs Host lab.internal:80 -> passes Origin gate, reaches auth).
	crossPortReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.50:8080/api/v1/events", nil)
	crossPortReq.Host = "192.168.1.50:8080"
	crossPortReq.Header.Set("Origin", "http://192.168.1.50:3000")
	crossPortReq.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: adminToken})
	crossPortRec := httptest.NewRecorder()
	srvHandler.ServeHTTP(crossPortRec, crossPortReq)
	if crossPortRec.Code != http.StatusForbidden {
		t.Fatalf("non-loopback cross-port Origin status = %d, want 403", crossPortRec.Code)
	}

	defaultPortReq := httptest.NewRequest(http.MethodGet, "http://lab.internal/api/v1/events", nil)
	defaultPortReq.Host = "lab.internal:80"
	defaultPortReq.Header.Set("Origin", "http://lab.internal")
	// Omit cookie so if it passes the Origin gate (not 403), AuthenticateWSRequest returns 401 Unauthorized.
	defaultPortRec := httptest.NewRecorder()
	srvHandler.ServeHTTP(defaultPortRec, defaultPortReq)
	if defaultPortRec.Code != http.StatusUnauthorized {
		t.Fatalf("same-origin omitted default port :80 status = %d, want 401 (passed Origin gate)", defaultPortRec.Code)
	}

	// 2. Boot live HTTP server with active hijacked WebSockets (/events, /agent/control, /agent/stream, /sessions/{id}/stream)
	// and verify srvHandler.Close() drains every hijacked WS handler cleanly BEFORE st.Close()!
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	httpSrv := &http.Server{Handler: srvHandler}
	go func() { _ = httpSrv.Serve(ln) }()
	baseURL := "http://" + ln.Addr().String()
	wsBase := "ws://" + ln.Addr().String()
	client := &http.Client{Timeout: 3 * time.Second}

	// Connect /api/v1/events
	_, raw := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/auth/ws-ticket", adminToken, nil)
	var tResp struct {
		Ticket string `json:"ticket"`
	}
	_ = json.Unmarshal(raw, &tResp)
	evConn, _, err := websocket.Dial(ctx, wsBase+"/api/v1/events?ticket="+tResp.Ticket, nil)
	if err != nil {
		t.Fatalf("dial /events: %v", err)
	}
	defer evConn.CloseNow()

	// Connect distributed agent over /api/v1/agent/control + /api/v1/agent/stream/{id}
	adbMock := newMockAgentADB()
	adbMock.devices["Qin2Pro1911000823"] = "device"
	adbMock.snapshots["Qin2Pro1911000823"] = protocol.DeviceSnapshot{
		Serial: "Qin2Pro1911000823",
		Brand:  "Qin",
		Model:  "Qin 2 Pro",
		Width:  576,
		Height: 1440,
	}
	bridge := newTestWSAgentBridge(baseURL, agentToken)
	defer bridge.Close()
	agentRT, err := agentcore.NewRuntime(agentcore.Config{
		AgentID:   "agent-close-test",
		AgentName: "Close Test Node",
		Bridge:    bridge,
		ADB:       adbMock,
		SessionStarter: func(ctx context.Context, params agentcore.SessionStartParams) (agentcore.ActiveSession, error) {
			return startMockStreamSession(params), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	agentCtx, agentCancel := context.WithCancel(ctx)
	defer agentCancel()
	go func() { _ = agentRT.Run(agentCtx) }()

	// Wait for device registration
	waitDev := time.Now().Add(2 * time.Second)
	for {
		_, dRaw := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/devices", adminToken, nil)
		if strings.Contains(string(dRaw), "Qin2Pro1911000823") {
			break
		}
		if time.Now().After(waitDev) {
			t.Fatal("timed out waiting for device registration")
		}
		time.Sleep(15 * time.Millisecond)
	}

	// Start session and attach viewer stream WS
	resp, sRaw := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/sessions", adminToken, map[string]any{
		"serial":        "Qin2Pro1911000823",
		"qualityPreset": "hd",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /sessions status=%d body=%s", resp.StatusCode, sRaw)
	}
	var cSess struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(sRaw, &cSess)

	_, raw = doJSON(t, client, http.MethodPost, baseURL+"/api/v1/auth/ws-ticket", adminToken, nil)
	_ = json.Unmarshal(raw, &tResp)
	viewerConn, _, err := websocket.Dial(ctx, wsBase+"/api/v1/sessions/"+cSess.SessionID+"/stream?ticket="+tResp.Ticket, nil)
	if err != nil {
		t.Fatalf("dial /stream: %v", err)
	}
	defer viewerConn.CloseNow()

	// Now perform graceful shutdown in the exact order of cmd/server/main.go:
	// httpSrv.Shutdown -> srvHandler.Close() -> rMgr.Close() -> st.Close()
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 2*time.Second)
	_ = httpSrv.Shutdown(shutCtx)
	shutCancel()

	closeDone := make(chan struct{})
	go func() {
		_ = srvHandler.Close()
		close(closeDone)
	}()

	select {
	case <-closeDone:
	case <-time.After(2 * time.Second):
		t.Fatal("apiServer.Close() hung waiting for hijacked WebSockets to drain")
	}

	_ = rMgr.Close()
	if err := st.Close(); err != nil {
		t.Fatalf("st.Close() after apiServer.Close() failed: %v", err)
	}
}

func resolveLocalADBBinary() (string, bool) {
	if p := strings.TrimSpace(os.Getenv("AEROTEST_ADB_PATH")); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p, true
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		cand := filepath.Join(home, ".aerotest", "bin", "adb")
		if _, err := os.Stat(cand); err == nil {
			return cand, true
		}
	}
	if p, err := exec.LookPath("adb"); err == nil {
		return p, true
	}
	return "", false
}

func isDeviceConnectedViaADB(adbBin, serial string) bool {
	adbAddr := strings.TrimSpace(os.Getenv("AEROTEST_ADB_SERVER_ADDR"))
	if adbAddr == "" {
		adbAddr = "127.0.0.1:5037"
	}
	conn, err := net.DialTimeout("tcp", adbAddr, 250*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()

	args := []string{"devices"}
	if host, port, err := net.SplitHostPort(adbAddr); err == nil && host != "" && port != "" {
		args = []string{"-H", host, "-P", port, "devices"}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, adbBin, args...).Output()
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == serial && fields[1] == "device" {
			return true
		}
	}
	return false
}

func TestFullStack_RealHardware_Qin2ProE2E(t *testing.T) {
	const qinSerial = "Qin2Pro1911000823"

	adbBin, ok := resolveLocalADBBinary()
	if !ok {
		t.Skip("adb binary not found locally; skipping real hardware Qin 2 Pro E2E test")
	}
	if !isDeviceConnectedViaADB(adbBin, qinSerial) {
		t.Skipf("%s not attached in 'device' state; skipping real hardware Qin 2 Pro E2E test", qinSerial)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// Boot full-stack Server (SQLiteStore + Loopback Auth + Hub + Relay + Embedded agentcore.Runtime via LocalMemoryBridge)
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "qin2pro-e2e.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	authProv, err := auth.NewDefaultProvider(ctx, auth.Config{
		Store: st,
		Mode:  auth.ModeLocal,
	})
	if err != nil {
		t.Fatal(err)
	}

	h, err := hub.NewHub(ctx, hub.Config{Store: st})
	if err != nil {
		t.Fatal(err)
	}
	go h.RunWatchdog(ctx, 3*time.Second, 12*time.Second)

	rMgr := relay.NewManager(relay.ManagerConfig{
		OnActivity:     h.TouchLease,
		OnViewerChange: func(id string, n int) { h.SetViewerAttached(id, n > 0) },
	})
	defer rMgr.Close()

	localBridge := relay.NewLocalMemoryBridge(h, rMgr)
	defer localBridge.Close()

	embeddedRT, err := agentcore.NewRuntime(agentcore.Config{
		Embedded: true,
		Bridge:   localBridge,
	})
	if err != nil {
		t.Fatalf("NewRuntime(embedded) error: %v", err)
	}
	defer embeddedRT.Close()

	rtCtx, rtCancel := context.WithCancel(ctx)
	defer rtCancel()
	go func() { _ = embeddedRT.Run(rtCtx) }()

	srvHandler, err := httpapi.NewServer(httpapi.Config{
		Version: "0.1.0",
		Auth:    authProv,
		Hub:     h,
		Relay:   rMgr,
	})
	if err != nil {
		t.Fatalf("NewServer() error: %v", err)
	}

	ts := httptest.NewServer(srvHandler)
	defer ts.Close()
	client := ts.Client()

	// 1. Wait for GET /api/v1/devices to report Qin2Pro1911000823 (IDLE, 576x1440)
	var qinSnap protocol.DeviceSnapshot
	discoverDeadline := time.Now().Add(5 * time.Second)
	for {
		resp, raw := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/devices", "", nil)
		if resp.StatusCode == http.StatusOK {
			var list struct {
				Devices []protocol.DeviceSnapshot `json:"devices"`
			}
			_ = json.Unmarshal(raw, &list)
			for _, d := range list.Devices {
				if d.Serial == qinSerial && d.State == protocol.DeviceStateIdle {
					qinSnap = d
					break
				}
			}
		}
		if qinSnap.Serial == qinSerial {
			break
		}
		if time.Now().After(discoverDeadline) {
			t.Fatalf("timed out waiting for %s IDLE in /api/v1/devices", qinSerial)
		}
		time.Sleep(40 * time.Millisecond)
	}

	if qinSnap.Width != 576 || qinSnap.Height != 1440 {
		t.Fatalf("Qin 2 Pro resolution = %dx%d, want 576x1440", qinSnap.Width, qinSnap.Height)
	}
	t.Logf("Discovered Qin 2 Pro via /api/v1/devices: model=%q android=%s(SDK %d) size=%dx%d battery=%d%% state=%s",
		qinSnap.Model, qinSnap.AndroidVersion, qinSnap.SDKInt, qinSnap.Width, qinSnap.Height, qinSnap.Battery, qinSnap.State)

	// 2. Acquire exclusive session lease via POST /api/v1/sessions (qualityPreset: "hd")
	sessionStartAt := time.Now()
	resp, raw := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/sessions", "", map[string]any{
		"serial":        qinSerial,
		"qualityPreset": "hd",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/v1/sessions on Qin 2 Pro failed: status=%d body=%s", resp.StatusCode, raw)
	}
	var sessResp struct {
		SessionID string                  `json:"sessionId"`
		LeaseID   string                  `json:"leaseId"`
		Device    protocol.DeviceSnapshot `json:"device"`
		Quality   protocol.QualityConfig  `json:"quality"`
	}
	if err := json.Unmarshal(raw, &sessResp); err != nil || sessResp.SessionID == "" {
		t.Fatalf("decode POST /sessions response: %v (%s)", err, raw)
	}

	// 3. Open WebSocket to /api/v1/sessions/{sessionId}/stream
	streamWSURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/sessions/" + sessResp.SessionID + "/stream"
	wsConn, _, err := websocket.Dial(ctx, streamWSURL, nil)
	if err != nil {
		t.Fatalf("dial %s failed: %v", streamWSURL, err)
	}
	wsConn.SetReadLimit(16 << 20)

	// Send KEYCODE_WAKEUP (224) + PING (0x16) over binary WS to verify control injection & measure full-stack RTT
	wakeupFrame := protocol.EncodeKeyFrame(uint64(time.Now().UnixMicro()), protocol.KeyEvent{
		Action:  protocol.KeyActionClick,
		KeyCode: 224, // KEYCODE_WAKEUP
	})
	if err := wsConn.Write(ctx, websocket.MessageBinary, wakeupFrame); err != nil {
		t.Fatalf("write KEY_EVENT(Wakeup): %v", err)
	}

	pingSentMicros := uint64(time.Now().UnixMicro())
	if err := wsConn.Write(ctx, websocket.MessageBinary, protocol.EncodePingFrame(pingSentMicros)); err != nil {
		t.Fatalf("write PING: %v", err)
	}

	// 4. Verify receiving 0x04 SCREEN_META, 0x01 VIDEO_CONFIG, 0x02 VIDEO_KEYFRAME, and 0x06 PONG within < 3s!
	var (
		gotMeta       *protocol.ScreenMeta
		configBytes   int
		keyframeBytes int
		rttDuration   time.Duration
		gotPong       bool
	)
	streamDeadline := time.Now().Add(3 * time.Second)
	for gotMeta == nil || configBytes == 0 || keyframeBytes == 0 || !gotPong {
		rem := time.Until(streamDeadline)
		if rem <= 0 {
			_ = wsConn.CloseNow()
			t.Fatalf("timed out (< 3s) waiting for Qin 2 Pro frames over HTTP/WS Server (meta=%+v config=%dB keyframe=%dB pong=%v)",
				gotMeta, configBytes, keyframeBytes, gotPong)
		}
		rCtx, rCancel := context.WithTimeout(ctx, rem)
		typ, data, rErr := wsConn.Read(rCtx)
		rCancel()
		if rErr != nil {
			t.Fatalf("read /stream WS from Qin 2 Pro: %v", rErr)
		}
		if typ != websocket.MessageBinary {
			continue
		}
		hdr, pl, decErr := protocol.DecodeFrame(data)
		if decErr != nil {
			t.Fatalf("DecodeFrame: %v", decErr)
		}
		switch hdr.Type {
		case protocol.FrameScreenMeta:
			m, err := protocol.DecodeScreenMeta(hdr, pl)
			if err != nil {
				t.Fatal(err)
			}
			gotMeta = &m
		case protocol.FrameVideoConfig:
			configBytes = len(pl)
		case protocol.FrameVideoKeyframe:
			keyframeBytes = len(pl)
		case protocol.FramePong:
			if hdr.TimestampUs == pingSentMicros {
				nowUs := uint64(time.Now().UnixMicro())
				if nowUs >= pingSentMicros {
					rttDuration = time.Duration(nowUs-pingSentMicros) * time.Microsecond
				}
				gotPong = true
			}
		}
	}

	if gotMeta.PhysicalWidth != 576 || gotMeta.PhysicalHeight != 1440 {
		t.Fatalf("SCREEN_META physical dimensions = %dx%d, want 576x1440", gotMeta.PhysicalWidth, gotMeta.PhysicalHeight)
	}
	t.Logf("Full-Stack Qin 2 Pro H.264 WS Stream OK in %v: ScreenMeta=%+v, SPS/PPS=%dB, IDR Keyframe=%dB, Full-Stack PING->PONG RTT=%v",
		time.Since(sessionStartAt), *gotMeta, configBytes, keyframeBytes, rttDuration)

	// 5. Close viewer WebSocket directly (simulating browser tab close) -> verify IDLE in < 1.5s & zero lingering scrcpy processes!
	tabCloseAt := time.Now()
	_ = wsConn.Close(websocket.StatusNormalClosure, "viewer closed")

	idleDeadline := time.Now().Add(1500 * time.Millisecond)
	returnedIdle := false
	for time.Now().Before(idleDeadline) {
		resp, raw := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/devices", "", nil)
		if resp.StatusCode == http.StatusOK {
			var list struct {
				Devices []protocol.DeviceSnapshot `json:"devices"`
			}
			_ = json.Unmarshal(raw, &list)
			for _, d := range list.Devices {
				if d.Serial == qinSerial && d.State == protocol.DeviceStateIdle && d.Lease == nil {
					returnedIdle = true
					break
				}
			}
		}
		if returnedIdle {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !returnedIdle {
		t.Fatalf("Qin 2 Pro did not return to IDLE within 1.5s after viewer WS closed")
	}
	t.Logf("Qin 2 Pro lease automatically released to IDLE in %v after viewer WS closed", time.Since(tabCloseAt))

	var lastPS string
	scrcpyClean := false
	for i := 0; i < 12; i++ {
		psCtx, psCancel := context.WithTimeout(context.Background(), 3*time.Second)
		out, psErr := exec.CommandContext(psCtx, adbBin, "-s", qinSerial, "shell", "ps -A 2>/dev/null || ps").Output()
		psCancel()
		if psErr != nil {
			t.Fatalf("adb -s %s shell ps failed: %v", qinSerial, psErr)
		}
		lastPS = string(out)
		if !strings.Contains(strings.ToLower(lastPS), "scrcpy") {
			scrcpyClean = true
			break
		}
		time.Sleep(80 * time.Millisecond)
	}
	if !scrcpyClean {
		t.Fatalf("lingering scrcpy process found on Qin 2 Pro after viewer WS closed:\n%s", lastPS)
	}
}
