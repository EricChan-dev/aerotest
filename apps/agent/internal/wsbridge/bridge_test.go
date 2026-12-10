package wsbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/packages/protocol"
	"github.com/coder/websocket"
)

type testCtrlHandler struct {
	fn func(ctx context.Context, env protocol.ControlEnvelope) (protocol.ControlAckPayload, error)
}

func (h *testCtrlHandler) HandleControl(ctx context.Context, env protocol.ControlEnvelope) (protocol.ControlAckPayload, error) {
	return h.fn(ctx, env)
}

func TestBridge_AuthControlAckStreamPipeAndReconnect(t *testing.T) {
	const wantToken = "secret-agent-token-123"

	var (
		controlConns atomic.Int32
		streamConns  atomic.Int32
		regCh        = make(chan protocol.ControlEnvelope, 8)
		ackCh        = make(chan protocol.ControlEnvelope, 8)
		serverDropCh = make(chan struct{})
		dropOnce     sync.Once
	)

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/agent/control", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+wantToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		conn.SetReadLimit(16 << 20)

		connNum := controlConns.Add(1)
		ctx := r.Context()

		// Read incoming control messages from Agent
		readDone := make(chan struct{})
		go func() {
			defer close(readDone)
			for {
				_, data, err := conn.Read(ctx)
				if err != nil {
					return
				}
				var env protocol.ControlEnvelope
				if err := json.Unmarshal(data, &env); err == nil {
					if env.Type == protocol.CtrlAck {
						ackCh <- env
					} else if env.Type == protocol.CtrlAgentRegister {
						regCh <- env
					}
				}
			}
		}()

		if connNum == 1 {
			// Wait for initial agent.register, then send session.start, then simulate network drop!
			<-serverDropCh
			_ = conn.Close(websocket.StatusGoingAway, "simulated server restart")
			return
		}

		// On second connection, send a session.start command and expect control.ack!
		startEnv, _ := protocol.NewControlEnvelope(protocol.CtrlSessionStart, "req_ws_1", time.Now().UnixMilli(), protocol.SessionStartPayload{
			SessionID: "ses_ws_42",
			Serial:    "Qin2Pro1911000823",
			MaxSize:   720,
			BitRate:   3_000_000,
			MaxFPS:    60,
		})
		b, _ := json.Marshal(startEnv)
		_ = conn.Write(ctx, websocket.MessageText, b)

		<-readDone
	})

	mux.HandleFunc("/api/v1/agent/stream/", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+wantToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		sessionID := strings.TrimPrefix(r.URL.Path, "/api/v1/agent/stream/")
		if sessionID != "ses_ws_42" {
			http.Error(w, "unexpected sessionId", http.StatusBadRequest)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		conn.SetReadLimit(16 << 20)
		streamConns.Add(1)

		ctx := r.Context()
		// Echo binary frames back with a PING -> PONG check
		for {
			typ, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			if typ == websocket.MessageBinary {
				// Echo a touch frame downstream
				downTouch := protocol.EncodeTouchFrame(999, protocol.TouchEvent{
					Action:       protocol.TouchActionDown,
					PointerID:    0,
					X:            100,
					Y:            200,
					ScreenWidth:  576,
					ScreenHeight: 1440,
					Pressure:     0xFFFF,
				})
				_ = conn.Write(ctx, websocket.MessageBinary, append([]byte(nil), data...))
				_ = conn.Write(ctx, websocket.MessageBinary, downTouch)
			}
		}
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	// Pass HTTP base URL to verify automatic normalization to ws://.../api/v1/agent/control and /api/v1/agent/stream/{id}
	bridge, err := NewBridge(Config{
		ServerURL:      srv.URL,
		Token:          wantToken,
		InitialBackoff: 15 * time.Millisecond,
		MaxBackoff:     60 * time.Millisecond,
		PingInterval:   40 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewBridge() error: %v", err)
	}

	bridge.SetOnConnected(func(connCtx context.Context) {
		env, _ := protocol.NewControlEnvelope(protocol.CtrlAgentRegister, "", time.Now().UnixMilli(), protocol.AgentRegisterPayload{
			Agent: protocol.AgentInfo{ID: "agent-ws-test"},
		})
		_ = bridge.SendControl(connCtx, env)
	})

	streamVerifiedCh := make(chan struct{}, 1)
	handler := &testCtrlHandler{
		fn: func(ctx context.Context, env protocol.ControlEnvelope) (protocol.ControlAckPayload, error) {
			if env.Type == protocol.CtrlSessionStart {
				pl, err := protocol.DecodeControlPayload[protocol.SessionStartPayload](env)
				if err != nil {
					return protocol.ControlAckPayload{OK: false, Error: err.Error()}, err
				}
				pipe, err := bridge.OpenSessionStream(ctx, pl.SessionID)
				if err != nil {
					return protocol.ControlAckPayload{OK: false, Error: err.Error()}, err
				}
				defer pipe.Close()

				upFrame := protocol.EncodeScreenMetaFrame(1234, protocol.ScreenMeta{
					CodedWidth:     288,
					CodedHeight:    720,
					PhysicalWidth:  576,
					PhysicalHeight: 1440,
				})
				if err := pipe.SendBinaryFrame(ctx, upFrame); err != nil {
					return protocol.ControlAckPayload{OK: false, Error: err.Error()}, err
				}
				f1, err := pipe.RecvBinaryFrame(ctx)
				if err != nil || !bytes.Equal(f1, upFrame) {
					t.Errorf("RecvBinaryFrame f1 mismatch: err=%v", err)
				}
				f2, err := pipe.RecvBinaryFrame(ctx)
				if err != nil {
					t.Errorf("RecvBinaryFrame f2 err=%v", err)
				}
				hdr2, _, decErr := protocol.DecodeFrame(f2)
				if decErr == nil && hdr2.Type == protocol.FrameTouchEvent {
					select {
					case streamVerifiedCh <- struct{}{}:
					default:
					}
				}
				return protocol.ControlAckPayload{OK: true}, nil
			}
			return protocol.ControlAckPayload{OK: false, Error: "unknown"}, nil
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runDone := make(chan error, 1)
	go func() {
		runDone <- bridge.Run(ctx, handler)
	}()

	// 1. Expect first connection's agent.register
	select {
	case <-regCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for first agent.register")
	}

	// Allow at least one 40ms WebSocket Ping keepalive cycle to succeed
	time.Sleep(60 * time.Millisecond)

	// 2. Drop first connection on server side -> Bridge must automatically reconnect with backoff!
	dropOnce.Do(func() { close(serverDropCh) })

	// 3. Expect second connection's agent.register
	select {
	case <-regCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for reconnected agent.register")
	}

	// 4. Expect session stream binary roundtrip AND control.ack for req_ws_1
	select {
	case <-streamVerifiedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for binary StreamPipe roundtrip")
	}

	select {
	case ackEnv := <-ackCh:
		if ackEnv.ReqID != "req_ws_1" {
			t.Fatalf("ack ReqID = %q, want req_ws_1", ackEnv.ReqID)
		}
		ackPl, err := protocol.DecodeControlPayload[protocol.ControlAckPayload](ackEnv)
		if err != nil || !ackPl.OK {
			t.Fatalf("unexpected ack payload: %+v err=%v", ackPl, err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for control.ack")
	}

	if streamConns.Load() != 1 {
		t.Fatalf("streamConns = %d, want 1", streamConns.Load())
	}

	cancel()
	_ = bridge.Close()
	select {
	case err := <-runDone:
		if err != nil {
			t.Fatalf("bridge.Run returned error on cancel: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("bridge.Run did not exit cleanly")
	}
}

func TestResolveAgentWSURLs(t *testing.T) {
	cases := []struct {
		in         string
		wantCtrl   string
		wantStream string
		wantErr    bool
	}{
		{
			in:         "http://127.0.0.1:8080",
			wantCtrl:   "ws://127.0.0.1:8080/api/v1/agent/control",
			wantStream: "ws://127.0.0.1:8080/api/v1/agent/stream",
		},
		{
			in:         "https://aerotest.corp.local/sub/",
			wantCtrl:   "wss://aerotest.corp.local/sub/api/v1/agent/control",
			wantStream: "wss://aerotest.corp.local/sub/api/v1/agent/stream",
		},
		{
			in:         "ws://192.168.1.10:8080/api/v1/agent/control",
			wantCtrl:   "ws://192.168.1.10:8080/api/v1/agent/control",
			wantStream: "ws://192.168.1.10:8080/api/v1/agent/stream",
		},
		{
			in:      "",
			wantErr: true,
		},
		{
			in:      "ftp://127.0.0.1:8080",
			wantErr: true,
		},
	}

	for _, tc := range cases {
		ctrl, stream, err := resolveAgentWSURLs(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("resolveAgentWSURLs(%q) expected error, got nil", tc.in)
			}
			continue
		}
		if err != nil || ctrl != tc.wantCtrl || stream != tc.wantStream {
			t.Fatalf("resolveAgentWSURLs(%q) = (%q, %q, %v), want (%q, %q, nil)",
				tc.in, ctrl, stream, err, tc.wantCtrl, tc.wantStream)
		}
	}
}

func TestBridge_OnConnectedRegisterPrecedesQueuedHeartbeats(t *testing.T) {
	receivedTypes := make(chan protocol.ControlType, 8)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/agent/control", func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		for {
			_, data, err := conn.Read(r.Context())
			if err != nil {
				return
			}
			var env protocol.ControlEnvelope
			if json.Unmarshal(data, &env) == nil {
				receivedTypes <- env.Type
			}
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	bridge, err := NewBridge(Config{
		ServerURL:      srv.URL,
		InitialBackoff: 10 * time.Millisecond,
		MaxBackoff:     40 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.Close()

	// Delay inside OnConnected so any queued heartbeat waiting on readyCh would race ahead if readyCh closed early!
	bridge.SetOnConnected(func(connCtx context.Context) {
		time.Sleep(40 * time.Millisecond)
		env, _ := protocol.NewControlEnvelope(protocol.CtrlAgentRegister, "", time.Now().UnixMilli(), protocol.AgentRegisterPayload{
			Agent: protocol.AgentInfo{ID: "agent-order-test"},
		})
		_ = bridge.SendControl(connCtx, env)
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Queue a heartbeat BEFORE bridge.Run even connects!
	hbDone := make(chan error, 1)
	go func() {
		hbEnv, _ := protocol.NewControlEnvelope(protocol.CtrlAgentHeartbeat, "", time.Now().UnixMilli(), protocol.AgentHeartbeatPayload{
			AgentID: "agent-order-test",
		})
		hbDone <- bridge.SendControl(ctx, hbEnv)
	}()

	time.Sleep(10 * time.Millisecond)
	go func() { _ = bridge.Run(ctx, nil) }()

	if err := <-hbDone; err != nil {
		t.Fatalf("queued SendControl(heartbeat) failed: %v", err)
	}

	first := <-receivedTypes
	second := <-receivedTypes
	if first != protocol.CtrlAgentRegister || second != protocol.CtrlAgentHeartbeat {
		t.Fatalf("control frame arrival order = [%s, %s], want [agent.register, agent.heartbeat]", first, second)
	}
}

func TestBridge_DownloadTransfer(t *testing.T) {
	const wantToken = "agent-transfer-tok"
	apkBytes := bytes.Repeat([]byte("APK_STREAM_CHUNK_"), 1024)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/agent/transfers/{transferId}", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+wantToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.PathValue("transferId") != "tr_valid_1" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.android.package-archive")
		_, _ = w.Write(apkBytes)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/agent/control"
	bridge, err := NewBridge(Config{
		ServerURL: wsURL,
		Token:     wantToken,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.Close()

	var dst bytes.Buffer
	if err := bridge.DownloadTransfer(context.Background(), "tr_valid_1", &dst); err != nil {
		t.Fatalf("DownloadTransfer(tr_valid_1) error: %v", err)
	}
	if !bytes.Equal(dst.Bytes(), apkBytes) {
		t.Fatalf("downloaded %d bytes, want %d bytes", dst.Len(), len(apkBytes))
	}

	if err := bridge.DownloadTransfer(context.Background(), "tr_missing", &dst); err == nil {
		t.Fatal("expected error for 404 transferId")
	}
}


