package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/ai"
	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/automation"
	"github.com/EricChan-dev/aerotest/apps/server/internal/ee"
	"github.com/EricChan-dev/aerotest/apps/server/internal/harness"
	"github.com/EricChan-dev/aerotest/apps/server/internal/hub"
	"github.com/EricChan-dev/aerotest/apps/server/internal/mcp"
	"github.com/EricChan-dev/aerotest/apps/server/internal/plugins"
	"github.com/EricChan-dev/aerotest/apps/server/internal/relay"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/apps/server/internal/updater"
	"github.com/EricChan-dev/aerotest/apps/server/internal/webrtcbridge"
	"github.com/EricChan-dev/aerotest/packages/protocol"
	"github.com/coder/websocket"
)

const (
	DefaultVersion          = "0.3.0"
	DefaultWSPingInterval   = 20 * time.Second
	DefaultAgentAckTimeout  = 8 * time.Second
	DefaultAgentStopTimeout = 3 * time.Second
	maxJSONBodyBytes        = 1 << 20  // 1 MiB
	maxAgentControlWSBytes  = 16 << 20 // 16 MiB
)

// Config configures the HTTP REST, WebSocket, and optional static SPA Server.
type Config struct {
	Version           string
	StorageDriver     string
	CoordinatorDriver string
	Auth              auth.AuthProvider
	Hub               *hub.Hub
	Relay             *relay.Manager
	Store             store.Store
	HomeDir           string
	PluginsDir        string
	TrustedProxies    []string
	Runner            *automation.Runner
	SyncGroups        *automation.SyncGroupManager
	Updater           *updater.Manager
	AI                *ai.Service
	EE                *ee.Manager
	WebRTC            *webrtcbridge.WebRTCBridge
	Plugins           *plugins.Registry
	MCPConnectors     *mcp.ConnectorManager
	Harness           *harness.Engine
	LogProvider       func() string
	WebFS             fs.FS
	WSPingInterval    time.Duration
	AgentAckTimeout   time.Duration
	Logger            *slog.Logger
}

// Server implements http.Handler for AeroTest's REST/WebSocket endpoints and optional embedded SPA assets.
type Server struct {
	version           string
	storageDriver     string
	coordinatorDriver string
	auth              auth.AuthProvider
	hub             *hub.Hub
	relay           *relay.Manager
	store           store.Store
	runner          *automation.Runner
	ownsRunner      bool
	syncGroups      *automation.SyncGroupManager
	updater         *updater.Manager
	ai              *ai.Service
	ee              *ee.Manager
	webrtc          *webrtcbridge.WebRTCBridge
	ownsWebRTC      bool
	mcp             *mcp.Server
	plugins         *plugins.Registry
	mcpConnectors   *mcp.ConnectorManager
	harness         *harness.Engine
	ownsHarness     bool
	previews        *devicePreviewCache
	logProvider     func() string
	wsPingInterval  time.Duration
	agentAckTimeout time.Duration
	logger          *slog.Logger

	apiMux *http.ServeMux

	webMu sync.RWMutex
	webFS fs.FS

	transfersMu sync.Mutex
	transfers   map[string]apkTransferEntry

	shutdownCtx    context.Context
	shutdownCancel context.CancelFunc
	wsMu           sync.Mutex
	closing        bool
	wsWG           sync.WaitGroup
}

// NewServer constructs and wires a new HTTP/WebSocket API Server.
func NewServer(cfg Config) (*Server, error) {
	if cfg.Auth == nil {
		return nil, errors.New("httpapi: Config.Auth must not be nil")
	}
	if cfg.Hub == nil {
		return nil, errors.New("httpapi: Config.Hub must not be nil")
	}
	if cfg.Relay == nil {
		return nil, errors.New("httpapi: Config.Relay must not be nil")
	}

	ver := strings.TrimSpace(cfg.Version)
	if ver == "" {
		ver = DefaultVersion
	}
	pingInterval := cfg.WSPingInterval
	if pingInterval <= 0 {
		pingInterval = DefaultWSPingInterval
	}
	ackTimeout := cfg.AgentAckTimeout
	if ackTimeout <= 0 {
		ackTimeout = DefaultAgentAckTimeout
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	shutdownCtx, shutdownCancel := context.WithCancel(context.Background())

	st := cfg.Store
	if st == nil {
		st = cfg.Hub.Store()
	}

	storageDriver := strings.TrimSpace(cfg.StorageDriver)
	if storageDriver == "" {
		if _, isPG := st.(*store.PostgresStore); isPG {
			storageDriver = store.DriverPostgres
		} else {
			storageDriver = store.DriverSQLite
		}
	}

	coordinatorDriver := strings.TrimSpace(cfg.CoordinatorDriver)
	if coordinatorDriver == "" {
		if cfg.Hub != nil && cfg.Hub.Coordinator() != nil && strings.TrimSpace(cfg.Hub.Coordinator().DriverName()) != "" {
			coordinatorDriver = strings.TrimSpace(cfg.Hub.Coordinator().DriverName())
		} else {
			coordinatorDriver = hub.CoordinatorDriverMemory
		}
	}

	s := &Server{
		version:           ver,
		storageDriver:     storageDriver,
		coordinatorDriver: coordinatorDriver,
		auth:              cfg.Auth,
		hub:             cfg.Hub,
		relay:           cfg.Relay,
		store:           st,
		runner:          cfg.Runner,
		syncGroups:      cfg.SyncGroups,
		updater:         cfg.Updater,
		ai:              cfg.AI,
		ee:              cfg.EE,
		webrtc:          cfg.WebRTC,
		plugins:         cfg.Plugins,
		mcpConnectors:   cfg.MCPConnectors,
		harness:         cfg.Harness,
		logProvider:     cfg.LogProvider,
		wsPingInterval:  pingInterval,
		agentAckTimeout: ackTimeout,
		logger:          logger,
		apiMux:          http.NewServeMux(),
		webFS:             cfg.WebFS,
		previews:          newDevicePreviewCache(),
		transfers:         make(map[string]apkTransferEntry),
		shutdownCtx:     shutdownCtx,
		shutdownCancel:  shutdownCancel,
	}

	devCtrl := &hubDeviceController{server: s}
	if s.runner == nil && st != nil {
		s.runner = automation.NewRunner(automation.RunnerConfig{
			Store:      st,
			Controller: devCtrl,
		})
		s.ownsRunner = true
	}
	if s.syncGroups == nil {
		s.syncGroups = automation.NewSyncGroupManager(devCtrl)
	}
	if s.updater == nil {
		s.updater = updater.NewManager(updater.Config{HomeDir: cfg.HomeDir})
	}
	if s.ee == nil {
		s.ee = ee.NewManager(ee.Config{
			Store:          st,
			Auth:           cfg.Auth,
			TrustedProxies: ee.ParseTrustedProxies(cfg.TrustedProxies),
		})
	}
	if s.ai == nil {
		s.ai = ai.NewService(ai.ServiceConfig{
			Store:       st,
			Controller:  devCtrl,
			CreditMeter: s.ee,
		})
	} else if !s.ai.HasCreditMeter() {
		s.ai.SetCreditMeter(s.ee)
	}
	if s.webrtc == nil {
		s.webrtc = webrtcbridge.NewBridge(webrtcbridge.Config{
			OnActivity: s.hub.TouchLease,
		})
		s.ownsWebRTC = true
	}
	if s.runner != nil && !s.runner.HasHealer() {
		s.runner.SetHealer(s.ai)
	}
	if s.runner != nil && s.ee != nil {
		s.runner.SetEnforceWorkspaceQuota(true)
	}

	allowLocalExec := cfg.Auth.Mode() == auth.ModeLocal || strings.EqualFold(strings.TrimSpace(os.Getenv("AEROTEST_ALLOW_SCRIPT_PLUGINS")), "true")
	allowPrivateCIDRs, _ := plugins.ParseCIDRList(os.Getenv("AEROTEST_WEBHOOK_ALLOW_PRIVATE_CIDRS"))
	pluginsDir := strings.TrimSpace(cfg.PluginsDir)
	if pluginsDir == "" && strings.TrimSpace(cfg.HomeDir) != "" {
		pluginsDir = filepath.Join(cfg.HomeDir, "plugins")
	}
	if s.plugins == nil {
		plugReg, pErr := plugins.NewRegistry(plugins.Config{
			Store:              st,
			PluginsDir:         pluginsDir,
			AllowScriptPlugins: allowLocalExec,
			AllowPrivateCIDRs:  allowPrivateCIDRs,
		})
		if pErr != nil {
			shutdownCancel()
			return nil, fmt.Errorf("httpapi: initialize plugin registry: %w", pErr)
		}
		s.plugins = plugReg
	}
	if s.mcpConnectors == nil {
		s.mcpConnectors = mcp.NewConnectorManager(mcp.ConnectorManagerConfig{
			Store:             st,
			AllowStdio:        allowLocalExec,
			AllowPrivateCIDRs: allowPrivateCIDRs,
		})
	}

	s.mcp = mcp.NewServer(mcp.Config{
		Version:          ver,
		Hub:              s.hub,
		Relay:            s.relay,
		Store:            st,
		EE:               s.ee,
		Plugins:          s.plugins,
		RegisterTransfer: s.registerTransfer,
		DeleteTransfer:   s.deleteTransfer,
		OnSessionRelease: func(sess hub.SessionRecord, ctrlSender hub.ControlSender, reason string) {
			if s.webrtc != nil {
				s.webrtc.CloseSession(sess.SessionID)
			}
			s.settleSessionDeviceUsage(sess.WorkspaceID, sess.SessionID, sess.AcquiredAt)
			s.stopAgentSession(ctrlSender, sess.SessionID, reason)
		},
		OnPreviewCapture: func(workspaceID, serial string, rawImageBytes []byte) {
			_, _ = s.StoreDevicePreview(workspaceID, serial, rawImageBytes)
		},
		RecordAudit: s.recordAudit,
	})
	s.mcp.SetPlugins(s.plugins)

	if s.harness == nil {
		s.harness = harness.NewEngine(harness.EngineConfig{
			Store:         st,
			DeviceOps:     &harnessDeviceOps{server: s, ctrl: devCtrl},
			Plugins:       s.plugins,
			MCPConnectors: s.mcpConnectors,
		})
		s.ownsHarness = true
	}

	s.hub.SetOnLeaseEvicted(s.handleLeaseEvicted)
	s.registerRoutes()
	return s, nil
}

// Runner returns the active automation playback Runner (with Phase 3 AI LocatorHealer attached by default).
func (s *Server) Runner() *automation.Runner {
	return s.runner
}

// AI returns the active Phase 3 dual-engine AI Service.
func (s *Server) AI() *ai.Service {
	return s.ai
}

// EE returns the active Phase 3 Open Core Enterprise & Cloud Manager.
func (s *Server) EE() *ee.Manager {
	return s.ee
}

// WebRTC returns the active pure-Go pion/webrtc/v4 H.264 & DataChannel media engine.
func (s *Server) WebRTC() *webrtcbridge.WebRTCBridge {
	return s.webrtc
}

// MCP returns the active native AeroTest Model Context Protocol (MCP) JSON-RPC 2.0 server.
func (s *Server) MCP() *mcp.Server {
	return s.mcp
}

// Plugins returns the active zero-compile Plugin Registry.
func (s *Server) Plugins() *plugins.Registry {
	return s.plugins
}

// MCPConnectors returns the active Inbound External MCP ConnectorManager.
func (s *Server) MCPConnectors() *mcp.ConnectorManager {
	return s.mcpConnectors
}

// Harness returns the active AeroTest Agentic Harness Engine.
func (s *Server) Harness() *harness.Engine {
	return s.harness
}

// Close cancels all active hijacked WebSocket handlers and background control goroutines,
// waiting until every handler has exited so underlying stores can be closed safely.
func (s *Server) Close() error {
	s.wsMu.Lock()
	if !s.closing {
		s.closing = true
		s.shutdownCancel()
	}
	s.wsMu.Unlock()

	if s.ownsHarness && s.harness != nil {
		s.harness.Close()
	}
	if s.ownsWebRTC && s.webrtc != nil {
		_ = s.webrtc.Close()
	}
	if s.ownsRunner && s.runner != nil {
		_ = s.runner.Close()
	}
	s.wsWG.Wait()
	return nil
}

func (s *Server) enterWS(reqCtx context.Context) (context.Context, func(), bool) {
	s.wsMu.Lock()
	if s.closing {
		s.wsMu.Unlock()
		return nil, nil, false
	}
	s.wsWG.Add(1)
	s.wsMu.Unlock()

	wsCtx, wsCancel := context.WithCancel(reqCtx)
	stopOnShutdown := context.AfterFunc(s.shutdownCtx, wsCancel)
	cleanup := func() {
		stopOnShutdown()
		wsCancel()
		s.wsWG.Done()
	}
	return wsCtx, cleanup, true
}

func (s *Server) spawnTracked(fn func()) {
	s.wsMu.Lock()
	if s.closing {
		s.wsMu.Unlock()
		return
	}
	s.wsWG.Add(1)
	s.wsMu.Unlock()

	go func() {
		defer s.wsWG.Done()
		fn()
	}()
}

// SetWebFS mounts or replaces the static SPA filesystem (ready for M1-C `go:embed` web assets).
func (s *Server) SetWebFS(webFS fs.FS) {
	s.webMu.Lock()
	s.webFS = webFS
	s.webMu.Unlock()
}

func (s *Server) registerRoutes() {
	// Public health & authentication endpoints
	s.apiMux.HandleFunc("GET /api/v1/health", s.handleHealth)
	s.apiMux.HandleFunc("GET /api/v1/auth/mode", s.handleAuthMode)
	s.apiMux.HandleFunc("POST /api/v1/auth/setup", s.handleAuthSetup)
	s.apiMux.HandleFunc("POST /api/v1/auth/login", s.handleAuthLogin)
	s.apiMux.HandleFunc("POST /api/v1/auth/logout", s.handleAuthLogout)
	s.apiMux.HandleFunc("POST /api/v1/auth/ws-ticket", s.handleAuthWSTicket)

	// Device inventory, alias management, screen preview cache & direct streaming file push
	s.apiMux.HandleFunc("GET /api/v1/devices", s.handleListDevices)
	s.apiMux.HandleFunc("PATCH /api/v1/devices/{serial}", s.handleUpdateDeviceAlias)
	s.apiMux.HandleFunc("GET /api/v1/devices/{serial}/preview", s.handleGetDevicePreview)
	s.apiMux.HandleFunc("POST /api/v1/devices/{serial}/preview", s.handlePostDevicePreview)
	s.apiMux.HandleFunc("POST /api/v1/devices/{serial}/files", s.handlePushDeviceFile)

	// Native Model Context Protocol (MCP) Streamable HTTP JSON-RPC 2.0 endpoint
	s.apiMux.HandleFunc("POST /api/v1/mcp", s.handleMCPHTTP)

	// Exclusive session lease lifecycle
	s.apiMux.HandleFunc("POST /api/v1/sessions", s.handleCreateSession)
	s.apiMux.HandleFunc("DELETE /api/v1/sessions/{sessionId}", s.handleReleaseSession)
	s.apiMux.HandleFunc("POST /api/v1/sessions/{sessionId}/release", s.handleReleaseSession)

	// Frontend WebSockets
	s.apiMux.HandleFunc("GET /api/v1/events", s.handleEventsWS)
	s.apiMux.HandleFunc("GET /api/v1/sessions/{sessionId}/stream", s.handleViewerStreamWS)

	// Distributed Agent WebSockets
	s.apiMux.HandleFunc("GET /api/v1/agent/control", s.handleAgentControlWS)
	s.apiMux.HandleFunc("GET /api/v1/agent/stream/{sessionId}", s.handleAgentStreamWS)

	// M2 App Management, UI Hierarchy Inspector, Live Logcat & Interactive Shell endpoints
	s.registerM2Routes()

	// Phase 2 WebView CDP/WebKit Inspector & iOS WDA/DDI endpoints
	s.registerWebViewAndIOSRoutes()

	// Phase 2 Automation Test Engine, 1-to-N Semantic Sync, SHA-256 Hot Updater & Desensitized Diagnostics
	s.registerPhase2AutomationRoutes()

	// Phase 3 AI Suite (Case Generation, Visual/Semantic Self-Healing, Report Analysis, Log Diagnostics)
	s.registerPhase3AIRoutes()

	// Phase 3 Open Core Enterprise (Multi-Tenant RBAC, SSO, Approvals, Audit, Watermark, Cloud Billing) & pion/webrtc Engine
	s.registerPhase3EEAndWebRTCRoutes()

	// v0.3.0 Agentic Harness, Bidirectional MCP Profiles/Connectors & Pluggable Plugins
	s.registerV030Routes()
}

// ServeHTTP dispatches `/api/*` requests to Go 1.22+ `http.ServeMux` and non-API routes to the optional SPA handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	cleanPath := path.Clean("/" + r.URL.Path)
	if cleanPath == "/api" || strings.HasPrefix(cleanPath, "/api/") {
		s.apiMux.ServeHTTP(w, r)
		return
	}
	s.serveSPA(w, r)
}

func (s *Server) handleLeaseEvicted(ev hub.EvictedLease) {
	if s.webrtc != nil {
		s.webrtc.CloseSession(ev.Session.SessionID)
	}
	s.relay.CloseSession(ev.Session.SessionID)
	s.relay.EvictDeviceRawStreams(ev.Session.Serial, "")
	s.settleSessionDeviceUsage(ev.Session.WorkspaceID, ev.Session.SessionID, ev.Session.AcquiredAt)
	if ev.SendControl == nil {
		return
	}
	if ev.Reason == "takeover" {
		// Stop the superseded Scrcpy session synchronously before starting the replacement session on the same device.
		s.stopAgentSession(ev.SendControl, ev.Session.SessionID, ev.Reason)
		return
	}
	s.spawnTracked(func() {
		s.stopAgentSession(ev.SendControl, ev.Session.SessionID, ev.Reason)
	})
}

func (s *Server) stopAgentSession(sendCtrl hub.ControlSender, sessionID, reason string) {
	if sendCtrl == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	reqID, _ := randomHexID("req_", 8)
	stopEnv, err := protocol.NewControlEnvelope(
		protocol.CtrlSessionStop,
		reqID,
		time.Now().UnixMilli(),
		protocol.SessionStopPayload{
			SessionID: sessionID,
			Reason:    reason,
		},
	)
	if err != nil {
		return
	}
	stopCtx, cancel := context.WithTimeout(s.shutdownCtx, DefaultAgentStopTimeout)
	defer cancel()
	_, _ = sendCtrl(stopCtx, stopEnv)
}

// --- REST Endpoints ---

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                true,
		"version":           s.version,
		"mode":              string(s.auth.Mode()),
		"storageDriver":     s.storageDriver,
		"coordinatorDriver": s.coordinatorDriver,
	})
}

func (s *Server) handleMCPHTTP(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	s.mcp.ServeHTTPWithPrincipal(w, r, principal)
}

func (s *Server) handleAuthMode(w http.ResponseWriter, r *http.Request) {
	status, err := s.auth.AuthModeStatus(r.Context(), r)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query auth mode")
		return
	}
	writeJSON(w, http.StatusOK, status)
}

type credentialsRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	status, err := s.auth.AuthModeStatus(r.Context(), r)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to inspect setup state")
		return
	}
	if !status.SetupRequired {
		writeError(w, http.StatusConflict, "initial admin setup is not required or already completed")
		return
	}

	var req credentialsRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	principal, err := s.auth.SetupAdmin(r.Context(), req.Username, req.Password)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrSetupAlreadyCompleted):
			writeError(w, http.StatusConflict, err.Error())
		case errors.Is(err, auth.ErrInvalidInput):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "failed to create admin user")
		}
		return
	}

	token, err := s.auth.IssueToken(principal)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to issue session token")
		return
	}
	http.SetCookie(w, s.auth.BuildSessionCookie(r, token))
	writeJSON(w, http.StatusOK, map[string]any{
		"token": token,
		"user":  principal,
	})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	var req credentialsRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	token, principal, err := s.auth.Login(r.Context(), req.Username, req.Password)
	if err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) || errors.Is(err, auth.ErrInvalidInput) {
			writeError(w, http.StatusUnauthorized, "invalid username or password")
			return
		}
		writeError(w, http.StatusInternalServerError, "login failed")
		return
	}

	http.SetCookie(w, s.auth.BuildSessionCookie(r, token))
	writeJSON(w, http.StatusOK, map[string]any{
		"token": token,
		"user":  principal,
	})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	http.SetCookie(w, s.auth.ClearSessionCookie(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAuthWSTicket(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	ticket, err := s.auth.IssueWSTicket(principal)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to issue websocket ticket")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ticket": ticket,
	})
}

func (s *Server) handleListDevices(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	devices := s.hub.ListDevices(principal.WorkspaceID)
	if devices == nil {
		devices = []protocol.DeviceSnapshot{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"devices": devices,
	})
}

type updateAliasRequest struct {
	Alias string `json:"alias"`
}

func (s *Server) handleUpdateDeviceAlias(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	serial := strings.TrimSpace(r.PathValue("serial"))
	if serial == "" {
		writeError(w, http.StatusBadRequest, "device serial is required")
		return
	}
	if !s.checkDeviceBorrowAllowedHTTP(w, r.Context(), principal, serial) {
		return
	}

	var req updateAliasRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	snap, err := s.hub.UpdateDeviceAlias(r.Context(), principal.WorkspaceID, serial, req.Alias)
	if err != nil {
		if errors.Is(err, hub.ErrDeviceNotFound) {
			writeError(w, http.StatusNotFound, "device not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to update device alias")
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

type createSessionRequest struct {
	Serial        string                     `json:"serial"`
	QualityPreset protocol.QualityPresetName `json:"qualityPreset"`
	Takeover      bool                       `json:"takeover"`
}

func (s *Server) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}

	var req createSessionRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Serial = strings.TrimSpace(req.Serial)
	if req.Serial == "" {
		writeError(w, http.StatusBadRequest, "serial must not be empty")
		return
	}

	preset := protocol.QualityPresetName(strings.ToLower(strings.TrimSpace(string(req.QualityPreset))))
	switch preset {
	case "":
		preset = protocol.QualityHD
	case protocol.QualityFluent, protocol.QualityHD, protocol.QualityOriginal:
	default:
		writeError(w, http.StatusBadRequest, fmt.Sprintf("unsupported qualityPreset %q", req.QualityPreset))
		return
	}

	if s.ee != nil {
		if err := s.ee.CheckDeviceBorrowAllowed(r.Context(), principal, req.Serial); err != nil {
			if errors.Is(err, ee.ErrApprovalRequired) {
				writeJSON(w, http.StatusForbidden, map[string]any{
					"error":  "device borrowing approval required before starting a remote session",
					"code":   "APPROVAL_REQUIRED",
					"serial": req.Serial,
				})
				return
			}
			writeError(w, http.StatusInternalServerError, "failed to check device borrowing approval")
			return
		}
	}

	ctx := auth.ContextWithPrincipal(r.Context(), principal)
	sessRec, ctrlSender, err := s.hub.AcquireLease(ctx, hub.AcquireLeaseReq{
		WorkspaceID:   principal.WorkspaceID,
		Serial:        req.Serial,
		OwnerUserID:   principal.UserID,
		OwnerName:     principal.Username,
		OwnerRole:     principal.Role,
		QualityPreset: preset,
		Takeover:      req.Takeover,
	})
	if err != nil {
		var busyErr *hub.DeviceBusyError
		if errors.As(err, &busyErr) {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":       busyErr.Error(),
				"code":        "DEVICE_BUSY",
				"serial":      busyErr.Serial,
				"ownerUserId": busyErr.OwnerUserID,
				"ownerName":   busyErr.OwnerName,
			})
			return
		}
		if errors.Is(err, hub.ErrDeviceNotFound) {
			writeError(w, http.StatusNotFound, "device not found")
			return
		}
		if errors.Is(err, hub.ErrDeviceOffline) {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error": "device is offline",
				"code":  "DEVICE_OFFLINE",
			})
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Evict any existing raw /shell or /logcat streams on this device opened by non-owners before lease acquisition.
	s.relay.EvictDeviceRawStreams(req.Serial, principal.UserID)

	// Pre-create the RelaySession BEFORE dispatching session.start so the Agent's immediate
	// OpenSessionStream (/api/v1/agent/stream/{sessionId} or LocalMemoryBridge) binds cleanly.
	_ = s.relay.GetOrCreateSession(sessRec.SessionID)

	reqID, _ := randomHexID("req_", 8)
	startEnv, err := protocol.NewControlEnvelope(
		protocol.CtrlSessionStart,
		reqID,
		time.Now().UnixMilli(),
		protocol.SessionStartPayload{
			SessionID: sessRec.SessionID,
			Serial:    sessRec.Serial,
			MaxSize:   sessRec.Quality.MaxSize,
			BitRate:   sessRec.Quality.BitRate,
			MaxFPS:    sessRec.Quality.MaxFPS,
		},
	)
	if err != nil {
		s.relay.CloseSession(sessRec.SessionID)
		s.hub.ReleaseLease(sessRec.Serial, sessRec.LeaseID)
		writeError(w, http.StatusInternalServerError, "failed to encode session.start envelope")
		return
	}

	startCtx, cancel := context.WithTimeout(r.Context(), s.agentAckTimeout)
	ack, sendErr := ctrlSender(startCtx, startEnv)
	cancel()

	if sendErr != nil || !ack.OK {
		s.relay.CloseSession(sessRec.SessionID)
		s.hub.ReleaseLease(sessRec.Serial, sessRec.LeaseID)
		s.spawnTracked(func() {
			s.stopAgentSession(ctrlSender, sessRec.SessionID, "rollback_failed_start")
		})

		errDetail := strings.TrimSpace(ack.Error)
		if errDetail == "" && sendErr != nil {
			errDetail = sendErr.Error()
		}
		if errDetail == "" {
			errDetail = "agent failed to start remote session"
		}
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"error": "failed to start device stream on agent: " + errDetail,
			"code":  "AGENT_START_FAILED",
		})
		return
	}

	curSess, active := s.hub.GetSession(sessRec.SessionID)
	if !active || curSess.LeaseID != sessRec.LeaseID {
		s.relay.CloseSession(sessRec.SessionID)
		s.spawnTracked(func() {
			s.stopAgentSession(ctrlSender, sessRec.SessionID, "lease_evicted_during_start")
		})
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "session lease was evicted or device disconnected during startup",
			"code":  "SESSION_EVICTED",
		})
		return
	}

	s.hub.TouchLease(sessRec.SessionID)
	s.recordAudit(r, principal, "session.acquire", "device", sessRec.Serial, fmt.Sprintf("sessionId=%s preset=%s", sessRec.SessionID, sessRec.QualityPreset))

	devSnap, _ := s.hub.GetDevice(principal.WorkspaceID, sessRec.Serial)
	writeJSON(w, http.StatusCreated, map[string]any{
		"sessionId":     sessRec.SessionID,
		"leaseId":       sessRec.LeaseID,
		"device":        devSnap,
		"quality":       sessRec.Quality,
		"qualityPreset": sessRec.QualityPreset,
	})
}

func (s *Server) handleReleaseSession(w http.ResponseWriter, r *http.Request) {
	rawPrincipal, err := s.auth.AuthenticateRequest(r)
	if err != nil && r.Method == http.MethodPost && r.URL != nil {
		// Support navigator.sendBeacon("/api/v1/sessions/{id}/release?ticket=...") fallback
		if ticket := strings.TrimSpace(r.URL.Query().Get("ticket")); ticket != "" {
			rawPrincipal, err = s.auth.ConsumeWSTicket(ticket)
		}
	}
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	principal, ok := s.resolveAndAuthorizePrincipal(w, r, rawPrincipal)
	if !ok {
		return
	}

	sessionID := strings.TrimSpace(r.PathValue("sessionId"))
	if sessionID == "" {
		writeError(w, http.StatusBadRequest, "sessionId is required")
		return
	}

	released, sessRec, ctrlSender, err := s.hub.ReleaseSessionByUser(sessionID, principal)
	if err != nil {
		switch {
		case errors.Is(err, hub.ErrForbidden):
			writeError(w, http.StatusForbidden, "forbidden: session is owned by another user")
		case errors.Is(err, hub.ErrSessionNotFound):
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":       true,
				"released": false,
			})
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}

	if released {
		if s.webrtc != nil {
			s.webrtc.CloseSession(sessRec.SessionID)
		}
		s.relay.CloseSession(sessRec.SessionID)
		s.relay.EvictDeviceRawStreams(sessRec.Serial, "")
		s.settleSessionDeviceUsage(sessRec.WorkspaceID, sessRec.SessionID, sessRec.AcquiredAt)
		s.recordAudit(r, principal, "session.release", "session", sessRec.SessionID, fmt.Sprintf("serial=%s", sessRec.Serial))
		s.stopAgentSession(ctrlSender, sessRec.SessionID, "released_by_user")
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"released": released,
	})
}

// --- Frontend WebSockets (/api/v1/events & /api/v1/sessions/{sessionId}/stream) ---

type snapshotWireEvent struct {
	Type      hub.HubEventType          `json:"type"`
	Timestamp int64                     `json:"ts"`
	Devices   []protocol.DeviceSnapshot `json:"devices"`
}

func (s *Server) handleEventsWS(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.authenticateViewerWS(w, r)
	if !ok {
		return
	}

	baseCtx, leaveWS, wsOK := s.enterWS(r.Context())
	if !wsOK {
		writeError(w, http.StatusServiceUnavailable, "server is shutting down")
		return
	}
	defer leaveWS()

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer conn.CloseNow()

	// Subscribe BEFORE snapshotting devices so zero intermediate events can be lost.
	evCh, unsub := s.hub.SubscribeEvents()
	defer unsub()

	wsCtx, wsCancel := context.WithCancel(baseCtx)
	defer wsCancel()

	// Drain incoming frames so coder/websocket processes Pong frames and detects client closure promptly.
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer wsCancel()
		for {
			if _, _, rErr := conn.Read(wsCtx); rErr != nil {
				return
			}
		}
	}()
	defer wg.Wait()

	initDevs := s.hub.ListDevices(principal.WorkspaceID)
	if initDevs == nil {
		initDevs = []protocol.DeviceSnapshot{}
	}
	if err := writeWSJSON(wsCtx, conn, snapshotWireEvent{
		Type:      hub.EventDevicesSnapshot,
		Timestamp: time.Now().UnixMilli(),
		Devices:   initDevs,
	}); err != nil {
		return
	}

	ticker := time.NewTicker(s.wsPingInterval)
	defer ticker.Stop()

	for {
		select {
		case <-wsCtx.Done():
			return

		case <-ticker.C:
			if err := pingWS(wsCtx, conn, s.wsPingInterval); err != nil {
				return
			}

		case ev := <-evCh:
			if ev.Type == hub.EventDevicesSnapshot {
				devs := filterWorkspaceDevices(ev.Devices, principal.WorkspaceID)
				if err := writeWSJSON(wsCtx, conn, snapshotWireEvent{
					Type:      hub.EventDevicesSnapshot,
					Timestamp: ev.Timestamp,
					Devices:   devs,
				}); err != nil {
					return
				}
				continue
			}

			if ev.Device != nil && principal.WorkspaceID != "" && ev.Device.WorkspaceID != "" && ev.Device.WorkspaceID != principal.WorkspaceID {
				continue
			}
			if err := writeWSJSON(wsCtx, conn, ev); err != nil {
				return
			}
		}
	}
}

type viewerTrackingPipe struct {
	protocol.StreamPipe
	hub       *hub.Hub
	sessionID string
	lastTouch atomic.Int64
}

func (p *viewerTrackingPipe) touchThrottled() {
	now := time.Now().UnixMilli()
	prev := p.lastTouch.Load()
	if now-prev >= 1000 && p.lastTouch.CompareAndSwap(prev, now) {
		p.hub.TouchLease(p.sessionID)
	}
}

func (p *viewerTrackingPipe) SendBinaryFrame(ctx context.Context, frame []byte) error {
	if err := p.StreamPipe.SendBinaryFrame(ctx, frame); err != nil {
		return err
	}
	p.touchThrottled()
	return nil
}

func (p *viewerTrackingPipe) RecvBinaryFrame(ctx context.Context) ([]byte, error) {
	raw, err := p.StreamPipe.RecvBinaryFrame(ctx)
	if err != nil {
		return nil, err
	}
	p.touchThrottled()
	return raw, nil
}

func (s *Server) handleViewerStreamWS(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.authenticateViewerWS(w, r)
	if !ok {
		return
	}
	if !ee.CheckPermission(principal.Role, ee.PermDeviceControl) {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error": "forbidden: device.control permission required for interactive stream",
			"code":  "RBAC_FORBIDDEN",
		})
		return
	}

	sessionID := strings.TrimSpace(r.PathValue("sessionId"))
	if sessionID == "" {
		writeError(w, http.StatusBadRequest, "sessionId is required")
		return
	}

	sessRec, exists := s.hub.GetSession(sessionID)
	if !exists {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}

	sameWorkspace := sessRec.WorkspaceID == "" || principal.WorkspaceID == "" || sessRec.WorkspaceID == principal.WorkspaceID
	if !sameWorkspace && !ee.IsSystemAdminRole(principal.Role) {
		writeError(w, http.StatusForbidden, "forbidden: session belongs to another workspace")
		return
	}

	isOwner := principal.UserID != "" && principal.UserID == sessRec.OwnerUserID
	isAdmin := ee.IsWorkspaceAdminRole(principal.Role)
	if !isOwner && !isAdmin {
		writeError(w, http.StatusForbidden, "forbidden: session belongs to another user")
		return
	}

	relaySess, exists := s.relay.GetSession(sessionID)
	if !exists {
		writeError(w, http.StatusNotFound, "relay stream not found")
		return
	}

	wsCtx, leaveWS, wsOK := s.enterWS(r.Context())
	if !wsOK {
		writeError(w, http.StatusServiceUnavailable, "server is shutting down")
		return
	}
	defer leaveWS()

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}

	wsPipe := relay.NewWSStreamPipe(sessionID, conn, s.wsPingInterval)
	trackedPipe := &viewerTrackingPipe{
		StreamPipe: wsPipe,
		hub:        s.hub,
		sessionID:  sessionID,
	}
	trackedPipe.lastTouch.Store(time.Now().UnixMilli())

	s.hub.SetViewerAttached(sessionID, true)
	s.hub.TouchLease(sessionID)

	_ = relaySess.AttachViewer(wsCtx, trackedPipe)
	_ = trackedPipe.Close()

	// Automatically release the exclusive lease via CAS and stop Scrcpy on the Agent ONLY when
	// no active viewers remain (protects React 19 <StrictMode> brief double-mount and secondary admin observers).
	if relaySess.ViewerCount() == 0 {
		released, relSess := s.hub.ReleaseLease(sessRec.Serial, sessRec.LeaseID)
		if released {
			if s.webrtc != nil {
				s.webrtc.CloseSession(sessionID)
			}
			s.relay.CloseSession(sessionID)
			s.settleSessionDeviceUsage(relSess.WorkspaceID, relSess.SessionID, relSess.AcquiredAt)
			if ctrlSender, agOK := s.hub.AgentControlSender(sessRec.AgentID); agOK {
				s.stopAgentSession(ctrlSender, sessionID, "viewer_ws_closed")
			}
		}
	}
}

// --- Distributed Agent WebSockets (/api/v1/agent/control & /api/v1/agent/stream/{sessionId}) ---

type agentControlSession struct {
	conn       *websocket.Conn
	ackTimeout time.Duration
	ctx        context.Context
	cancel     context.CancelFunc
	doneCh     chan struct{}
	closeOnce  sync.Once
	writeMu    sync.Mutex

	pendingMu sync.Mutex
	pending   map[string]chan protocol.ControlAckPayload
}

func newAgentControlSession(parentCtx context.Context, conn *websocket.Conn, ackTimeout time.Duration) *agentControlSession {
	ctx, cancel := context.WithCancel(parentCtx)
	return &agentControlSession{
		conn:       conn,
		ackTimeout: ackTimeout,
		ctx:        ctx,
		cancel:     cancel,
		doneCh:     make(chan struct{}),
		pending:    make(map[string]chan protocol.ControlAckPayload),
	}
}

func (a *agentControlSession) close() {
	a.closeOnce.Do(func() {
		a.cancel()
		close(a.doneCh)
		_ = a.conn.Close(websocket.StatusNormalClosure, "")
	})
}

func (a *agentControlSession) sendControl(ctx context.Context, env protocol.ControlEnvelope) (protocol.ControlAckPayload, error) {
	if strings.TrimSpace(env.ReqID) == "" {
		id, err := randomHexID("req_", 8)
		if err != nil {
			return protocol.ControlAckPayload{OK: false, Error: err.Error()}, err
		}
		env.ReqID = id
	}

	ackCh := make(chan protocol.ControlAckPayload, 1)
	a.pendingMu.Lock()
	select {
	case <-a.doneCh:
		a.pendingMu.Unlock()
		err := errors.New("httpapi: agent control websocket closed")
		return protocol.ControlAckPayload{OK: false, Error: err.Error()}, err
	case <-a.ctx.Done():
		a.pendingMu.Unlock()
		err := errors.New("httpapi: agent control websocket shutting down")
		return protocol.ControlAckPayload{OK: false, Error: err.Error()}, err
	default:
		a.pending[env.ReqID] = ackCh
	}
	a.pendingMu.Unlock()

	defer func() {
		a.pendingMu.Lock()
		delete(a.pending, env.ReqID)
		a.pendingMu.Unlock()
	}()

	raw, err := json.Marshal(env)
	if err != nil {
		return protocol.ControlAckPayload{OK: false, Error: err.Error()}, err
	}

	waitCtx := ctx
	var waitCancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		waitCtx, waitCancel = context.WithTimeout(ctx, a.ackTimeout)
		defer waitCancel()
	}

	a.writeMu.Lock()
	writeErr := a.conn.Write(waitCtx, websocket.MessageText, raw)
	a.writeMu.Unlock()
	if writeErr != nil {
		return protocol.ControlAckPayload{OK: false, Error: writeErr.Error()}, writeErr
	}

	select {
	case ack := <-ackCh:
		return ack, nil
	case <-a.doneCh:
		err := errors.New("httpapi: agent control websocket disconnected while awaiting ack")
		return protocol.ControlAckPayload{OK: false, Error: err.Error()}, err
	case <-a.ctx.Done():
		err := errors.New("httpapi: agent control websocket shut down while awaiting ack")
		return protocol.ControlAckPayload{OK: false, Error: err.Error()}, err
	case <-waitCtx.Done():
		err := fmt.Errorf("httpapi: agent control ack timed out: %w", waitCtx.Err())
		return protocol.ControlAckPayload{OK: false, Error: err.Error()}, err
	}
}

func (a *agentControlSession) deliverAck(env protocol.ControlEnvelope) {
	if strings.TrimSpace(env.ReqID) == "" {
		return
	}
	pl, err := protocol.DecodeControlPayload[protocol.ControlAckPayload](env)
	if err != nil {
		pl = protocol.ControlAckPayload{OK: false, Error: err.Error()}
	}
	a.pendingMu.Lock()
	ch, ok := a.pending[env.ReqID]
	a.pendingMu.Unlock()
	if ok {
		select {
		case ch <- pl:
		default:
		}
	}
}

func (s *Server) handleAgentControlWS(w http.ResponseWriter, r *http.Request) {
	if !s.requireAgentToken(w, r) {
		return
	}

	wsCtx, leaveWS, wsOK := s.enterWS(r.Context())
	if !wsOK {
		writeError(w, http.StatusServiceUnavailable, "server is shutting down")
		return
	}
	defer leaveWS()

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	conn.SetReadLimit(maxAgentControlWSBytes)

	ac := newAgentControlSession(wsCtx, conn, s.agentAckTimeout)

	var (
		registeredAgentID string
		registeredConnGen uint64
		pingWG            sync.WaitGroup
	)

	pingWG.Add(1)
	go func() {
		defer pingWG.Done()
		ticker := time.NewTicker(s.wsPingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ac.ctx.Done():
				return
			case <-ticker.C:
				if err := pingWS(ac.ctx, conn, s.wsPingInterval); err != nil {
					ac.close()
					return
				}
			}
		}
	}()

	defer func() {
		ac.close()
		pingWG.Wait()
		if registeredAgentID != "" && registeredConnGen != 0 {
			s.hub.UnregisterAgent(context.Background(), registeredAgentID, registeredConnGen)
		}
	}()

	for {
		_, data, readErr := conn.Read(ac.ctx)
		if readErr != nil {
			return
		}

		var env protocol.ControlEnvelope
		if err := json.Unmarshal(data, &env); err != nil {
			continue
		}

		switch env.Type {
		case protocol.CtrlAck:
			ac.deliverAck(env)

		case protocol.CtrlAgentRegister:
			pl, err := protocol.DecodeControlPayload[protocol.AgentRegisterPayload](env)
			if err != nil {
				continue
			}
			gen, err := s.hub.RegisterAgent(ac.ctx, pl.Agent, pl.Devices, ac.sendControl)
			if err != nil {
				continue
			}
			if registeredAgentID != "" && registeredAgentID != pl.Agent.ID && registeredConnGen != 0 {
				s.hub.UnregisterAgent(context.Background(), registeredAgentID, registeredConnGen)
			}
			registeredAgentID = strings.TrimSpace(pl.Agent.ID)
			registeredConnGen = gen

		case protocol.CtrlAgentHeartbeat:
			pl, err := protocol.DecodeControlPayload[protocol.AgentHeartbeatPayload](env)
			if err != nil {
				continue
			}
			id := strings.TrimSpace(pl.AgentID)
			if id == "" {
				id = registeredAgentID
			}
			s.hub.HeartbeatAgent(ac.ctx, id)

		case protocol.CtrlDeviceUpsert:
			snap, err := protocol.DecodeControlPayload[protocol.DeviceSnapshot](env)
			if err != nil {
				continue
			}
			id := strings.TrimSpace(snap.AgentID)
			if id == "" {
				id = registeredAgentID
			}
			_, _ = s.hub.UpsertDevice(ac.ctx, id, snap)

		case protocol.CtrlDeviceOffline:
			pl, err := protocol.DecodeControlPayload[protocol.DeviceOfflinePayload](env)
			if err != nil {
				continue
			}
			id := strings.TrimSpace(pl.AgentID)
			if id == "" {
				id = registeredAgentID
			}
			s.hub.MarkDeviceOffline(ac.ctx, id, pl.Serial)

		case protocol.CtrlSessionStopped:
			pl, err := protocol.DecodeControlPayload[protocol.SessionStoppedPayload](env)
			if err != nil {
				continue
			}
			s.hub.HandleAgentSessionStopped(pl.SessionID, pl.Serial, pl.ErrMsg)
			if s.webrtc != nil {
				s.webrtc.CloseSession(pl.SessionID)
			}
			s.relay.CloseSession(pl.SessionID)
		}
	}
}

func (s *Server) handleAgentStreamWS(w http.ResponseWriter, r *http.Request) {
	if !s.requireAgentToken(w, r) {
		return
	}

	sessionID := strings.TrimSpace(r.PathValue("sessionId"))
	if sessionID == "" {
		writeError(w, http.StatusBadRequest, "sessionId is required")
		return
	}

	isRaw := relay.IsRawStreamID(sessionID)
	if isRaw {
		if _, rawExists := s.relay.GetRawStream(sessionID); !rawExists {
			writeError(w, http.StatusNotFound, "raw stream not found")
			return
		}
	} else {
		_, relayExists := s.relay.GetSession(sessionID)
		_, hubExists := s.hub.GetSession(sessionID)
		if !relayExists && !hubExists {
			writeError(w, http.StatusNotFound, "session not found")
			return
		}
	}

	wsCtx, leaveWS, wsOK := s.enterWS(r.Context())
	if !wsOK {
		writeError(w, http.StatusServiceUnavailable, "server is shutting down")
		return
	}
	defer leaveWS()

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	var pipe protocol.StreamPipe
	if isRaw {
		pipe = relay.NewRawWSStreamPipe(sessionID, conn, s.wsPingInterval)
	} else {
		pipe = relay.NewWSStreamPipe(sessionID, conn, s.wsPingInterval)
	}
	defer pipe.Close()

	_ = s.relay.ServeAgentStream(wsCtx, sessionID, pipe)
}

// --- Static SPA Handler ---

func (s *Server) serveSPA(w http.ResponseWriter, r *http.Request) {
	s.webMu.RLock()
	webFS := s.webFS
	s.webMu.RUnlock()

	if webFS == nil {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	cleanRel := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if cleanRel != "" {
		if info, err := fs.Stat(webFS, cleanRel); err == nil && !info.IsDir() {
			http.FileServerFS(webFS).ServeHTTP(w, r)
			return
		}
	}

	indexBytes, err := fs.ReadFile(webFS, "index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(indexBytes))
}

// --- Auth, WebSocket & JSON Helpers ---

func (s *Server) requireAuth(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	rawPrincipal, err := s.auth.AuthenticateRequest(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return auth.Principal{}, false
	}
	return s.resolveAndAuthorizePrincipal(w, r, rawPrincipal)
}

func (s *Server) requireAgentToken(w http.ResponseWriter, r *http.Request) bool {
	tok, ok := bearerTokenFromHeader(r)
	if !ok || !s.auth.VerifyAgentToken(tok) {
		writeError(w, http.StatusUnauthorized, "invalid agent bearer token")
		return false
	}
	return true
}

func (s *Server) authenticateViewerWS(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	hasTicket := r.URL != nil && strings.TrimSpace(r.URL.Query().Get("ticket")) != ""
	_, hasBearer := bearerTokenFromHeader(r)

	// Enforce strict same-origin / loopback Origin check BEFORE authenticating whenever relying on ambient
	// browser credentials (no single-use ticket and no explicit Bearer token), regardless of auth mode,
	// protecting both ModeServer CSWSH and ModeLocal reverse-proxy misconfigurations.
	if !hasTicket && !hasBearer {
		reqSecure := r != nil && r.TLS != nil
		if !reqSecure && s.auth != nil {
			if c := s.auth.ClearSessionCookie(r); c != nil && c.Secure {
				reqSecure = true
			}
		}
		if !isSameOrLoopbackOriginWithSecure(r, reqSecure) {
			writeError(w, http.StatusForbidden, "cross-origin cookie websocket upgrade forbidden; use /api/v1/auth/ws-ticket")
			return auth.Principal{}, false
		}
	}

	rawPrincipal, err := s.auth.AuthenticateWSRequest(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return auth.Principal{}, false
	}
	return s.resolveAndAuthorizePrincipal(w, r, rawPrincipal)
}

func isSameOrLoopbackOrigin(r *http.Request) bool {
	return isSameOrLoopbackOriginWithSecure(r, r != nil && r.TLS != nil)
}

func isSameOrLoopbackOriginWithSecure(r *http.Request, reqSecure bool) bool {
	if r == nil {
		return false
	}
	origins := r.Header["Origin"]
	if len(origins) == 0 {
		return true
	}

	reqHost, reqPort, ok := splitHostAndOptionalPort(r.Host)
	if !ok {
		return false
	}
	if reqPort == "" {
		if reqSecure {
			reqPort = "443"
		} else {
			reqPort = "80"
		}
	}

	for _, rawOrigin := range origins {
		u, err := url.Parse(strings.TrimSpace(rawOrigin))
		if err != nil || u.Host == "" {
			return false
		}
		scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
		var defaultOriginPort string
		switch scheme {
		case "http", "ws":
			defaultOriginPort = "80"
		case "https", "wss":
			defaultOriginPort = "443"
		default:
			return false
		}

		originHost, originPort, hostOK := splitHostAndOptionalPort(u.Host)
		if !hostOK {
			return false
		}
		if originPort == "" {
			originPort = defaultOriginPort
		}

		if isLoopbackHost(originHost) && isLoopbackHost(reqHost) {
			continue
		}
		if strings.EqualFold(originHost, reqHost) && originPort == reqPort {
			continue
		}
		return false
	}
	return true
}

func splitHostAndOptionalPort(hostPort string) (string, string, bool) {
	trimmed := strings.TrimSpace(hostPort)
	if trimmed == "" {
		return "", "", false
	}
	if h, p, err := net.SplitHostPort(trimmed); err == nil {
		h = strings.Trim(h, "[]")
		if h == "" || p == "" {
			return "", "", false
		}
		for i := 0; i < len(p); i++ {
			if p[i] < '0' || p[i] > '9' {
				return "", "", false
			}
		}
		return h, p, true
	}
	if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
		inner := strings.TrimSuffix(strings.TrimPrefix(trimmed, "["), "]")
		return inner, "", inner != ""
	}
	if strings.Contains(trimmed, ":") {
		return "", "", false
	}
	return trimmed, "", true
}

func isLoopbackHost(h string) bool {
	h = strings.TrimSpace(h)
	return strings.EqualFold(h, "localhost") || h == "127.0.0.1" || h == "::1"
}

func bearerTokenFromHeader(r *http.Request) (string, bool) {
	if r == nil {
		return "", false
	}
	hdr := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(hdr) <= 7 || !strings.EqualFold(hdr[:7], "Bearer ") {
		return "", false
	}
	tok := strings.TrimSpace(hdr[7:])
	return tok, tok != ""
}

func filterWorkspaceDevices(devs []protocol.DeviceSnapshot, workspaceID string) []protocol.DeviceSnapshot {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		if devs == nil {
			return []protocol.DeviceSnapshot{}
		}
		return devs
	}
	out := make([]protocol.DeviceSnapshot, 0, len(devs))
	for _, d := range devs {
		if d.WorkspaceID == "" || d.WorkspaceID == workspaceID {
			out = append(out, d)
		}
	}
	return out
}

func writeWSJSON(ctx context.Context, conn *websocket.Conn, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	wCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return conn.Write(wCtx, websocket.MessageText, raw)
}

func pingWS(ctx context.Context, conn *websocket.Conn, interval time.Duration) error {
	timeout := 10 * time.Second
	if interval > 0 && interval < timeout {
		timeout = interval * 2
	}
	pCtx, cancel := context.WithTimeout(ctx, timeout)
	err := conn.Ping(pCtx)
	cancel()
	if err != nil && ctx.Err() == nil {
		_ = conn.CloseNow()
	}
	return err
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	if r.Body == nil {
		return errors.New("request body must not be empty")
	}
	limited := http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	dec := json.NewDecoder(limited)
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("request body must not be empty")
		}
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{
		"error": msg,
	})
}

func randomHexID(prefix string, numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(buf), nil
}
