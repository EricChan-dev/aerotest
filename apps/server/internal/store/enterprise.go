package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

var (
	ErrDuplicateWorkspace = errors.New("store: workspace already exists")
	ErrAIQuotaExceeded    = errors.New("store: monthly AI credit quota exceeded for workspace")
)

const (
	DefaultWorkspaceName         = "默认工作区"
	DefaultSeededMonthlyCredits  = 1000
	DefaultSeededMaxConcurrency  = 4
	defaultCommunityConcurrency  = 2
	defaultCommunityAICredits    = 100
)

// WorkspaceRecord extends protocol.WorkspaceInfo with server-side metering and approval policy fields.
type WorkspaceRecord struct {
	protocol.WorkspaceInfo
	UsedDeviceSeconds     int64 `json:"usedDeviceSeconds"`
	RequireBorrowApproval bool  `json:"requireBorrowApproval"`
}

const enterpriseSchemaDDL = `
CREATE TABLE IF NOT EXISTS workspaces (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	plan TEXT NOT NULL DEFAULT 'community',
	default_entry_mode TEXT NOT NULL DEFAULT 'workbench',
	max_concurrent_runs INTEGER NOT NULL DEFAULT 2,
	monthly_ai_credits INTEGER NOT NULL DEFAULT 100,
	used_ai_credits INTEGER NOT NULL DEFAULT 0,
	used_device_seconds INTEGER NOT NULL DEFAULT 0,
	require_borrow_approval INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS workspace_members (
	workspace_id TEXT NOT NULL,
	user_id TEXT NOT NULL,
	username TEXT NOT NULL,
	role TEXT NOT NULL,
	added_at INTEGER NOT NULL,
	PRIMARY KEY (workspace_id, user_id)
);

CREATE TABLE IF NOT EXISTS device_approvals (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL,
	serial TEXT NOT NULL,
	requester_user_id TEXT NOT NULL,
	requester_name TEXT NOT NULL,
	reason TEXT NOT NULL,
	duration_minutes INTEGER NOT NULL,
	status TEXT NOT NULL,
	reviewer_name TEXT NOT NULL DEFAULT '',
	reviewed_at INTEGER NOT NULL DEFAULT 0,
	expires_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS audit_logs (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL,
	actor_user_id TEXT NOT NULL,
	actor_name TEXT NOT NULL,
	actor_role TEXT NOT NULL,
	action TEXT NOT NULL,
	target_type TEXT NOT NULL,
	target_id TEXT NOT NULL,
	detail TEXT NOT NULL,
	remote_ip TEXT NOT NULL,
	created_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_workspace_members_user ON workspace_members(user_id);
CREATE INDEX IF NOT EXISTS idx_device_approvals_ws_status ON device_approvals(workspace_id, status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_device_approvals_active ON device_approvals(workspace_id, serial, requester_user_id, status, expires_at);
CREATE INDEX IF NOT EXISTS idx_audit_logs_ws_time ON audit_logs(workspace_id, created_at DESC);
`

func resolveSeedWorkspacePlan() string {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv("AEROTEST_DEFAULT_PLAN")))
	switch raw {
	case protocol.WorkspacePlanCommunity, protocol.WorkspacePlanCloudPro, protocol.WorkspacePlanEnterprise:
		return raw
	default:
		return protocol.WorkspacePlanCommunity
	}
}

func (s *SQLiteStore) migrateEnterprise(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, enterpriseSchemaDDL); err != nil {
		return fmt.Errorf("store: migrate enterprise sqlite schema: %w", err)
	}
	if err := s.ensureColumnExists(ctx, "workspaces", "default_entry_mode", "TEXT NOT NULL DEFAULT 'workbench'"); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, v030SQLiteSchemaDDL); err != nil {
		return fmt.Errorf("store: migrate v0.3.0 sqlite schema: %w", err)
	}

	now := time.Now().UnixMilli()
	seedPlan := resolveSeedWorkspacePlan()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO workspaces (
			id, name, plan, default_entry_mode, max_concurrent_runs, monthly_ai_credits,
			used_ai_credits, used_device_seconds, require_borrow_approval, created_at
		) VALUES (?, ?, ?, ?, ?, ?, 0, 0, 0, ?)
		ON CONFLICT(id) DO NOTHING
	`,
		protocol.DefaultWorkspaceID,
		DefaultWorkspaceName,
		seedPlan,
		protocol.EntryModeWorkbench,
		DefaultSeededMaxConcurrency,
		DefaultSeededMonthlyCredits,
		now,
	)
	if err != nil {
		return fmt.Errorf("store: seed default workspace: %w", err)
	}
	return nil
}

func secondsToBillableMinutes(sec int64) int64 {
	if sec <= 0 {
		return 0
	}
	return (sec + 59) / 60
}

func scanWorkspaceRow(scanner interface{ Scan(dest ...any) error }) (WorkspaceRecord, error) {
	var (
		rec             WorkspaceRecord
		requireApproval int
	)
	if err := scanner.Scan(
		&rec.ID,
		&rec.Name,
		&rec.Plan,
		&rec.DefaultEntryMode,
		&rec.MaxConcurrentRuns,
		&rec.MonthlyAICredits,
		&rec.UsedAICredits,
		&rec.UsedDeviceSeconds,
		&requireApproval,
		&rec.CreatedAt,
	); err != nil {
		return WorkspaceRecord{}, err
	}
	rec.DefaultEntryMode = protocol.NormalizeWorkspaceEntryMode(rec.DefaultEntryMode)
	rec.RequireBorrowApproval = requireApproval != 0
	rec.UsedDeviceMinutes = secondsToBillableMinutes(rec.UsedDeviceSeconds)
	return rec, nil
}

// --- Workspaces & Cloud Metering ---

func (s *SQLiteStore) CreateWorkspace(ctx context.Context, ws WorkspaceRecord) error {
	ws.ID = strings.TrimSpace(ws.ID)
	ws.Name = strings.TrimSpace(ws.Name)
	if ws.ID == "" || ws.Name == "" {
		return errors.New("store: workspace id and name must not be empty")
	}
	ws.Plan = strings.ToLower(strings.TrimSpace(ws.Plan))
	if ws.Plan == "" {
		ws.Plan = protocol.WorkspacePlanCommunity
	}
	ws.DefaultEntryMode = protocol.NormalizeWorkspaceEntryMode(ws.DefaultEntryMode)
	if ws.MaxConcurrentRuns <= 0 {
		ws.MaxConcurrentRuns = defaultCommunityConcurrency
	}
	if ws.MonthlyAICredits < 0 {
		ws.MonthlyAICredits = 0
	}
	if ws.MonthlyAICredits == 0 && ws.Plan == protocol.WorkspacePlanCommunity {
		ws.MonthlyAICredits = defaultCommunityAICredits
	}
	if ws.CreatedAt <= 0 {
		ws.CreatedAt = time.Now().UnixMilli()
	}
	reqApproval := 0
	if ws.RequireBorrowApproval {
		reqApproval = 1
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO workspaces (
			id, name, plan, default_entry_mode, max_concurrent_runs, monthly_ai_credits,
			used_ai_credits, used_device_seconds, require_borrow_approval, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		ws.ID,
		ws.Name,
		ws.Plan,
		ws.DefaultEntryMode,
		ws.MaxConcurrentRuns,
		ws.MonthlyAICredits,
		max(0, ws.UsedAICredits),
		max(int64(0), ws.UsedDeviceSeconds),
		reqApproval,
		ws.CreatedAt,
	)
	if err != nil {
		if isUniqueConstraintError(err) {
			return ErrDuplicateWorkspace
		}
		return fmt.Errorf("store: create workspace %q: %w", ws.ID, err)
	}
	return nil
}

func (s *SQLiteStore) GetWorkspace(ctx context.Context, id string) (WorkspaceRecord, error) {
	id = normalizeWorkspace(id)
	row := s.db.QueryRowContext(ctx, `
		SELECT id, name, plan, default_entry_mode, max_concurrent_runs, monthly_ai_credits,
		       used_ai_credits, used_device_seconds, require_borrow_approval, created_at
		FROM workspaces
		WHERE id = ?
	`, id)
	rec, err := scanWorkspaceRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkspaceRecord{}, ErrNotFound
	}
	if err != nil {
		return WorkspaceRecord{}, fmt.Errorf("store: get workspace %q: %w", id, err)
	}
	return rec, nil
}

func (s *SQLiteStore) ListWorkspaces(ctx context.Context) ([]WorkspaceRecord, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, plan, default_entry_mode, max_concurrent_runs, monthly_ai_credits,
		       used_ai_credits, used_device_seconds, require_borrow_approval, created_at
		FROM workspaces
		ORDER BY CASE WHEN id = 'default' THEN 0 ELSE 1 END, created_at ASC, id ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("store: list workspaces: %w", err)
	}
	defer rows.Close()

	list := make([]WorkspaceRecord, 0)
	for rows.Next() {
		rec, scanErr := scanWorkspaceRow(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("store: scan workspace row: %w", scanErr)
		}
		list = append(list, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate workspaces: %w", err)
	}
	return list, nil
}

func (s *SQLiteStore) UpdateWorkspaceBilling(
	ctx context.Context,
	id, plan string,
	maxConcurrentRuns, monthlyAICredits int,
	resetUsedCredits bool,
) (WorkspaceRecord, error) {
	id = normalizeWorkspace(id)
	plan = strings.ToLower(strings.TrimSpace(plan))
	if plan == "" {
		return WorkspaceRecord{}, errors.New("store: workspace plan must not be empty")
	}
	if maxConcurrentRuns <= 0 {
		maxConcurrentRuns = 1
	}
	if monthlyAICredits < 0 {
		monthlyAICredits = 0
	}

	var (
		res sql.Result
		err error
	)
	if resetUsedCredits {
		res, err = s.db.ExecContext(ctx, `
			UPDATE workspaces
			SET plan = ?, max_concurrent_runs = ?, monthly_ai_credits = ?, used_ai_credits = 0
			WHERE id = ?
		`, plan, maxConcurrentRuns, monthlyAICredits, id)
	} else {
		res, err = s.db.ExecContext(ctx, `
			UPDATE workspaces
			SET plan = ?, max_concurrent_runs = ?, monthly_ai_credits = ?
			WHERE id = ?
		`, plan, maxConcurrentRuns, monthlyAICredits, id)
	}
	if err != nil {
		return WorkspaceRecord{}, fmt.Errorf("store: update workspace billing %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return WorkspaceRecord{}, fmt.Errorf("store: workspace billing rows affected: %w", err)
	}
	if n == 0 {
		return WorkspaceRecord{}, ErrNotFound
	}
	return s.GetWorkspace(ctx, id)
}

func (s *SQLiteStore) SetWorkspaceBorrowApproval(ctx context.Context, id string, requireApproval bool) error {
	id = normalizeWorkspace(id)
	flag := 0
	if requireApproval {
		flag = 1
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE workspaces
		SET require_borrow_approval = ?
		WHERE id = ?
	`, flag, id)
	if err != nil {
		return fmt.Errorf("store: set borrow approval for %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: borrow approval rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *SQLiteStore) SetWorkspaceDefaultEntryMode(ctx context.Context, id, entryMode string) (WorkspaceRecord, error) {
	id = normalizeWorkspace(id)
	mode := protocol.NormalizeWorkspaceEntryMode(entryMode)
	res, err := s.db.ExecContext(ctx, `
		UPDATE workspaces
		SET default_entry_mode = ?
		WHERE id = ?
	`, mode, id)
	if err != nil {
		return WorkspaceRecord{}, fmt.Errorf("store: set default entry mode for %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return WorkspaceRecord{}, fmt.Errorf("store: default entry mode rows affected: %w", err)
	}
	if n == 0 {
		return WorkspaceRecord{}, ErrNotFound
	}
	return s.GetWorkspace(ctx, id)
}

func (s *SQLiteStore) ConsumeWorkspaceAICredit(ctx context.Context, id string, delta int) (WorkspaceRecord, error) {
	id = normalizeWorkspace(id)
	if delta <= 0 {
		delta = 1
	}

	res, err := s.db.ExecContext(ctx, `
		UPDATE workspaces
		SET used_ai_credits = used_ai_credits + ?
		WHERE id = ? AND (used_ai_credits + ? <= monthly_ai_credits)
	`, delta, id, delta)
	if err != nil {
		return WorkspaceRecord{}, fmt.Errorf("store: consume AI credit for %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return WorkspaceRecord{}, fmt.Errorf("store: consume AI credit rows affected: %w", err)
	}
	if n == 0 {
		ws, getErr := s.GetWorkspace(ctx, id)
		if getErr != nil {
			return WorkspaceRecord{}, getErr
		}
		return ws, fmt.Errorf("%w (workspace=%s used=%d/%d)", ErrAIQuotaExceeded, id, ws.UsedAICredits, ws.MonthlyAICredits)
	}
	return s.GetWorkspace(ctx, id)
}

func (s *SQLiteStore) AddWorkspaceDeviceSeconds(ctx context.Context, id string, seconds int64) (WorkspaceRecord, error) {
	id = normalizeWorkspace(id)
	if seconds <= 0 {
		return s.GetWorkspace(ctx, id)
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE workspaces
		SET used_device_seconds = used_device_seconds + ?
		WHERE id = ?
	`, seconds, id)
	if err != nil {
		return WorkspaceRecord{}, fmt.Errorf("store: add device seconds for %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return WorkspaceRecord{}, fmt.Errorf("store: add device seconds rows affected: %w", err)
	}
	if n == 0 {
		return WorkspaceRecord{}, ErrNotFound
	}
	return s.GetWorkspace(ctx, id)
}

// --- Workspace Members ---

func (s *SQLiteStore) UpsertWorkspaceMember(ctx context.Context, m protocol.WorkspaceMember) error {
	m.WorkspaceID = normalizeWorkspace(m.WorkspaceID)
	m.UserID = strings.TrimSpace(m.UserID)
	m.Username = strings.TrimSpace(m.Username)
	roleStr := strings.TrimSpace(string(m.Role))
	if m.UserID == "" || m.Username == "" || roleStr == "" {
		return errors.New("store: workspace member userId, username, and role must not be empty")
	}
	if m.AddedAt <= 0 {
		m.AddedAt = time.Now().UnixMilli()
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO workspace_members (workspace_id, user_id, username, role, added_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(workspace_id, user_id) DO UPDATE SET
			username = excluded.username,
			role = excluded.role
	`, m.WorkspaceID, m.UserID, m.Username, roleStr, m.AddedAt)
	if err != nil {
		return fmt.Errorf("store: upsert workspace member (%s, %s): %w", m.WorkspaceID, m.UserID, err)
	}
	return nil
}

func (s *SQLiteStore) GetWorkspaceMember(ctx context.Context, workspaceID, userID string) (protocol.WorkspaceMember, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	userID = strings.TrimSpace(userID)
	var (
		m    protocol.WorkspaceMember
		role string
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT workspace_id, user_id, username, role, added_at
		FROM workspace_members
		WHERE workspace_id = ? AND user_id = ?
	`, workspaceID, userID).Scan(&m.WorkspaceID, &m.UserID, &m.Username, &role, &m.AddedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.WorkspaceMember{}, ErrNotFound
	}
	if err != nil {
		return protocol.WorkspaceMember{}, fmt.Errorf("store: get workspace member (%s, %s): %w", workspaceID, userID, err)
	}
	m.Role = protocol.WorkspaceRole(role)
	return m, nil
}

func (s *SQLiteStore) ListWorkspaceMembers(ctx context.Context, workspaceID string) ([]protocol.WorkspaceMember, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	rows, err := s.db.QueryContext(ctx, `
		SELECT workspace_id, user_id, username, role, added_at
		FROM workspace_members
		WHERE workspace_id = ?
		ORDER BY added_at ASC, user_id ASC
	`, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("store: list workspace members: %w", err)
	}
	defer rows.Close()

	list := make([]protocol.WorkspaceMember, 0)
	for rows.Next() {
		var (
			m    protocol.WorkspaceMember
			role string
		)
		if err := rows.Scan(&m.WorkspaceID, &m.UserID, &m.Username, &role, &m.AddedAt); err != nil {
			return nil, fmt.Errorf("store: scan workspace member: %w", err)
		}
		m.Role = protocol.WorkspaceRole(role)
		list = append(list, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate workspace members: %w", err)
	}
	return list, nil
}

func (s *SQLiteStore) ListUserWorkspaces(ctx context.Context, userID string) ([]WorkspaceRecord, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return []WorkspaceRecord{}, nil
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT w.id, w.name, w.plan, w.default_entry_mode, w.max_concurrent_runs, w.monthly_ai_credits,
		       w.used_ai_credits, w.used_device_seconds, w.require_borrow_approval, w.created_at
		FROM workspaces w
		INNER JOIN workspace_members m ON m.workspace_id = w.id
		WHERE m.user_id = ?
		ORDER BY CASE WHEN w.id = 'default' THEN 0 ELSE 1 END, w.created_at ASC, w.id ASC
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("store: list user workspaces: %w", err)
	}
	defer rows.Close()

	list := make([]WorkspaceRecord, 0)
	for rows.Next() {
		rec, scanErr := scanWorkspaceRow(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("store: scan user workspace: %w", scanErr)
		}
		list = append(list, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate user workspaces: %w", err)
	}
	return list, nil
}

func (s *SQLiteStore) DeleteWorkspaceMember(ctx context.Context, workspaceID, userID string) error {
	workspaceID = normalizeWorkspace(workspaceID)
	userID = strings.TrimSpace(userID)
	res, err := s.db.ExecContext(ctx, `
		DELETE FROM workspace_members
		WHERE workspace_id = ? AND user_id = ?
	`, workspaceID, userID)
	if err != nil {
		return fmt.Errorf("store: delete workspace member (%s, %s): %w", workspaceID, userID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: delete workspace member rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Device Borrowing Approvals ---

func (s *SQLiteStore) CreateDeviceApproval(ctx context.Context, a protocol.DeviceApproval) error {
	a.ID = strings.TrimSpace(a.ID)
	a.WorkspaceID = normalizeWorkspace(a.WorkspaceID)
	a.Serial = strings.TrimSpace(a.Serial)
	a.RequesterUserID = strings.TrimSpace(a.RequesterUserID)
	a.RequesterName = strings.TrimSpace(a.RequesterName)
	a.Reason = strings.TrimSpace(a.Reason)
	if a.ID == "" || a.Serial == "" || a.RequesterUserID == "" {
		return errors.New("store: approval id, serial, and requesterUserId must not be empty")
	}
	if a.RequesterName == "" {
		a.RequesterName = a.RequesterUserID
	}
	if a.DurationMinutes <= 0 {
		return errors.New("store: approval durationMinutes must be > 0")
	}
	if strings.TrimSpace(a.Status) == "" {
		a.Status = protocol.ApprovalStatusPending
	}
	if a.CreatedAt <= 0 {
		a.CreatedAt = time.Now().UnixMilli()
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO device_approvals (
			id, workspace_id, serial, requester_user_id, requester_name,
			reason, duration_minutes, status, reviewer_name, reviewed_at, expires_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		a.ID, a.WorkspaceID, a.Serial, a.RequesterUserID, a.RequesterName,
		a.Reason, a.DurationMinutes, a.Status, strings.TrimSpace(a.ReviewerName),
		a.ReviewedAt, a.ExpiresAt, a.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("store: create device approval %q: %w", a.ID, err)
	}
	return nil
}

func scanDeviceApproval(scanner interface{ Scan(dest ...any) error }) (protocol.DeviceApproval, error) {
	var a protocol.DeviceApproval
	err := scanner.Scan(
		&a.ID,
		&a.WorkspaceID,
		&a.Serial,
		&a.RequesterUserID,
		&a.RequesterName,
		&a.Reason,
		&a.DurationMinutes,
		&a.Status,
		&a.ReviewerName,
		&a.ReviewedAt,
		&a.ExpiresAt,
		&a.CreatedAt,
	)
	return a, err
}

func (s *SQLiteStore) GetDeviceApproval(ctx context.Context, workspaceID, id string) (protocol.DeviceApproval, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	row := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, serial, requester_user_id, requester_name,
		       reason, duration_minutes, status, reviewer_name, reviewed_at, expires_at, created_at
		FROM device_approvals
		WHERE workspace_id = ? AND id = ?
	`, workspaceID, id)
	a, err := scanDeviceApproval(row)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.DeviceApproval{}, ErrNotFound
	}
	if err != nil {
		return protocol.DeviceApproval{}, fmt.Errorf("store: get device approval %q: %w", id, err)
	}
	return a, nil
}

func (s *SQLiteStore) ListDeviceApprovals(ctx context.Context, workspaceID, status string) ([]protocol.DeviceApproval, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	status = strings.ToUpper(strings.TrimSpace(status))

	var (
		rows *sql.Rows
		err  error
	)
	if status == "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, serial, requester_user_id, requester_name,
			       reason, duration_minutes, status, reviewer_name, reviewed_at, expires_at, created_at
			FROM device_approvals
			WHERE workspace_id = ?
			ORDER BY created_at DESC, id DESC
		`, workspaceID)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, serial, requester_user_id, requester_name,
			       reason, duration_minutes, status, reviewer_name, reviewed_at, expires_at, created_at
			FROM device_approvals
			WHERE workspace_id = ? AND status = ?
			ORDER BY created_at DESC, id DESC
		`, workspaceID, status)
	}
	if err != nil {
		return nil, fmt.Errorf("store: list device approvals: %w", err)
	}
	defer rows.Close()

	list := make([]protocol.DeviceApproval, 0)
	for rows.Next() {
		a, scanErr := scanDeviceApproval(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("store: scan device approval: %w", scanErr)
		}
		list = append(list, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate device approvals: %w", err)
	}
	return list, nil
}

func (s *SQLiteStore) ReviewDeviceApproval(
	ctx context.Context,
	workspaceID, id, status, reviewerName string,
	reviewedAt, expiresAt int64,
) (protocol.DeviceApproval, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	status = strings.ToUpper(strings.TrimSpace(status))
	reviewerName = strings.TrimSpace(reviewerName)
	if reviewedAt <= 0 {
		reviewedAt = time.Now().UnixMilli()
	}

	res, err := s.db.ExecContext(ctx, `
		UPDATE device_approvals
		SET status = ?, reviewer_name = ?, reviewed_at = ?, expires_at = ?
		WHERE workspace_id = ? AND id = ?
	`, status, reviewerName, reviewedAt, expiresAt, workspaceID, id)
	if err != nil {
		return protocol.DeviceApproval{}, fmt.Errorf("store: review device approval %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return protocol.DeviceApproval{}, fmt.Errorf("store: review device approval rows affected: %w", err)
	}
	if n == 0 {
		return protocol.DeviceApproval{}, ErrNotFound
	}
	return s.GetDeviceApproval(ctx, workspaceID, id)
}

func (s *SQLiteStore) GetActiveDeviceApproval(
	ctx context.Context,
	workspaceID, serial, userID string,
	nowMs int64,
) (protocol.DeviceApproval, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	serial = strings.TrimSpace(serial)
	userID = strings.TrimSpace(userID)
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}

	row := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, serial, requester_user_id, requester_name,
		       reason, duration_minutes, status, reviewer_name, reviewed_at, expires_at, created_at
		FROM device_approvals
		WHERE workspace_id = ?
		  AND serial = ?
		  AND requester_user_id = ?
		  AND status = ?
		  AND expires_at > ?
		ORDER BY expires_at DESC
		LIMIT 1
	`, workspaceID, serial, userID, protocol.ApprovalStatusApproved, nowMs)
	a, err := scanDeviceApproval(row)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.DeviceApproval{}, ErrNotFound
	}
	if err != nil {
		return protocol.DeviceApproval{}, fmt.Errorf("store: get active device approval: %w", err)
	}
	return a, nil
}

// --- Security Audit Logs ---

func (s *SQLiteStore) AppendAuditLog(ctx context.Context, entry protocol.AuditLogEntry) error {
	entry.ID = strings.TrimSpace(entry.ID)
	entry.WorkspaceID = normalizeWorkspace(entry.WorkspaceID)
	entry.Action = strings.TrimSpace(entry.Action)
	if entry.ID == "" || entry.Action == "" {
		return errors.New("store: audit log id and action must not be empty")
	}
	if entry.CreatedAt <= 0 {
		entry.CreatedAt = time.Now().UnixMilli()
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO audit_logs (
			id, workspace_id, actor_user_id, actor_name, actor_role,
			action, target_type, target_id, detail, remote_ip, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		entry.ID,
		entry.WorkspaceID,
		strings.TrimSpace(entry.ActorUserID),
		strings.TrimSpace(entry.ActorName),
		strings.TrimSpace(entry.ActorRole),
		entry.Action,
		strings.TrimSpace(entry.TargetType),
		strings.TrimSpace(entry.TargetID),
		strings.TrimSpace(entry.Detail),
		strings.TrimSpace(entry.RemoteIP),
		entry.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("store: append audit log %q: %w", entry.ID, err)
	}
	return nil
}

func (s *SQLiteStore) ListAuditLogs(ctx context.Context, workspaceID, action string, limit int) ([]protocol.AuditLogEntry, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	action = strings.TrimSpace(action)
	if limit <= 0 || limit > 500 {
		limit = 100
	}

	var (
		rows *sql.Rows
		err  error
	)
	if action == "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, actor_user_id, actor_name, actor_role,
			       action, target_type, target_id, detail, remote_ip, created_at
			FROM audit_logs
			WHERE workspace_id = ?
			ORDER BY created_at DESC, id DESC
			LIMIT ?
		`, workspaceID, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, actor_user_id, actor_name, actor_role,
			       action, target_type, target_id, detail, remote_ip, created_at
			FROM audit_logs
			WHERE workspace_id = ? AND action = ?
			ORDER BY created_at DESC, id DESC
			LIMIT ?
		`, workspaceID, action, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("store: list audit logs: %w", err)
	}
	defer rows.Close()

	list := make([]protocol.AuditLogEntry, 0)
	for rows.Next() {
		var e protocol.AuditLogEntry
		if err := rows.Scan(
			&e.ID,
			&e.WorkspaceID,
			&e.ActorUserID,
			&e.ActorName,
			&e.ActorRole,
			&e.Action,
			&e.TargetType,
			&e.TargetID,
			&e.Detail,
			&e.RemoteIP,
			&e.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("store: scan audit log row: %w", err)
		}
		list = append(list, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate audit logs: %w", err)
	}
	return list, nil
}
