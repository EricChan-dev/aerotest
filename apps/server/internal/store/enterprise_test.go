package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

func TestSQLiteStore_EnterpriseMigrationAndWorkspaceLifecycle(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "aerotest-ee.db")

	st, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite() error: %v", err)
	}
	defer st.Close()

	// 1. Default workspace must be auto-seeded with generous out-of-the-box AI credits.
	defWS, err := st.GetWorkspace(ctx, protocol.DefaultWorkspaceID)
	if err != nil {
		t.Fatalf("GetWorkspace(default) error: %v", err)
	}
	if defWS.ID != protocol.DefaultWorkspaceID || defWS.Name != "默认工作区" {
		t.Fatalf("unexpected default workspace identity: %+v", defWS)
	}
	if defWS.MonthlyAICredits < 1000 || defWS.UsedAICredits != 0 || defWS.UsedDeviceSeconds != 0 || defWS.RequireBorrowApproval {
		t.Fatalf("unexpected default workspace seed values: %+v", defWS)
	}

	// Consume a credit and add device seconds, then re-open DB to verify migration idempotency preserves usage.
	if _, err := st.ConsumeWorkspaceAICredit(ctx, protocol.DefaultWorkspaceID, 3); err != nil {
		t.Fatalf("ConsumeWorkspaceAICredit(default) error: %v", err)
	}
	if _, err := st.AddWorkspaceDeviceSeconds(ctx, protocol.DefaultWorkspaceID, 95); err != nil {
		t.Fatalf("AddWorkspaceDeviceSeconds(default) error: %v", err)
	}

	_ = st.Close()
	st, err = OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("re-open OpenSQLite() error: %v", err)
	}
	defer st.Close()

	defWS, err = st.GetWorkspace(ctx, protocol.DefaultWorkspaceID)
	if err != nil {
		t.Fatalf("GetWorkspace(default) after re-open error: %v", err)
	}
	if defWS.UsedAICredits != 3 || defWS.UsedDeviceSeconds != 95 || defWS.UsedDeviceMinutes != 2 {
		t.Fatalf("expected usedAiCredits=3, usedDeviceSeconds=95, usedDeviceMinutes=2; got %+v", defWS)
	}

	// 2. Create additional tenant workspace & verify duplicate protection
	err = st.CreateWorkspace(ctx, WorkspaceRecord{
		WorkspaceInfo: protocol.WorkspaceInfo{
			ID:                "ws_fintech",
			Name:              "金融支付事业部",
			Plan:              protocol.WorkspacePlanCommunity,
			MaxConcurrentRuns: 2,
			MonthlyAICredits:  2,
			CreatedAt:         1700000100000,
		},
		RequireBorrowApproval: true,
	})
	if err != nil {
		t.Fatalf("CreateWorkspace(ws_fintech) error: %v", err)
	}
	if dupErr := st.CreateWorkspace(ctx, WorkspaceRecord{
		WorkspaceInfo: protocol.WorkspaceInfo{
			ID:   "ws_fintech",
			Name: "Dup",
		},
	}); !errors.Is(dupErr, ErrDuplicateWorkspace) {
		t.Fatalf("duplicate CreateWorkspace() = %v, want ErrDuplicateWorkspace", dupErr)
	}

	allWS, err := st.ListWorkspaces(ctx)
	if err != nil || len(allWS) != 2 {
		t.Fatalf("ListWorkspaces() = %+v, err=%v; want 2 workspaces", allWS, err)
	}

	// 3. Quota enforcement & plan upgrade
	if _, err := st.ConsumeWorkspaceAICredit(ctx, "ws_fintech", 2); err != nil {
		t.Fatalf("ConsumeWorkspaceAICredit(2/2) error: %v", err)
	}
	if _, err := st.ConsumeWorkspaceAICredit(ctx, "ws_fintech", 1); !errors.Is(err, ErrAIQuotaExceeded) {
		t.Fatalf("ConsumeWorkspaceAICredit(exceeded) = %v, want ErrAIQuotaExceeded", err)
	}

	upgraded, err := st.UpdateWorkspaceBilling(ctx, "ws_fintech", protocol.WorkspacePlanCloudPro, 12, 5000, false)
	if err != nil {
		t.Fatalf("UpdateWorkspaceBilling() error: %v", err)
	}
	if upgraded.Plan != protocol.WorkspacePlanCloudPro || upgraded.MaxConcurrentRuns != 12 || upgraded.MonthlyAICredits != 5000 || upgraded.UsedAICredits != 2 {
		t.Fatalf("unexpected upgraded workspace: %+v", upgraded)
	}
	if _, err := st.ConsumeWorkspaceAICredit(ctx, "ws_fintech", 1); err != nil {
		t.Fatalf("ConsumeWorkspaceAICredit after upgrade error: %v", err)
	}

	if err := st.SetWorkspaceBorrowApproval(ctx, "ws_fintech", false); err != nil {
		t.Fatalf("SetWorkspaceBorrowApproval(false) error: %v", err)
	}
	wsFintech, err := st.GetWorkspace(ctx, "ws_fintech")
	if err != nil || wsFintech.RequireBorrowApproval {
		t.Fatalf("expected RequireBorrowApproval=false, got %+v, err=%v", wsFintech, err)
	}
}

func TestSQLiteStore_WorkspaceMembersApprovalsAndAuditLogs(t *testing.T) {
	ctx := context.Background()
	st, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite(:memory:) error: %v", err)
	}
	defer st.Close()

	if err := st.CreateWorkspace(ctx, WorkspaceRecord{
		WorkspaceInfo: protocol.WorkspaceInfo{
			ID:   "ws_alpha",
			Name: "Alpha Team",
			Plan: protocol.WorkspacePlanEnterprise,
		},
		RequireBorrowApproval: true,
	}); err != nil {
		t.Fatalf("CreateWorkspace(ws_alpha) error: %v", err)
	}

	// 1. Workspace Members CRUD
	if err := st.UpsertWorkspaceMember(ctx, protocol.WorkspaceMember{
		WorkspaceID: "ws_alpha",
		UserID:      "usr_1",
		Username:    "alice",
		Role:        protocol.RoleQAEngineer,
		AddedAt:     1700000200000,
	}); err != nil {
		t.Fatalf("UpsertWorkspaceMember() error: %v", err)
	}
	// Promote role via upsert
	if err := st.UpsertWorkspaceMember(ctx, protocol.WorkspaceMember{
		WorkspaceID: "ws_alpha",
		UserID:      "usr_1",
		Username:    "alice",
		Role:        protocol.RoleWorkspaceAdmin,
		AddedAt:     1700000205000,
	}); err != nil {
		t.Fatalf("UpsertWorkspaceMember(promote) error: %v", err)
	}
	if err := st.UpsertWorkspaceMember(ctx, protocol.WorkspaceMember{
		WorkspaceID: "ws_alpha",
		UserID:      "usr_2",
		Username:    "bob_viewer",
		Role:        protocol.RoleViewer,
	}); err != nil {
		t.Fatalf("UpsertWorkspaceMember(bob) error: %v", err)
	}

	mem, err := st.GetWorkspaceMember(ctx, "ws_alpha", "usr_1")
	if err != nil || mem.Role != protocol.RoleWorkspaceAdmin {
		t.Fatalf("GetWorkspaceMember() = %+v, err=%v", mem, err)
	}

	members, err := st.ListWorkspaceMembers(ctx, "ws_alpha")
	if err != nil || len(members) != 2 {
		t.Fatalf("ListWorkspaceMembers() = %+v, err=%v", members, err)
	}

	userWS, err := st.ListUserWorkspaces(ctx, "usr_1")
	if err != nil || len(userWS) != 1 || userWS[0].ID != "ws_alpha" {
		t.Fatalf("ListUserWorkspaces(usr_1) = %+v, err=%v", userWS, err)
	}

	if err := st.DeleteWorkspaceMember(ctx, "ws_alpha", "usr_2"); err != nil {
		t.Fatalf("DeleteWorkspaceMember() error: %v", err)
	}
	if _, err := st.GetWorkspaceMember(ctx, "ws_alpha", "usr_2"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetWorkspaceMember(deleted) = %v, want ErrNotFound", err)
	}

	// 2. Device Approvals Lifecycle
	reqTime := int64(1700000300000)
	ap := protocol.DeviceApproval{
		ID:              "apr_001",
		WorkspaceID:     "ws_alpha",
		Serial:          "DEV_PIXEL_8",
		RequesterUserID: "usr_qa",
		RequesterName:   "charlie_qa",
		Reason:          "双十一压测回归",
		DurationMinutes: 30,
		Status:          protocol.ApprovalStatusPending,
		CreatedAt:       reqTime,
	}
	if err := st.CreateDeviceApproval(ctx, ap); err != nil {
		t.Fatalf("CreateDeviceApproval() error: %v", err)
	}

	// Pending approval must not count as active
	if _, err := st.GetActiveDeviceApproval(ctx, "ws_alpha", "DEV_PIXEL_8", "usr_qa", reqTime+1000); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetActiveDeviceApproval(pending) = %v, want ErrNotFound", err)
	}

	reviewTime := reqTime + 5000
	expTime := reviewTime + 30*60*1000
	reviewed, err := st.ReviewDeviceApproval(ctx, "ws_alpha", "apr_001", protocol.ApprovalStatusApproved, "alice", reviewTime, expTime)
	if err != nil {
		t.Fatalf("ReviewDeviceApproval() error: %v", err)
	}
	if reviewed.Status != protocol.ApprovalStatusApproved || reviewed.ReviewerName != "alice" || reviewed.ExpiresAt != expTime {
		t.Fatalf("unexpected reviewed approval: %+v", reviewed)
	}

	active, err := st.GetActiveDeviceApproval(ctx, "ws_alpha", "DEV_PIXEL_8", "usr_qa", reviewTime+60_000)
	if err != nil || active.ID != "apr_001" {
		t.Fatalf("GetActiveDeviceApproval(valid) = %+v, err=%v", active, err)
	}

	// Expired check
	if _, err := st.GetActiveDeviceApproval(ctx, "ws_alpha", "DEV_PIXEL_8", "usr_qa", expTime+1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetActiveDeviceApproval(expired) = %v, want ErrNotFound", err)
	}

	approvedList, err := st.ListDeviceApprovals(ctx, "ws_alpha", protocol.ApprovalStatusApproved)
	if err != nil || len(approvedList) != 1 {
		t.Fatalf("ListDeviceApprovals(APPROVED) = %+v, err=%v", approvedList, err)
	}

	// 3. Immutable Security Audit Logs
	if err := st.AppendAuditLog(ctx, protocol.AuditLogEntry{
		ID:          "aud_1",
		WorkspaceID: "ws_alpha",
		ActorUserID: "usr_1",
		ActorName:   "alice",
		ActorRole:   string(protocol.RoleWorkspaceAdmin),
		Action:      "approval.review",
		TargetType:  "device_approval",
		TargetID:    "apr_001",
		Detail:      "APPROVED borrow request for DEV_PIXEL_8 (30m)",
		RemoteIP:    "10.20.30.40",
		CreatedAt:   1700000400000,
	}); err != nil {
		t.Fatalf("AppendAuditLog(1) error: %v", err)
	}
	if err := st.AppendAuditLog(ctx, protocol.AuditLogEntry{
		ID:          "aud_2",
		WorkspaceID: "ws_alpha",
		ActorUserID: "usr_qa",
		ActorName:   "charlie_qa",
		ActorRole:   string(protocol.RoleQAEngineer),
		Action:      "session.acquire",
		TargetType:  "device",
		TargetID:    "DEV_PIXEL_8",
		Detail:      "sessionId=ses_123 preset=hd",
		RemoteIP:    "10.20.30.41",
		CreatedAt:   1700000410000,
	}); err != nil {
		t.Fatalf("AppendAuditLog(2) error: %v", err)
	}

	logs, err := st.ListAuditLogs(ctx, "ws_alpha", "", 50)
	if err != nil || len(logs) != 2 || logs[0].ID != "aud_2" || logs[1].ID != "aud_1" {
		t.Fatalf("ListAuditLogs(ws_alpha) = %+v, err=%v; want newest first", logs, err)
	}

	filtered, err := st.ListAuditLogs(ctx, "ws_alpha", "session.acquire", 50)
	if err != nil || len(filtered) != 1 || filtered[0].ID != "aud_2" {
		t.Fatalf("ListAuditLogs(session.acquire) = %+v, err=%v", filtered, err)
	}

	otherLogs, err := st.ListAuditLogs(ctx, protocol.DefaultWorkspaceID, "", 50)
	if err != nil || len(otherLogs) != 0 {
		t.Fatalf("ListAuditLogs(default) = %+v, err=%v; want isolated empty list", otherLogs, err)
	}
}
