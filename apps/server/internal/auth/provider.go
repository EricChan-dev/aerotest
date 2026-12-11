package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
	"golang.org/x/crypto/bcrypt"
)

type Mode string

const (
	ModeLocal  Mode = "local"
	ModeServer Mode = "server"

	SessionCookieName       = "aerotest_session"
	DefaultSessionTTL       = 24 * time.Hour
	DefaultWSTicketTTL      = 30 * time.Second
	MaxOutstandingWSTickets = 4096

	settingJWTSecret  = "auth.jwt_secret"
	settingAgentToken = "auth.agent_token"
)

var (
	ErrUnauthorized          = errors.New("auth: unauthorized")
	ErrInvalidCredentials    = errors.New("auth: invalid username or password")
	ErrSetupAlreadyCompleted = errors.New("auth: initial admin setup already completed")
	ErrInvalidInput          = errors.New("auth: username and password must not be empty")
)

// Principal represents an authenticated user identity injected into request context.
type Principal struct {
	UserID      string `json:"id"`
	Username    string `json:"name"`
	Role        string `json:"role"`
	WorkspaceID string `json:"workspaceId"`
}

type principalContextKey struct{}

// ContextWithPrincipal returns a derived context carrying p.
func ContextWithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalContextKey{}, p)
}

// PrincipalFromContext extracts Principal from ctx if present.
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	if ctx == nil {
		return Principal{}, false
	}
	p, ok := ctx.Value(principalContextKey{}).(Principal)
	return p, ok
}

// AuthModeStatus matches @aerotest/protocol AuthModeResponse JSON contract for GET /api/v1/auth/mode.
type AuthModeStatus struct {
	Mode          string     `json:"mode"` // "loopback" | "password"
	SetupRequired bool       `json:"setupRequired,omitempty"`
	Authenticated bool       `json:"authenticated"`
	User          *Principal `json:"user,omitempty"`
}

// AuthProvider is the Open Core authentication & session extension boundary.
// Community edition uses DefaultProvider; Enterprise edition can swap in SSO / RBAC / multi-tenant workspaces.
type AuthProvider interface {
	Mode() Mode
	AuthModeStatus(ctx context.Context, r *http.Request) (AuthModeStatus, error)
	SetupAdmin(ctx context.Context, username, password string) (Principal, error)
	Login(ctx context.Context, username, password string) (token string, principal Principal, err error)
	IssueToken(principal Principal) (string, error)
	AuthenticateRequest(r *http.Request) (Principal, error)
	AuthenticateWSRequest(r *http.Request) (Principal, error)
	IssueWSTicket(principal Principal) (string, error)
	ConsumeWSTicket(ticket string) (Principal, error)
	VerifyAgentToken(token string) bool
	AgentToken() string
	BuildSessionCookie(r *http.Request, token string) *http.Cookie
	ClearSessionCookie(r *http.Request) *http.Cookie
}

// Config configures DefaultProvider.
type Config struct {
	Store          store.Store
	Mode           Mode
	JWTSecret      string
	AgentToken     string
	AdminUser      string
	AdminPassword  string
	TrustedProxies []string
	SessionTTL     time.Duration
	WSTicketTTL    time.Duration
	MaxWSTickets   int
	BcryptCost     int
	Now            func() time.Time
}

type wsTicketEntry struct {
	principal Principal
	expiresAt time.Time
	seq       uint64
}

// DefaultProvider implements dual-mode authentication (anti-proxy-bypass loopback vs password/JWT + AgentToken).
type DefaultProvider struct {
	store          store.Store
	mode           Mode
	jwtSecret      []byte
	agentToken     string
	trustedProxies []string
	trustedNets    []*net.IPNet
	sessionTTL     time.Duration
	ticketTTL      time.Duration
	maxTickets     int
	bcryptCost     int
	nowFn          func() time.Time

	setupMu   sync.Mutex
	ticketMu  sync.Mutex
	ticketSeq uint64
	tickets   map[string]wsTicketEntry
}

var _ AuthProvider = (*DefaultProvider)(nil)

var localDeveloperPrincipal = Principal{
	UserID:      "local",
	Username:    "Local Developer",
	Role:        "admin",
	WorkspaceID: protocol.DefaultWorkspaceID,
}

// NewDefaultProvider initializes DefaultProvider, persisting auto-generated secrets and running env admin bootstrap if needed.
func NewDefaultProvider(ctx context.Context, cfg Config) (*DefaultProvider, error) {
	if cfg.Store == nil {
		return nil, errors.New("auth: Config.Store must not be nil")
	}

	mode := cfg.Mode
	if mode == "" {
		mode = ModeLocal
	}
	if mode != ModeLocal && mode != ModeServer {
		return nil, fmt.Errorf("auth: unsupported mode %q", mode)
	}

	sessionTTL := cfg.SessionTTL
	if sessionTTL <= 0 {
		sessionTTL = DefaultSessionTTL
	}
	ticketTTL := cfg.WSTicketTTL
	if ticketTTL <= 0 {
		ticketTTL = DefaultWSTicketTTL
	}
	maxTickets := cfg.MaxWSTickets
	if maxTickets <= 0 {
		maxTickets = MaxOutstandingWSTickets
	}
	bcryptCost := cfg.BcryptCost
	if bcryptCost <= 0 {
		bcryptCost = bcrypt.DefaultCost
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	explicitJWTSecret := strings.TrimSpace(cfg.JWTSecret)
	if explicitJWTSecret == "" {
		explicitJWTSecret = strings.TrimSpace(os.Getenv("AEROTEST_JWT_SECRET"))
	}
	jwtSecret, err := resolveOrPersistSecret(ctx, cfg.Store, settingJWTSecret, explicitJWTSecret, "", 32)
	if err != nil {
		return nil, fmt.Errorf("auth: resolve jwt secret: %w", err)
	}

	explicitAgentToken := strings.TrimSpace(cfg.AgentToken)
	if explicitAgentToken == "" {
		explicitAgentToken = strings.TrimSpace(os.Getenv("AEROTEST_AGENT_TOKEN"))
	}
	agentToken, err := resolveOrPersistSecret(ctx, cfg.Store, settingAgentToken, explicitAgentToken, "agt_", 24)
	if err != nil {
		return nil, fmt.Errorf("auth: resolve agent token: %w", err)
	}

	p := &DefaultProvider{
		store:          cfg.Store,
		mode:           mode,
		jwtSecret:      []byte(jwtSecret),
		agentToken:     agentToken,
		trustedProxies: append([]string(nil), cfg.TrustedProxies...),
		trustedNets:    parseTrustedProxyNets(cfg.TrustedProxies),
		sessionTTL:     sessionTTL,
		ticketTTL:      ticketTTL,
		maxTickets:     maxTickets,
		bcryptCost:     bcryptCost,
		nowFn:          nowFn,
		tickets:        make(map[string]wsTicketEntry),
	}

	adminUser := strings.TrimSpace(cfg.AdminUser)
	if adminUser == "" {
		adminUser = strings.TrimSpace(os.Getenv("AEROTEST_ADMIN_USER"))
	}
	adminPass := cfg.AdminPassword
	if adminPass == "" {
		adminPass = os.Getenv("AEROTEST_ADMIN_PASSWORD")
	}

	if adminUser != "" && adminPass != "" {
		count, err := p.store.CountUsers(ctx)
		if err != nil {
			return nil, fmt.Errorf("auth: check users for env bootstrap: %w", err)
		}
		if count == 0 {
			if _, err := p.SetupAdmin(ctx, adminUser, adminPass); err != nil && !errors.Is(err, ErrSetupAlreadyCompleted) {
				return nil, fmt.Errorf("auth: bootstrap admin from env: %w", err)
			}
		}
	}

	return p, nil
}

func (p *DefaultProvider) Mode() Mode {
	return p.mode
}

func (p *DefaultProvider) AgentToken() string {
	return p.agentToken
}

func (p *DefaultProvider) AuthModeStatus(ctx context.Context, r *http.Request) (AuthModeStatus, error) {
	if p.isDirectLoopbackRequest(r) {
		cp := localDeveloperPrincipal
		return AuthModeStatus{
			Mode:          "loopback",
			Authenticated: true,
			User:          &cp,
		}, nil
	}

	count, err := p.store.CountUsers(ctx)
	if err != nil {
		return AuthModeStatus{}, err
	}
	if count == 0 {
		return AuthModeStatus{
			Mode:          "password",
			SetupRequired: true,
			Authenticated: false,
		}, nil
	}

	if r != nil {
		if principal, authErr := p.authenticateTokenOrCookie(r); authErr == nil {
			return AuthModeStatus{
				Mode:          "password",
				Authenticated: true,
				User:          &principal,
			}, nil
		}
	}

	return AuthModeStatus{
		Mode:          "password",
		Authenticated: false,
	}, nil
}

func (p *DefaultProvider) SetupAdmin(ctx context.Context, username, password string) (Principal, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return Principal{}, ErrInvalidInput
	}

	p.setupMu.Lock()
	defer p.setupMu.Unlock()

	count, err := p.store.CountUsers(ctx)
	if err != nil {
		return Principal{}, err
	}
	if count > 0 {
		return Principal{}, ErrSetupAlreadyCompleted
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), p.bcryptCost)
	if err != nil {
		return Principal{}, fmt.Errorf("auth: hash admin password: %w", err)
	}

	userID, err := randomPrefixedHex("usr_", 12)
	if err != nil {
		return Principal{}, err
	}

	u := store.User{
		ID:           userID,
		WorkspaceID:  protocol.DefaultWorkspaceID,
		Username:     username,
		PasswordHash: string(hash),
		Role:         "admin",
		CreatedAt:    p.nowFn().UnixMilli(),
	}
	if err := p.store.CreateUser(ctx, u); err != nil {
		if errors.Is(err, store.ErrDuplicateUser) {
			return Principal{}, ErrSetupAlreadyCompleted
		}
		return Principal{}, err
	}

	return Principal{
		UserID:      u.ID,
		Username:    u.Username,
		Role:        u.Role,
		WorkspaceID: u.WorkspaceID,
	}, nil
}

func (p *DefaultProvider) Login(ctx context.Context, username, password string) (string, Principal, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return "", Principal{}, ErrInvalidCredentials
	}

	u, err := p.store.GetUserByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return "", Principal{}, ErrInvalidCredentials
		}
		return "", Principal{}, err
	}

	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)); err != nil {
		return "", Principal{}, ErrInvalidCredentials
	}

	wsID := strings.TrimSpace(u.WorkspaceID)
	if wsID == "" {
		wsID = protocol.DefaultWorkspaceID
	}
	principal := Principal{
		UserID:      u.ID,
		Username:    u.Username,
		Role:        u.Role,
		WorkspaceID: wsID,
	}

	token, err := p.IssueToken(principal)
	if err != nil {
		return "", Principal{}, err
	}
	return token, principal, nil
}

type jwtHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
}

type jwtClaims struct {
	Sub         string `json:"sub"`
	Username    string `json:"name"`
	Role        string `json:"role"`
	WorkspaceID string `json:"wid"`
	IssuedAt    int64  `json:"iat"`
	ExpiresAt   int64  `json:"exp"`
}

var encodedHS256Header = base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))

func (p *DefaultProvider) IssueToken(principal Principal) (string, error) {
	if strings.TrimSpace(principal.UserID) == "" {
		return "", errors.New("auth: principal UserID must not be empty")
	}
	wsID := strings.TrimSpace(principal.WorkspaceID)
	if wsID == "" {
		wsID = protocol.DefaultWorkspaceID
	}

	now := p.nowFn()
	claims := jwtClaims{
		Sub:         principal.UserID,
		Username:    principal.Username,
		Role:        principal.Role,
		WorkspaceID: wsID,
		IssuedAt:    now.Unix(),
		ExpiresAt:   now.Add(p.sessionTTL).Unix(),
	}
	claimsJSON, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("auth: marshal jwt claims: %w", err)
	}

	signingInput := encodedHS256Header + "." + base64.RawURLEncoding.EncodeToString(claimsJSON)
	sig := p.signHS256(signingInput)
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func (p *DefaultProvider) verifyJWT(rawToken string) (Principal, error) {
	parts := strings.Split(strings.TrimSpace(rawToken), ".")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return Principal{}, ErrUnauthorized
	}

	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Principal{}, ErrUnauthorized
	}
	var hdr jwtHeader
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil || hdr.Alg != "HS256" {
		return Principal{}, ErrUnauthorized
	}

	gotSig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Principal{}, ErrUnauthorized
	}
	expectedSig := p.signHS256(parts[0] + "." + parts[1])
	if !hmac.Equal(gotSig, expectedSig) {
		return Principal{}, ErrUnauthorized
	}

	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Principal{}, ErrUnauthorized
	}
	var claims jwtClaims
	if err := json.Unmarshal(claimsBytes, &claims); err != nil {
		return Principal{}, ErrUnauthorized
	}
	if strings.TrimSpace(claims.Sub) == "" || p.nowFn().Unix() >= claims.ExpiresAt {
		return Principal{}, ErrUnauthorized
	}

	wsID := strings.TrimSpace(claims.WorkspaceID)
	if wsID == "" {
		wsID = protocol.DefaultWorkspaceID
	}
	return Principal{
		UserID:      claims.Sub,
		Username:    claims.Username,
		Role:        claims.Role,
		WorkspaceID: wsID,
	}, nil
}

func (p *DefaultProvider) signHS256(input string) []byte {
	mac := hmac.New(sha256.New, p.jwtSecret)
	_, _ = mac.Write([]byte(input))
	return mac.Sum(nil)
}

func (p *DefaultProvider) AuthenticateRequest(r *http.Request) (Principal, error) {
	if r == nil {
		return Principal{}, ErrUnauthorized
	}
	if p.isDirectLoopbackRequest(r) {
		return localDeveloperPrincipal, nil
	}
	return p.authenticateTokenOrCookie(r)
}

func (p *DefaultProvider) AuthenticateWSRequest(r *http.Request) (Principal, error) {
	if r == nil {
		return Principal{}, ErrUnauthorized
	}
	if p.isDirectLoopbackRequest(r) {
		return localDeveloperPrincipal, nil
	}
	if r.URL != nil {
		if ticket := strings.TrimSpace(r.URL.Query().Get("ticket")); ticket != "" {
			return p.ConsumeWSTicket(ticket)
		}
	}
	return p.authenticateTokenOrCookie(r)
}

func (p *DefaultProvider) authenticateTokenOrCookie(r *http.Request) (Principal, error) {
	if bearer, ok := extractBearerToken(r); ok {
		return p.verifyJWT(bearer)
	}
	if cookie, err := r.Cookie(SessionCookieName); err == nil && strings.TrimSpace(cookie.Value) != "" {
		return p.verifyJWT(cookie.Value)
	}
	return Principal{}, ErrUnauthorized
}

func (p *DefaultProvider) IssueWSTicket(principal Principal) (string, error) {
	if strings.TrimSpace(principal.UserID) == "" {
		return "", errors.New("auth: principal UserID must not be empty")
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("auth: generate ws ticket: %w", err)
	}
	ticket := hex.EncodeToString(raw)
	now := p.nowFn()

	p.ticketMu.Lock()
	for k, v := range p.tickets {
		if !now.Before(v.expiresAt) {
			delete(p.tickets, k)
		}
	}
	for len(p.tickets) >= p.maxTickets {
		var (
			oldestKey string
			oldestExp time.Time
			oldestSeq uint64
			first     = true
		)
		for k, v := range p.tickets {
			if first || v.expiresAt.Before(oldestExp) || (v.expiresAt.Equal(oldestExp) && v.seq < oldestSeq) {
				oldestKey = k
				oldestExp = v.expiresAt
				oldestSeq = v.seq
				first = false
			}
		}
		if first {
			break
		}
		delete(p.tickets, oldestKey)
	}
	p.ticketSeq++
	p.tickets[ticket] = wsTicketEntry{
		principal: principal,
		expiresAt: now.Add(p.ticketTTL),
		seq:       p.ticketSeq,
	}
	p.ticketMu.Unlock()

	return ticket, nil
}

func (p *DefaultProvider) ConsumeWSTicket(ticket string) (Principal, error) {
	ticket = strings.TrimSpace(ticket)
	if ticket == "" {
		return Principal{}, ErrUnauthorized
	}

	now := p.nowFn()
	p.ticketMu.Lock()
	entry, exists := p.tickets[ticket]
	if exists {
		delete(p.tickets, ticket)
	}
	p.ticketMu.Unlock()

	if !exists || !now.Before(entry.expiresAt) {
		return Principal{}, ErrUnauthorized
	}
	return entry.principal, nil
}

func (p *DefaultProvider) VerifyAgentToken(token string) bool {
	if len(token) == 0 || len(p.agentToken) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(p.agentToken)) == 1
}

func (p *DefaultProvider) BuildSessionCookie(r *http.Request, token string) *http.Cookie {
	return buildSessionCookieWithNets(r, token, int(p.sessionTTL.Seconds()), p.trustedNets)
}

func (p *DefaultProvider) ClearSessionCookie(r *http.Request) *http.Cookie {
	return buildSessionCookieWithNets(r, "", -1, p.trustedNets)
}

// BuildSessionCookie creates the HttpOnly `aerotest_session` cookie, setting `Secure: true` ONLY when
// `r.TLS != nil` or `r` arrives from one of `trustedProxies` with `X-Forwarded-Proto: https` (so plain LAN HTTP works).
func BuildSessionCookie(r *http.Request, token string, trustedProxies []string) *http.Cookie {
	return buildSessionCookieWithNets(r, token, int(DefaultSessionTTL.Seconds()), parseTrustedProxyNets(trustedProxies))
}

func buildSessionCookieWithNets(r *http.Request, token string, maxAge int, trustedNets []*net.IPNet) *http.Cookie {
	c := &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   isSecureRequest(r, trustedNets),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	}
	if maxAge < 0 {
		c.Expires = time.Unix(0, 0)
	}
	return c
}

// isDirectLoopbackRequest enforces the 4-part anti-proxy-bypass iron rule for ModeLocal:
//  1. Mode is ModeLocal
//  2. TCP r.RemoteAddr IP is loopback (127.0.0.1 / ::1)
//  3. r.Host (and Origin header if present) host is localhost, 127.0.0.1, or ::1
//  4. NO X-Real-IP, X-Forwarded-For, X-Forwarded-Host, X-Forwarded-Proto, X-Forwarded-*, or Forwarded headers exist
func (p *DefaultProvider) isDirectLoopbackRequest(r *http.Request) bool {
	if p.mode != ModeLocal || r == nil {
		return false
	}

	remoteIP := parseRemoteIP(r.RemoteAddr)
	if remoteIP == nil || !remoteIP.IsLoopback() {
		return false
	}

	for hdrName := range r.Header {
		lower := strings.ToLower(hdrName)
		if lower == "forwarded" || lower == "x-real-ip" || strings.HasPrefix(lower, "x-forwarded-") {
			return false
		}
	}

	hostOnly, ok := extractHostOnly(r.Host)
	if !ok || !isLoopbackHostname(hostOnly) {
		return false
	}

	if origins, hasOrigin := r.Header["Origin"]; hasOrigin {
		if len(origins) == 0 {
			return false
		}
		for _, rawOrigin := range origins {
			u, err := url.Parse(strings.TrimSpace(rawOrigin))
			if err != nil || u.Host == "" {
				return false
			}
			if !isLoopbackHostname(u.Hostname()) {
				return false
			}
		}
	}

	return true
}

func isSecureRequest(r *http.Request, trustedNets []*net.IPNet) bool {
	if r == nil {
		return false
	}
	if r.TLS != nil {
		return true
	}
	if len(trustedNets) == 0 {
		return false
	}
	remoteIP := parseRemoteIP(r.RemoteAddr)
	if remoteIP == nil || !ipInNets(remoteIP, trustedNets) {
		return false
	}
	xfp := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))
	if xfp == "" {
		return false
	}
	firstProto := strings.TrimSpace(strings.Split(xfp, ",")[0])
	return strings.EqualFold(firstProto, "https")
}

func parseTrustedProxyNets(entries []string) []*net.IPNet {
	var nets []*net.IPNet
	for _, raw := range entries {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		if _, cidr, err := net.ParseCIDR(item); err == nil && cidr != nil {
			nets = append(nets, cidr)
			continue
		}
		if ip := net.ParseIP(item); ip != nil {
			bits := 128
			if v4 := ip.To4(); v4 != nil {
				ip = v4
				bits = 32
			}
			nets = append(nets, &net.IPNet{
				IP:   ip,
				Mask: net.CIDRMask(bits, bits),
			})
		}
	}
	return nets
}

func ipInNets(ip net.IP, nets []*net.IPNet) bool {
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func parseRemoteIP(remoteAddr string) net.IP {
	trimmed := strings.TrimSpace(remoteAddr)
	if trimmed == "" {
		return nil
	}
	if host, _, err := net.SplitHostPort(trimmed); err == nil {
		return net.ParseIP(strings.Trim(host, "[]"))
	}
	return net.ParseIP(strings.Trim(trimmed, "[]"))
}

func extractHostOnly(hostPort string) (string, bool) {
	trimmed := strings.TrimSpace(hostPort)
	if trimmed == "" {
		return "", false
	}
	if h, _, err := net.SplitHostPort(trimmed); err == nil {
		return strings.Trim(h, "[]"), h != ""
	}
	if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
		inner := strings.TrimSuffix(strings.TrimPrefix(trimmed, "["), "]")
		return inner, inner != ""
	}
	if strings.Contains(trimmed, ":") {
		return "", false
	}
	return trimmed, true
}

func isLoopbackHostname(h string) bool {
	h = strings.TrimSpace(h)
	return strings.EqualFold(h, "localhost") || h == "127.0.0.1" || h == "::1"
}

func extractBearerToken(r *http.Request) (string, bool) {
	if r == nil {
		return "", false
	}
	authHdr := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(authHdr) <= 7 || !strings.EqualFold(authHdr[:7], "Bearer ") {
		return "", false
	}
	tok := strings.TrimSpace(authHdr[7:])
	return tok, tok != ""
}

func resolveOrPersistSecret(ctx context.Context, st store.Store, key, explicit, prefix string, numBytes int) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	persisted, err := st.GetSetting(ctx, key)
	if err == nil && strings.TrimSpace(persisted) != "" {
		return strings.TrimSpace(persisted), nil
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", err
	}

	generated, err := randomPrefixedHex(prefix, numBytes)
	if err != nil {
		return "", err
	}
	if err := st.SetSetting(ctx, key, generated); err != nil {
		return "", err
	}
	return generated, nil
}

func randomPrefixedHex(prefix string, numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("auth: crypto/rand read failed: %w", err)
	}
	return prefix + hex.EncodeToString(buf), nil
}
