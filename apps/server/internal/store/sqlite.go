package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/EricChan-dev/aerotest/packages/protocol"
	_ "modernc.org/sqlite"
)

var (
	ErrNotFound                   = errors.New("store: record not found")
	ErrDuplicateUser              = errors.New("store: username already exists")
	ErrCannotDeleteDefaultProject = errors.New("store: default project cannot be deleted")
)

// User represents a persisted AeroTest local account.
type User struct {
	ID           string `json:"id"`
	WorkspaceID  string `json:"workspaceId"`
	Username     string `json:"username"`
	PasswordHash string `json:"-"`
	Role         string `json:"role"`
	CreatedAt    int64  `json:"createdAt"`
}

// Store is the persistence abstraction for AeroTest control-plane state.
// Community edition ships SQLiteStore (pure-Go modernc.org/sqlite); Enterprise edition can plug in PostgreSQL.
type Store interface {
	GetSetting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error

	CountUsers(ctx context.Context) (int, error)
	CreateUser(ctx context.Context, user User) error
	GetUserByUsername(ctx context.Context, username string) (User, error)
	GetUserByID(ctx context.Context, id string) (User, error)

	UpsertAgent(ctx context.Context, agent protocol.AgentInfo) error
	ListAgents(ctx context.Context, workspaceID string) ([]protocol.AgentInfo, error)

	UpsertDevice(ctx context.Context, dev protocol.DeviceSnapshot) error
	UpdateDeviceAlias(ctx context.Context, workspaceID, serial, alias string) error
	ListDevices(ctx context.Context, workspaceID string) ([]protocol.DeviceSnapshot, error)

	CreateProject(ctx context.Context, proj protocol.Project) error
	GetProject(ctx context.Context, workspaceID, id string) (protocol.Project, error)
	UpdateProject(ctx context.Context, proj protocol.Project) error
	DeleteProject(ctx context.Context, workspaceID, id string) error
	ListProjects(ctx context.Context, workspaceID string) ([]protocol.Project, error)

	UpsertElement(ctx context.Context, el protocol.SavedElement) error
	GetElement(ctx context.Context, workspaceID, id string) (protocol.SavedElement, error)
	ListElements(ctx context.Context, workspaceID, projectID string) ([]protocol.SavedElement, error)
	DeleteElement(ctx context.Context, workspaceID, id string) error

	CreateOrUpdateTestCase(ctx context.Context, tc protocol.TestCase) error
	GetTestCase(ctx context.Context, workspaceID, id string) (protocol.TestCase, error)
	ListTestCases(ctx context.Context, workspaceID, projectID string) ([]protocol.TestCase, error)
	DeleteTestCase(ctx context.Context, workspaceID, id string) error

	CreateTestRun(ctx context.Context, run protocol.TestRun) error
	UpdateTestRun(ctx context.Context, run protocol.TestRun) error
	GetTestRun(ctx context.Context, workspaceID, id string) (protocol.TestRun, error)
	ListTestRuns(ctx context.Context, workspaceID, caseID string, limit int) ([]protocol.TestRun, error)

	CreateOrUpdateTestSuite(ctx context.Context, suite protocol.TestSuite) error
	GetTestSuite(ctx context.Context, workspaceID, id string) (protocol.TestSuite, error)
	GetTestSuiteByIDGlobal(ctx context.Context, id string) (protocol.TestSuite, error)
	ListTestSuites(ctx context.Context, workspaceID, projectID string) ([]protocol.TestSuite, error)
	DeleteTestSuite(ctx context.Context, workspaceID, id string) error

	CreateTestSuiteRun(ctx context.Context, sr protocol.TestSuiteRun) error
	UpdateTestSuiteRun(ctx context.Context, sr protocol.TestSuiteRun) error
	GetTestSuiteRun(ctx context.Context, workspaceID, id string) (protocol.TestSuiteRun, error)
	ListTestSuiteRuns(ctx context.Context, workspaceID, projectID, suiteID string, limit int) ([]protocol.TestSuiteRun, error)

	CreateWorkspace(ctx context.Context, ws WorkspaceRecord) error
	GetWorkspace(ctx context.Context, id string) (WorkspaceRecord, error)
	ListWorkspaces(ctx context.Context) ([]WorkspaceRecord, error)
	UpdateWorkspaceBilling(ctx context.Context, id, plan string, maxConcurrentRuns, monthlyAICredits int, resetUsedCredits bool) (WorkspaceRecord, error)
	SetWorkspaceBorrowApproval(ctx context.Context, id string, requireApproval bool) error
	SetWorkspaceDefaultEntryMode(ctx context.Context, id, entryMode string) (WorkspaceRecord, error)
	ConsumeWorkspaceAICredit(ctx context.Context, id string, delta int) (WorkspaceRecord, error)
	AddWorkspaceDeviceSeconds(ctx context.Context, id string, seconds int64) (WorkspaceRecord, error)

	GetMCPOutboundProfile(ctx context.Context, workspaceID string) (protocol.MCPOutboundProfile, error)
	UpsertMCPOutboundProfile(ctx context.Context, profile protocol.MCPOutboundProfile) error

	UpsertExternalMCPConnector(ctx context.Context, conn protocol.ExternalMCPConnector) error
	GetExternalMCPConnector(ctx context.Context, workspaceID, id string) (protocol.ExternalMCPConnector, error)
	ListExternalMCPConnectors(ctx context.Context, workspaceID string) ([]protocol.ExternalMCPConnector, error)
	DeleteExternalMCPConnector(ctx context.Context, workspaceID, id string) error

	UpsertInstalledPlugin(ctx context.Context, rec protocol.InstalledPluginRecord) error
	GetInstalledPlugin(ctx context.Context, workspaceID, pluginID string) (protocol.InstalledPluginRecord, error)
	ListInstalledPlugins(ctx context.Context, workspaceID string) ([]protocol.InstalledPluginRecord, error)
	DeleteInstalledPlugin(ctx context.Context, workspaceID, pluginID string) error

	UpsertWorkspaceMember(ctx context.Context, m protocol.WorkspaceMember) error
	GetWorkspaceMember(ctx context.Context, workspaceID, userID string) (protocol.WorkspaceMember, error)
	ListWorkspaceMembers(ctx context.Context, workspaceID string) ([]protocol.WorkspaceMember, error)
	ListUserWorkspaces(ctx context.Context, userID string) ([]WorkspaceRecord, error)
	DeleteWorkspaceMember(ctx context.Context, workspaceID, userID string) error

	CreateDeviceApproval(ctx context.Context, a protocol.DeviceApproval) error
	GetDeviceApproval(ctx context.Context, workspaceID, id string) (protocol.DeviceApproval, error)
	ListDeviceApprovals(ctx context.Context, workspaceID, status string) ([]protocol.DeviceApproval, error)
	ReviewDeviceApproval(ctx context.Context, workspaceID, id, status, reviewerName string, reviewedAt, expiresAt int64) (protocol.DeviceApproval, error)
	GetActiveDeviceApproval(ctx context.Context, workspaceID, serial, userID string, nowMs int64) (protocol.DeviceApproval, error)

	AppendAuditLog(ctx context.Context, entry protocol.AuditLogEntry) error
	ListAuditLogs(ctx context.Context, workspaceID, action string, limit int) ([]protocol.AuditLogEntry, error)

	Close() error
}

// SQLiteStore implements Store backed by pure-Go modernc.org/sqlite in WAL mode.
type SQLiteStore struct {
	db *sql.DB
}

var _ Store = (*SQLiteStore)(nil)

const schemaDDL = `
CREATE TABLE IF NOT EXISTS system_settings (
	key TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL DEFAULT 'default',
	value TEXT NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS users (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL DEFAULT 'default',
	username TEXT UNIQUE NOT NULL,
	password_hash TEXT NOT NULL,
	role TEXT NOT NULL,
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS agents (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL DEFAULT 'default',
	name TEXT NOT NULL,
	host TEXT NOT NULL,
	os TEXT NOT NULL,
	arch TEXT NOT NULL,
	version TEXT NOT NULL,
	embedded INTEGER NOT NULL DEFAULT 0,
	last_seen_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS devices (
	serial TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL DEFAULT 'default',
	agent_id TEXT NOT NULL,
	alias TEXT NOT NULL DEFAULT '',
	platform TEXT NOT NULL DEFAULT '',
	connection_type TEXT NOT NULL DEFAULT '',
	wda_url TEXT NOT NULL DEFAULT '',
	brand TEXT NOT NULL,
	model TEXT NOT NULL,
	android_version TEXT NOT NULL,
	os_version TEXT NOT NULL DEFAULT '',
	sdk_int INTEGER NOT NULL,
	abi TEXT NOT NULL,
	width INTEGER NOT NULL,
	height INTEGER NOT NULL,
	last_battery INTEGER NOT NULL,
	last_online_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_users_workspace ON users(workspace_id);
CREATE INDEX IF NOT EXISTS idx_agents_workspace ON agents(workspace_id);
CREATE INDEX IF NOT EXISTS idx_devices_workspace ON devices(workspace_id);
`

// OpenSQLite opens (or creates) a pure-Go SQLite database at dbPath, enables WAL, busy_timeout=5000,
// and foreign_keys=ON, and applies idempotent schema migrations.
func OpenSQLite(dbPath string) (*SQLiteStore, error) {
	trimmed := strings.TrimSpace(dbPath)
	if trimmed == "" {
		return nil, errors.New("store: sqlite database path must not be empty")
	}

	isMemory := trimmed == ":memory:" || strings.Contains(trimmed, "mode=memory")
	if !isMemory && !strings.HasPrefix(trimmed, "file:") {
		dir := filepath.Dir(trimmed)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("store: create sqlite directory %q: %w", dir, err)
			}
		}
	}

	dsn := buildSQLiteDSN(trimmed)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("store: open sqlite %q: %w", trimmed, err)
	}

	// Single writer/connection pool eliminates SQLITE_BUSY contention across concurrent goroutines
	// and preserves shared state when :memory: is used in unit tests.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA busy_timeout=5000;",
		"PRAGMA foreign_keys=ON;",
	}
	for _, stmt := range pragmas {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("store: apply %q: %w", stmt, err)
		}
	}

	st := &SQLiteStore{db: db}
	if err := st.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}

	return st, nil
}

func buildSQLiteDSN(rawPath string) string {
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "journal_mode(WAL)")

	if rawPath == ":memory:" {
		return ":memory:?" + q.Encode()
	}
	if strings.Contains(rawPath, "?") {
		return rawPath + "&" + q.Encode()
	}
	return rawPath + "?" + q.Encode()
}

func (s *SQLiteStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *SQLiteStore) GetSetting(ctx context.Context, key string) (string, error) {
	var val string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM system_settings WHERE key = ?`, strings.TrimSpace(key)).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("store: get setting %q: %w", key, err)
	}
	return val, nil
}

func (s *SQLiteStore) SetSetting(ctx context.Context, key, value string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("store: setting key must not be empty")
	}
	now := time.Now().UnixMilli()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO system_settings (key, workspace_id, value, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET
			value = excluded.value,
			updated_at = excluded.updated_at
	`, key, protocol.DefaultWorkspaceID, value, now)
	if err != nil {
		return fmt.Errorf("store: set setting %q: %w", key, err)
	}
	return nil
}

func (s *SQLiteStore) CountUsers(ctx context.Context) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM users`).Scan(&count); err != nil {
		return 0, fmt.Errorf("store: count users: %w", err)
	}
	return count, nil
}

func (s *SQLiteStore) CreateUser(ctx context.Context, user User) error {
	user.ID = strings.TrimSpace(user.ID)
	user.Username = strings.TrimSpace(user.Username)
	if user.ID == "" || user.Username == "" {
		return errors.New("store: user id and username must not be empty")
	}
	if strings.TrimSpace(user.WorkspaceID) == "" {
		user.WorkspaceID = protocol.DefaultWorkspaceID
	}
	if strings.TrimSpace(user.Role) == "" {
		user.Role = "admin"
	}
	if user.CreatedAt <= 0 {
		user.CreatedAt = time.Now().UnixMilli()
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO users (id, workspace_id, username, password_hash, role, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, user.ID, user.WorkspaceID, user.Username, user.PasswordHash, user.Role, user.CreatedAt)
	if err != nil {
		if isUniqueConstraintError(err) {
			return ErrDuplicateUser
		}
		return fmt.Errorf("store: create user %q: %w", user.Username, err)
	}
	return nil
}

func (s *SQLiteStore) GetUserByUsername(ctx context.Context, username string) (User, error) {
	var u User
	err := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, username, password_hash, role, created_at
		FROM users
		WHERE username = ?
	`, strings.TrimSpace(username)).Scan(&u.ID, &u.WorkspaceID, &u.Username, &u.PasswordHash, &u.Role, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("store: get user by username %q: %w", username, err)
	}
	return u, nil
}

func (s *SQLiteStore) GetUserByID(ctx context.Context, id string) (User, error) {
	var u User
	err := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, username, password_hash, role, created_at
		FROM users
		WHERE id = ?
	`, strings.TrimSpace(id)).Scan(&u.ID, &u.WorkspaceID, &u.Username, &u.PasswordHash, &u.Role, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("store: get user by id %q: %w", id, err)
	}
	return u, nil
}

func (s *SQLiteStore) UpsertAgent(ctx context.Context, agent protocol.AgentInfo) error {
	agent.ID = strings.TrimSpace(agent.ID)
	if agent.ID == "" {
		return errors.New("store: agent id must not be empty")
	}
	if strings.TrimSpace(agent.WorkspaceID) == "" {
		agent.WorkspaceID = protocol.DefaultWorkspaceID
	}
	if agent.LastSeenAt <= 0 {
		agent.LastSeenAt = time.Now().UnixMilli()
	}
	embeddedInt := 0
	if agent.Embedded {
		embeddedInt = 1
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO agents (id, workspace_id, name, host, os, arch, version, embedded, last_seen_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			workspace_id = excluded.workspace_id,
			name = excluded.name,
			host = excluded.host,
			os = excluded.os,
			arch = excluded.arch,
			version = excluded.version,
			embedded = excluded.embedded,
			last_seen_at = excluded.last_seen_at
	`, agent.ID, agent.WorkspaceID, agent.Name, agent.Host, agent.OS, agent.Arch, agent.Version, embeddedInt, agent.LastSeenAt)
	if err != nil {
		return fmt.Errorf("store: upsert agent %q: %w", agent.ID, err)
	}
	return nil
}

func (s *SQLiteStore) ListAgents(ctx context.Context, workspaceID string) ([]protocol.AgentInfo, error) {
	workspaceID = strings.TrimSpace(workspaceID)

	var (
		rows *sql.Rows
		err  error
	)
	if workspaceID == "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, name, host, os, arch, version, embedded, last_seen_at
			FROM agents
			ORDER BY id ASC
		`)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, name, host, os, arch, version, embedded, last_seen_at
			FROM agents
			WHERE workspace_id = ?
			ORDER BY id ASC
		`, workspaceID)
	}
	if err != nil {
		return nil, fmt.Errorf("store: list agents: %w", err)
	}
	defer rows.Close()

	var list []protocol.AgentInfo
	for rows.Next() {
		var (
			a           protocol.AgentInfo
			embeddedInt int
		)
		if err := rows.Scan(&a.ID, &a.WorkspaceID, &a.Name, &a.Host, &a.OS, &a.Arch, &a.Version, &embeddedInt, &a.LastSeenAt); err != nil {
			return nil, fmt.Errorf("store: scan agent row: %w", err)
		}
		a.Embedded = embeddedInt != 0
		list = append(list, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate agents: %w", err)
	}
	return list, nil
}

func (s *SQLiteStore) UpsertDevice(ctx context.Context, dev protocol.DeviceSnapshot) error {
	dev.Serial = strings.TrimSpace(dev.Serial)
	if dev.Serial == "" {
		return errors.New("store: device serial must not be empty")
	}
	if strings.TrimSpace(dev.WorkspaceID) == "" {
		dev.WorkspaceID = protocol.DefaultWorkspaceID
	}
	if dev.LastOnlineAt <= 0 {
		dev.LastOnlineAt = time.Now().UnixMilli()
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO devices (
			serial, workspace_id, agent_id, alias, platform, connection_type, wda_url,
			brand, model, android_version, os_version, sdk_int, abi, width, height, last_battery, last_online_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(serial) DO UPDATE SET
			workspace_id = excluded.workspace_id,
			agent_id = excluded.agent_id,
			alias = CASE WHEN excluded.alias <> '' THEN excluded.alias ELSE devices.alias END,
			platform = excluded.platform,
			connection_type = excluded.connection_type,
			wda_url = excluded.wda_url,
			brand = excluded.brand,
			model = excluded.model,
			android_version = excluded.android_version,
			os_version = excluded.os_version,
			sdk_int = excluded.sdk_int,
			abi = excluded.abi,
			width = excluded.width,
			height = excluded.height,
			last_battery = excluded.last_battery,
			last_online_at = excluded.last_online_at
	`,
		dev.Serial, dev.WorkspaceID, dev.AgentID, dev.Alias,
		strings.TrimSpace(dev.Platform), strings.TrimSpace(dev.ConnectionType), strings.TrimSpace(dev.WDAURL),
		dev.Brand, dev.Model, dev.AndroidVersion, strings.TrimSpace(dev.OSVersion),
		dev.SDKInt, dev.ABI, dev.Width, dev.Height, dev.Battery, dev.LastOnlineAt,
	)
	if err != nil {
		return fmt.Errorf("store: upsert device %q: %w", dev.Serial, err)
	}
	return nil
}

func (s *SQLiteStore) UpdateDeviceAlias(ctx context.Context, workspaceID, serial, alias string) error {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		workspaceID = protocol.DefaultWorkspaceID
	}
	serial = strings.TrimSpace(serial)
	if serial == "" {
		return errors.New("store: device serial must not be empty")
	}

	res, err := s.db.ExecContext(ctx, `
		UPDATE devices
		SET alias = ?
		WHERE workspace_id = ? AND serial = ?
	`, strings.TrimSpace(alias), workspaceID, serial)
	if err != nil {
		return fmt.Errorf("store: update alias for %q: %w", serial, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: rows affected for %q: %w", serial, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *SQLiteStore) ListDevices(ctx context.Context, workspaceID string) ([]protocol.DeviceSnapshot, error) {
	workspaceID = strings.TrimSpace(workspaceID)

	var (
		rows *sql.Rows
		err  error
	)
	if workspaceID == "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT serial, workspace_id, agent_id, alias, platform, connection_type, wda_url,
			       brand, model, android_version, os_version, sdk_int, abi, width, height, last_battery, last_online_at
			FROM devices
			ORDER BY serial ASC
		`)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT serial, workspace_id, agent_id, alias, platform, connection_type, wda_url,
			       brand, model, android_version, os_version, sdk_int, abi, width, height, last_battery, last_online_at
			FROM devices
			WHERE workspace_id = ?
			ORDER BY serial ASC
		`, workspaceID)
	}
	if err != nil {
		return nil, fmt.Errorf("store: list devices: %w", err)
	}
	defer rows.Close()

	list := make([]protocol.DeviceSnapshot, 0)
	for rows.Next() {
		var d protocol.DeviceSnapshot
		if err := rows.Scan(
			&d.Serial, &d.WorkspaceID, &d.AgentID, &d.Alias, &d.Platform, &d.ConnectionType, &d.WDAURL,
			&d.Brand, &d.Model, &d.AndroidVersion, &d.OSVersion, &d.SDKInt, &d.ABI, &d.Width, &d.Height, &d.Battery, &d.LastOnlineAt,
		); err != nil {
			return nil, fmt.Errorf("store: scan device row: %w", err)
		}
		// Persisted snapshots always load as OFFLINE with nil Lease; live Hub owns online/lease state.
		d.State = protocol.DeviceStateOffline
		d.Lease = nil
		list = append(list, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate devices: %w", err)
	}
	return list, nil
}

func isUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint failed") || strings.Contains(msg, "constraint failed: users.username")
}
