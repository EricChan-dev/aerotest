package ee

import (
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
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

func newTestEEManager(t *testing.T, nowFn func() time.Time) (*Manager, store.Store, auth.AuthProvider) {
	t.Helper()
	ctx := context.Background()
	st, err := store.OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite() error: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	authProv, err := auth.NewDefaultProvider(ctx, auth.Config{
		Store:      st,
		Mode:       auth.ModeServer,
		JWTSecret:  "test-ee-jwt-secret-0123456789abcdef",
		BcryptCost: 4,
		Now:        nowFn,
	})
	if err != nil {
		t.Fatalf("NewDefaultProvider() error: %v", err)
	}

	mgr := NewManager(Config{
		Store: st,
		Auth:  authProv,
		Now:   nowFn,
	})
	return mgr, st, authProv
}

func TestCheckPermissionAndMultiTenantWorkspaceResolution(t *testing.T) {
	ctx := context.Background()
	mgr, _, _ := newTestEEManager(t, nil)

	// 1. RBAC Role Hierarchy: super_admin/admin > workspace_admin > qa_engineer > developer > viewer
	if !CheckPermission(string(protocol.RoleSuperAdmin), PermSystemAdmin) || !CheckPermission("admin", PermSystemAdmin) {
		t.Fatalf("expected super_admin and admin to hold PermSystemAdmin")
	}
	if CheckPermission(string(protocol.RoleWorkspaceAdmin), PermSystemAdmin) {
		t.Fatalf("workspace_admin must not hold PermSystemAdmin")
	}
	if !CheckPermission(string(protocol.RoleWorkspaceAdmin), PermWorkspaceAdmin) {
		t.Fatalf("expected workspace_admin to hold PermWorkspaceAdmin")
	}
	if CheckPermission(string(protocol.RoleQAEngineer), PermWorkspaceAdmin) {
		t.Fatalf("qa_engineer must not hold PermWorkspaceAdmin")
	}
	if !CheckPermission(string(protocol.RoleQAEngineer), PermCaseDelete) {
		t.Fatalf("qa_engineer must hold PermCaseDelete")
	}
	if CheckPermission(string(protocol.RoleDeveloper), PermCaseDelete) {
		t.Fatalf("developer must not hold PermCaseDelete")
	}
	if !CheckPermission(string(protocol.RoleDeveloper), PermAppManage) || !CheckPermission(string(protocol.RoleDeveloper), PermShellAccess) {
		t.Fatalf("developer must hold PermAppManage and PermShellAccess")
	}
	// Viewer is strictly read-only
	if !CheckPermission(string(protocol.RoleViewer), PermRead) {
		t.Fatalf("viewer must hold PermRead")
	}
	for _, forbiddenPerm := range []Permission{
		PermDeviceControl,
		PermAppManage,
		PermShellAccess,
		PermCaseWrite,
		PermCaseDelete,
		PermApprovalRequest,
		PermWorkspaceAdmin,
		PermSystemAdmin,
	} {
		if CheckPermission(string(protocol.RoleViewer), forbiddenPerm) {
			t.Fatalf("viewer must NOT hold %s", forbiddenPerm)
		}
	}

	// 2. Multi-Tenant Workspace Isolation via X-AeroTest-Workspace
	wsA, err := mgr.CreateWorkspace(ctx, CreateWorkspaceRequest{
		ID:   "ws_tenant_a",
		Name: "Tenant A",
		Plan: protocol.WorkspacePlanEnterprise,
	})
	if err != nil {
		t.Fatalf("CreateWorkspace(ws_tenant_a) error: %v", err)
	}
	_, err = mgr.CreateWorkspace(ctx, CreateWorkspaceRequest{
		ID:   "ws_tenant_b",
		Name: "Tenant B",
		Plan: protocol.WorkspacePlanCloudPro,
	})
	if err != nil {
		t.Fatalf("CreateWorkspace(ws_tenant_b) error: %v", err)
	}

	_, err = mgr.UpsertMember(ctx, wsA.ID, "admin", UpsertMemberRequest{
		UserID:   "usr_alice",
		Username: "alice",
		Role:     protocol.RoleViewer,
	})
	if err != nil {
		t.Fatalf("UpsertMember(alice -> ws_tenant_a) error: %v", err)
	}

	aliceBase := auth.Principal{
		UserID:      "usr_alice",
		Username:    "alice",
		Role:        "member",
		WorkspaceID: protocol.DefaultWorkspaceID,
	}

	// Alice can switch to ws_tenant_a and inherits her assigned workspace role ("viewer")
	resolvedA, err := mgr.ResolvePrincipalWorkspace(ctx, aliceBase, "ws_tenant_a")
	if err != nil {
		t.Fatalf("ResolvePrincipalWorkspace(ws_tenant_a) error: %v", err)
	}
	if resolvedA.WorkspaceID != "ws_tenant_a" || resolvedA.Role != string(protocol.RoleViewer) {
		t.Fatalf("expected WorkspaceID=ws_tenant_a, Role=viewer; got %+v", resolvedA)
	}

	// Alice CANNOT switch to ws_tenant_b (cross-tenant access denied -> ErrForbidden)
	if _, err := mgr.ResolvePrincipalWorkspace(ctx, aliceBase, "ws_tenant_b"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("ResolvePrincipalWorkspace(ws_tenant_b) = %v, want ErrForbidden", err)
	}

	// System admin CAN switch to ws_tenant_b
	adminBase := auth.Principal{
		UserID:      "usr_root",
		Username:    "root",
		Role:        "admin",
		WorkspaceID: protocol.DefaultWorkspaceID,
	}
	resolvedAdmin, err := mgr.ResolvePrincipalWorkspace(ctx, adminBase, "ws_tenant_b")
	if err != nil || resolvedAdmin.WorkspaceID != "ws_tenant_b" {
		t.Fatalf("admin ResolvePrincipalWorkspace(ws_tenant_b) = %+v, err=%v", resolvedAdmin, err)
	}
}

func TestEnterpriseSSO_OIDC_RS256_UserInfo_AndDomainEnforcement(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1750000000, 0)
	mgr, _, _ := newTestEEManager(t, func() time.Time { return now })

	// Generate real RSA-2048 keypair to test OIDC RS256 JWKS verification + UserInfo endpoint
	rsaPriv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa.GenerateKey() error: %v", err)
	}

	var idpURL string
	idpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":            idpURL,
				"jwks_uri":          idpURL + "/jwks.json",
				"userinfo_endpoint": idpURL + "/userinfo",
			})
		case "/jwks.json":
			nB64 := base64.RawURLEncoding.EncodeToString(rsaPriv.PublicKey.N.Bytes())
			eBytes := big.NewInt(int64(rsaPriv.PublicKey.E)).Bytes()
			eB64 := base64.RawURLEncoding.EncodeToString(eBytes)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"keys": []map[string]any{
					{
						"kty": "RSA",
						"kid": "idp-key-1",
						"alg": "RS256",
						"use": "sig",
						"n":   nB64,
						"e":   eB64,
					},
				},
			})
		case "/userinfo":
			if r.Header.Get("Authorization") != "Bearer valid-oidc-access-token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sub":                "oidc_sub_888",
				"email":              "dev.lead@corp.example.com",
				"preferred_username": "dev.lead",
				"email_verified":     true,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer idpSrv.Close()
	idpURL = idpSrv.URL

	// Configure SSO with client secret & verify secret is masked on GET
	savedCfg, err := mgr.UpdateSSOConfig(ctx, protocol.DefaultWorkspaceID, SSOConfigUpdateRequest{
		Enabled:        true,
		Protocol:       protocol.SSOProtocolOIDC,
		IssuerURL:      idpURL,
		ClientID:       "aerotest-enterprise-client",
		ClientSecret:   "super-secret-oidc-client-key-9999",
		AllowedDomains: []string{"corp.example.com"},
		DefaultRole:    protocol.RoleQAEngineer,
	})
	if err != nil {
		t.Fatalf("UpdateSSOConfig() error: %v", err)
	}
	if !savedCfg.HasClientSecret || strings.Contains(savedCfg.ClientSecretMasked, "super-secret-oidc") {
		t.Fatalf("client secret was not properly masked: %+v", savedCfg)
	}

	gotCfg, err := mgr.GetSSOConfig(ctx, protocol.DefaultWorkspaceID)
	if err != nil || !gotCfg.HasClientSecret || strings.Contains(gotCfg.ClientSecretMasked, "super-secret-oidc") {
		t.Fatalf("GetSSOConfig() leaked or lost secret: %+v, err=%v", gotCfg, err)
	}

	// Sign RS256 OIDC ID Token
	signRS256IDToken := func(email string) string {
		t.Helper()
		hdrJSON, _ := json.Marshal(map[string]any{"alg": "RS256", "typ": "JWT", "kid": "idp-key-1"})
		claimsJSON, _ := json.Marshal(map[string]any{
			"iss":   idpURL,
			"aud":   "aerotest-enterprise-client",
			"sub":   "sub_" + email,
			"email": email,
			"iat":   now.Unix(),
			"exp":   now.Add(10 * time.Minute).Unix(),
		})
		unsigned := base64.RawURLEncoding.EncodeToString(hdrJSON) + "." + base64.RawURLEncoding.EncodeToString(claimsJSON)
		digest := sha256.Sum256([]byte(unsigned))
		sig, sErr := rsa.SignPKCS1v15(rand.Reader, rsaPriv, crypto.SHA256, digest[:])
		if sErr != nil {
			t.Fatalf("rsa.SignPKCS1v15: %v", sErr)
		}
		return unsigned + "." + base64.RawURLEncoding.EncodeToString(sig)
	}

	// 0) Test OIDC RS256 IDToken verified against IdP /.well-known/openid-configuration -> jwks_uri
	rsaTok := signRS256IDToken("rsa.engineer@corp.example.com")
	rsaJWT, rsaPrincipal, err := mgr.AuthenticateSSO(ctx, SSOLoginRequest{
		WorkspaceID: protocol.DefaultWorkspaceID,
		IDToken:     rsaTok,
	})
	if err != nil || rsaJWT == "" || rsaPrincipal.Username != "rsa.engineer@corp.example.com" {
		t.Fatalf("AuthenticateSSO(RS256 IDToken) = %+v, tok=%q, err=%v", rsaPrincipal, rsaJWT, err)
	}

	// 1) Test OIDC AccessToken -> UserInfo endpoint auto-provisioning
	tok, principal, err := mgr.AuthenticateSSO(ctx, SSOLoginRequest{
		WorkspaceID: protocol.DefaultWorkspaceID,
		AccessToken: "valid-oidc-access-token",
	})
	if err != nil {
		t.Fatalf("AuthenticateSSO(AccessToken) error: %v", err)
	}
	if tok == "" || principal.Username != "dev.lead@corp.example.com" || principal.Role != string(protocol.RoleQAEngineer) {
		t.Fatalf("unexpected SSO principal: %+v, tok=%q", principal, tok)
	}

	// Verify both RS256 and UserInfo SSO users were auto-provisioned into workspace_members
	members, err := mgr.ListMembers(ctx, protocol.DefaultWorkspaceID)
	if err != nil || len(members) != 2 || members[0].Role != protocol.RoleQAEngineer || members[1].Role != protocol.RoleQAEngineer {
		t.Fatalf("expected 2 auto-provisioned WorkspaceMembers, got %+v, err=%v", members, err)
	}

	// 2) Test HS256 OIDC IDToken with disallowed domain -> rejected!
	buildHS256IDToken := func(secret, email string) string {
		hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
		claimsRaw, _ := json.Marshal(map[string]any{
			"iss":   idpURL,
			"aud":   "aerotest-enterprise-client",
			"sub":   "hs_sub_" + email,
			"email": email,
			"exp":   now.Add(15 * time.Minute).Unix(),
		})
		unsigned := hdr + "." + base64.RawURLEncoding.EncodeToString(claimsRaw)
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write([]byte(unsigned))
		return unsigned + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	}

	badDomainTok := buildHS256IDToken("super-secret-oidc-client-key-9999", "attacker@gmail.com")
	if _, _, err := mgr.AuthenticateSSO(ctx, SSOLoginRequest{
		WorkspaceID: protocol.DefaultWorkspaceID,
		IDToken:     badDomainTok,
	}); !errors.Is(err, ErrSSODomainForbidden) {
		t.Fatalf("expected ErrSSODomainForbidden for disallowed domain, got %v", err)
	}

	// Forged signature -> rejected!
	forgedTok := buildHS256IDToken("wrong-secret", "alice@corp.example.com")
	if _, _, err := mgr.AuthenticateSSO(ctx, SSOLoginRequest{
		WorkspaceID: protocol.DefaultWorkspaceID,
		IDToken:     forgedTok,
	}); err == nil {
		t.Fatalf("expected forged OIDC IDToken signature to be rejected")
	}

	// Valid HS256 IDToken with allowed domain -> succeeds!
	goodTok := buildHS256IDToken("super-secret-oidc-client-key-9999", "qa.alice@corp.example.com")
	jwtSession, aliceP, err := mgr.AuthenticateSSO(ctx, SSOLoginRequest{
		WorkspaceID: protocol.DefaultWorkspaceID,
		IDToken:     goodTok,
	})
	if err != nil || jwtSession == "" || aliceP.Username != "qa.alice@corp.example.com" {
		t.Fatalf("AuthenticateSSO(valid HS256 IDToken) = %+v, tok=%q, err=%v", aliceP, jwtSession, err)
	}
}

func TestDeviceBorrowApprovalAndCloudBillingQuota(t *testing.T) {
	ctx := context.Background()
	curTime := time.Unix(1750001000, 0)
	mgr, _, _ := newTestEEManager(t, func() time.Time { return curTime })

	// Enable borrow approval policy on default workspace
	if err := mgr.SetApprovalPolicy(ctx, protocol.DefaultWorkspaceID, true); err != nil {
		t.Fatalf("SetApprovalPolicy(true) error: %v", err)
	}

	qaUser := auth.Principal{
		UserID:      "usr_qa_1",
		Username:    "qa_zhang",
		Role:        string(protocol.RoleQAEngineer),
		WorkspaceID: protocol.DefaultWorkspaceID,
	}
	wsAdmin := auth.Principal{
		UserID:      "usr_ws_admin",
		Username:    "lead_wang",
		Role:        string(protocol.RoleWorkspaceAdmin),
		WorkspaceID: protocol.DefaultWorkspaceID,
	}

	// Before approval, non-admin QA engineer is blocked with ErrApprovalRequired
	if err := mgr.CheckDeviceBorrowAllowed(ctx, qaUser, "SERIAL_XIAOMI_14"); !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("CheckDeviceBorrowAllowed(no approval) = %v, want ErrApprovalRequired", err)
	}
	// Workspace admin bypasses borrow approval requirement
	if err := mgr.CheckDeviceBorrowAllowed(ctx, wsAdmin, "SERIAL_XIAOMI_14"); err != nil {
		t.Fatalf("admin CheckDeviceBorrowAllowed() = %v, want nil", err)
	}

	// Submit borrow request (15 minutes)
	ap, err := mgr.SubmitApproval(ctx, qaUser, CreateApprovalRequest{
		Serial:          "SERIAL_XIAOMI_14",
		DurationMinutes: 15,
		Reason:          "回归登录与推送",
	})
	if err != nil {
		t.Fatalf("SubmitApproval() error: %v", err)
	}

	// Approve request
	approvedBool := true
	reviewed, err := mgr.ReviewApproval(ctx, wsAdmin, ap.ID, ReviewApprovalRequest{
		Approved: &approvedBool,
	})
	if err != nil {
		t.Fatalf("ReviewApproval() error: %v", err)
	}
	if reviewed.Status != protocol.ApprovalStatusApproved || reviewed.ExpiresAt <= curTime.UnixMilli() {
		t.Fatalf("unexpected reviewed approval: %+v", reviewed)
	}

	// Now QA engineer is permitted to acquire session!
	if err := mgr.CheckDeviceBorrowAllowed(ctx, qaUser, "SERIAL_XIAOMI_14"); err != nil {
		t.Fatalf("CheckDeviceBorrowAllowed(approved) = %v, want nil", err)
	}

	// Advance clock past 15m expiration -> blocked again!
	curTime = curTime.Add(16 * time.Minute)
	if err := mgr.CheckDeviceBorrowAllowed(ctx, qaUser, "SERIAL_XIAOMI_14"); !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("CheckDeviceBorrowAllowed(expired) = %v, want ErrApprovalRequired", err)
	}

	// Test Cloud AI Credit Metering + Idempotent Session Device-Seconds Billing
	quota2 := 2
	if _, err := mgr.UpdateBillingPlan(ctx, protocol.DefaultWorkspaceID, BillingPlanUpdateRequest{
		Plan:             protocol.WorkspacePlanCommunity,
		MonthlyAICredits: &quota2,
	}); err != nil {
		t.Fatalf("UpdateBillingPlan(2 credits) error: %v", err)
	}

	if err := mgr.ConsumeAICredit(ctx, protocol.DefaultWorkspaceID, "generate_case"); err != nil {
		t.Fatalf("ConsumeAICredit(1) error: %v", err)
	}
	if err := mgr.ConsumeAICredit(ctx, protocol.DefaultWorkspaceID, "diagnose_logs"); err != nil {
		t.Fatalf("ConsumeAICredit(2) error: %v", err)
	}
	if err := mgr.ConsumeAICredit(ctx, protocol.DefaultWorkspaceID, "analyze_run"); !errors.Is(err, ErrAIQuotaExceeded) {
		t.Fatalf("ConsumeAICredit(3 - exhausted) = %v, want ErrAIQuotaExceeded", err)
	}

	// Settle a 130-second remote session twice -> idempotent per sessionID!
	sec1, err := mgr.SettleSessionUsage(ctx, "ses_demo_1", protocol.DefaultWorkspaceID, 1_000_000, 1_130_000)
	if err != nil || sec1 != 130 {
		t.Fatalf("SettleSessionUsage(1st) = %d, err=%v; want 130", sec1, err)
	}
	sec2, err := mgr.SettleSessionUsage(ctx, "ses_demo_1", protocol.DefaultWorkspaceID, 1_000_000, 1_130_000)
	if err != nil || sec2 != 0 {
		t.Fatalf("SettleSessionUsage(duplicate) = %d, err=%v; want 0", sec2, err)
	}

	usage, err := mgr.GetBillingUsage(ctx, protocol.DefaultWorkspaceID)
	if err != nil {
		t.Fatalf("GetBillingUsage() error: %v", err)
	}
	if usage.UsedAICredits != 2 || usage.RemainingAICredits != 0 || usage.UsedDeviceSeconds != 130 || usage.UsedDeviceMinutes != 3 {
		t.Fatalf("unexpected billing usage: %+v", usage)
	}

	// Verify LDAP HMAC assertion login as well
	_, err = mgr.UpdateSSOConfig(ctx, protocol.DefaultWorkspaceID, SSOConfigUpdateRequest{
		Enabled:        true,
		Protocol:       protocol.SSOProtocolLDAP,
		IssuerURL:      "ldap://directory.corp.internal",
		ClientID:       "aerotest-ldap-bridge",
		ClientSecret:   "ldap-bridge-hmac-secret-1234",
		AllowedDomains: []string{"corp.internal"},
		DefaultRole:    protocol.RoleDeveloper,
	})
	if err != nil {
		t.Fatalf("UpdateSSOConfig(LDAP) error: %v", err)
	}
	mac := hmac.New(sha256.New, []byte("ldap-bridge-hmac-secret-1234"))
	_, _ = mac.Write([]byte("bob@corp.internal"))
	assertion := hex.EncodeToString(mac.Sum(nil))

	ldapTok, ldapUser, err := mgr.AuthenticateSSO(ctx, SSOLoginRequest{
		WorkspaceID: protocol.DefaultWorkspaceID,
		Email:       "bob@corp.internal",
		Assertion:   assertion,
	})
	if err != nil || ldapTok == "" || ldapUser.Role != string(protocol.RoleDeveloper) {
		t.Fatalf("LDAP assertion AuthenticateSSO() = %+v, tok=%q, err=%v", ldapUser, ldapTok, err)
	}
}

func TestAuditRecordingAndDynamicWatermarkPolicy(t *testing.T) {
	ctx := context.Background()
	mgr, _, _ := newTestEEManager(t, nil)

	defWM, err := mgr.GetWatermarkPolicy(ctx, protocol.DefaultWorkspaceID)
	if err != nil {
		t.Fatalf("GetWatermarkPolicy(default) error: %v", err)
	}
	if defWM.WorkspaceID != protocol.DefaultWorkspaceID || defWM.Opacity <= 0 {
		t.Fatalf("unexpected default watermark policy: %+v", defWM)
	}

	updatedWM, err := mgr.UpdateWatermarkPolicy(ctx, protocol.DefaultWorkspaceID, protocol.WatermarkPolicy{
		Enabled:       true,
		ShowUsername:  true,
		ShowIP:        true,
		ShowTimestamp: true,
		CustomText:    "严禁外传 - AeroTest Enterprise",
		Opacity:       0.25,
	})
	if err != nil {
		t.Fatalf("UpdateWatermarkPolicy() error: %v", err)
	}
	if !updatedWM.Enabled || updatedWM.Opacity != 0.25 || updatedWM.CustomText != "严禁外传 - AeroTest Enterprise" {
		t.Fatalf("unexpected updated watermark: %+v", updatedWM)
	}

	actor := auth.Principal{
		UserID:      "usr_sec_admin",
		Username:    "sec_admin",
		Role:        string(protocol.RoleSuperAdmin),
		WorkspaceID: protocol.DefaultWorkspaceID,
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions", nil)
	req.RemoteAddr = "192.168.10.88:54321"
	mgr.RecordAudit(auth.ContextWithPrincipal(ctx, actor), req, "session.acquire", "device", "DEV_001", "preset=hd")

	logs, err := mgr.ListAuditLogs(ctx, protocol.DefaultWorkspaceID, "session.acquire", 20)
	if err != nil || len(logs) != 1 {
		t.Fatalf("ListAuditLogs() = %+v, err=%v; want 1 entry", logs, err)
	}
	if logs[0].ActorName != "sec_admin" || logs[0].RemoteIP != "192.168.10.88" || logs[0].TargetID != "DEV_001" {
		t.Fatalf("unexpected audit log entry: %+v", logs[0])
	}
}

type failingDeviceSecondsStore struct {
	store.Store
	failNext bool
}

func (f *failingDeviceSecondsStore) AddWorkspaceDeviceSeconds(ctx context.Context, id string, seconds int64) (store.WorkspaceRecord, error) {
	if f.failNext {
		f.failNext = false
		return store.WorkspaceRecord{}, errors.New("sqlite: transient SQLITE_BUSY error")
	}
	return f.Store.AddWorkspaceDeviceSeconds(ctx, id, seconds)
}

func TestPhase3SecurityHardening_RBAC_SSOTakeover_Revocation_TrustedProxy_SSRF_And_SettleRetry(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1750002000, 0)
	mgr, st, authProv := newTestEEManager(t, func() time.Time { return now })

	// 1. [Critical #1] Block case-insensitive "SUPER_ADMIN" RBAC privilege escalation + cap non-sysadmin membership
	wsSec, err := mgr.CreateWorkspace(ctx, CreateWorkspaceRequest{
		ID:   "ws_sec",
		Name: "Security Workspace",
		Plan: protocol.WorkspacePlanEnterprise,
	})
	if err != nil {
		t.Fatalf("CreateWorkspace(ws_sec) error: %v", err)
	}

	// workspace_admin cannot grant "SUPER_ADMIN" (mixed/upper case)
	if _, err := mgr.UpsertMember(ctx, wsSec.ID, string(protocol.RoleWorkspaceAdmin), UpsertMemberRequest{
		UserID:   "usr_escalate",
		Username: "escalator",
		Role:     protocol.WorkspaceRole("SUPER_ADMIN"),
	}); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("expected ErrPermissionDenied for workspace_admin granting SUPER_ADMIN, got %v", err)
	}

	// System admin grants super_admin; workspace_admin cannot demote or delete that super_admin member
	if _, err := mgr.UpsertMember(ctx, wsSec.ID, "admin", UpsertMemberRequest{
		UserID:   "usr_sys_peer",
		Username: "sys_peer",
		Role:     protocol.RoleSuperAdmin,
	}); err != nil {
		t.Fatalf("admin UpsertMember(super_admin) error: %v", err)
	}
	if _, err := mgr.UpsertMember(ctx, wsSec.ID, string(protocol.RoleWorkspaceAdmin), UpsertMemberRequest{
		UserID:   "usr_sys_peer",
		Username: "sys_peer",
		Role:     protocol.RoleViewer,
	}); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("expected ErrPermissionDenied when workspace_admin modifies super_admin member, got %v", err)
	}
	if err := mgr.RemoveMember(ctx, wsSec.ID, string(protocol.RoleWorkspaceAdmin), "usr_sys_peer"); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("expected ErrPermissionDenied when workspace_admin deletes super_admin member, got %v", err)
	}

	// Even if workspace_members has super_admin for a non-system-admin raw principal, ResolvePrincipalWorkspace caps role to workspace_admin
	capped, err := mgr.ResolvePrincipalWorkspace(ctx, auth.Principal{
		UserID:      "usr_sys_peer",
		Username:    "sys_peer",
		Role:        "member",
		WorkspaceID: protocol.DefaultWorkspaceID,
	}, wsSec.ID)
	if err != nil {
		t.Fatalf("ResolvePrincipalWorkspace(capped) error: %v", err)
	}
	if capped.Role != string(protocol.RoleWorkspaceAdmin) || CheckPermission(capped.Role, PermSystemAdmin) {
		t.Fatalf("expected tenant membership role capped to workspace_admin without PermSystemAdmin, got %+v", capped)
	}

	// 2. [Critical #2] & [Important #3] Block Multi-Tenant SSO takeover of local "admin" + enforce immediate membership revocation
	localAdmin, err := authProv.SetupAdmin(ctx, "admin", "SuperStrongLocalAdmin#1")
	if err != nil {
		t.Fatalf("SetupAdmin(admin) error: %v", err)
	}
	if _, err := mgr.UpdateSSOConfig(ctx, wsSec.ID, SSOConfigUpdateRequest{
		Enabled:        true,
		Protocol:       protocol.SSOProtocolLDAP,
		IssuerURL:      "ldap://idp.tenant-b.example",
		ClientID:       "tenant-b-ldap",
		ClientSecret:   "tenant-b-secret-9876",
		AllowedDomains: nil,
		DefaultRole:    protocol.RoleDeveloper,
	}); err != nil {
		t.Fatalf("UpdateSSOConfig(ws_sec) error: %v", err)
	}
	mac := hmac.New(sha256.New, []byte("tenant-b-secret-9876"))
	_, _ = mac.Write([]byte("admin"))
	ssoTok, ssoAdminClaimP, err := mgr.AuthenticateSSO(ctx, SSOLoginRequest{
		WorkspaceID: wsSec.ID,
		Username:    "admin",
		Assertion:   hex.EncodeToString(mac.Sum(nil)),
	})
	if err != nil || ssoTok == "" {
		t.Fatalf("AuthenticateSSO(username=admin in ws_sec) error: %v", err)
	}
	if ssoAdminClaimP.UserID == localAdmin.UserID || !strings.HasPrefix(ssoAdminClaimP.UserID, "usr_sso_") {
		t.Fatalf("SSO asserted 'admin' hijacked local admin or lacked usr_sso_ prefix: local=%+v sso=%+v", localAdmin, ssoAdminClaimP)
	}
	if ssoAdminClaimP.Username != "admin" || ssoAdminClaimP.Role != string(protocol.RoleDeveloper) || ssoAdminClaimP.WorkspaceID != wsSec.ID {
		t.Fatalf("unexpected SSO principal for Tenant B 'admin': %+v", ssoAdminClaimP)
	}
	persistedSSOUser, err := st.GetUserByID(ctx, ssoAdminClaimP.UserID)
	if err != nil {
		t.Fatalf("GetUserByID(%s) error: %v", ssoAdminClaimP.UserID, err)
	}
	if persistedSSOUser.Username != "sso:ws_sec:admin" || persistedSSOUser.WorkspaceID != wsSec.ID || persistedSSOUser.PasswordHash != "!sso_managed_account!" {
		t.Fatalf("unexpected persisted SSO user record: %+v", persistedSSOUser)
	}
	// Tenant B SSO user asserting "admin" CANNOT access Tenant A ("default")!
	if _, err := mgr.ResolvePrincipalWorkspace(ctx, ssoAdminClaimP, protocol.DefaultWorkspaceID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden when Tenant B SSO 'admin' accesses default workspace, got %v", err)
	}
	// Removing SSO user's membership immediately revokes access even when targetWS == homeWS!
	if err := mgr.RemoveMember(ctx, wsSec.ID, "admin", ssoAdminClaimP.UserID); err != nil {
		t.Fatalf("RemoveMember(sso user) error: %v", err)
	}
	if _, err := mgr.ResolvePrincipalWorkspace(ctx, ssoAdminClaimP, ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected immediate ErrForbidden after SSO membership deletion (empty header), got %v", err)
	}
	if _, err := mgr.ResolvePrincipalWorkspace(ctx, ssoAdminClaimP, wsSec.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected immediate ErrForbidden after SSO membership deletion (explicit header), got %v", err)
	}
	accessible, err := mgr.ListAccessibleWorkspaces(ctx, ssoAdminClaimP)
	if err != nil || len(accessible) != 0 {
		t.Fatalf("expected 0 accessible workspaces after SSO revocation, got %+v, err=%v", accessible, err)
	}

	// 3. [Important #4] Harden ExtractClientIP against LAN X-Forwarded-For spoofing
	lanSpoofReq := httptest.NewRequest(http.MethodPost, "/api/v1/sessions", nil)
	lanSpoofReq.RemoteAddr = "192.168.1.50:51234"
	lanSpoofReq.Header.Set("X-Forwarded-For", "8.8.8.8")
	lanSpoofReq.Header.Set("X-Real-IP", "1.1.1.1")
	if got := mgr.ExtractClientIP(lanSpoofReq); got != "192.168.1.50" {
		t.Fatalf("ExtractClientIP(untrusted LAN peer with spoofed XFF) = %q, want 192.168.1.50", got)
	}
	mgr.RecordAuditWithPrincipal(ctx, localAdmin, lanSpoofReq, "lan.spoof.test", "device", "DEV_LAN", "spoof-check")
	spoofLogs, err := mgr.ListAuditLogs(ctx, protocol.DefaultWorkspaceID, "lan.spoof.test", 5)
	if err != nil || len(spoofLogs) != 1 || spoofLogs[0].RemoteIP != "192.168.1.50" {
		t.Fatalf("expected true LAN IP 192.168.1.50 in audit_logs, got %+v, err=%v", spoofLogs, err)
	}

	trustedMgr := NewManager(Config{
		Store:          st,
		Auth:           authProv,
		TrustedProxies: ParseTrustedProxies([]string{"10.10.0.1", "172.16.0.0/12"}),
	})
	proxyReq := httptest.NewRequest(http.MethodGet, "/api/v1/ee/watermark", nil)
	proxyReq.RemoteAddr = "10.10.0.1:44321"
	proxyReq.Header.Set("X-Forwarded-For", "8.8.8.8, 192.168.1.50")
	if got := trustedMgr.ExtractClientIP(proxyReq); got != "192.168.1.50" {
		t.Fatalf("trustedMgr.ExtractClientIP(trusted proxy) = %q, want 192.168.1.50", got)
	}

	// 4. [Important #5] DNS Rebinding SSRF DialContext guard on outbound SSO HTTP client
	dialGuard := newSSRFSafeDialContext(nil, func(_ context.Context, _, host string) ([]netip.Addr, error) {
		switch host {
		case "rebind-v4.evil.test":
			return []netip.Addr{netip.MustParseAddr("169.254.169.254")}, nil
		case "rebind-v6map.evil.test":
			return []netip.Addr{netip.MustParseAddr("::ffff:169.254.169.254")}, nil
		case "rebind-ll6.evil.test":
			return []netip.Addr{netip.MustParseAddr("fe80::1")}, nil
		default:
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		}
	})
	for _, blockedHost := range []string{
		"rebind-v4.evil.test:80",
		"rebind-v6map.evil.test:80",
		"rebind-ll6.evil.test:80",
		"169.254.169.254:80",
	} {
		if conn, dErr := dialGuard(ctx, "tcp", blockedHost); dErr == nil {
			_ = conn.Close()
			t.Fatalf("expected SSRF DialContext to block %s", blockedHost)
		}
	}

	// 5. [Important #7] SettleSessionUsage transient DB error rolls back settledSet so retry succeeds
	flakyStore := &failingDeviceSecondsStore{Store: st, failNext: true}
	retryMgr := NewManager(Config{
		Store: flakyStore,
		Auth:  authProv,
		Now:   func() time.Time { return now },
	})
	if _, err := retryMgr.SettleSessionUsage(ctx, "ses_retry_1", wsSec.ID, 1_000, 46_000); err == nil {
		t.Fatalf("expected transient DB failure on 1st SettleSessionUsage call")
	}
	settledSec, err := retryMgr.SettleSessionUsage(ctx, "ses_retry_1", wsSec.ID, 1_000, 46_000)
	if err != nil || settledSec != 45 {
		t.Fatalf("expected SettleSessionUsage retry to succeed with 45s, got sec=%d err=%v", settledSec, err)
	}
}

