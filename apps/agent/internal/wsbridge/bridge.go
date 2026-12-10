package wsbridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/EricChan-dev/aerotest/packages/protocol"
	"github.com/coder/websocket"
)

const (
	DefaultPingInterval   = 20 * time.Second
	DefaultInitialBackoff = 500 * time.Millisecond
	DefaultMaxBackoff     = 15 * time.Second
	DefaultDialTimeout    = 10 * time.Second
	defaultCmdTimeout     = 15 * time.Second
	installCmdTimeout     = 100 * time.Second
	maxWSReadLimitBytes   = 16 << 20 // 16 MiB
)

// Config configures the distributed outbound WebSocket AgentBridge.
type Config struct {
	ServerURL      string
	Token          string
	HTTPClient     *http.Client
	PingInterval   time.Duration
	InitialBackoff time.Duration
	MaxBackoff     time.Duration
	DialTimeout    time.Duration
}

type onConnectedConnKey struct{}

// Bridge implements protocol.AgentBridge over outbound WebSockets:
//   - Persistent JSON control channel: /api/v1/agent/control (with 20s Ping & exponential backoff reconnect)
//   - On-demand binary media/control stream per session: /api/v1/agent/stream/{sessionId}
type Bridge struct {
	controlURL      string
	streamBaseURL   string
	transferBaseURL string
	token           string
	httpClient      *http.Client
	pingInterval    time.Duration
	initialBackoff  time.Duration
	maxBackoff      time.Duration
	dialTimeout     time.Duration

	mu          sync.RWMutex
	initConn    *websocket.Conn
	ctrlConn    *websocket.Conn
	readyCh     chan struct{}
	onConnected func(ctx context.Context)

	ctrlWriteMu sync.Mutex
	closed      atomic.Bool
	closeOnce   sync.Once
	closeCh     chan struct{}
}

// NewBridge validates ServerURL and constructs a new WSAgentBridge.
func NewBridge(cfg Config) (*Bridge, error) {
	ctrlURL, streamBase, transferBase, err := resolveAgentURLs(cfg.ServerURL)
	if err != nil {
		return nil, err
	}

	pingInt := cfg.PingInterval
	if pingInt <= 0 {
		pingInt = DefaultPingInterval
	}
	initBackoff := cfg.InitialBackoff
	if initBackoff <= 0 {
		initBackoff = DefaultInitialBackoff
	}
	maxBackoff := cfg.MaxBackoff
	if maxBackoff <= 0 {
		maxBackoff = DefaultMaxBackoff
	}
	if maxBackoff < initBackoff {
		maxBackoff = initBackoff
	}
	dialTimeout := cfg.DialTimeout
	if dialTimeout <= 0 {
		dialTimeout = DefaultDialTimeout
	}

	return &Bridge{
		controlURL:      ctrlURL,
		streamBaseURL:   streamBase,
		transferBaseURL: transferBase,
		token:           strings.TrimSpace(cfg.Token),
		httpClient:      cfg.HTTPClient,
		pingInterval:    pingInt,
		initialBackoff:  initBackoff,
		maxBackoff:      maxBackoff,
		dialTimeout:     dialTimeout,
		readyCh:         make(chan struct{}),
		closeCh:         make(chan struct{}),
	}, nil
}

// SetOnConnected registers a callback fired asynchronously upon every successful control WS connection.
func (b *Bridge) SetOnConnected(fn func(ctx context.Context)) {
	b.mu.Lock()
	b.onConnected = fn
	b.mu.Unlock()
}

// SendControl serializes and transmits a JSON ControlEnvelope over the active control WebSocket.
func (b *Bridge) SendControl(ctx context.Context, env protocol.ControlEnvelope) error {
	if b.closed.Load() {
		return errors.New("wsbridge: bridge closed")
	}

	conn, err := b.waitForControlConn(ctx, env.Type == protocol.CtrlAgentRegister)
	if err != nil {
		return err
	}

	raw, err := json.Marshal(env)
	if err != nil {
		return fmt.Errorf("wsbridge: marshal control envelope: %w", err)
	}

	return b.writeControlConn(ctx, conn, raw)
}

// OpenSessionStream establishes an outbound binary WebSocket to /api/v1/agent/stream/{sessionId}.
func (b *Bridge) OpenSessionStream(ctx context.Context, sessionID string) (protocol.StreamPipe, error) {
	if b.closed.Load() {
		return nil, errors.New("wsbridge: bridge closed")
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, errors.New("wsbridge: sessionId must not be empty")
	}

	targetURL := b.streamBaseURL + "/" + url.PathEscape(sessionID)
	dialCtx, cancel := context.WithTimeout(ctx, b.dialTimeout)
	defer cancel()

	conn, _, err := websocket.Dial(dialCtx, targetURL, b.dialOptions())
	if err != nil {
		return nil, fmt.Errorf("wsbridge: dial session stream %s: %w", targetURL, err)
	}
	conn.SetReadLimit(maxWSReadLimitBytes)

	return newWSStreamPipe(sessionID, conn, b.pingInterval), nil
}

// DownloadTransfer streams GET /api/v1/agent/transfers/{transferID} authenticated with the Agent bearer token into dst.
func (b *Bridge) DownloadTransfer(ctx context.Context, transferID string, dst io.Writer) error {
	if b.closed.Load() {
		return errors.New("wsbridge: bridge closed")
	}
	transferID = strings.TrimSpace(transferID)
	if transferID == "" {
		return errors.New("wsbridge: transferId must not be empty")
	}
	if dst == nil {
		return errors.New("wsbridge: transfer destination writer must not be nil")
	}

	targetURL := b.transferBaseURL + "/" + url.PathEscape(transferID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return fmt.Errorf("wsbridge: build transfer request: %w", err)
	}
	if b.token != "" {
		req.Header.Set("Authorization", "Bearer "+b.token)
	}

	client := b.httpClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("wsbridge: download transfer %s: %w", transferID, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("wsbridge: download transfer %s failed with HTTP %d: %s", transferID, resp.StatusCode, strings.TrimSpace(string(errBody)))
	}
	if _, err := io.Copy(dst, resp.Body); err != nil {
		return fmt.Errorf("wsbridge: stream transfer %s body: %w", transferID, err)
	}
	return nil
}

// Run maintains the persistent /api/v1/agent/control connection with exponential backoff reconnect
// and 20s WebSocket Ping keepalives until ctx is canceled or Close() is called.
func (b *Bridge) Run(ctx context.Context, handler protocol.ControlHandler) error {
	backoff := b.initialBackoff

	for {
		if ctx.Err() != nil || b.closed.Load() {
			return nil
		}

		dialCtx, dialCancel := context.WithTimeout(ctx, b.dialTimeout)
		conn, _, err := websocket.Dial(dialCtx, b.controlURL, b.dialOptions())
		dialCancel()

		if err != nil {
			if ctx.Err() != nil || b.closed.Load() {
				return nil
			}
			if !b.sleepBackoff(ctx, backoff) {
				return nil
			}
			backoff = nextBackoff(backoff, b.maxBackoff)
			continue
		}

		backoff = b.initialBackoff
		conn.SetReadLimit(maxWSReadLimitBytes)
		b.prepareControlConn(conn)

		b.serveSingleControlConn(ctx, conn, handler)
		b.clearControlConn(conn)

		if ctx.Err() != nil || b.closed.Load() {
			return nil
		}
		if !b.sleepBackoff(ctx, backoff) {
			return nil
		}
		backoff = nextBackoff(backoff, b.maxBackoff)
	}
}

// Close permanently shuts down the Bridge and closes any active control WebSocket.
func (b *Bridge) Close() error {
	b.closeOnce.Do(func() {
		b.closed.Store(true)
		close(b.closeCh)

		b.mu.Lock()
		conn := b.ctrlConn
		if conn == nil {
			conn = b.initConn
		}
		b.ctrlConn = nil
		b.initConn = nil
		b.mu.Unlock()

		if conn != nil {
			_ = conn.Close(websocket.StatusNormalClosure, "agent shutting down")
		}
	})
	return nil
}

func (b *Bridge) serveSingleControlConn(parentCtx context.Context, conn *websocket.Conn, handler protocol.ControlHandler) {
	connCtx, cancel := context.WithCancel(parentCtx)
	var wg sync.WaitGroup

	// Close watchdog on Bridge.Close()
	stopWatch := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		select {
		case <-b.closeCh:
			cancel()
			_ = conn.Close(websocket.StatusNormalClosure, "bridge closed")
		case <-connCtx.Done():
		case <-stopWatch:
		}
	}()

	// 20s protocol-level WebSocket Ping keepalive loop
	wg.Add(1)
	go func() {
		defer wg.Done()
		runPingLoop(connCtx, conn, b.pingInterval)
	}()

	// Fire OnConnected observer (e.g. agentcore.Runtime sending agent.register) synchronously
	// BEFORE closing readyCh so agent.register is strictly sent ahead of any queued heartbeats/upserts.
	b.mu.RLock()
	onConn := b.onConnected
	b.mu.RUnlock()
	if onConn != nil {
		initCtx := context.WithValue(connCtx, onConnectedConnKey{}, conn)
		onConn(initCtx)
	}
	b.activateControlConn(conn)

	for {
		_, data, err := conn.Read(connCtx)
		if err != nil {
			break
		}

		var env protocol.ControlEnvelope
		if err := json.Unmarshal(data, &env); err != nil {
			continue
		}
		if env.Type == protocol.CtrlAck || handler == nil {
			continue
		}

		wg.Add(1)
		go func(e protocol.ControlEnvelope) {
			defer wg.Done()
			timeout := defaultCmdTimeout
			if e.Type == protocol.CtrlAppInstall {
				timeout = installCmdTimeout
			}
			cmdCtx, cmdCancel := context.WithTimeout(connCtx, timeout)
			ack, cmdErr := handler.HandleControl(cmdCtx, e)
			cmdCancel()

			if cmdErr != nil && ack.OK {
				ack = protocol.ControlAckPayload{
					OK:    false,
					Error: cmdErr.Error(),
				}
			}
			if e.ReqID == "" {
				return
			}
			ackEnv, encErr := protocol.NewControlEnvelope(protocol.CtrlAck, e.ReqID, time.Now().UnixMilli(), ack)
			if encErr != nil {
				return
			}
			rawAck, encErr := json.Marshal(ackEnv)
			if encErr != nil {
				return
			}
			wCtx, wCancel := context.WithTimeout(connCtx, 5*time.Second)
			_ = b.writeControlConn(wCtx, conn, rawAck)
			wCancel()
		}(env)
	}

	close(stopWatch)
	cancel()
	_ = conn.Close(websocket.StatusNormalClosure, "")
	wg.Wait()
}

func (b *Bridge) writeControlConn(ctx context.Context, conn *websocket.Conn, raw []byte) error {
	b.ctrlWriteMu.Lock()
	defer b.ctrlWriteMu.Unlock()
	return conn.Write(ctx, websocket.MessageText, raw)
}

func (b *Bridge) prepareControlConn(conn *websocket.Conn) {
	b.mu.Lock()
	b.initConn = conn
	b.mu.Unlock()
}

func (b *Bridge) activateControlConn(conn *websocket.Conn) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed.Load() || b.initConn != conn {
		return
	}
	b.initConn = nil
	b.ctrlConn = conn
	ch := b.readyCh
	select {
	case <-ch:
	default:
		close(ch)
	}
}

func (b *Bridge) clearControlConn(conn *websocket.Conn) {
	b.mu.Lock()
	if b.ctrlConn == conn || b.initConn == conn {
		b.ctrlConn = nil
		b.initConn = nil
		b.readyCh = make(chan struct{})
	}
	b.mu.Unlock()
}

func (b *Bridge) waitForControlConn(ctx context.Context, allowInit bool) (*websocket.Conn, error) {
	if c, ok := ctx.Value(onConnectedConnKey{}).(*websocket.Conn); ok && c != nil {
		return c, nil
	}
	for {
		b.mu.RLock()
		conn := b.ctrlConn
		if conn == nil && allowInit {
			conn = b.initConn
		}
		ready := b.readyCh
		b.mu.RUnlock()

		if conn != nil {
			return conn, nil
		}
		select {
		case <-b.closeCh:
			return nil, errors.New("wsbridge: bridge closed")
		case <-ctx.Done():
			return nil, fmt.Errorf("wsbridge: control websocket not connected: %w", ctx.Err())
		case <-ready:
		}
	}
}

func (b *Bridge) dialOptions() *websocket.DialOptions {
	opts := &websocket.DialOptions{
		HTTPClient: b.httpClient,
	}
	if b.token != "" {
		opts.HTTPHeader = http.Header{
			"Authorization": []string{"Bearer " + b.token},
		}
	}
	return opts
}

func (b *Bridge) sleepBackoff(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-b.closeCh:
		return false
	case <-t.C:
		return true
	}
}

func nextBackoff(cur, max time.Duration) time.Duration {
	next := cur * 2
	if next > max {
		return max
	}
	return next
}

func runPingLoop(ctx context.Context, conn *websocket.Conn, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			pTimeout := 10 * time.Second
			if interval < pTimeout {
				pTimeout = interval * 2
			}
			pCtx, cancel := context.WithTimeout(ctx, pTimeout)
			err := conn.Ping(pCtx)
			cancel()
			if err != nil {
				if ctx.Err() == nil {
					_ = conn.CloseNow()
				}
				return
			}
		}
	}
}

// wsStreamPipe implements protocol.StreamPipe over a dedicated binary WebSocket.
type wsStreamPipe struct {
	sessionID string
	conn      *websocket.Conn
	ctx       context.Context
	cancel    context.CancelFunc
	writeMu   sync.Mutex
	closeOnce sync.Once
	wg        sync.WaitGroup
}

func newWSStreamPipe(sessionID string, conn *websocket.Conn, pingInterval time.Duration) *wsStreamPipe {
	ctx, cancel := context.WithCancel(context.Background())
	p := &wsStreamPipe{
		sessionID: sessionID,
		conn:      conn,
		ctx:       ctx,
		cancel:    cancel,
	}
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		runPingLoop(ctx, conn, pingInterval)
	}()
	return p
}

func (p *wsStreamPipe) SessionID() string { return p.sessionID }

func (p *wsStreamPipe) SendBinaryFrame(ctx context.Context, frame []byte) error {
	if p.ctx.Err() != nil {
		return errors.New("wsbridge: stream pipe closed")
	}
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	return p.conn.Write(ctx, websocket.MessageBinary, frame)
}

func (p *wsStreamPipe) RecvBinaryFrame(ctx context.Context) ([]byte, error) {
	for {
		typ, data, err := p.conn.Read(ctx)
		if err != nil {
			return nil, err
		}
		if typ == websocket.MessageBinary {
			return data, nil
		}
	}
}

func (p *wsStreamPipe) Close() error {
	p.closeOnce.Do(func() {
		p.cancel()
		_ = p.conn.Close(websocket.StatusNormalClosure, "")
		p.wg.Wait()
	})
	return nil
}

func resolveAgentWSURLs(rawServerURL string) (controlURL string, streamBaseURL string, err error) {
	ctrl, stream, _, err := resolveAgentURLs(rawServerURL)
	return ctrl, stream, err
}

func resolveAgentURLs(rawServerURL string) (controlURL string, streamBaseURL string, transferBaseURL string, err error) {
	trimmed := strings.TrimSpace(rawServerURL)
	if trimmed == "" {
		return "", "", "", errors.New("wsbridge: ServerURL must not be empty")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", "", "", fmt.Errorf("wsbridge: invalid ServerURL %q: %w", rawServerURL, err)
	}
	if u.Host == "" {
		return "", "", "", fmt.Errorf("wsbridge: ServerURL %q missing host", rawServerURL)
	}

	var wsScheme, httpScheme string
	switch strings.ToLower(u.Scheme) {
	case "http", "ws":
		wsScheme = "ws"
		httpScheme = "http"
	case "https", "wss":
		wsScheme = "wss"
		httpScheme = "https"
	default:
		return "", "", "", fmt.Errorf("wsbridge: unsupported URL scheme %q", u.Scheme)
	}
	u.Scheme = wsScheme

	cleanPath := strings.TrimRight(u.Path, "/")
	const ctrlSuffix = "/api/v1/agent/control"
	var basePrefix string
	if strings.HasSuffix(cleanPath, ctrlSuffix) {
		basePrefix = strings.TrimSuffix(cleanPath, ctrlSuffix)
	} else {
		basePrefix = cleanPath
	}

	ctrlU := *u
	ctrlU.Path = basePrefix + "/api/v1/agent/control"

	streamU := *u
	streamU.Path = basePrefix + "/api/v1/agent/stream"
	streamU.RawQuery = ""

	transferU := *u
	transferU.Scheme = httpScheme
	transferU.Path = basePrefix + "/api/v1/agent/transfers"
	transferU.RawQuery = ""

	return ctrlU.String(), streamU.String(), transferU.String(), nil
}
