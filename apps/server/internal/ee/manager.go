package ee

import (
	"bytes"
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/ai"
	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	// WorkspaceHeaderName switches the active workspace context on authenticated HTTP requests.
	WorkspaceHeaderName = "X-AeroTest-Workspace"

	ssoConfigSettingPrefix     = "ee_sso_config:"
	watermarkSettingPrefix     = "ee_watermark:"
	maxSSOHTTPBodyBytes        = 256 * 1024
	maxSettledSessionCache     = 4096
	ssoUserIDPrefix            = "usr_sso_"
	ssoManagedPasswordSentinel = "!sso_managed_account!"
)

var (
	ErrInvalidInput       = errors.New("ee: invalid input")
	ErrForbidden          = errors.New("ee: forbidden")
	ErrPermissionDenied   = errors.New("ee: permission denied")
	ErrWorkspaceNotFound  = errors.New("ee: workspace not found")
	ErrSSODisabled        = errors.New("ee: enterprise SSO is not enabled for this workspace")
	ErrSSOAuthFailed      = errors.New("ee: SSO token or credential verification failed")
	ErrSSODomainForbidden = errors.New("ee: email domain is not allowed by workspace SSO policy")
	ErrApprovalRequired   = errors.New("ee: active device borrowing approval is required")
	ErrAIQuotaExceeded    = errors.New("ee: monthly AI credit quota exceeded")

	workspaceSlugPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{1,63}$`)
)

// Permission enumerates fine-grained enterprise RBAC capabilities.
type Permission string

const (
	PermRead            Permission = "workspace.read"
	PermDeviceControl   Permission = "device.control"
	PermAppManage       Permission = "app.manage"
	PermShellAccess     Permission = "shell.access"
	PermCaseWrite       Permission = "case.write"
	PermCaseDelete      Permission = "case.delete"
	PermApprovalRequest Permission = "approval.request"
	PermWorkspaceAdmin  Permission = "workspace.admin"
	PermSystemAdmin     Permission = "system.admin"
)

// RoleRank maps enterprise and legacy roles onto a strict numerical privilege hierarchy:
// super_admin / admin (50) > workspace_admin (40) > qa_engineer / member (30) > developer (20) > viewer (10).
func RoleRank(role string) int {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "admin", string(protocol.RoleSuperAdmin):
		return 50
	case string(protocol.RoleWorkspaceAdmin):
		return 40
	case string(protocol.RoleQAEngineer), "member":
		return 30
	case string(protocol.RoleDeveloper):
		return 20
	case string(protocol.RoleViewer):
		return 10
	default:
		return 0
	}
}

func requiredRankForPermission(perm Permission) int {
	switch perm {
	case PermRead:
		return 10
	case PermDeviceControl, PermAppManage, PermShellAccess, PermCaseWrite, PermApprovalRequest:
		return 20
	case PermCaseDelete:
		return 30
	case PermWorkspaceAdmin:
		return 40
	case PermSystemAdmin:
		return 50
	default:
		return 50
	}
}

// CheckPermission reports whether role holds sufficient privilege for perm.
func CheckPermission(role string, perm Permission) bool {
	rank := RoleRank(role)
	if rank == 0 {
		return false
	}
	return rank >= requiredRankForPermission(perm)
}

// IsSystemAdminRole reports whether role is global admin or super_admin.
func IsSystemAdminRole(role string) bool {
	return RoleRank(role) >= 50
}

// IsWorkspaceAdminRole reports whether role is admin, super_admin, or workspace_admin.
func IsWorkspaceAdminRole(role string) bool {
	return RoleRank(role) >= 40
}

// IsValidWorkspaceRole reports whether r is one of the 5 canonical WorkspaceRole values.
func IsValidWorkspaceRole(r protocol.WorkspaceRole) bool {
	switch r {
	case protocol.RoleSuperAdmin,
		protocol.RoleWorkspaceAdmin,
		protocol.RoleQAEngineer,
		protocol.RoleDeveloper,
		protocol.RoleViewer:
		return true
	default:
		return false
	}
}

// MaskSecret masks sensitive credentials for safe display in GET responses.
func MaskSecret(secret string) string {
	trimmed := strings.TrimSpace(secret)
	if trimmed == "" {
		return ""
	}
	if len(trimmed) <= 8 {
		return "********"
	}
	return trimmed[:4] + "****" + trimmed[len(trimmed)-4:]
}

// ParseTrustedProxies parses IP addresses and CIDR blocks (matching config.TrustedProxies) into canonical netip.Prefix entries.
func ParseTrustedProxies(entries []string) []netip.Prefix {
	if len(entries) == 0 {
		return nil
	}
	out := make([]netip.Prefix, 0, len(entries))
	for _, raw := range entries {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		if pfx, err := netip.ParsePrefix(item); err == nil && pfx.IsValid() {
			addr := pfx.Addr().WithZone("")
			if addr.Is4In6() && pfx.Bits() >= 96 {
				unmapped := addr.Unmap()
				out = append(out, netip.PrefixFrom(unmapped, pfx.Bits()-96).Masked())
			} else {
				out = append(out, netip.PrefixFrom(addr, pfx.Bits()).Masked())
			}
			continue
		}
		if addr, err := netip.ParseAddr(item); err == nil && addr.IsValid() {
			clean := addr.WithZone("").Unmap()
			out = append(out, netip.PrefixFrom(clean, clean.BitLen()))
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func isSSOManagedUserID(userID string) bool {
	return strings.HasPrefix(strings.TrimSpace(userID), ssoUserIDPrefix)
}

func newSSRFSafeDialContext(
	dialer *net.Dialer,
	lookupFn func(ctx context.Context, network, host string) ([]netip.Addr, error),
) func(ctx context.Context, network, addr string) (net.Conn, error) {
	if dialer == nil {
		dialer = &net.Dialer{Timeout: 5 * time.Second}
	}
	if lookupFn == nil {
		lookupFn = net.DefaultResolver.LookupNetIP
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		host = strings.Trim(host, "[]")
		if parsedIP, parseErr := netip.ParseAddr(host); parseErr == nil {
			clean := parsedIP.WithZone("").Unmap()
			if protocol.IsBlockedSSRFAddr(clean) {
				return nil, fmt.Errorf("ee: target address %s blocked by SSRF policy", clean.String())
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(clean.String(), port))
		}
		ips, err := lookupFn(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("ee: no IP addresses resolved for %q", host)
		}
		var safeAddr netip.Addr
		for _, ip := range ips {
			clean := ip.WithZone("").Unmap()
			if protocol.IsBlockedSSRFAddr(clean) {
				return nil, fmt.Errorf("ee: target address %s (%s) blocked by SSRF policy", host, clean.String())
			}
			if !safeAddr.IsValid() {
				safeAddr = clean
			}
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(safeAddr.String(), port))
	}
}

// Config configures the Open Core Enterprise & Cloud Manager.
type Config struct {
	Store          store.Store
	Auth           auth.AuthProvider
	HTTPClient     *http.Client
	TrustedProxies []netip.Prefix
	Now            func() time.Time
}

// Manager coordinates multi-tenant workspaces, fine-grained RBAC, OIDC/LDAP SSO,
// device borrowing approvals, security audit logs, dynamic watermarks, and Cloud AI/device metering.
type Manager struct {
	store          store.Store
	auth           auth.AuthProvider
	httpClient     *http.Client
	trustedProxies []netip.Prefix
	nowFn          func() time.Time

	settledMu    sync.Mutex
	settledOrder []string
	settledSet   map[string]struct{}
}

var _ ai.CreditMeter = (*Manager)(nil)

// NewManager creates a new Enterprise & Cloud Manager.
func NewManager(cfg Config) *Manager {
	hc := cfg.HTTPClient
	if hc == nil {
		dialer := &net.Dialer{Timeout: 5 * time.Second}
		transport := &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           newSSRFSafeDialContext(dialer, net.DefaultResolver.LookupNetIP),
			TLSHandshakeTimeout:   5 * time.Second,
			ResponseHeaderTimeout: 8 * time.Second,
			IdleConnTimeout:       30 * time.Second,
		}
		hc = &http.Client{
			Timeout:   8 * time.Second,
			Transport: transport,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 3 {
					return errors.New("ee: too many SSO HTTP redirects")
				}
				if _, err := protocol.ValidateCustomEndpointURL(req.URL.String()); err != nil {
					return fmt.Errorf("ee: blocked SSO redirect: %w", err)
				}
				return nil
			},
		}
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	var proxies []netip.Prefix
	if len(cfg.TrustedProxies) > 0 {
		proxies = append([]netip.Prefix(nil), cfg.TrustedProxies...)
	}
	return &Manager{
		store:          cfg.Store,
		auth:           cfg.Auth,
		httpClient:     hc,
		trustedProxies: proxies,
		nowFn:          nowFn,
		settledSet:     make(map[string]struct{}),
	}
}

func normalizeWS(ws string) string {
	ws = strings.TrimSpace(ws)
	if ws == "" {
		return protocol.DefaultWorkspaceID
	}
	return ws
}

// --- 1. Multi-Tenant Workspace Resolution & Member Management ---

// ResolvePrincipalWorkspace resolves the active workspace from X-AeroTest-Workspace (if provided)
// and enforces tenant membership isolation + workspace-specific RBAC role binding.
func (m *Manager) ResolvePrincipalWorkspace(
	ctx context.Context,
	p auth.Principal,
	headerWorkspaceID string,
) (auth.Principal, error) {
	isGlobalSysAdmin := IsSystemAdminRole(p.Role) && !isSSOManagedUserID(p.UserID)
	homeWS := normalizeWS(p.WorkspaceID)
	p.WorkspaceID = homeWS
	targetWS := strings.TrimSpace(headerWorkspaceID)
	if targetWS == "" {
		targetWS = homeWS
	}

	if m.store == nil {
		if !isGlobalSysAdmin {
			if isSSOManagedUserID(p.UserID) || targetWS != protocol.DefaultWorkspaceID || targetWS != homeWS {
				return auth.Principal{}, ErrForbidden
			}
		}
		p.WorkspaceID = targetWS
		return p, nil
	}

	if isGlobalSysAdmin {
		if targetWS != homeWS {
			if _, err := m.store.GetWorkspace(ctx, targetWS); err != nil {
				if errors.Is(err, store.ErrNotFound) {
					return auth.Principal{}, ErrWorkspaceNotFound
				}
				return auth.Principal{}, err
			}
		}
		p.WorkspaceID = targetWS
		return p, nil
	}

	mem, err := m.store.GetWorkspaceMember(ctx, targetWS, p.UserID)
	if err == nil {
		if _, wsErr := m.store.GetWorkspace(ctx, targetWS); wsErr != nil {
			if errors.Is(wsErr, store.ErrNotFound) {
				return auth.Principal{}, ErrForbidden
			}
			return auth.Principal{}, wsErr
		}
		resolvedRole := strings.ToLower(strings.TrimSpace(string(mem.Role)))
		if IsSystemAdminRole(resolvedRole) {
			resolvedRole = string(protocol.RoleWorkspaceAdmin)
		}
		p.WorkspaceID = targetWS
		p.Role = resolvedRole
		return p, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return auth.Principal{}, err
	}

	// Non-default workspaces and all SSO-managed users strictly require an active row in workspace_members
	// so membership revocation takes effect immediately without waiting for JWT expiry.
	if targetWS != protocol.DefaultWorkspaceID || isSSOManagedUserID(p.UserID) {
		return auth.Principal{}, ErrForbidden
	}

	// Local default-workspace accounts without explicit workspace_members rows may access default workspace.
	if targetWS == homeWS {
		return p, nil
	}
	return auth.Principal{}, ErrForbidden
}

// CreateWorkspaceRequest specifies parameters for creating a new multi-tenant workspace.
type CreateWorkspaceRequest struct {
	ID                    string `json:"id,omitempty"`
	Name                  string `json:"name"`
	Plan                  string `json:"plan,omitempty"`
	MaxConcurrentRuns     int    `json:"maxConcurrentRuns,omitempty"`
	MonthlyAICredits      int    `json:"monthlyAiCredits,omitempty"`
	RequireBorrowApproval bool   `json:"requireBorrowApproval,omitempty"`
}

func planDefaults(plan string) (maxRuns int, monthlyCredits int) {
	switch plan {
	case protocol.WorkspacePlanEnterprise:
		return 50, 50000
	case protocol.WorkspacePlanCloudPro:
		return 10, 5000
	default:
		return 2, 100
	}
}

func validatePlan(plan string) (string, error) {
	p := strings.ToLower(strings.TrimSpace(plan))
	if p == "" {
		return protocol.WorkspacePlanCommunity, nil
	}
	switch p {
	case protocol.WorkspacePlanCommunity, protocol.WorkspacePlanCloudPro, protocol.WorkspacePlanEnterprise:
		return p, nil
	default:
		return "", fmt.Errorf("%w: unsupported workspace plan %q", ErrInvalidInput, plan)
	}
}

// CreateWorkspace creates and persists a new isolated tenant workspace.
func (m *Manager) CreateWorkspace(ctx context.Context, req CreateWorkspaceRequest) (store.WorkspaceRecord, error) {
	if m.store == nil {
		return store.WorkspaceRecord{}, errors.New("ee: store not configured")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return store.WorkspaceRecord{}, fmt.Errorf("%w: workspace name is required", ErrInvalidInput)
	}
	plan, err := validatePlan(req.Plan)
	if err != nil {
		return store.WorkspaceRecord{}, err
	}

	wsID := strings.TrimSpace(req.ID)
	if wsID == "" {
		wsID, err = randomEEID("ws_", 6)
		if err != nil {
			return store.WorkspaceRecord{}, err
		}
	} else if !workspaceSlugPattern.MatchString(wsID) {
		return store.WorkspaceRecord{}, fmt.Errorf("%w: workspace id %q must match [a-zA-Z0-9_-]{2,64}", ErrInvalidInput, wsID)
	}

	defRuns, defCredits := planDefaults(plan)
	maxRuns := req.MaxConcurrentRuns
	if maxRuns <= 0 {
		maxRuns = defRuns
	}
	credits := req.MonthlyAICredits
	if credits <= 0 {
		credits = defCredits
	}

	rec := store.WorkspaceRecord{
		WorkspaceInfo: protocol.WorkspaceInfo{
			ID:                wsID,
			Name:              name,
			Plan:              plan,
			MaxConcurrentRuns: maxRuns,
			MonthlyAICredits:  credits,
			CreatedAt:         m.nowFn().UnixMilli(),
		},
		RequireBorrowApproval: req.RequireBorrowApproval,
	}
	if err := m.store.CreateWorkspace(ctx, rec); err != nil {
		return store.WorkspaceRecord{}, err
	}
	return m.store.GetWorkspace(ctx, wsID)
}

// ListAccessibleWorkspaces returns all workspaces for system admins or member/primary workspaces for regular users.
func (m *Manager) ListAccessibleWorkspaces(ctx context.Context, p auth.Principal) ([]store.WorkspaceRecord, error) {
	if m.store == nil {
		return []store.WorkspaceRecord{}, nil
	}
	if IsSystemAdminRole(p.Role) && !isSSOManagedUserID(p.UserID) {
		return m.store.ListWorkspaces(ctx)
	}

	seen := make(map[string]struct{})
	out := make([]store.WorkspaceRecord, 0, 2)

	homeWS := normalizeWS(p.WorkspaceID)
	if homeWS == protocol.DefaultWorkspaceID && !isSSOManagedUserID(p.UserID) {
		if ws, err := m.store.GetWorkspace(ctx, homeWS); err == nil {
			seen[ws.ID] = struct{}{}
			out = append(out, ws)
		}
	}
	memberWS, err := m.store.ListUserWorkspaces(ctx, p.UserID)
	if err != nil {
		return nil, err
	}
	for _, ws := range memberWS {
		if _, dup := seen[ws.ID]; dup {
			continue
		}
		seen[ws.ID] = struct{}{}
		out = append(out, ws)
	}
	return out, nil
}

// UpsertMemberRequest binds or updates a user's WorkspaceRole inside a workspace.
type UpsertMemberRequest struct {
	UserID   string                 `json:"userId,omitempty"`
	Username string                 `json:"username,omitempty"`
	Role     protocol.WorkspaceRole `json:"role"`
}

// UpsertMember adds or updates a member in workspaceID, enforcing actorRole RBAC boundaries.
func (m *Manager) UpsertMember(
	ctx context.Context,
	workspaceID string,
	actorRole string,
	req UpsertMemberRequest,
) (protocol.WorkspaceMember, error) {
	if m.store == nil {
		return protocol.WorkspaceMember{}, errors.New("ee: store not configured")
	}
	if !IsWorkspaceAdminRole(actorRole) {
		return protocol.WorkspaceMember{}, ErrPermissionDenied
	}

	wsID := normalizeWS(workspaceID)
	if _, err := m.store.GetWorkspace(ctx, wsID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return protocol.WorkspaceMember{}, ErrWorkspaceNotFound
		}
		return protocol.WorkspaceMember{}, err
	}

	role := protocol.WorkspaceRole(strings.ToLower(strings.TrimSpace(string(req.Role))))
	if !IsValidWorkspaceRole(role) {
		return protocol.WorkspaceMember{}, fmt.Errorf("%w: invalid workspace role %q", ErrInvalidInput, req.Role)
	}
	if role == protocol.RoleSuperAdmin && !IsSystemAdminRole(actorRole) {
		return protocol.WorkspaceMember{}, ErrPermissionDenied
	}

	userID := strings.TrimSpace(req.UserID)
	username := strings.TrimSpace(req.Username)
	if userID == "" && username == "" {
		return protocol.WorkspaceMember{}, fmt.Errorf("%w: userId or username is required", ErrInvalidInput)
	}
	if userID == "" && username != "" {
		if u, err := m.store.GetUserByUsername(ctx, username); err == nil {
			userID = u.ID
		} else if ssoUser, ssoErr := m.store.GetUserByUsername(ctx, fmt.Sprintf("sso:%s:%s", wsID, strings.ToLower(username))); ssoErr == nil {
			userID = ssoUser.ID
		} else {
			userID = "usr_" + sanitizeSlug(username)
		}
	} else if username == "" && userID != "" {
		if existingMem, err := m.store.GetWorkspaceMember(ctx, wsID, userID); err == nil && strings.TrimSpace(existingMem.Username) != "" {
			username = existingMem.Username
		} else if u, err := m.store.GetUserByID(ctx, userID); err == nil {
			username = strings.TrimPrefix(u.Username, fmt.Sprintf("sso:%s:", wsID))
		} else {
			username = userID
		}
	}

	if existingMem, err := m.store.GetWorkspaceMember(ctx, wsID, userID); err == nil {
		if IsSystemAdminRole(string(existingMem.Role)) && !IsSystemAdminRole(actorRole) {
			return protocol.WorkspaceMember{}, ErrPermissionDenied
		}
	} else if !errors.Is(err, store.ErrNotFound) {
		return protocol.WorkspaceMember{}, err
	}

	member := protocol.WorkspaceMember{
		WorkspaceID: wsID,
		UserID:      userID,
		Username:    username,
		Role:        role,
		AddedAt:     m.nowFn().UnixMilli(),
	}
	if err := m.store.UpsertWorkspaceMember(ctx, member); err != nil {
		return protocol.WorkspaceMember{}, err
	}
	return m.store.GetWorkspaceMember(ctx, wsID, userID)
}

// ListMembers returns all explicit members of workspaceID.
func (m *Manager) ListMembers(ctx context.Context, workspaceID string) ([]protocol.WorkspaceMember, error) {
	if m.store == nil {
		return []protocol.WorkspaceMember{}, nil
	}
	wsID := normalizeWS(workspaceID)
	if _, err := m.store.GetWorkspace(ctx, wsID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrWorkspaceNotFound
		}
		return nil, err
	}
	return m.store.ListWorkspaceMembers(ctx, wsID)
}

// RemoveMember deletes userID from workspaceID, enforcing actorRole RBAC boundaries.
func (m *Manager) RemoveMember(ctx context.Context, workspaceID, actorRole, userID string) error {
	if m.store == nil {
		return errors.New("ee: store not configured")
	}
	if !IsWorkspaceAdminRole(actorRole) {
		return ErrPermissionDenied
	}
	wsID := normalizeWS(workspaceID)
	uid := strings.TrimSpace(userID)
	existing, err := m.store.GetWorkspaceMember(ctx, wsID, uid)
	if err != nil {
		return err
	}
	if IsSystemAdminRole(string(existing.Role)) && !IsSystemAdminRole(actorRole) {
		return ErrPermissionDenied
	}
	return m.store.DeleteWorkspaceMember(ctx, wsID, uid)
}

// --- 2. Enterprise SSO (OIDC & LDAP) ---

type persistedSSOConfig struct {
	WorkspaceID    string                 `json:"workspaceId"`
	Enabled        bool                   `json:"enabled"`
	Protocol       string                 `json:"protocol"`
	IssuerURL      string                 `json:"issuerUrl"`
	ClientID       string                 `json:"clientId"`
	ClientSecret   string                 `json:"clientSecret,omitempty"`
	AllowedDomains []string               `json:"allowedDomains"`
	DefaultRole    protocol.WorkspaceRole `json:"defaultRole"`
	UpdatedAt      int64                  `json:"updatedAt"`
}

// SSOConfigView returns the public protocol.SSOConfig alongside a masked client secret placeholder.
type SSOConfigView struct {
	protocol.SSOConfig
	ClientSecretMasked string `json:"clientSecretMasked"`
}

// SSOConfigUpdateRequest updates per-workspace OIDC/LDAP Single Sign-On settings.
type SSOConfigUpdateRequest struct {
	Enabled        bool                   `json:"enabled"`
	Protocol       string                 `json:"protocol"`
	IssuerURL      string                 `json:"issuerUrl"`
	ClientID       string                 `json:"clientId"`
	ClientSecret   string                 `json:"clientSecret,omitempty"`
	AllowedDomains []string               `json:"allowedDomains"`
	DefaultRole    protocol.WorkspaceRole `json:"defaultRole"`
}

// SSOLoginRequest submits an OIDC ID Token / Access Token / Authorization Code or LDAP assertion for login.
type SSOLoginRequest struct {
	WorkspaceID string `json:"workspaceId,omitempty"`
	IDToken     string `json:"idToken,omitempty"`
	AccessToken string `json:"accessToken,omitempty"`
	Code        string `json:"code,omitempty"`
	RedirectURI string `json:"redirectUri,omitempty"`
	Email       string `json:"email,omitempty"`
	Username    string `json:"username,omitempty"`
	Assertion   string `json:"assertion,omitempty"`
	Password    string `json:"password,omitempty"`
}

func defaultPersistedSSOConfig(workspaceID string) persistedSSOConfig {
	return persistedSSOConfig{
		WorkspaceID:    normalizeWS(workspaceID),
		Enabled:        false,
		Protocol:       protocol.SSOProtocolOIDC,
		IssuerURL:      "",
		ClientID:       "",
		ClientSecret:   "",
		AllowedDomains: []string{},
		DefaultRole:    protocol.RoleViewer,
		UpdatedAt:      0,
	}
}

func toSSOConfigView(p persistedSSOConfig) SSOConfigView {
	domains := p.AllowedDomains
	if domains == nil {
		domains = []string{}
	}
	hasSecret := strings.TrimSpace(p.ClientSecret) != ""
	return SSOConfigView{
		SSOConfig: protocol.SSOConfig{
			WorkspaceID:     p.WorkspaceID,
			Enabled:         p.Enabled,
			Protocol:        p.Protocol,
			IssuerURL:       p.IssuerURL,
			ClientID:        p.ClientID,
			HasClientSecret: hasSecret,
			AllowedDomains:  domains,
			DefaultRole:     p.DefaultRole,
			UpdatedAt:       p.UpdatedAt,
		},
		ClientSecretMasked: MaskSecret(p.ClientSecret),
	}
}

func (m *Manager) loadPersistedSSOConfig(ctx context.Context, workspaceID string) persistedSSOConfig {
	wsID := normalizeWS(workspaceID)
	def := defaultPersistedSSOConfig(wsID)
	if m.store == nil {
		return def
	}
	raw, err := m.store.GetSetting(ctx, ssoConfigSettingPrefix+wsID)
	if err != nil || strings.TrimSpace(raw) == "" {
		return def
	}
	var loaded persistedSSOConfig
	if err := json.Unmarshal([]byte(raw), &loaded); err != nil {
		return def
	}
	loaded.WorkspaceID = wsID
	if loaded.Protocol == "" {
		loaded.Protocol = protocol.SSOProtocolOIDC
	}
	if !IsValidWorkspaceRole(loaded.DefaultRole) {
		loaded.DefaultRole = protocol.RoleViewer
	}
	if loaded.AllowedDomains == nil {
		loaded.AllowedDomains = []string{}
	}
	return loaded
}

// GetSSOConfig returns the workspace's SSO configuration with client secret strictly masked.
func (m *Manager) GetSSOConfig(ctx context.Context, workspaceID string) (SSOConfigView, error) {
	return toSSOConfigView(m.loadPersistedSSOConfig(ctx, workspaceID)), nil
}

// UpdateSSOConfig validates and persists the workspace's OIDC or LDAP SSO configuration.
func (m *Manager) UpdateSSOConfig(
	ctx context.Context,
	workspaceID string,
	req SSOConfigUpdateRequest,
) (SSOConfigView, error) {
	if m.store == nil {
		return SSOConfigView{}, errors.New("ee: store not configured")
	}
	wsID := normalizeWS(workspaceID)
	existing := m.loadPersistedSSOConfig(ctx, wsID)

	proto := strings.ToLower(strings.TrimSpace(req.Protocol))
	if proto == "" {
		proto = protocol.SSOProtocolOIDC
	}
	if proto != protocol.SSOProtocolOIDC && proto != protocol.SSOProtocolLDAP {
		return SSOConfigView{}, fmt.Errorf("%w: protocol must be 'oidc' or 'ldap'", ErrInvalidInput)
	}

	defRole := protocol.WorkspaceRole(strings.ToLower(strings.TrimSpace(string(req.DefaultRole))))
	if defRole == "" {
		defRole = protocol.RoleViewer
	}
	if !IsValidWorkspaceRole(defRole) || defRole == protocol.RoleSuperAdmin {
		return SSOConfigView{}, fmt.Errorf("%w: defaultRole must be workspace_admin, qa_engineer, developer, or viewer", ErrInvalidInput)
	}

	issuer := strings.TrimSpace(req.IssuerURL)
	clientID := strings.TrimSpace(req.ClientID)
	if req.Enabled && (issuer == "" || clientID == "") {
		return SSOConfigView{}, fmt.Errorf("%w: issuerUrl and clientId are required when enabling SSO", ErrInvalidInput)
	}
	if issuer != "" {
		if err := validateSSOIssuerURL(proto, issuer); err != nil {
			return SSOConfigView{}, err
		}
	}

	secret := existing.ClientSecret
	incomingSecret := strings.TrimSpace(req.ClientSecret)
	switch {
	case incomingSecret == "":
		// Preserve existing secret
	case incomingSecret == protocol.AIClearAPIKeySentinel:
		secret = ""
	case existing.ClientSecret != "" && incomingSecret == MaskSecret(existing.ClientSecret):
		// Ignore echoed mask placeholder
	default:
		secret = incomingSecret
	}

	domains := make([]string, 0, len(req.AllowedDomains))
	seenDom := make(map[string]struct{})
	for _, d := range req.AllowedDomains {
		norm := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(d), "@"))
		if norm == "" {
			continue
		}
		if _, dup := seenDom[norm]; !dup {
			seenDom[norm] = struct{}{}
			domains = append(domains, norm)
		}
	}

	updated := persistedSSOConfig{
		WorkspaceID:    wsID,
		Enabled:        req.Enabled,
		Protocol:       proto,
		IssuerURL:      issuer,
		ClientID:       clientID,
		ClientSecret:   secret,
		AllowedDomains: domains,
		DefaultRole:    defRole,
		UpdatedAt:      m.nowFn().UnixMilli(),
	}
	raw, err := json.Marshal(updated)
	if err != nil {
		return SSOConfigView{}, fmt.Errorf("ee: encode SSO config: %w", err)
	}
	if err := m.store.SetSetting(ctx, ssoConfigSettingPrefix+wsID, string(raw)); err != nil {
		return SSOConfigView{}, err
	}
	return toSSOConfigView(updated), nil
}

type verifiedSSOIdentity struct {
	Subject  string
	Email    string
	Username string
}

// AuthenticateSSO verifies an enterprise OIDC/LDAP login request, enforces AllowedDomains,
// auto-provisions the user into WorkspaceMember, and mints an authenticated AeroTest JWT session.
func (m *Manager) AuthenticateSSO(ctx context.Context, req SSOLoginRequest) (string, auth.Principal, error) {
	if m.store == nil || m.auth == nil {
		return "", auth.Principal{}, errors.New("ee: store and auth provider must be configured")
	}
	wsID := normalizeWS(req.WorkspaceID)
	if _, err := m.store.GetWorkspace(ctx, wsID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return "", auth.Principal{}, ErrWorkspaceNotFound
		}
		return "", auth.Principal{}, err
	}

	cfg := m.loadPersistedSSOConfig(ctx, wsID)
	if !cfg.Enabled {
		return "", auth.Principal{}, ErrSSODisabled
	}

	var (
		ident verifiedSSOIdentity
		err   error
	)
	switch cfg.Protocol {
	case protocol.SSOProtocolOIDC:
		ident, err = m.verifyOIDCLogin(ctx, cfg, req)
	case protocol.SSOProtocolLDAP:
		ident, err = m.verifyLDAPLogin(ctx, cfg, req)
	default:
		return "", auth.Principal{}, fmt.Errorf("%w: unsupported SSO protocol %q", ErrSSOAuthFailed, cfg.Protocol)
	}
	if err != nil {
		return "", auth.Principal{}, err
	}

	email := strings.ToLower(strings.TrimSpace(ident.Email))
	if len(cfg.AllowedDomains) > 0 {
		atIdx := strings.LastIndexByte(email, '@')
		if atIdx <= 0 || atIdx == len(email)-1 {
			return "", auth.Principal{}, ErrSSODomainForbidden
		}
		domain := email[atIdx+1:]
		allowed := false
		for _, ad := range cfg.AllowedDomains {
			if strings.EqualFold(domain, ad) {
				allowed = true
				break
			}
		}
		if !allowed {
			return "", auth.Principal{}, ErrSSODomainForbidden
		}
	}

	displayUsername := email
	if displayUsername == "" {
		displayUsername = strings.TrimSpace(ident.Username)
	}
	if displayUsername == "" {
		displayUsername = strings.TrimSpace(ident.Subject)
	}
	if displayUsername == "" {
		return "", auth.Principal{}, fmt.Errorf("%w: verified SSO identity contains no email or username", ErrSSOAuthFailed)
	}
	normalizedIdentity := strings.ToLower(strings.TrimSpace(displayUsername))
	internalUsername := fmt.Sprintf("sso:%s:%s", wsID, normalizedIdentity)

	assignedRole := protocol.WorkspaceRole(strings.ToLower(strings.TrimSpace(string(cfg.DefaultRole))))
	if !IsValidWorkspaceRole(assignedRole) || IsSystemAdminRole(string(assignedRole)) {
		assignedRole = protocol.RoleViewer
	}

	user, userErr := m.store.GetUserByUsername(ctx, internalUsername)
	if errors.Is(userErr, store.ErrNotFound) {
		uid, idErr := randomEEID(ssoUserIDPrefix, 10)
		if idErr != nil {
			return "", auth.Principal{}, idErr
		}
		user = store.User{
			ID:           uid,
			WorkspaceID:  wsID,
			Username:     internalUsername,
			PasswordHash: ssoManagedPasswordSentinel,
			Role:         string(assignedRole),
			CreatedAt:    m.nowFn().UnixMilli(),
		}
		if createErr := m.store.CreateUser(ctx, user); createErr != nil {
			if errors.Is(createErr, store.ErrDuplicateUser) {
				user, userErr = m.store.GetUserByUsername(ctx, internalUsername)
				if userErr != nil {
					return "", auth.Principal{}, userErr
				}
			} else {
				return "", auth.Principal{}, createErr
			}
		}
	} else if userErr != nil {
		return "", auth.Principal{}, userErr
	}

	if !isSSOManagedUserID(user.ID) || normalizeWS(user.WorkspaceID) != wsID || user.PasswordHash != ssoManagedPasswordSentinel {
		return "", auth.Principal{}, fmt.Errorf("%w: SSO identity conflicts with non-SSO or cross-workspace account", ErrSSOAuthFailed)
	}

	effectiveRole := assignedRole
	if existingMem, memErr := m.store.GetWorkspaceMember(ctx, wsID, user.ID); memErr == nil {
		memRole := protocol.WorkspaceRole(strings.ToLower(strings.TrimSpace(string(existingMem.Role))))
		if IsSystemAdminRole(string(memRole)) {
			effectiveRole = protocol.RoleWorkspaceAdmin
		} else if IsValidWorkspaceRole(memRole) {
			effectiveRole = memRole
		}
	} else if errors.Is(memErr, store.ErrNotFound) {
		if upErr := m.store.UpsertWorkspaceMember(ctx, protocol.WorkspaceMember{
			WorkspaceID: wsID,
			UserID:      user.ID,
			Username:    displayUsername,
			Role:        assignedRole,
			AddedAt:     m.nowFn().UnixMilli(),
		}); upErr != nil {
			return "", auth.Principal{}, upErr
		}
	} else {
		return "", auth.Principal{}, memErr
	}

	principal := auth.Principal{
		UserID:      user.ID,
		Username:    displayUsername,
		Role:        string(effectiveRole),
		WorkspaceID: wsID,
	}
	token, err := m.auth.IssueToken(principal)
	if err != nil {
		return "", auth.Principal{}, err
	}
	return token, principal, nil
}

type oidcDiscoveryDoc struct {
	Issuer           string `json:"issuer"`
	TokenEndpoint    string `json:"token_endpoint"`
	UserInfoEndpoint string `json:"userinfo_endpoint"`
	JWKSURI          string `json:"jwks_uri"`
}

func (m *Manager) discoverOIDC(ctx context.Context, issuerURL string) oidcDiscoveryDoc {
	base := strings.TrimRight(strings.TrimSpace(issuerURL), "/")
	doc := oidcDiscoveryDoc{
		Issuer:           base,
		TokenEndpoint:    base + "/token",
		UserInfoEndpoint: base + "/userinfo",
		JWKSURI:          base + "/.well-known/jwks.json",
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/.well-known/openid-configuration", nil)
	if err != nil {
		return doc
	}
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return doc
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return doc
	}
	var discovered oidcDiscoveryDoc
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxSSOHTTPBodyBytes)).Decode(&discovered); err == nil {
		if ep := strings.TrimSpace(discovered.TokenEndpoint); ep != "" {
			if _, vErr := protocol.ValidateCustomEndpointURL(ep); vErr == nil {
				doc.TokenEndpoint = ep
			}
		}
		if ep := strings.TrimSpace(discovered.UserInfoEndpoint); ep != "" {
			if _, vErr := protocol.ValidateCustomEndpointURL(ep); vErr == nil {
				doc.UserInfoEndpoint = ep
			}
		}
		if ep := strings.TrimSpace(discovered.JWKSURI); ep != "" {
			if _, vErr := protocol.ValidateCustomEndpointURL(ep); vErr == nil {
				doc.JWKSURI = ep
			}
		}
	}
	return doc
}

func (m *Manager) verifyOIDCLogin(ctx context.Context, cfg persistedSSOConfig, req SSOLoginRequest) (verifiedSSOIdentity, error) {
	idToken := strings.TrimSpace(req.IDToken)
	accessToken := strings.TrimSpace(req.AccessToken)
	code := strings.TrimSpace(req.Code)

	var disc *oidcDiscoveryDoc
	getDiscovery := func() oidcDiscoveryDoc {
		if disc == nil {
			d := m.discoverOIDC(ctx, cfg.IssuerURL)
			disc = &d
		}
		return *disc
	}

	if code != "" && idToken == "" && accessToken == "" {
		d := getDiscovery()
		form := url.Values{}
		form.Set("grant_type", "authorization_code")
		form.Set("code", code)
		form.Set("client_id", cfg.ClientID)
		if cfg.ClientSecret != "" {
			form.Set("client_secret", cfg.ClientSecret)
		}
		if strings.TrimSpace(req.RedirectURI) != "" {
			form.Set("redirect_uri", strings.TrimSpace(req.RedirectURI))
		}
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, d.TokenEndpoint, strings.NewReader(form.Encode()))
		if err != nil {
			return verifiedSSOIdentity{}, fmt.Errorf("%w: %v", ErrSSOAuthFailed, err)
		}
		httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := m.httpClient.Do(httpReq)
		if err != nil {
			return verifiedSSOIdentity{}, fmt.Errorf("%w: token exchange failed: %v", ErrSSOAuthFailed, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return verifiedSSOIdentity{}, fmt.Errorf("%w: token endpoint returned HTTP %d", ErrSSOAuthFailed, resp.StatusCode)
		}
		var tokResp struct {
			IDToken     string `json:"id_token"`
			AccessToken string `json:"access_token"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, maxSSOHTTPBodyBytes)).Decode(&tokResp); err != nil {
			return verifiedSSOIdentity{}, fmt.Errorf("%w: invalid token endpoint JSON", ErrSSOAuthFailed)
		}
		idToken = strings.TrimSpace(tokResp.IDToken)
		accessToken = strings.TrimSpace(tokResp.AccessToken)
	}

	if idToken != "" {
		return m.verifyOIDCIDToken(ctx, cfg, idToken, getDiscovery)
	}
	if accessToken != "" {
		d := getDiscovery()
		return m.verifyOIDCUserInfo(ctx, d.UserInfoEndpoint, accessToken)
	}
	return verifiedSSOIdentity{}, fmt.Errorf("%w: idToken, accessToken, or authorization code is required", ErrSSOAuthFailed)
}

func (m *Manager) verifyOIDCIDToken(
	ctx context.Context,
	cfg persistedSSOConfig,
	rawToken string,
	getDiscovery func() oidcDiscoveryDoc,
) (verifiedSSOIdentity, error) {
	parts := strings.Split(strings.TrimSpace(rawToken), ".")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return verifiedSSOIdentity{}, fmt.Errorf("%w: malformed OIDC JWT", ErrSSOAuthFailed)
	}

	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return verifiedSSOIdentity{}, fmt.Errorf("%w: invalid OIDC JWT header encoding", ErrSSOAuthFailed)
	}
	var hdr struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil {
		return verifiedSSOIdentity{}, fmt.Errorf("%w: invalid OIDC JWT header JSON", ErrSSOAuthFailed)
	}

	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return verifiedSSOIdentity{}, fmt.Errorf("%w: invalid OIDC JWT signature encoding", ErrSSOAuthFailed)
	}
	signingInput := parts[0] + "." + parts[1]

	switch hdr.Alg {
	case "HS256":
		if strings.TrimSpace(cfg.ClientSecret) == "" {
			return verifiedSSOIdentity{}, fmt.Errorf("%w: HS256 OIDC IDToken requires configured client secret", ErrSSOAuthFailed)
		}
		mac := hmac.New(sha256.New, []byte(cfg.ClientSecret))
		_, _ = mac.Write([]byte(signingInput))
		if !hmac.Equal(sigBytes, mac.Sum(nil)) {
			return verifiedSSOIdentity{}, fmt.Errorf("%w: HS256 signature mismatch", ErrSSOAuthFailed)
		}

	case "RS256":
		d := getDiscovery()
		if err := m.verifyRS256ViaJWKS(ctx, d.JWKSURI, hdr.Kid, signingInput, sigBytes); err != nil {
			return verifiedSSOIdentity{}, err
		}

	default:
		return verifiedSSOIdentity{}, fmt.Errorf("%w: unsupported OIDC JWT alg %q", ErrSSOAuthFailed, hdr.Alg)
	}

	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return verifiedSSOIdentity{}, fmt.Errorf("%w: invalid OIDC JWT claims encoding", ErrSSOAuthFailed)
	}
	var claims struct {
		Iss               string          `json:"iss"`
		Aud               json.RawMessage `json:"aud"`
		Sub               string          `json:"sub"`
		Email             string          `json:"email"`
		PreferredUsername string          `json:"preferred_username"`
		Name              string          `json:"name"`
		Exp               int64           `json:"exp"`
	}
	if err := json.Unmarshal(claimsBytes, &claims); err != nil {
		return verifiedSSOIdentity{}, fmt.Errorf("%w: invalid OIDC JWT claims JSON", ErrSSOAuthFailed)
	}

	normExpectedIss := strings.TrimRight(strings.TrimSpace(cfg.IssuerURL), "/")
	normGotIss := strings.TrimRight(strings.TrimSpace(claims.Iss), "/")
	if normExpectedIss != "" && !strings.EqualFold(normExpectedIss, normGotIss) {
		return verifiedSSOIdentity{}, fmt.Errorf("%w: issuer mismatch", ErrSSOAuthFailed)
	}
	if !audienceMatches(claims.Aud, cfg.ClientID) {
		return verifiedSSOIdentity{}, fmt.Errorf("%w: audience mismatch", ErrSSOAuthFailed)
	}
	if claims.Exp <= m.nowFn().Unix() {
		return verifiedSSOIdentity{}, fmt.Errorf("%w: OIDC IDToken has expired", ErrSSOAuthFailed)
	}

	uname := strings.TrimSpace(claims.PreferredUsername)
	if uname == "" {
		uname = strings.TrimSpace(claims.Name)
	}
	return verifiedSSOIdentity{
		Subject:  strings.TrimSpace(claims.Sub),
		Email:    strings.TrimSpace(claims.Email),
		Username: uname,
	}, nil
}

func audienceMatches(rawAud json.RawMessage, expectedClientID string) bool {
	expectedClientID = strings.TrimSpace(expectedClientID)
	if expectedClientID == "" {
		return true
	}
	if len(rawAud) == 0 {
		return false
	}
	var single string
	if err := json.Unmarshal(rawAud, &single); err == nil {
		return strings.TrimSpace(single) == expectedClientID
	}
	var list []string
	if err := json.Unmarshal(rawAud, &list); err == nil {
		for _, item := range list {
			if strings.TrimSpace(item) == expectedClientID {
				return true
			}
		}
	}
	return false
}

func (m *Manager) verifyRS256ViaJWKS(ctx context.Context, jwksURI, kid, signingInput string, sig []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURI, nil)
	if err != nil {
		return fmt.Errorf("%w: invalid jwks_uri: %v", ErrSSOAuthFailed, err)
	}
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("%w: fetch JWKS failed: %v", ErrSSOAuthFailed, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: JWKS endpoint returned HTTP %d", ErrSSOAuthFailed, resp.StatusCode)
	}

	var jwks struct {
		Keys []struct {
			Kty string `json:"kty"`
			Kid string `json:"kid"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxSSOHTTPBodyBytes)).Decode(&jwks); err != nil {
		return fmt.Errorf("%w: decode JWKS JSON: %v", ErrSSOAuthFailed, err)
	}

	digest := sha256.Sum256([]byte(signingInput))
	for _, k := range jwks.Keys {
		if !strings.EqualFold(k.Kty, "RSA") {
			continue
		}
		if kid != "" && k.Kid != "" && k.Kid != kid {
			continue
		}
		nBytes, nErr := base64.RawURLEncoding.DecodeString(k.N)
		eBytes, eErr := base64.RawURLEncoding.DecodeString(k.E)
		if nErr != nil || eErr != nil || len(nBytes) == 0 || len(eBytes) == 0 {
			continue
		}
		eInt := int(new(big.Int).SetBytes(eBytes).Int64())
		if eInt <= 1 {
			continue
		}
		pub := &rsa.PublicKey{
			N: new(big.Int).SetBytes(nBytes),
			E: eInt,
		}
		if rsa.VerifyPKCS1v15(pub, crypto.SHA256, digest[:], sig) == nil {
			return nil
		}
	}
	return fmt.Errorf("%w: RS256 signature verification failed against JWKS", ErrSSOAuthFailed)
}

func (m *Manager) verifyOIDCUserInfo(ctx context.Context, userInfoURL, accessToken string) (verifiedSSOIdentity, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, userInfoURL, nil)
	if err != nil {
		return verifiedSSOIdentity{}, fmt.Errorf("%w: %v", ErrSSOAuthFailed, err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return verifiedSSOIdentity{}, fmt.Errorf("%w: userinfo request failed: %v", ErrSSOAuthFailed, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return verifiedSSOIdentity{}, fmt.Errorf("%w: userinfo endpoint returned HTTP %d", ErrSSOAuthFailed, resp.StatusCode)
	}

	var info struct {
		Sub               string `json:"sub"`
		Email             string `json:"email"`
		PreferredUsername string `json:"preferred_username"`
		Name              string `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxSSOHTTPBodyBytes)).Decode(&info); err != nil {
		return verifiedSSOIdentity{}, fmt.Errorf("%w: invalid userinfo response", ErrSSOAuthFailed)
	}
	if strings.TrimSpace(info.Sub) == "" && strings.TrimSpace(info.Email) == "" {
		return verifiedSSOIdentity{}, fmt.Errorf("%w: empty userinfo claims", ErrSSOAuthFailed)
	}
	uname := strings.TrimSpace(info.PreferredUsername)
	if uname == "" {
		uname = strings.TrimSpace(info.Name)
	}
	return verifiedSSOIdentity{
		Subject:  strings.TrimSpace(info.Sub),
		Email:    strings.TrimSpace(info.Email),
		Username: uname,
	}, nil
}

func (m *Manager) verifyLDAPLogin(ctx context.Context, cfg persistedSSOConfig, req SSOLoginRequest) (verifiedSSOIdentity, error) {
	email := strings.ToLower(strings.TrimSpace(req.Email))
	username := strings.TrimSpace(req.Username)
	identity := email
	if identity == "" {
		identity = username
	}
	if identity == "" {
		return verifiedSSOIdentity{}, fmt.Errorf("%w: email or username is required for LDAP SSO", ErrSSOAuthFailed)
	}

	// Mode A: Enterprise LDAP Gateway HMAC-SHA256 signed assertion
	if assertion := strings.TrimSpace(req.Assertion); assertion != "" {
		if strings.TrimSpace(cfg.ClientSecret) == "" {
			return verifiedSSOIdentity{}, fmt.Errorf("%w: client secret required to verify LDAP assertion", ErrSSOAuthFailed)
		}
		gotSig, err := hex.DecodeString(assertion)
		if err != nil {
			gotSig, err = base64.RawURLEncoding.DecodeString(assertion)
			if err != nil {
				return verifiedSSOIdentity{}, fmt.Errorf("%w: malformed assertion signature", ErrSSOAuthFailed)
			}
		}
		mac := hmac.New(sha256.New, []byte(cfg.ClientSecret))
		_, _ = mac.Write([]byte(identity))
		if !hmac.Equal(gotSig, mac.Sum(nil)) {
			return verifiedSSOIdentity{}, fmt.Errorf("%w: invalid LDAP assertion signature", ErrSSOAuthFailed)
		}
		return verifiedSSOIdentity{
			Subject:  "ldap:" + identity,
			Email:    email,
			Username: firstNonEmpty(username, email),
		}, nil
	}

	// Mode B: Enterprise LDAP HTTP Auth Connector Webhook
	lowerIss := strings.ToLower(strings.TrimSpace(cfg.IssuerURL))
	if (strings.HasPrefix(lowerIss, "http://") || strings.HasPrefix(lowerIss, "https://")) && req.Password != "" {
		bodyRaw, _ := json.Marshal(map[string]string{
			"clientId": cfg.ClientID,
			"email":    email,
			"username": username,
			"password": req.Password,
		})
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSpace(cfg.IssuerURL), bytes.NewReader(bodyRaw))
		if err != nil {
			return verifiedSSOIdentity{}, fmt.Errorf("%w: %v", ErrSSOAuthFailed, err)
		}
		httpReq.Header.Set("Content-Type", "application/json")
		if cfg.ClientSecret != "" {
			httpReq.Header.Set("X-Client-Secret", cfg.ClientSecret)
		}
		resp, err := m.httpClient.Do(httpReq)
		if err != nil {
			return verifiedSSOIdentity{}, fmt.Errorf("%w: LDAP auth gateway unreachable: %v", ErrSSOAuthFailed, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return verifiedSSOIdentity{}, fmt.Errorf("%w: LDAP authentication rejected (HTTP %d)", ErrSSOAuthFailed, resp.StatusCode)
		}
		var out struct {
			Sub      string `json:"sub"`
			Email    string `json:"email"`
			Username string `json:"username"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, maxSSOHTTPBodyBytes)).Decode(&out)
		return verifiedSSOIdentity{
			Subject:  firstNonEmpty(out.Sub, "ldap:"+identity),
			Email:    firstNonEmpty(strings.ToLower(strings.TrimSpace(out.Email)), email),
			Username: firstNonEmpty(out.Username, username, email),
		}, nil
	}

	return verifiedSSOIdentity{}, fmt.Errorf("%w: valid LDAP assertion or gateway credentials required", ErrSSOAuthFailed)
}

// --- 3. Device Borrowing Approval Workflow ---

// CreateApprovalRequest submits a device borrow request.
type CreateApprovalRequest struct {
	Serial          string `json:"serial"`
	DurationMinutes int    `json:"durationMinutes"`
	Reason          string `json:"reason"`
}

// ReviewApprovalRequest approves or rejects a pending DeviceApproval.
type ReviewApprovalRequest struct {
	Approved *bool  `json:"approved,omitempty"`
	Status   string `json:"status,omitempty"`
}

// SubmitApproval creates a PENDING DeviceApproval record in caller's workspace.
func (m *Manager) SubmitApproval(
	ctx context.Context,
	p auth.Principal,
	req CreateApprovalRequest,
) (protocol.DeviceApproval, error) {
	if m.store == nil {
		return protocol.DeviceApproval{}, errors.New("ee: store not configured")
	}
	serial := strings.TrimSpace(req.Serial)
	reason := strings.TrimSpace(req.Reason)
	if serial == "" {
		return protocol.DeviceApproval{}, fmt.Errorf("%w: device serial is required", ErrInvalidInput)
	}
	if reason == "" {
		reason = "远控真机调试申请"
	}
	dur := req.DurationMinutes
	if dur <= 0 {
		dur = 30
	}
	if dur > 7*24*60 {
		return protocol.DeviceApproval{}, fmt.Errorf("%w: durationMinutes must not exceed 10080 (7 days)", ErrInvalidInput)
	}

	id, err := randomEEID("apr_", 8)
	if err != nil {
		return protocol.DeviceApproval{}, err
	}
	ap := protocol.DeviceApproval{
		ID:              id,
		WorkspaceID:     normalizeWS(p.WorkspaceID),
		Serial:          serial,
		RequesterUserID: p.UserID,
		RequesterName:   firstNonEmpty(p.Username, p.UserID),
		Reason:          reason,
		DurationMinutes: dur,
		Status:          protocol.ApprovalStatusPending,
		CreatedAt:       m.nowFn().UnixMilli(),
	}
	if err := m.store.CreateDeviceApproval(ctx, ap); err != nil {
		return protocol.DeviceApproval{}, err
	}
	return ap, nil
}

// ListApprovals returns device borrow requests and the workspace's active RequireBorrowApproval flag.
func (m *Manager) ListApprovals(ctx context.Context, workspaceID, status string) ([]protocol.DeviceApproval, bool, error) {
	if m.store == nil {
		return []protocol.DeviceApproval{}, false, nil
	}
	wsID := normalizeWS(workspaceID)
	ws, err := m.store.GetWorkspace(ctx, wsID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, false, err
	}
	list, err := m.store.ListDeviceApprovals(ctx, wsID, status)
	if err != nil {
		return nil, false, err
	}
	return list, ws.RequireBorrowApproval, nil
}

// ReviewApproval transitions an approval to APPROVED (computing ExpiresAt = now + duration) or REJECTED.
func (m *Manager) ReviewApproval(
	ctx context.Context,
	reviewer auth.Principal,
	approvalID string,
	req ReviewApprovalRequest,
) (protocol.DeviceApproval, error) {
	if m.store == nil {
		return protocol.DeviceApproval{}, errors.New("ee: store not configured")
	}
	wsID := normalizeWS(reviewer.WorkspaceID)
	existing, err := m.store.GetDeviceApproval(ctx, wsID, approvalID)
	if err != nil {
		return protocol.DeviceApproval{}, err
	}

	var status string
	if s := strings.ToUpper(strings.TrimSpace(req.Status)); s != "" {
		if s != protocol.ApprovalStatusApproved && s != protocol.ApprovalStatusRejected {
			return protocol.DeviceApproval{}, fmt.Errorf("%w: status must be APPROVED or REJECTED", ErrInvalidInput)
		}
		status = s
	} else if req.Approved != nil {
		if *req.Approved {
			status = protocol.ApprovalStatusApproved
		} else {
			status = protocol.ApprovalStatusRejected
		}
	} else {
		return protocol.DeviceApproval{}, fmt.Errorf("%w: approved boolean or status (APPROVED/REJECTED) is required", ErrInvalidInput)
	}

	nowMs := m.nowFn().UnixMilli()
	var expiresAt int64
	if status == protocol.ApprovalStatusApproved {
		expiresAt = nowMs + int64(existing.DurationMinutes)*60*1000
	}
	return m.store.ReviewDeviceApproval(
		ctx,
		wsID,
		existing.ID,
		status,
		firstNonEmpty(reviewer.Username, reviewer.UserID),
		nowMs,
		expiresAt,
	)
}

// SetApprovalPolicy enables or disables mandatory device borrowing approvals on workspaceID.
func (m *Manager) SetApprovalPolicy(ctx context.Context, workspaceID string, requireApproval bool) error {
	if m.store == nil {
		return errors.New("ee: store not configured")
	}
	return m.store.SetWorkspaceBorrowApproval(ctx, normalizeWS(workspaceID), requireApproval)
}

// CheckDeviceBorrowAllowed verifies whether caller p may acquire a remote session on serial.
// When the workspace enables RequireBorrowApproval, non-admin users must hold an active unexpired APPROVED record.
func (m *Manager) CheckDeviceBorrowAllowed(ctx context.Context, p auth.Principal, serial string) error {
	if m.store == nil || IsWorkspaceAdminRole(p.Role) {
		return nil
	}
	wsID := normalizeWS(p.WorkspaceID)
	ws, err := m.store.GetWorkspace(ctx, wsID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		return err
	}
	if !ws.RequireBorrowApproval {
		return nil
	}

	_, err = m.store.GetActiveDeviceApproval(ctx, wsID, strings.TrimSpace(serial), p.UserID, m.nowFn().UnixMilli())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrApprovalRequired
		}
		return err
	}
	return nil
}

// --- 4. Security Audit Logs & Dynamic Anti-Leakage Screen Watermark ---

func addrInPrefixes(addr netip.Addr, prefixes []netip.Prefix) bool {
	if !addr.IsValid() || len(prefixes) == 0 {
		return false
	}
	clean := addr.WithZone("").Unmap()
	for _, pfx := range prefixes {
		if pfx.Contains(clean) || pfx.Contains(addr.WithZone("")) {
			return true
		}
	}
	return false
}

// ExtractClientIP extracts the normalized client IP address from r, honoring X-Forwarded-For / X-Real-IP
// ONLY when the immediate TCP peer explicitly matches one of trustedProxies (never blindly trusting RFC1918 LAN clients).
func ExtractClientIP(r *http.Request, trustedProxies ...netip.Prefix) string {
	if r == nil {
		return ""
	}
	addr := strings.TrimSpace(r.RemoteAddr)
	directHost := strings.Trim(addr, "[]")
	if host, _, err := net.SplitHostPort(addr); err == nil {
		directHost = strings.Trim(host, "[]")
	}
	directAddr, err := netip.ParseAddr(directHost)
	if err == nil {
		directAddr = directAddr.WithZone("").Unmap()
		directHost = directAddr.String()
	}

	if err == nil && addrInPrefixes(directAddr, trustedProxies) {
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			parts := strings.Split(xff, ",")
			var fallback string
			for i := len(parts) - 1; i >= 0; i-- {
				hop, hopErr := netip.ParseAddr(strings.TrimSpace(parts[i]))
				if hopErr != nil {
					continue
				}
				hop = hop.WithZone("").Unmap()
				fallback = hop.String()
				if !addrInPrefixes(hop, trustedProxies) {
					return hop.String()
				}
			}
			if fallback != "" {
				return fallback
			}
		}
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			if ip, xErr := netip.ParseAddr(xri); xErr == nil {
				return ip.WithZone("").Unmap().String()
			}
		}
	}
	return directHost
}

// ExtractClientIP resolves the client IP using the Manager's configured TrustedProxies.
func (m *Manager) ExtractClientIP(r *http.Request) string {
	if m == nil {
		return ExtractClientIP(r)
	}
	return ExtractClientIP(r, m.trustedProxies...)
}

// RecordAudit appends an immutable operational/security AuditLogEntry using Principal from ctx.
func (m *Manager) RecordAudit(
	ctx context.Context,
	r *http.Request,
	action, targetType, targetID, detail string,
) {
	p, _ := auth.PrincipalFromContext(ctx)
	m.RecordAuditWithPrincipal(ctx, p, r, action, targetType, targetID, detail)
}

// RecordAuditWithPrincipal appends an immutable operational/security AuditLogEntry for actor p.
func (m *Manager) RecordAuditWithPrincipal(
	ctx context.Context,
	p auth.Principal,
	r *http.Request,
	action, targetType, targetID, detail string,
) {
	if m == nil || m.store == nil || strings.TrimSpace(action) == "" {
		return
	}
	id, err := randomEEID("aud_", 10)
	if err != nil {
		return
	}
	_ = m.store.AppendAuditLog(ctx, protocol.AuditLogEntry{
		ID:          id,
		WorkspaceID: normalizeWS(p.WorkspaceID),
		ActorUserID: p.UserID,
		ActorName:   p.Username,
		ActorRole:   p.Role,
		Action:      strings.TrimSpace(action),
		TargetType:  strings.TrimSpace(targetType),
		TargetID:    strings.TrimSpace(targetID),
		Detail:      strings.TrimSpace(detail),
		RemoteIP:    m.ExtractClientIP(r),
		CreatedAt:   m.nowFn().UnixMilli(),
	})
}

// ListAuditLogs queries recent workspace-scoped security audit events.
func (m *Manager) ListAuditLogs(ctx context.Context, workspaceID, action string, limit int) ([]protocol.AuditLogEntry, error) {
	if m.store == nil {
		return []protocol.AuditLogEntry{}, nil
	}
	return m.store.ListAuditLogs(ctx, normalizeWS(workspaceID), action, limit)
}

func defaultWatermarkPolicy(workspaceID string) protocol.WatermarkPolicy {
	return protocol.WatermarkPolicy{
		WorkspaceID:   normalizeWS(workspaceID),
		Enabled:       false,
		ShowUsername:  true,
		ShowIP:        true,
		ShowTimestamp: true,
		CustomText:    "AeroTest Confidential",
		Opacity:       0.18,
	}
}

// GetWatermarkPolicy returns the workspace's dynamic anti-leakage screen watermark policy.
func (m *Manager) GetWatermarkPolicy(ctx context.Context, workspaceID string) (protocol.WatermarkPolicy, error) {
	wsID := normalizeWS(workspaceID)
	def := defaultWatermarkPolicy(wsID)
	if m.store == nil {
		return def, nil
	}
	raw, err := m.store.GetSetting(ctx, watermarkSettingPrefix+wsID)
	if err != nil || strings.TrimSpace(raw) == "" {
		return def, nil
	}
	var loaded protocol.WatermarkPolicy
	if err := json.Unmarshal([]byte(raw), &loaded); err != nil {
		return def, nil
	}
	loaded.WorkspaceID = wsID
	if loaded.Opacity <= 0 || loaded.Opacity > 1 {
		loaded.Opacity = 0.18
	}
	return loaded, nil
}

// UpdateWatermarkPolicy validates and persists a workspace's dynamic screen watermark policy.
func (m *Manager) UpdateWatermarkPolicy(
	ctx context.Context,
	workspaceID string,
	req protocol.WatermarkPolicy,
) (protocol.WatermarkPolicy, error) {
	if m.store == nil {
		return protocol.WatermarkPolicy{}, errors.New("ee: store not configured")
	}
	wsID := normalizeWS(workspaceID)
	if req.Opacity < 0 || req.Opacity > 1 {
		return protocol.WatermarkPolicy{}, fmt.Errorf("%w: opacity must be between 0.0 and 1.0", ErrInvalidInput)
	}
	opacity := req.Opacity
	if opacity == 0 {
		opacity = 0.18
	}

	policy := protocol.WatermarkPolicy{
		WorkspaceID:   wsID,
		Enabled:       req.Enabled,
		ShowUsername:  req.ShowUsername,
		ShowIP:        req.ShowIP,
		ShowTimestamp: req.ShowTimestamp,
		CustomText:    strings.TrimSpace(req.CustomText),
		Opacity:       opacity,
	}
	raw, err := json.Marshal(policy)
	if err != nil {
		return protocol.WatermarkPolicy{}, fmt.Errorf("ee: encode watermark policy: %w", err)
	}
	if err := m.store.SetSetting(ctx, watermarkSettingPrefix+wsID, string(raw)); err != nil {
		return protocol.WatermarkPolicy{}, err
	}
	return policy, nil
}

// --- 5. Cloud Usage & AI Credit Billing ---

// BillingUsage summarizes a workspace's plan, AI credit quota/consumption, and metered remote device duration.
type BillingUsage struct {
	protocol.WorkspaceInfo
	WorkspaceID           string `json:"workspaceId"`
	RemainingAICredits    int    `json:"remainingAiCredits"`
	UsedDeviceSeconds     int64  `json:"usedDeviceSeconds"`
	RequireBorrowApproval bool   `json:"requireBorrowApproval"`
}

// BillingPlanUpdateRequest upgrades a workspace's subscription plan and/or adjusts concurrent run & AI credit quotas.
type BillingPlanUpdateRequest struct {
	Plan              string `json:"plan,omitempty"`
	MaxConcurrentRuns *int   `json:"maxConcurrentRuns,omitempty"`
	MonthlyAICredits  *int   `json:"monthlyAiCredits,omitempty"`
	ResetUsedCredits  bool   `json:"resetUsedCredits,omitempty"`
}

func toBillingUsage(ws store.WorkspaceRecord) BillingUsage {
	rem := ws.MonthlyAICredits - ws.UsedAICredits
	if rem < 0 {
		rem = 0
	}
	return BillingUsage{
		WorkspaceInfo:         ws.WorkspaceInfo,
		WorkspaceID:           ws.ID,
		RemainingAICredits:    rem,
		UsedDeviceSeconds:     ws.UsedDeviceSeconds,
		RequireBorrowApproval: ws.RequireBorrowApproval,
	}
}

// ConsumeAICredit implements ai.CreditMeter, atomically incrementing used_ai_credits and enforcing monthly_ai_credits.
func (m *Manager) ConsumeAICredit(ctx context.Context, workspaceID, _ string) error {
	if m == nil || m.store == nil {
		return nil
	}
	wsID := normalizeWS(workspaceID)
	_, err := m.store.ConsumeWorkspaceAICredit(ctx, wsID, 1)
	if err != nil {
		if errors.Is(err, store.ErrAIQuotaExceeded) {
			return fmt.Errorf("%w: %v", ErrAIQuotaExceeded, err)
		}
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		return err
	}
	return nil
}

// AddDeviceUsageSeconds adds elapsed remote-control seconds to workspaceID's cumulative meter.
func (m *Manager) AddDeviceUsageSeconds(ctx context.Context, workspaceID string, seconds int64) (store.WorkspaceRecord, error) {
	if m.store == nil {
		return store.WorkspaceRecord{}, errors.New("ee: store not configured")
	}
	return m.store.AddWorkspaceDeviceSeconds(ctx, normalizeWS(workspaceID), seconds)
}

// SettleSessionUsage computes elapsed seconds for a terminated remote session (minimum 1s)
// and bills workspaceID at most once per unique sessionID.
func (m *Manager) SettleSessionUsage(
	ctx context.Context,
	sessionID, workspaceID string,
	acquiredAtMs, endedAtMs int64,
) (int64, error) {
	if m == nil || m.store == nil {
		return 0, nil
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return 0, nil
	}
	if endedAtMs <= 0 {
		endedAtMs = m.nowFn().UnixMilli()
	}

	m.settledMu.Lock()
	if _, already := m.settledSet[sessionID]; already {
		m.settledMu.Unlock()
		return 0, nil
	}
	if len(m.settledOrder) >= maxSettledSessionCache {
		oldest := m.settledOrder[0]
		m.settledOrder = m.settledOrder[1:]
		delete(m.settledSet, oldest)
	}
	m.settledOrder = append(m.settledOrder, sessionID)
	m.settledSet[sessionID] = struct{}{}
	m.settledMu.Unlock()

	var elapsedSec int64 = 1
	if acquiredAtMs > 0 && endedAtMs > acquiredAtMs {
		elapsedSec = (endedAtMs - acquiredAtMs + 999) / 1000
		if elapsedSec < 1 {
			elapsedSec = 1
		}
	}

	if _, err := m.store.AddWorkspaceDeviceSeconds(ctx, normalizeWS(workspaceID), elapsedSec); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return 0, nil
		}
		m.settledMu.Lock()
		delete(m.settledSet, sessionID)
		for i := len(m.settledOrder) - 1; i >= 0; i-- {
			if m.settledOrder[i] == sessionID {
				m.settledOrder = append(m.settledOrder[:i], m.settledOrder[i+1:]...)
				break
			}
		}
		m.settledMu.Unlock()
		return 0, err
	}
	return elapsedSec, nil
}

// GetBillingUsage returns current metered Cloud usage and quota state for workspaceID.
func (m *Manager) GetBillingUsage(ctx context.Context, workspaceID string) (BillingUsage, error) {
	if m.store == nil {
		return BillingUsage{}, errors.New("ee: store not configured")
	}
	ws, err := m.store.GetWorkspace(ctx, normalizeWS(workspaceID))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return BillingUsage{}, ErrWorkspaceNotFound
		}
		return BillingUsage{}, err
	}
	return toBillingUsage(ws), nil
}

// UpdateBillingPlan upgrades a workspace's subscription plan and/or updates its concurrency & AI credit quotas.
func (m *Manager) UpdateBillingPlan(
	ctx context.Context,
	workspaceID string,
	req BillingPlanUpdateRequest,
) (BillingUsage, error) {
	if m.store == nil {
		return BillingUsage{}, errors.New("ee: store not configured")
	}
	wsID := normalizeWS(workspaceID)
	cur, err := m.store.GetWorkspace(ctx, wsID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return BillingUsage{}, ErrWorkspaceNotFound
		}
		return BillingUsage{}, err
	}

	plan := cur.Plan
	planChanged := false
	if strings.TrimSpace(req.Plan) != "" {
		validated, pErr := validatePlan(req.Plan)
		if pErr != nil {
			return BillingUsage{}, pErr
		}
		planChanged = validated != cur.Plan
		plan = validated
	}

	defRuns, defCredits := planDefaults(plan)
	maxRuns := cur.MaxConcurrentRuns
	if req.MaxConcurrentRuns != nil {
		if *req.MaxConcurrentRuns <= 0 {
			return BillingUsage{}, fmt.Errorf("%w: maxConcurrentRuns must be > 0", ErrInvalidInput)
		}
		maxRuns = *req.MaxConcurrentRuns
	} else if planChanged {
		maxRuns = defRuns
	}

	credits := cur.MonthlyAICredits
	if req.MonthlyAICredits != nil {
		if *req.MonthlyAICredits < 0 {
			return BillingUsage{}, fmt.Errorf("%w: monthlyAiCredits must be >= 0", ErrInvalidInput)
		}
		credits = *req.MonthlyAICredits
	} else if planChanged {
		credits = defCredits
	}

	updated, err := m.store.UpdateWorkspaceBilling(ctx, wsID, plan, maxRuns, credits, req.ResetUsedCredits)
	if err != nil {
		return BillingUsage{}, err
	}
	return toBillingUsage(updated), nil
}

func validateSSOIssuerURL(proto, rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return fmt.Errorf("%w: invalid issuerUrl %q", ErrInvalidInput, rawURL)
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	switch proto {
	case protocol.SSOProtocolOIDC:
		if scheme != "http" && scheme != "https" {
			return fmt.Errorf("%w: OIDC issuerUrl must use http or https scheme", ErrInvalidInput)
		}
		if _, err := protocol.ValidateCustomEndpointURL(rawURL); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidInput, err)
		}
	case protocol.SSOProtocolLDAP:
		if scheme != "ldap" && scheme != "ldaps" && scheme != "http" && scheme != "https" {
			return fmt.Errorf("%w: LDAP issuerUrl must use ldap, ldaps, http, or https scheme", ErrInvalidInput)
		}
		if scheme == "http" || scheme == "https" {
			if _, err := protocol.ValidateCustomEndpointURL(rawURL); err != nil {
				return fmt.Errorf("%w: %v", ErrInvalidInput, err)
			}
		}
	}
	return nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func sanitizeSlug(raw string) string {
	var b strings.Builder
	for i := 0; i < len(raw) && b.Len() < 32; i++ {
		c := raw[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "member"
	}
	return b.String()
}

func randomEEID(prefix string, numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("ee: crypto/rand failed: %w", err)
	}
	return prefix + hex.EncodeToString(buf), nil
}
