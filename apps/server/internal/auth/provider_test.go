package auth

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
	"golang.org/x/crypto/bcrypt"
)

func newTestSQLiteStore(t *testing.T) *store.SQLiteStore {
	t.Helper()
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "auth-test.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestContextPrincipalRoundTrip(t *testing.T) {
	if _, ok := PrincipalFromContext(context.Background()); ok {
		t.Fatal("expected empty context to have no Principal")
	}
	want := Principal{
		UserID:      "u1",
		Username:    "alice",
		Role:        "admin",
		WorkspaceID: protocol.DefaultWorkspaceID,
	}
	ctx := ContextWithPrincipal(context.Background(), want)
	got, ok := PrincipalFromContext(ctx)
	if !ok || got != want {
		t.Fatalf("PrincipalFromContext = (%+v, %v), want (%+v, true)", got, ok, want)
	}
}

func TestDefaultProvider_ModeLocal_LoopbackAndAntiProxyBypass(t *testing.T) {
	ctx := context.Background()
	st := newTestSQLiteStore(t)

	prov, err := NewDefaultProvider(ctx, Config{
		Store:      st,
		Mode:       ModeLocal,
		BcryptCost: bcrypt.MinCost,
	})
	if err != nil {
		t.Fatalf("NewDefaultProvider: %v", err)
	}

	// 1. Direct IPv4 loopback succeeds
	reqOK := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/v1/devices", nil)
	reqOK.RemoteAddr = "127.0.0.1:54123"
	reqOK.Host = "127.0.0.1:8080"

	p, err := prov.AuthenticateRequest(reqOK)
	if err != nil {
		t.Fatalf("direct IPv4 loopback rejected: %v", err)
	}
	if p.UserID != "local" || p.Username != "Local Developer" || p.Role != "admin" || p.WorkspaceID != "default" {
		t.Fatalf("unexpected loopback principal: %+v", p)
	}

	status, err := prov.AuthModeStatus(ctx, reqOK)
	if err != nil {
		t.Fatalf("AuthModeStatus: %v", err)
	}
	if status.Mode != "loopback" || !status.Authenticated || status.User == nil || status.User.UserID != "local" {
		t.Fatalf("unexpected loopback AuthModeStatus: %+v", status)
	}

	// 2. Direct IPv6 loopback with localhost Origin succeeds
	reqV6 := httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/v1/devices", nil)
	reqV6.RemoteAddr = "[::1]:54124"
	reqV6.Host = "localhost:8080"
	reqV6.Header.Set("Origin", "http://localhost:5173")
	if _, err := prov.AuthenticateRequest(reqV6); err != nil {
		t.Fatalf("direct IPv6 loopback with localhost origin rejected: %v", err)
	}

	// 3. Anti-proxy-bypass iron rules: ALL of these MUST reject auto-login!
	cases := []struct {
		name   string
		mutate func(r *http.Request)
	}{
		{
			name: "x_forwarded_for_present",
			mutate: func(r *http.Request) {
				r.Header.Set("X-Forwarded-For", "203.0.113.5")
			},
		},
		{
			name: "x_forwarded_host_present",
			mutate: func(r *http.Request) {
				r.Header.Set("X-Forwarded-Host", "aerotest.example.com")
			},
		},
		{
			name: "x_forwarded_proto_present",
			mutate: func(r *http.Request) {
				r.Header.Set("X-Forwarded-Proto", "https")
			},
		},
		{
			name: "rfc7239_forwarded_present",
			mutate: func(r *http.Request) {
				r.Header.Set("Forwarded", "for=203.0.113.5;proto=http")
			},
		},
		{
			name: "evil_origin_header",
			mutate: func(r *http.Request) {
				r.Header.Set("Origin", "http://evil.example")
			},
		},
		{
			name: "null_origin_header",
			mutate: func(r *http.Request) {
				r.Header.Set("Origin", "null")
			},
		},
		{
			name: "non_loopback_host_header",
			mutate: func(r *http.Request) {
				r.Host = "192.168.1.20:8080"
			},
		},
		{
			name: "non_loopback_remote_addr",
			mutate: func(r *http.Request) {
				r.RemoteAddr = "192.168.1.55:60123"
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/v1/devices", nil)
			r.RemoteAddr = "127.0.0.1:54125"
			r.Host = "localhost:8080"
			tc.mutate(r)

			if gotP, err := prov.AuthenticateRequest(r); !errors.Is(err, ErrUnauthorized) {
				t.Fatalf("expected ErrUnauthorized for %s, got principal=%+v err=%v", tc.name, gotP, err)
			}

			stResp, err := prov.AuthModeStatus(ctx, r)
			if err != nil {
				t.Fatalf("AuthModeStatus(%s): %v", tc.name, err)
			}
			if stResp.Mode != "password" || stResp.Authenticated {
				t.Fatalf("expected Mode=password Authenticated=false on proxied/remote request, got %+v", stResp)
			}
		})
	}

	// 4. Proxied request in ModeLocal still succeeds when carrying valid JWT!
	if _, err := prov.SetupAdmin(ctx, "lanadmin", "LanSecret123!"); err != nil {
		t.Fatalf("SetupAdmin: %v", err)
	}
	jwtTok, _, err := prov.Login(ctx, "lanadmin", "LanSecret123!")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	proxiedWithToken := httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/v1/devices", nil)
	proxiedWithToken.RemoteAddr = "127.0.0.1:54126"
	proxiedWithToken.Host = "localhost:8080"
	proxiedWithToken.Header.Set("X-Forwarded-For", "203.0.113.5")
	proxiedWithToken.Header.Set("Authorization", "Bearer "+jwtTok)

	authedP, err := prov.AuthenticateRequest(proxiedWithToken)
	if err != nil || authedP.Username != "lanadmin" {
		t.Fatalf("expected proxied request with valid Bearer JWT to authenticate, got %+v, err=%v", authedP, err)
	}
}

func TestDefaultProvider_ModeServer_SetupRaceLoginJWTAndPersistence(t *testing.T) {
	ctx := context.Background()
	st := newTestSQLiteStore(t)

	nowMu := sync.Mutex{}
	currentNow := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return currentNow
	}
	advanceClock := func(d time.Duration) {
		nowMu.Lock()
		currentNow = currentNow.Add(d)
		nowMu.Unlock()
	}

	prov, err := NewDefaultProvider(ctx, Config{
		Store:      st,
		Mode:       ModeServer,
		Now:        clock,
		BcryptCost: bcrypt.MinCost,
	})
	if err != nil {
		t.Fatalf("NewDefaultProvider: %v", err)
	}

	// 1. Even clean 127.0.0.1 loopback request MUST require auth in ModeServer!
	localReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/v1/devices", nil)
	localReq.RemoteAddr = "127.0.0.1:55555"
	localReq.Host = "127.0.0.1:8080"
	if _, err := prov.AuthenticateRequest(localReq); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("ModeServer must reject unauthenticated loopback request, got %v", err)
	}

	modeBefore, err := prov.AuthModeStatus(ctx, localReq)
	if err != nil {
		t.Fatalf("AuthModeStatus before setup: %v", err)
	}
	if modeBefore.Mode != "password" || !modeBefore.SetupRequired || modeBefore.Authenticated {
		t.Fatalf("unexpected pre-setup AuthModeStatus: %+v", modeBefore)
	}

	// 2. Concurrent double-setup race test: exactly 1 succeeds
	var (
		wg       sync.WaitGroup
		winCount atomic.Int32
		dupCount atomic.Int32
	)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := prov.SetupAdmin(ctx, "rootadmin", "AdminPass#2026")
			if err == nil {
				winCount.Add(1)
			} else if errors.Is(err, ErrSetupAlreadyCompleted) {
				dupCount.Add(1)
			} else {
				t.Errorf("unexpected SetupAdmin error: %v", err)
			}
		}()
	}
	wg.Wait()
	if winCount.Load() != 1 || dupCount.Load() != 7 {
		t.Fatalf("SetupAdmin race: wins=%d dups=%d, want 1 win and 7 ErrSetupAlreadyCompleted", winCount.Load(), dupCount.Load())
	}

	modeAfter, err := prov.AuthModeStatus(ctx, localReq)
	if err != nil {
		t.Fatalf("AuthModeStatus after setup: %v", err)
	}
	if modeAfter.SetupRequired || modeAfter.Authenticated {
		t.Fatalf("unexpected post-setup unauthed AuthModeStatus: %+v", modeAfter)
	}

	// 3. Login validation & JWT verification (Bearer + Cookie)
	if _, _, err := prov.Login(ctx, "rootadmin", "wrong-password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials, got %v", err)
	}
	token, principal, err := prov.Login(ctx, "rootadmin", "AdminPass#2026")
	if err != nil {
		t.Fatalf("Login() error: %v", err)
	}
	if principal.Username != "rootadmin" || principal.Role != "admin" || principal.WorkspaceID != "default" {
		t.Fatalf("unexpected Login principal: %+v", principal)
	}

	// Authenticate via Cookie
	cookieReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.10:8080/api/v1/devices", nil)
	cookieReq.AddCookie(BuildSessionCookie(cookieReq, token, nil))
	gotCookieP, err := prov.AuthenticateRequest(cookieReq)
	if err != nil || gotCookieP != principal {
		t.Fatalf("cookie auth failed: got %+v, err=%v", gotCookieP, err)
	}

	// Reject tampered signature & alg:none
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("expected 3-part JWT, got %q", token)
	}
	tampered := parts[0] + "." + parts[1] + ".invalidsig"
	badReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/v1/devices", nil)
	badReq.Header.Set("Authorization", "Bearer "+tampered)
	if _, err := prov.AuthenticateRequest(badReq); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected tampered JWT to be rejected, got %v", err)
	}

	noneHdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	noneTok := noneHdr + "." + parts[1] + "."
	noneReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/v1/devices", nil)
	noneReq.Header.Set("Authorization", "Bearer "+noneTok)
	if _, err := prov.AuthenticateRequest(noneReq); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected alg=none JWT to be rejected, got %v", err)
	}

	// 4. Restarting DefaultProvider against same Store preserves auto-generated jwt_secret & agent_token
	origAgentToken := prov.AgentToken()
	restarted, err := NewDefaultProvider(ctx, Config{
		Store: st,
		Mode:  ModeServer,
		Now:   clock,
	})
	if err != nil {
		t.Fatalf("restart NewDefaultProvider: %v", err)
	}
	if restarted.AgentToken() != origAgentToken {
		t.Fatalf("persisted AgentToken mismatch across restart: got %q, want %q", restarted.AgentToken(), origAgentToken)
	}
	if _, err := restarted.AuthenticateRequest(cookieReq); err != nil {
		t.Fatalf("persisted JWTSecret failed to validate existing token across restart: %v", err)
	}

	// 5. Advance clock past 24h expiry -> JWT rejected
	advanceClock(24*time.Hour + time.Minute)
	if _, err := restarted.AuthenticateRequest(cookieReq); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected expired JWT (>24h) to be rejected, got %v", err)
	}
}

func TestDefaultProvider_EnvBootstrapCookieSecurityWSTicketAndAgentToken(t *testing.T) {
	ctx := context.Background()
	st := newTestSQLiteStore(t)

	t.Setenv("AEROTEST_ADMIN_USER", "opsadmin")
	t.Setenv("AEROTEST_ADMIN_PASSWORD", "OpsBoot#99")
	t.Setenv("AEROTEST_AGENT_TOKEN", "agt_fixed_cluster_secret")

	nowMu := sync.Mutex{}
	currentNow := time.Now()
	clock := func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return currentNow
	}
	advanceClock := func(d time.Duration) {
		nowMu.Lock()
		currentNow = currentNow.Add(d)
		nowMu.Unlock()
	}

	prov, err := NewDefaultProvider(ctx, Config{
		Store:      st,
		Mode:       ModeServer,
		Now:        clock,
		BcryptCost: bcrypt.MinCost,
	})
	if err != nil {
		t.Fatalf("NewDefaultProvider env bootstrap: %v", err)
	}

	// Verify env bootstrap created admin account
	tok, principal, err := prov.Login(ctx, "opsadmin", "OpsBoot#99")
	if err != nil {
		t.Fatalf("Login with env-bootstrapped admin failed: %v", err)
	}
	_ = tok

	// Verify BuildSessionCookie Secure attribute logic
	trusted := []string{"127.0.0.1", "10.0.0.0/8"}

	// (a) LAN HTTP -> Secure: false
	lanReq := httptest.NewRequest(http.MethodPost, "http://192.168.1.20:8080/api/v1/auth/login", nil)
	lanReq.RemoteAddr = "192.168.1.88:50001"
	if c := BuildSessionCookie(lanReq, "jwt1", trusted); c.Secure || !c.HttpOnly || c.Name != SessionCookieName {
		t.Fatalf("LAN HTTP cookie should have Secure=false HttpOnly=true, got %+v", c)
	}

	// (b) Untrusted client spoofing X-Forwarded-Proto: https -> Secure: false
	spoofReq := httptest.NewRequest(http.MethodPost, "http://192.168.1.20:8080/api/v1/auth/login", nil)
	spoofReq.RemoteAddr = "192.168.1.88:50002"
	spoofReq.Header.Set("X-Forwarded-Proto", "https")
	if c := BuildSessionCookie(spoofReq, "jwt1", trusted); c.Secure {
		t.Fatalf("untrusted proxy X-Forwarded-Proto must NOT set Secure=true")
	}

	// (c) Trusted proxy sending X-Forwarded-Proto: https -> Secure: true
	proxyReq := httptest.NewRequest(http.MethodPost, "http://10.2.3.4:8080/api/v1/auth/login", nil)
	proxyReq.RemoteAddr = "10.0.5.12:41234"
	proxyReq.Header.Set("X-Forwarded-Proto", "https")
	if c := BuildSessionCookie(proxyReq, "jwt1", trusted); !c.Secure {
		t.Fatalf("trusted proxy X-Forwarded-Proto=https must set Secure=true")
	}

	// (d) Direct TLS -> Secure: true
	tlsReq := httptest.NewRequest(http.MethodPost, "https://aerotest.internal/api/v1/auth/login", nil)
	tlsReq.RemoteAddr = "192.168.1.88:50003"
	tlsReq.TLS = &tls.ConnectionState{}
	if c := BuildSessionCookie(tlsReq, "jwt1", nil); !c.Secure {
		t.Fatalf("native TLS request must set Secure=true")
	}

	// Verify 30s single-use WS ticket atomic consumption
	ticket, err := prov.IssueWSTicket(principal)
	if err != nil || len(ticket) < 32 {
		t.Fatalf("IssueWSTicket() = %q, err=%v", ticket, err)
	}

	var (
		wg      sync.WaitGroup
		success atomic.Int32
	)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			gotP, err := prov.ConsumeWSTicket(ticket)
			if err == nil && gotP == principal {
				success.Add(1)
			}
		}()
	}
	wg.Wait()
	if success.Load() != 1 {
		t.Fatalf("concurrent ConsumeWSTicket succeeded %d times, want exactly 1", success.Load())
	}
	if _, err := prov.ConsumeWSTicket(ticket); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("second ConsumeWSTicket = %v, want ErrUnauthorized", err)
	}

	// Verify WS ticket TTL expiry (30s)
	expTicket, err := prov.IssueWSTicket(principal)
	if err != nil {
		t.Fatalf("IssueWSTicket(exp): %v", err)
	}
	advanceClock(31 * time.Second)
	if _, err := prov.ConsumeWSTicket(expTicket); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expired WS ticket should fail with ErrUnauthorized, got %v", err)
	}

	// Verify AuthenticateWSRequest consumes ?ticket= query param
	wsTicket, _ := prov.IssueWSTicket(principal)
	wsReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.20:8080/api/v1/events?ticket="+wsTicket, nil)
	wsReq.RemoteAddr = "192.168.1.88:51111"
	wsP, err := prov.AuthenticateWSRequest(wsReq)
	if err != nil || wsP != principal {
		t.Fatalf("AuthenticateWSRequest(?ticket=) = %+v, err=%v", wsP, err)
	}
	if _, err := prov.AuthenticateWSRequest(wsReq); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("replayed ?ticket= WS request should fail, got %v", err)
	}

	// Verify constant-time AgentToken check
	if !prov.VerifyAgentToken("agt_fixed_cluster_secret") {
		t.Fatal("VerifyAgentToken rejected valid token")
	}
	if prov.VerifyAgentToken("agt_fixed_cluster_secreX") || prov.VerifyAgentToken("") || prov.VerifyAgentToken("short") {
		t.Fatal("VerifyAgentToken accepted invalid token")
	}
}
