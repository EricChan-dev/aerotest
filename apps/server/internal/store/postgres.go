package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/EricChan-dev/aerotest/packages/protocol"
	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
)

const (
	defaultPostgresMaxOpenConns    = 25
	defaultPostgresMaxIdleConns    = 5
	defaultPostgresConnMaxLifetime = 30 * time.Minute
	defaultPostgresConnMaxIdleTime = 5 * time.Minute
	postgresMigrationAdvisoryKey   = int64(7812020020)
)

// PostgresStore implements Store backed by pure-Go jackc/pgx/v5 (CGO_ENABLED=0).
type PostgresStore struct {
	db *sql.DB
}

var _ Store = (*PostgresStore)(nil)

const postgresSchemaDDL = `
CREATE TABLE IF NOT EXISTS system_settings (
	key TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL DEFAULT 'default',
	value TEXT NOT NULL,
	updated_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS users (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL DEFAULT 'default',
	username TEXT UNIQUE NOT NULL,
	password_hash TEXT NOT NULL,
	role TEXT NOT NULL,
	created_at BIGINT NOT NULL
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
	last_seen_at BIGINT NOT NULL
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
	last_online_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS projects (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL DEFAULT 'default',
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	variables_json JSONB NOT NULL DEFAULT '{}'::jsonb,
	popup_watchers_json JSONB NOT NULL DEFAULT '[]'::jsonb,
	archived INTEGER NOT NULL DEFAULT 0,
	created_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS elements (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL DEFAULT 'default',
	project_id TEXT NOT NULL DEFAULT 'proj_default',
	name TEXT NOT NULL,
	platform TEXT NOT NULL DEFAULT 'android',
	strategy TEXT NOT NULL,
	selector TEXT NOT NULL DEFAULT '',
	semantic_json JSONB NOT NULL DEFAULT '{}'::jsonb,
	created_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS test_cases (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL DEFAULT 'default',
	project_id TEXT NOT NULL DEFAULT 'proj_default',
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	platform TEXT NOT NULL DEFAULT 'android',
	folder TEXT NOT NULL DEFAULT '',
	priority TEXT NOT NULL DEFAULT 'P1',
	tags_json JSONB NOT NULL DEFAULT '[]'::jsonb,
	steps_json JSONB NOT NULL DEFAULT '[]'::jsonb,
	created_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS test_runs (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL DEFAULT 'default',
	project_id TEXT NOT NULL DEFAULT 'proj_default',
	case_id TEXT NOT NULL,
	case_name TEXT NOT NULL DEFAULT '',
	device_serial TEXT NOT NULL,
	device_model TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	total_steps INTEGER NOT NULL DEFAULT 0,
	passed_steps INTEGER NOT NULL DEFAULT 0,
	failed_steps INTEGER NOT NULL DEFAULT 0,
	healed_steps INTEGER NOT NULL DEFAULT 0,
	steps_result_json JSONB NOT NULL DEFAULT '[]'::jsonb,
	ai_summary TEXT NOT NULL DEFAULT '',
	started_at BIGINT NOT NULL,
	finished_at BIGINT NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS test_suites (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL DEFAULT 'default',
	project_id TEXT NOT NULL DEFAULT 'proj_default',
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	setup_case_id TEXT NOT NULL DEFAULT '',
	case_ids_json JSONB NOT NULL DEFAULT '[]'::jsonb,
	teardown_case_id TEXT NOT NULL DEFAULT '',
	webhook_token TEXT NOT NULL DEFAULT '',
	created_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS test_suite_runs (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL DEFAULT 'default',
	project_id TEXT NOT NULL DEFAULT 'proj_default',
	suite_id TEXT NOT NULL,
	suite_name TEXT NOT NULL DEFAULT '',
	trigger_source TEXT NOT NULL DEFAULT 'manual',
	device_serials_json JSONB NOT NULL DEFAULT '[]'::jsonb,
	status TEXT NOT NULL,
	total_runs INTEGER NOT NULL DEFAULT 0,
	passed_runs INTEGER NOT NULL DEFAULT 0,
	failed_runs INTEGER NOT NULL DEFAULT 0,
	healed_steps INTEGER NOT NULL DEFAULT 0,
	run_ids_json JSONB NOT NULL DEFAULT '[]'::jsonb,
	started_at BIGINT NOT NULL,
	finished_at BIGINT NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS workspaces (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	plan TEXT NOT NULL DEFAULT 'community',
	default_entry_mode TEXT NOT NULL DEFAULT 'workbench',
	max_concurrent_runs INTEGER NOT NULL DEFAULT 2,
	monthly_ai_credits INTEGER NOT NULL DEFAULT 100,
	used_ai_credits INTEGER NOT NULL DEFAULT 0,
	used_device_seconds BIGINT NOT NULL DEFAULT 0,
	require_borrow_approval INTEGER NOT NULL DEFAULT 0,
	created_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS workspace_members (
	workspace_id TEXT NOT NULL,
	user_id TEXT NOT NULL,
	username TEXT NOT NULL,
	role TEXT NOT NULL,
	added_at BIGINT NOT NULL,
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
	reviewed_at BIGINT NOT NULL DEFAULT 0,
	expires_at BIGINT NOT NULL DEFAULT 0,
	created_at BIGINT NOT NULL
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
	created_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS mcp_outbound_profiles (
	workspace_id TEXT PRIMARY KEY,
	mode TEXT NOT NULL DEFAULT 'standard',
	allowed_tools_json JSONB NOT NULL DEFAULT '[]'::jsonb,
	expose_plugin_tools INTEGER NOT NULL DEFAULT 1,
	updated_at BIGINT NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS mcp_external_connectors (
	workspace_id TEXT NOT NULL,
	id TEXT NOT NULL,
	payload_json JSONB NOT NULL,
	created_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL,
	PRIMARY KEY (workspace_id, id)
);

CREATE TABLE IF NOT EXISTS installed_plugins (
	workspace_id TEXT NOT NULL,
	plugin_id TEXT NOT NULL,
	source TEXT NOT NULL DEFAULT 'disk',
	dir_path TEXT NOT NULL DEFAULT '',
	enabled INTEGER NOT NULL DEFAULT 1,
	manifest_json JSONB NOT NULL,
	installed_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL,
	PRIMARY KEY (workspace_id, plugin_id)
);

ALTER TABLE devices ADD COLUMN IF NOT EXISTS platform TEXT NOT NULL DEFAULT '';
ALTER TABLE devices ADD COLUMN IF NOT EXISTS connection_type TEXT NOT NULL DEFAULT '';
ALTER TABLE devices ADD COLUMN IF NOT EXISTS wda_url TEXT NOT NULL DEFAULT '';
ALTER TABLE devices ADD COLUMN IF NOT EXISTS os_version TEXT NOT NULL DEFAULT '';

ALTER TABLE projects ADD COLUMN IF NOT EXISTS variables_json JSONB NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE projects ADD COLUMN IF NOT EXISTS popup_watchers_json JSONB NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE projects ADD COLUMN IF NOT EXISTS archived INTEGER NOT NULL DEFAULT 0;
ALTER TABLE projects ADD COLUMN IF NOT EXISTS updated_at BIGINT NOT NULL DEFAULT 0;

ALTER TABLE test_cases ADD COLUMN IF NOT EXISTS folder TEXT NOT NULL DEFAULT '';
ALTER TABLE test_cases ADD COLUMN IF NOT EXISTS priority TEXT NOT NULL DEFAULT 'P1';
ALTER TABLE test_cases ADD COLUMN IF NOT EXISTS tags_json JSONB NOT NULL DEFAULT '[]'::jsonb;

ALTER TABLE workspaces ADD COLUMN IF NOT EXISTS default_entry_mode TEXT NOT NULL DEFAULT 'workbench';

CREATE INDEX IF NOT EXISTS idx_users_workspace ON users(workspace_id);
CREATE INDEX IF NOT EXISTS idx_agents_workspace ON agents(workspace_id);
CREATE INDEX IF NOT EXISTS idx_devices_workspace ON devices(workspace_id);
CREATE INDEX IF NOT EXISTS idx_projects_workspace ON projects(workspace_id);
CREATE INDEX IF NOT EXISTS idx_elements_workspace_project ON elements(workspace_id, project_id);
CREATE INDEX IF NOT EXISTS idx_test_cases_workspace_project ON test_cases(workspace_id, project_id);
CREATE INDEX IF NOT EXISTS idx_test_runs_workspace ON test_runs(workspace_id, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_test_runs_case ON test_runs(workspace_id, case_id, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_test_suites_workspace_project ON test_suites(workspace_id, project_id);
CREATE INDEX IF NOT EXISTS idx_test_suite_runs_workspace ON test_suite_runs(workspace_id, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_test_suite_runs_suite ON test_suite_runs(workspace_id, suite_id, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_workspace_members_user ON workspace_members(user_id);
CREATE INDEX IF NOT EXISTS idx_device_approvals_ws_status ON device_approvals(workspace_id, status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_device_approvals_active ON device_approvals(workspace_id, serial, requester_user_id, status, expires_at);
CREATE INDEX IF NOT EXISTS idx_audit_logs_ws_time ON audit_logs(workspace_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_mcp_external_connectors_ws ON mcp_external_connectors(workspace_id, created_at ASC, id ASC);
CREATE INDEX IF NOT EXISTS idx_installed_plugins_ws ON installed_plugins(workspace_id, installed_at ASC, plugin_id ASC);
`

// OpenPostgres opens a pure-Go PostgreSQL connection pool via jackc/pgx/v5/stdlib,
// verifies connectivity, and applies idempotent DDL migrations + seed records.
func OpenPostgres(ctx context.Context, dsn string) (*PostgresStore, error) {
	return OpenPostgresWithPool(ctx, dsn, defaultPostgresMaxOpenConns, defaultPostgresMaxIdleConns)
}

func normalizePostgresDSN(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if idx := strings.Index(trimmed, "://"); idx > 0 {
		scheme := trimmed[:idx]
		if strings.EqualFold(scheme, "postgres") || strings.EqualFold(scheme, "postgresql") {
			return strings.ToLower(scheme) + trimmed[idx:]
		}
	}
	return trimmed
}

// OpenPostgresWithPool opens a pure-Go PostgreSQL connection pool with custom pool limits.
func OpenPostgresWithPool(ctx context.Context, dsn string, maxOpenConns, maxIdleConns int) (*PostgresStore, error) {
	trimmed := normalizePostgresDSN(dsn)
	if trimmed == "" {
		return nil, errors.New("store: postgres database URL must not be empty")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	db, err := sql.Open("pgx", trimmed)
	if err != nil {
		return nil, fmt.Errorf("store: open postgres (%s): %w", redactDSN(trimmed), sanitizeDSNError(err))
	}

	if maxOpenConns <= 0 {
		maxOpenConns = defaultPostgresMaxOpenConns
	}
	if maxIdleConns <= 0 {
		maxIdleConns = defaultPostgresMaxIdleConns
	}
	if maxIdleConns > maxOpenConns {
		maxIdleConns = maxOpenConns
	}
	db.SetMaxOpenConns(maxOpenConns)
	db.SetMaxIdleConns(maxIdleConns)
	db.SetConnMaxLifetime(defaultPostgresConnMaxLifetime)
	db.SetConnMaxIdleTime(defaultPostgresConnMaxIdleTime)

	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: ping postgres (%s): %w", redactDSN(trimmed), sanitizeDSNError(err))
	}

	st := &PostgresStore{db: db}
	if err := st.migrate(pingCtx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return st, nil
}

func (s *PostgresStore) migrate(ctx context.Context) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("store: acquire postgres migration conn: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, postgresMigrationAdvisoryKey); err != nil {
		return fmt.Errorf("store: acquire postgres migration advisory lock: %w", err)
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, _ = conn.ExecContext(unlockCtx, `SELECT pg_advisory_unlock($1)`, postgresMigrationAdvisoryKey)
	}()

	if _, err := conn.ExecContext(ctx, postgresSchemaDDL); err != nil {
		return fmt.Errorf("store: migrate postgres schema: %w", err)
	}

	now := time.Now().UnixMilli()
	seedPlan := resolveSeedWorkspacePlan()
	if _, err := conn.ExecContext(ctx, `
		INSERT INTO workspaces (
			id, name, plan, default_entry_mode, max_concurrent_runs, monthly_ai_credits,
			used_ai_credits, used_device_seconds, require_borrow_approval, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, 0, 0, 0, $7)
		ON CONFLICT (id) DO NOTHING
	`,
		protocol.DefaultWorkspaceID,
		DefaultWorkspaceName,
		seedPlan,
		protocol.EntryModeWorkbench,
		DefaultSeededMaxConcurrency,
		DefaultSeededMonthlyCredits,
		now,
	); err != nil {
		return fmt.Errorf("store: seed default workspace in postgres: %w", err)
	}

	var projCount int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(1) FROM projects`).Scan(&projCount); err != nil {
		return fmt.Errorf("store: check postgres projects seed state: %w", err)
	}
	if projCount == 0 {
		if _, err := conn.ExecContext(ctx, `
			INSERT INTO projects (
				id, workspace_id, name, description, variables_json, popup_watchers_json, archived, created_at, updated_at
			) VALUES ($1, $2, $3, $4, '{}'::jsonb, '[]'::jsonb, 0, $5, $6)
			ON CONFLICT (id) DO NOTHING
		`, protocol.DefaultProjectID, protocol.DefaultWorkspaceID, protocol.DefaultProjectName, "默认自动化测试项目", now, now); err != nil {
			return fmt.Errorf("store: seed default project in postgres: %w", err)
		}
	}
	return nil
}

func (s *PostgresStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func isPostgresUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "sqlstate 23505") || strings.Contains(msg, "duplicate key value violates unique constraint")
}

// --- Settings ---

func (s *PostgresStore) GetSetting(ctx context.Context, key string) (string, error) {
	var val string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM system_settings WHERE key = $1`, strings.TrimSpace(key)).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("store: get setting %q: %w", key, err)
	}
	return val, nil
}

func (s *PostgresStore) SetSetting(ctx context.Context, key, value string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("store: setting key must not be empty")
	}
	now := time.Now().UnixMilli()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO system_settings (key, workspace_id, value, updated_at)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (key) DO UPDATE SET
			value = EXCLUDED.value,
			updated_at = EXCLUDED.updated_at
	`, key, protocol.DefaultWorkspaceID, value, now)
	if err != nil {
		return fmt.Errorf("store: set setting %q: %w", key, err)
	}
	return nil
}

// --- Users ---

func (s *PostgresStore) CountUsers(ctx context.Context) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM users`).Scan(&count); err != nil {
		return 0, fmt.Errorf("store: count users: %w", err)
	}
	return count, nil
}

func (s *PostgresStore) CreateUser(ctx context.Context, user User) error {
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
		VALUES ($1, $2, $3, $4, $5, $6)
	`, user.ID, user.WorkspaceID, user.Username, user.PasswordHash, user.Role, user.CreatedAt)
	if err != nil {
		if isPostgresUniqueViolation(err) {
			return ErrDuplicateUser
		}
		return fmt.Errorf("store: create user %q: %w", user.Username, err)
	}
	return nil
}

func (s *PostgresStore) GetUserByUsername(ctx context.Context, username string) (User, error) {
	var u User
	err := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, username, password_hash, role, created_at
		FROM users
		WHERE username = $1
	`, strings.TrimSpace(username)).Scan(&u.ID, &u.WorkspaceID, &u.Username, &u.PasswordHash, &u.Role, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("store: get user by username %q: %w", username, err)
	}
	return u, nil
}

func (s *PostgresStore) GetUserByID(ctx context.Context, id string) (User, error) {
	var u User
	err := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, username, password_hash, role, created_at
		FROM users
		WHERE id = $1
	`, strings.TrimSpace(id)).Scan(&u.ID, &u.WorkspaceID, &u.Username, &u.PasswordHash, &u.Role, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("store: get user by id %q: %w", id, err)
	}
	return u, nil
}

// --- Agents & Devices ---

func (s *PostgresStore) UpsertAgent(ctx context.Context, agent protocol.AgentInfo) error {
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
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (id) DO UPDATE SET
			workspace_id = EXCLUDED.workspace_id,
			name = EXCLUDED.name,
			host = EXCLUDED.host,
			os = EXCLUDED.os,
			arch = EXCLUDED.arch,
			version = EXCLUDED.version,
			embedded = EXCLUDED.embedded,
			last_seen_at = EXCLUDED.last_seen_at
	`, agent.ID, agent.WorkspaceID, agent.Name, agent.Host, agent.OS, agent.Arch, agent.Version, embeddedInt, agent.LastSeenAt)
	if err != nil {
		return fmt.Errorf("store: upsert agent %q: %w", agent.ID, err)
	}
	return nil
}

func (s *PostgresStore) ListAgents(ctx context.Context, workspaceID string) ([]protocol.AgentInfo, error) {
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
			WHERE workspace_id = $1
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

func (s *PostgresStore) UpsertDevice(ctx context.Context, dev protocol.DeviceSnapshot) error {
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
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
		ON CONFLICT (serial) DO UPDATE SET
			workspace_id = EXCLUDED.workspace_id,
			agent_id = EXCLUDED.agent_id,
			alias = CASE WHEN EXCLUDED.alias <> '' THEN EXCLUDED.alias ELSE devices.alias END,
			platform = EXCLUDED.platform,
			connection_type = EXCLUDED.connection_type,
			wda_url = EXCLUDED.wda_url,
			brand = EXCLUDED.brand,
			model = EXCLUDED.model,
			android_version = EXCLUDED.android_version,
			os_version = EXCLUDED.os_version,
			sdk_int = EXCLUDED.sdk_int,
			abi = EXCLUDED.abi,
			width = EXCLUDED.width,
			height = EXCLUDED.height,
			last_battery = EXCLUDED.last_battery,
			last_online_at = EXCLUDED.last_online_at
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

func (s *PostgresStore) UpdateDeviceAlias(ctx context.Context, workspaceID, serial, alias string) error {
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
		SET alias = $1
		WHERE workspace_id = $2 AND serial = $3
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

func (s *PostgresStore) ListDevices(ctx context.Context, workspaceID string) ([]protocol.DeviceSnapshot, error) {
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
			WHERE workspace_id = $1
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
		d.State = protocol.DeviceStateOffline
		d.Lease = nil
		list = append(list, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate devices: %w", err)
	}
	return list, nil
}

// --- Projects ---

func (s *PostgresStore) CreateProject(ctx context.Context, proj protocol.Project) error {
	proj.ID = strings.TrimSpace(proj.ID)
	proj.Name = strings.TrimSpace(proj.Name)
	if proj.ID == "" || proj.Name == "" {
		return errors.New("store: project id and name must not be empty")
	}
	proj.WorkspaceID = normalizeWorkspace(proj.WorkspaceID)
	now := time.Now().UnixMilli()
	if proj.CreatedAt <= 0 {
		proj.CreatedAt = now
	}
	if proj.UpdatedAt <= 0 {
		proj.UpdatedAt = proj.CreatedAt
	}

	varsJSON, watchersJSON, archivedInt, err := marshalProjectExtras(proj)
	if err != nil {
		return err
	}

	_, err = s.db.ExecContext(ctx, `
		INSERT INTO projects (
			id, workspace_id, name, description, variables_json, popup_watchers_json, archived, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5::jsonb, $6::jsonb, $7, $8, $9)
	`, proj.ID, proj.WorkspaceID, proj.Name, strings.TrimSpace(proj.Description),
		varsJSON, watchersJSON, archivedInt, proj.CreatedAt, proj.UpdatedAt)
	if err != nil {
		return fmt.Errorf("store: create project %q: %w", proj.ID, err)
	}
	return nil
}

func (s *PostgresStore) GetProject(ctx context.Context, workspaceID, id string) (protocol.Project, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	row := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, name, description, variables_json::text, popup_watchers_json::text, archived, created_at, updated_at
		FROM projects
		WHERE workspace_id = $1 AND id = $2
	`, workspaceID, id)
	proj, err := scanProjectRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.Project{}, ErrNotFound
	}
	if err != nil {
		return protocol.Project{}, fmt.Errorf("store: get project %q: %w", id, err)
	}
	return proj, nil
}

func (s *PostgresStore) UpdateProject(ctx context.Context, proj protocol.Project) error {
	proj.ID = strings.TrimSpace(proj.ID)
	proj.Name = strings.TrimSpace(proj.Name)
	if proj.ID == "" || proj.Name == "" {
		return errors.New("store: project id and name must not be empty")
	}
	proj.WorkspaceID = normalizeWorkspace(proj.WorkspaceID)
	if proj.UpdatedAt <= 0 {
		proj.UpdatedAt = time.Now().UnixMilli()
	}

	varsJSON, watchersJSON, archivedInt, err := marshalProjectExtras(proj)
	if err != nil {
		return err
	}

	res, err := s.db.ExecContext(ctx, `
		UPDATE projects
		SET name = $1,
		    description = $2,
		    variables_json = $3::jsonb,
		    popup_watchers_json = $4::jsonb,
		    archived = $5,
		    updated_at = $6
		WHERE workspace_id = $7 AND id = $8
	`, proj.Name, strings.TrimSpace(proj.Description), varsJSON, watchersJSON, archivedInt, proj.UpdatedAt, proj.WorkspaceID, proj.ID)
	if err != nil {
		return fmt.Errorf("store: update project %q: %w", proj.ID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: update project rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) DeleteProject(ctx context.Context, workspaceID, id string) error {
	workspaceID = normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("store: project id must not be empty")
	}
	if id == protocol.DefaultProjectID {
		return ErrCannotDeleteDefaultProject
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin delete project tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `DELETE FROM projects WHERE workspace_id = $1 AND id = $2`, workspaceID, id)
	if err != nil {
		return fmt.Errorf("store: delete project %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: delete project rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}

	for _, table := range []string{"elements", "test_cases", "test_suites"} {
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM %s WHERE workspace_id = $1 AND project_id = $2`, table), workspaceID, id); err != nil {
			return fmt.Errorf("store: cascade delete %s for project %q: %w", table, id, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit delete project %q: %w", id, err)
	}
	return nil
}

func (s *PostgresStore) ListProjects(ctx context.Context, workspaceID string) ([]protocol.Project, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, workspace_id, name, description, variables_json::text, popup_watchers_json::text, archived, created_at, updated_at
		FROM projects
		WHERE workspace_id = $1
		ORDER BY created_at ASC, id ASC
	`, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("store: list projects: %w", err)
	}
	defer rows.Close()

	list := make([]protocol.Project, 0)
	for rows.Next() {
		p, scanErr := scanProjectRow(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("store: scan project row: %w", scanErr)
		}
		list = append(list, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate projects: %w", err)
	}
	return list, nil
}

// --- Elements ---

func (s *PostgresStore) UpsertElement(ctx context.Context, el protocol.SavedElement) error {
	el.ID = strings.TrimSpace(el.ID)
	el.Name = strings.TrimSpace(el.Name)
	if el.ID == "" || el.Name == "" {
		return errors.New("store: element id and name must not be empty")
	}
	el.WorkspaceID = normalizeWorkspace(el.WorkspaceID)
	el.ProjectID = normalizeProjectID(el.ProjectID)
	if strings.TrimSpace(el.Platform) == "" {
		el.Platform = protocol.PlatformAndroid
	}
	if el.Semantic.ResourceIDTail == "" && el.Semantic.ResourceID != "" {
		el.Semantic.ResourceIDTail = protocol.ExtractResourceIDTail(el.Semantic.ResourceID)
	}
	now := time.Now().UnixMilli()
	if el.CreatedAt <= 0 {
		el.CreatedAt = now
	}
	if el.UpdatedAt <= 0 {
		el.UpdatedAt = now
	}

	semRaw, err := json.Marshal(el.Semantic)
	if err != nil {
		return fmt.Errorf("store: marshal element semantic target: %w", err)
	}

	res, err := s.db.ExecContext(ctx, `
		INSERT INTO elements (
			id, workspace_id, project_id, name, platform, strategy, selector, semantic_json, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9, $10)
		ON CONFLICT (id) DO UPDATE SET
			project_id = EXCLUDED.project_id,
			name = EXCLUDED.name,
			platform = EXCLUDED.platform,
			strategy = EXCLUDED.strategy,
			selector = EXCLUDED.selector,
			semantic_json = EXCLUDED.semantic_json,
			updated_at = EXCLUDED.updated_at
		WHERE elements.workspace_id = EXCLUDED.workspace_id
	`, el.ID, el.WorkspaceID, el.ProjectID, el.Name, el.Platform, string(el.Strategy), el.Selector, string(semRaw), el.CreatedAt, el.UpdatedAt)
	if err != nil {
		return fmt.Errorf("store: upsert element %q: %w", el.ID, err)
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) GetElement(ctx context.Context, workspaceID, id string) (protocol.SavedElement, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	var (
		el       protocol.SavedElement
		strategy string
		semJSON  string
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, project_id, name, platform, strategy, selector, semantic_json::text, created_at, updated_at
		FROM elements
		WHERE workspace_id = $1 AND id = $2
	`, workspaceID, id).Scan(
		&el.ID, &el.WorkspaceID, &el.ProjectID, &el.Name, &el.Platform,
		&strategy, &el.Selector, &semJSON, &el.CreatedAt, &el.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.SavedElement{}, ErrNotFound
	}
	if err != nil {
		return protocol.SavedElement{}, fmt.Errorf("store: get element %q: %w", id, err)
	}
	el.Strategy = protocol.LocatorStrategy(strategy)
	if semJSON != "" {
		_ = json.Unmarshal([]byte(semJSON), &el.Semantic)
	}
	return el, nil
}

func (s *PostgresStore) ListElements(ctx context.Context, workspaceID, projectID string) ([]protocol.SavedElement, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	projectID = strings.TrimSpace(projectID)

	var (
		rows *sql.Rows
		err  error
	)
	if projectID == "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, project_id, name, platform, strategy, selector, semantic_json::text, created_at, updated_at
			FROM elements
			WHERE workspace_id = $1
			ORDER BY updated_at DESC, id ASC
		`, workspaceID)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, project_id, name, platform, strategy, selector, semantic_json::text, created_at, updated_at
			FROM elements
			WHERE workspace_id = $1 AND project_id = $2
			ORDER BY updated_at DESC, id ASC
		`, workspaceID, projectID)
	}
	if err != nil {
		return nil, fmt.Errorf("store: list elements: %w", err)
	}
	defer rows.Close()

	list := make([]protocol.SavedElement, 0)
	for rows.Next() {
		var (
			el       protocol.SavedElement
			strategy string
			semJSON  string
		)
		if err := rows.Scan(
			&el.ID, &el.WorkspaceID, &el.ProjectID, &el.Name, &el.Platform,
			&strategy, &el.Selector, &semJSON, &el.CreatedAt, &el.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("store: scan element row: %w", err)
		}
		el.Strategy = protocol.LocatorStrategy(strategy)
		if semJSON != "" {
			_ = json.Unmarshal([]byte(semJSON), &el.Semantic)
		}
		list = append(list, el)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate elements: %w", err)
	}
	return list, nil
}

func (s *PostgresStore) DeleteElement(ctx context.Context, workspaceID, id string) error {
	workspaceID = normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	res, err := s.db.ExecContext(ctx, `DELETE FROM elements WHERE workspace_id = $1 AND id = $2`, workspaceID, id)
	if err != nil {
		return fmt.Errorf("store: delete element %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: delete element rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Test Cases ---

func (s *PostgresStore) CreateOrUpdateTestCase(ctx context.Context, tc protocol.TestCase) error {
	tc.ID = strings.TrimSpace(tc.ID)
	tc.Name = strings.TrimSpace(tc.Name)
	if tc.ID == "" || tc.Name == "" {
		return errors.New("store: test case id and name must not be empty")
	}
	tc.WorkspaceID = normalizeWorkspace(tc.WorkspaceID)
	tc.ProjectID = normalizeProjectID(tc.ProjectID)
	if strings.TrimSpace(tc.Platform) == "" {
		tc.Platform = protocol.PlatformAndroid
	}
	tc.Folder = strings.TrimSpace(tc.Folder)
	tc.Priority = normalizeCasePriority(tc.Priority)
	if tc.Tags == nil {
		tc.Tags = []string{}
	}
	if tc.Steps == nil {
		tc.Steps = []protocol.TestStep{}
	}
	now := time.Now().UnixMilli()
	if tc.CreatedAt <= 0 {
		tc.CreatedAt = now
	}
	if tc.UpdatedAt <= 0 {
		tc.UpdatedAt = now
	}

	tagsRaw, err := json.Marshal(tc.Tags)
	if err != nil {
		return fmt.Errorf("store: marshal test case tags: %w", err)
	}
	stepsRaw, err := json.Marshal(tc.Steps)
	if err != nil {
		return fmt.Errorf("store: marshal test case steps: %w", err)
	}

	res, err := s.db.ExecContext(ctx, `
		INSERT INTO test_cases (
			id, workspace_id, project_id, name, description, platform, folder, priority, tags_json, steps_json, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb, $10::jsonb, $11, $12)
		ON CONFLICT (id) DO UPDATE SET
			project_id = EXCLUDED.project_id,
			name = EXCLUDED.name,
			description = EXCLUDED.description,
			platform = EXCLUDED.platform,
			folder = EXCLUDED.folder,
			priority = EXCLUDED.priority,
			tags_json = EXCLUDED.tags_json,
			steps_json = EXCLUDED.steps_json,
			updated_at = EXCLUDED.updated_at
		WHERE test_cases.workspace_id = EXCLUDED.workspace_id
	`, tc.ID, tc.WorkspaceID, tc.ProjectID, tc.Name, tc.Description, tc.Platform,
		tc.Folder, tc.Priority, string(tagsRaw), string(stepsRaw), tc.CreatedAt, tc.UpdatedAt)
	if err != nil {
		return fmt.Errorf("store: upsert test case %q: %w", tc.ID, err)
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) GetTestCase(ctx context.Context, workspaceID, id string) (protocol.TestCase, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	row := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, project_id, name, description, platform, folder, priority, tags_json::text, steps_json::text, created_at, updated_at
		FROM test_cases
		WHERE workspace_id = $1 AND id = $2
	`, workspaceID, id)
	tc, err := scanTestCaseRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.TestCase{}, ErrNotFound
	}
	if err != nil {
		return protocol.TestCase{}, fmt.Errorf("store: get test case %q: %w", id, err)
	}
	return tc, nil
}

func (s *PostgresStore) ListTestCases(ctx context.Context, workspaceID, projectID string) ([]protocol.TestCase, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	projectID = strings.TrimSpace(projectID)

	var (
		rows *sql.Rows
		err  error
	)
	if projectID == "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, project_id, name, description, platform, folder, priority, tags_json::text, steps_json::text, created_at, updated_at
			FROM test_cases
			WHERE workspace_id = $1
			ORDER BY updated_at DESC, id ASC
		`, workspaceID)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, project_id, name, description, platform, folder, priority, tags_json::text, steps_json::text, created_at, updated_at
			FROM test_cases
			WHERE workspace_id = $1 AND project_id = $2
			ORDER BY updated_at DESC, id ASC
		`, workspaceID, projectID)
	}
	if err != nil {
		return nil, fmt.Errorf("store: list test cases: %w", err)
	}
	defer rows.Close()

	list := make([]protocol.TestCase, 0)
	for rows.Next() {
		tc, scanErr := scanTestCaseRow(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("store: scan test case row: %w", scanErr)
		}
		list = append(list, tc)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate test cases: %w", err)
	}
	return list, nil
}

func (s *PostgresStore) DeleteTestCase(ctx context.Context, workspaceID, id string) error {
	workspaceID = normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	res, err := s.db.ExecContext(ctx, `DELETE FROM test_cases WHERE workspace_id = $1 AND id = $2`, workspaceID, id)
	if err != nil {
		return fmt.Errorf("store: delete test case %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: delete test case rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Test Runs ---

func (s *PostgresStore) CreateTestRun(ctx context.Context, run protocol.TestRun) error {
	run.ID = strings.TrimSpace(run.ID)
	run.CaseID = strings.TrimSpace(run.CaseID)
	run.DeviceSerial = strings.TrimSpace(run.DeviceSerial)
	if run.ID == "" || run.CaseID == "" || run.DeviceSerial == "" {
		return errors.New("store: test run id, caseId, and deviceSerial must not be empty")
	}
	run.WorkspaceID = normalizeWorkspace(run.WorkspaceID)
	run.ProjectID = normalizeProjectID(run.ProjectID)
	if strings.TrimSpace(run.Status) == "" {
		run.Status = protocol.TestRunStatusRunning
	}
	if run.Steps == nil {
		run.Steps = []protocol.StepRunResult{}
	}
	if run.StartedAt <= 0 {
		run.StartedAt = time.Now().UnixMilli()
	}

	stepsRaw, err := json.Marshal(run.Steps)
	if err != nil {
		return fmt.Errorf("store: marshal test run steps: %w", err)
	}

	_, err = s.db.ExecContext(ctx, `
		INSERT INTO test_runs (
			id, workspace_id, project_id, case_id, case_name, device_serial, device_model,
			status, total_steps, passed_steps, failed_steps, healed_steps,
			steps_result_json, ai_summary, started_at, finished_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13::jsonb, $14, $15, $16)
	`,
		run.ID, run.WorkspaceID, run.ProjectID, run.CaseID, run.CaseName, run.DeviceSerial, run.DeviceModel,
		run.Status, run.TotalSteps, run.PassedSteps, run.FailedSteps, run.HealedSteps,
		string(stepsRaw), run.AISummary, run.StartedAt, run.FinishedAt,
	)
	if err != nil {
		return fmt.Errorf("store: create test run %q: %w", run.ID, err)
	}
	return nil
}

func (s *PostgresStore) UpdateTestRun(ctx context.Context, run protocol.TestRun) error {
	run.ID = strings.TrimSpace(run.ID)
	if run.ID == "" {
		return errors.New("store: test run id must not be empty")
	}
	run.WorkspaceID = normalizeWorkspace(run.WorkspaceID)
	if run.Steps == nil {
		run.Steps = []protocol.StepRunResult{}
	}

	stepsRaw, err := json.Marshal(run.Steps)
	if err != nil {
		return fmt.Errorf("store: marshal test run steps: %w", err)
	}

	res, err := s.db.ExecContext(ctx, `
		UPDATE test_runs
		SET status = $1,
		    total_steps = $2,
		    passed_steps = $3,
		    failed_steps = $4,
		    healed_steps = $5,
		    steps_result_json = $6::jsonb,
		    ai_summary = $7,
		    finished_at = $8
		WHERE workspace_id = $9 AND id = $10
	`,
		run.Status, run.TotalSteps, run.PassedSteps, run.FailedSteps, run.HealedSteps,
		string(stepsRaw), run.AISummary, run.FinishedAt,
		run.WorkspaceID, run.ID,
	)
	if err != nil {
		return fmt.Errorf("store: update test run %q: %w", run.ID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: update test run rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) GetTestRun(ctx context.Context, workspaceID, id string) (protocol.TestRun, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	var (
		run       protocol.TestRun
		stepsJSON string
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, project_id, case_id, case_name, device_serial, device_model,
		       status, total_steps, passed_steps, failed_steps, healed_steps,
		       steps_result_json::text, ai_summary, started_at, finished_at
		FROM test_runs
		WHERE workspace_id = $1 AND id = $2
	`, workspaceID, id).Scan(
		&run.ID, &run.WorkspaceID, &run.ProjectID, &run.CaseID, &run.CaseName, &run.DeviceSerial, &run.DeviceModel,
		&run.Status, &run.TotalSteps, &run.PassedSteps, &run.FailedSteps, &run.HealedSteps,
		&stepsJSON, &run.AISummary, &run.StartedAt, &run.FinishedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.TestRun{}, ErrNotFound
	}
	if err != nil {
		return protocol.TestRun{}, fmt.Errorf("store: get test run %q: %w", id, err)
	}
	if stepsJSON != "" {
		_ = json.Unmarshal([]byte(stepsJSON), &run.Steps)
	}
	if run.Steps == nil {
		run.Steps = []protocol.StepRunResult{}
	}
	return run, nil
}

func (s *PostgresStore) ListTestRuns(ctx context.Context, workspaceID, caseID string, limit int) ([]protocol.TestRun, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	caseID = strings.TrimSpace(caseID)
	if limit <= 0 || limit > 500 {
		limit = 100
	}

	var (
		rows *sql.Rows
		err  error
	)
	switch {
	case workspaceID == "" && caseID == "":
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, project_id, case_id, case_name, device_serial, device_model,
			       status, total_steps, passed_steps, failed_steps, healed_steps,
			       steps_result_json::text, ai_summary, started_at, finished_at
			FROM test_runs
			ORDER BY started_at DESC, id DESC
			LIMIT $1
		`, limit)
	case caseID == "":
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, project_id, case_id, case_name, device_serial, device_model,
			       status, total_steps, passed_steps, failed_steps, healed_steps,
			       steps_result_json::text, ai_summary, started_at, finished_at
			FROM test_runs
			WHERE workspace_id = $1
			ORDER BY started_at DESC, id DESC
			LIMIT $2
		`, workspaceID, limit)
	default:
		ws := normalizeWorkspace(workspaceID)
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, project_id, case_id, case_name, device_serial, device_model,
			       status, total_steps, passed_steps, failed_steps, healed_steps,
			       steps_result_json::text, ai_summary, started_at, finished_at
			FROM test_runs
			WHERE workspace_id = $1 AND case_id = $2
			ORDER BY started_at DESC, id DESC
			LIMIT $3
		`, ws, caseID, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("store: list test runs: %w", err)
	}
	defer rows.Close()

	list := make([]protocol.TestRun, 0)
	for rows.Next() {
		var (
			run       protocol.TestRun
			stepsJSON string
		)
		if err := rows.Scan(
			&run.ID, &run.WorkspaceID, &run.ProjectID, &run.CaseID, &run.CaseName, &run.DeviceSerial, &run.DeviceModel,
			&run.Status, &run.TotalSteps, &run.PassedSteps, &run.FailedSteps, &run.HealedSteps,
			&stepsJSON, &run.AISummary, &run.StartedAt, &run.FinishedAt,
		); err != nil {
			return nil, fmt.Errorf("store: scan test run row: %w", err)
		}
		if stepsJSON != "" {
			_ = json.Unmarshal([]byte(stepsJSON), &run.Steps)
		}
		if run.Steps == nil {
			run.Steps = []protocol.StepRunResult{}
		}
		list = append(list, run)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate test runs: %w", err)
	}
	return list, nil
}

// --- Test Suites ---

func (s *PostgresStore) CreateOrUpdateTestSuite(ctx context.Context, suite protocol.TestSuite) error {
	suite.ID = strings.TrimSpace(suite.ID)
	suite.Name = strings.TrimSpace(suite.Name)
	if suite.ID == "" || suite.Name == "" {
		return errors.New("store: test suite id and name must not be empty")
	}
	suite.WorkspaceID = normalizeWorkspace(suite.WorkspaceID)
	suite.ProjectID = normalizeProjectID(suite.ProjectID)
	suite.SetupCaseID = strings.TrimSpace(suite.SetupCaseID)
	suite.TeardownCaseID = strings.TrimSpace(suite.TeardownCaseID)
	suite.WebhookToken = strings.TrimSpace(suite.WebhookToken)
	if suite.CaseIDs == nil {
		suite.CaseIDs = []string{}
	} else {
		cleaned := make([]string, 0, len(suite.CaseIDs))
		for _, cid := range suite.CaseIDs {
			if t := strings.TrimSpace(cid); t != "" {
				cleaned = append(cleaned, t)
			}
		}
		suite.CaseIDs = cleaned
	}

	now := time.Now().UnixMilli()
	if suite.CreatedAt <= 0 {
		suite.CreatedAt = now
	}
	if suite.UpdatedAt <= 0 {
		suite.UpdatedAt = now
	}

	caseIDsRaw, err := json.Marshal(suite.CaseIDs)
	if err != nil {
		return fmt.Errorf("store: marshal test suite caseIds: %w", err)
	}

	res, err := s.db.ExecContext(ctx, `
		INSERT INTO test_suites (
			id, workspace_id, project_id, name, description,
			setup_case_id, case_ids_json, teardown_case_id, webhook_token, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8, $9, $10, $11)
		ON CONFLICT (id) DO UPDATE SET
			project_id = EXCLUDED.project_id,
			name = EXCLUDED.name,
			description = EXCLUDED.description,
			setup_case_id = EXCLUDED.setup_case_id,
			case_ids_json = EXCLUDED.case_ids_json,
			teardown_case_id = EXCLUDED.teardown_case_id,
			webhook_token = CASE WHEN EXCLUDED.webhook_token <> '' THEN EXCLUDED.webhook_token ELSE test_suites.webhook_token END,
			updated_at = EXCLUDED.updated_at
		WHERE test_suites.workspace_id = EXCLUDED.workspace_id
	`,
		suite.ID, suite.WorkspaceID, suite.ProjectID, suite.Name, strings.TrimSpace(suite.Description),
		suite.SetupCaseID, string(caseIDsRaw), suite.TeardownCaseID, suite.WebhookToken, suite.CreatedAt, suite.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("store: upsert test suite %q: %w", suite.ID, err)
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) GetTestSuite(ctx context.Context, workspaceID, id string) (protocol.TestSuite, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	row := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, project_id, name, description,
		       setup_case_id, case_ids_json::text, teardown_case_id, webhook_token, created_at, updated_at
		FROM test_suites
		WHERE workspace_id = $1 AND id = $2
	`, workspaceID, id)
	suite, err := scanTestSuiteRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.TestSuite{}, ErrNotFound
	}
	if err != nil {
		return protocol.TestSuite{}, fmt.Errorf("store: get test suite %q: %w", id, err)
	}
	return suite, nil
}

func (s *PostgresStore) GetTestSuiteByIDGlobal(ctx context.Context, id string) (protocol.TestSuite, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return protocol.TestSuite{}, ErrNotFound
	}
	row := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, project_id, name, description,
		       setup_case_id, case_ids_json::text, teardown_case_id, webhook_token, created_at, updated_at
		FROM test_suites
		WHERE id = $1
	`, id)
	suite, err := scanTestSuiteRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.TestSuite{}, ErrNotFound
	}
	if err != nil {
		return protocol.TestSuite{}, fmt.Errorf("store: get test suite globally %q: %w", id, err)
	}
	return suite, nil
}

func (s *PostgresStore) ListTestSuites(ctx context.Context, workspaceID, projectID string) ([]protocol.TestSuite, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	projectID = strings.TrimSpace(projectID)

	var (
		rows *sql.Rows
		err  error
	)
	if projectID == "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, project_id, name, description,
			       setup_case_id, case_ids_json::text, teardown_case_id, webhook_token, created_at, updated_at
			FROM test_suites
			WHERE workspace_id = $1
			ORDER BY updated_at DESC, id ASC
		`, workspaceID)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, project_id, name, description,
			       setup_case_id, case_ids_json::text, teardown_case_id, webhook_token, created_at, updated_at
			FROM test_suites
			WHERE workspace_id = $1 AND project_id = $2
			ORDER BY updated_at DESC, id ASC
		`, workspaceID, projectID)
	}
	if err != nil {
		return nil, fmt.Errorf("store: list test suites: %w", err)
	}
	defer rows.Close()

	list := make([]protocol.TestSuite, 0)
	for rows.Next() {
		suite, scanErr := scanTestSuiteRow(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("store: scan test suite row: %w", scanErr)
		}
		list = append(list, suite)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate test suites: %w", err)
	}
	return list, nil
}

func (s *PostgresStore) DeleteTestSuite(ctx context.Context, workspaceID, id string) error {
	workspaceID = normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	res, err := s.db.ExecContext(ctx, `DELETE FROM test_suites WHERE workspace_id = $1 AND id = $2`, workspaceID, id)
	if err != nil {
		return fmt.Errorf("store: delete test suite %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: delete test suite rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Test Suite Runs ---

func (s *PostgresStore) CreateTestSuiteRun(ctx context.Context, sr protocol.TestSuiteRun) error {
	sr.ID = strings.TrimSpace(sr.ID)
	sr.SuiteID = strings.TrimSpace(sr.SuiteID)
	if sr.ID == "" || sr.SuiteID == "" {
		return errors.New("store: test suite run id and suiteId must not be empty")
	}
	sr.WorkspaceID = normalizeWorkspace(sr.WorkspaceID)
	sr.ProjectID = normalizeProjectID(sr.ProjectID)
	sr.TriggerSource = strings.TrimSpace(sr.TriggerSource)
	if sr.TriggerSource == "" {
		sr.TriggerSource = "manual"
	}
	if strings.TrimSpace(sr.Status) == "" {
		sr.Status = protocol.TestRunStatusRunning
	}
	if sr.DeviceSerials == nil {
		sr.DeviceSerials = []string{}
	}
	if sr.RunIDs == nil {
		sr.RunIDs = []string{}
	}
	if sr.StartedAt <= 0 {
		sr.StartedAt = time.Now().UnixMilli()
	}

	serialsRaw, err := json.Marshal(sr.DeviceSerials)
	if err != nil {
		return fmt.Errorf("store: marshal suite run deviceSerials: %w", err)
	}
	runIDsRaw, err := json.Marshal(sr.RunIDs)
	if err != nil {
		return fmt.Errorf("store: marshal suite run runIds: %w", err)
	}

	_, err = s.db.ExecContext(ctx, `
		INSERT INTO test_suite_runs (
			id, workspace_id, project_id, suite_id, suite_name, trigger_source, device_serials_json,
			status, total_runs, passed_runs, failed_runs, healed_steps, run_ids_json, started_at, finished_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8, $9, $10, $11, $12, $13::jsonb, $14, $15)
	`,
		sr.ID, sr.WorkspaceID, sr.ProjectID, sr.SuiteID, sr.SuiteName, sr.TriggerSource, string(serialsRaw),
		sr.Status, sr.TotalRuns, sr.PassedRuns, sr.FailedRuns, sr.HealedSteps, string(runIDsRaw), sr.StartedAt, sr.FinishedAt,
	)
	if err != nil {
		return fmt.Errorf("store: create test suite run %q: %w", sr.ID, err)
	}
	return nil
}

func (s *PostgresStore) UpdateTestSuiteRun(ctx context.Context, sr protocol.TestSuiteRun) error {
	sr.ID = strings.TrimSpace(sr.ID)
	if sr.ID == "" {
		return errors.New("store: test suite run id must not be empty")
	}
	sr.WorkspaceID = normalizeWorkspace(sr.WorkspaceID)
	if sr.RunIDs == nil {
		sr.RunIDs = []string{}
	}

	runIDsRaw, err := json.Marshal(sr.RunIDs)
	if err != nil {
		return fmt.Errorf("store: marshal suite run runIds: %w", err)
	}

	res, err := s.db.ExecContext(ctx, `
		UPDATE test_suite_runs
		SET status = $1,
		    total_runs = $2,
		    passed_runs = $3,
		    failed_runs = $4,
		    healed_steps = $5,
		    run_ids_json = $6::jsonb,
		    finished_at = $7
		WHERE workspace_id = $8 AND id = $9
	`,
		sr.Status, sr.TotalRuns, sr.PassedRuns, sr.FailedRuns, sr.HealedSteps,
		string(runIDsRaw), sr.FinishedAt, sr.WorkspaceID, sr.ID,
	)
	if err != nil {
		return fmt.Errorf("store: update test suite run %q: %w", sr.ID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: update test suite run rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) GetTestSuiteRun(ctx context.Context, workspaceID, id string) (protocol.TestSuiteRun, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	row := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, project_id, suite_id, suite_name, trigger_source, device_serials_json::text,
		       status, total_runs, passed_runs, failed_runs, healed_steps, run_ids_json::text, started_at, finished_at
		FROM test_suite_runs
		WHERE workspace_id = $1 AND id = $2
	`, workspaceID, id)
	sr, err := scanTestSuiteRunRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.TestSuiteRun{}, ErrNotFound
	}
	if err != nil {
		return protocol.TestSuiteRun{}, fmt.Errorf("store: get test suite run %q: %w", id, err)
	}
	return sr, nil
}

func (s *PostgresStore) ListTestSuiteRuns(ctx context.Context, workspaceID, projectID, suiteID string, limit int) ([]protocol.TestSuiteRun, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	projectID = strings.TrimSpace(projectID)
	suiteID = strings.TrimSpace(suiteID)
	if limit <= 0 || limit > 500 {
		limit = 100
	}

	var (
		query strings.Builder
		args  []any
	)
	query.WriteString(`
		SELECT id, workspace_id, project_id, suite_id, suite_name, trigger_source, device_serials_json::text,
		       status, total_runs, passed_runs, failed_runs, healed_steps, run_ids_json::text, started_at, finished_at
		FROM test_suite_runs
		WHERE workspace_id = $1
	`)
	args = append(args, workspaceID)

	if projectID != "" {
		args = append(args, projectID)
		query.WriteString(fmt.Sprintf(` AND project_id = $%d`, len(args)))
	}
	if suiteID != "" {
		args = append(args, suiteID)
		query.WriteString(fmt.Sprintf(` AND suite_id = $%d`, len(args)))
	}
	args = append(args, limit)
	query.WriteString(fmt.Sprintf(` ORDER BY started_at DESC, id DESC LIMIT $%d`, len(args)))

	rows, err := s.db.QueryContext(ctx, query.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("store: list test suite runs: %w", err)
	}
	defer rows.Close()

	list := make([]protocol.TestSuiteRun, 0)
	for rows.Next() {
		sr, scanErr := scanTestSuiteRunRow(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("store: scan test suite run row: %w", scanErr)
		}
		list = append(list, sr)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate test suite runs: %w", err)
	}
	return list, nil
}

// --- Workspaces & Cloud Metering ---

func (s *PostgresStore) CreateWorkspace(ctx context.Context, ws WorkspaceRecord) error {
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
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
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
		if isPostgresUniqueViolation(err) {
			return ErrDuplicateWorkspace
		}
		return fmt.Errorf("store: create workspace %q: %w", ws.ID, err)
	}
	return nil
}

func (s *PostgresStore) GetWorkspace(ctx context.Context, id string) (WorkspaceRecord, error) {
	id = normalizeWorkspace(id)
	row := s.db.QueryRowContext(ctx, `
		SELECT id, name, plan, default_entry_mode, max_concurrent_runs, monthly_ai_credits,
		       used_ai_credits, used_device_seconds, require_borrow_approval, created_at
		FROM workspaces
		WHERE id = $1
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

func (s *PostgresStore) ListWorkspaces(ctx context.Context) ([]WorkspaceRecord, error) {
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

func (s *PostgresStore) UpdateWorkspaceBilling(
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
			SET plan = $1, max_concurrent_runs = $2, monthly_ai_credits = $3, used_ai_credits = 0
			WHERE id = $4
		`, plan, maxConcurrentRuns, monthlyAICredits, id)
	} else {
		res, err = s.db.ExecContext(ctx, `
			UPDATE workspaces
			SET plan = $1, max_concurrent_runs = $2, monthly_ai_credits = $3
			WHERE id = $4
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

func (s *PostgresStore) SetWorkspaceBorrowApproval(ctx context.Context, id string, requireApproval bool) error {
	id = normalizeWorkspace(id)
	flag := 0
	if requireApproval {
		flag = 1
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE workspaces
		SET require_borrow_approval = $1
		WHERE id = $2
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

func (s *PostgresStore) SetWorkspaceDefaultEntryMode(ctx context.Context, id, entryMode string) (WorkspaceRecord, error) {
	id = normalizeWorkspace(id)
	mode := protocol.NormalizeWorkspaceEntryMode(entryMode)
	res, err := s.db.ExecContext(ctx, `
		UPDATE workspaces
		SET default_entry_mode = $1
		WHERE id = $2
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

func (s *PostgresStore) ConsumeWorkspaceAICredit(ctx context.Context, id string, delta int) (WorkspaceRecord, error) {
	id = normalizeWorkspace(id)
	if delta <= 0 {
		delta = 1
	}

	res, err := s.db.ExecContext(ctx, `
		UPDATE workspaces
		SET used_ai_credits = used_ai_credits + $1
		WHERE id = $2 AND (used_ai_credits + $1 <= monthly_ai_credits)
	`, delta, id)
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

func (s *PostgresStore) AddWorkspaceDeviceSeconds(ctx context.Context, id string, seconds int64) (WorkspaceRecord, error) {
	id = normalizeWorkspace(id)
	if seconds <= 0 {
		return s.GetWorkspace(ctx, id)
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE workspaces
		SET used_device_seconds = used_device_seconds + $1
		WHERE id = $2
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

func (s *PostgresStore) UpsertWorkspaceMember(ctx context.Context, m protocol.WorkspaceMember) error {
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
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (workspace_id, user_id) DO UPDATE SET
			username = EXCLUDED.username,
			role = EXCLUDED.role
	`, m.WorkspaceID, m.UserID, m.Username, roleStr, m.AddedAt)
	if err != nil {
		return fmt.Errorf("store: upsert workspace member (%s, %s): %w", m.WorkspaceID, m.UserID, err)
	}
	return nil
}

func (s *PostgresStore) GetWorkspaceMember(ctx context.Context, workspaceID, userID string) (protocol.WorkspaceMember, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	userID = strings.TrimSpace(userID)
	var (
		m    protocol.WorkspaceMember
		role string
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT workspace_id, user_id, username, role, added_at
		FROM workspace_members
		WHERE workspace_id = $1 AND user_id = $2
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

func (s *PostgresStore) ListWorkspaceMembers(ctx context.Context, workspaceID string) ([]protocol.WorkspaceMember, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	rows, err := s.db.QueryContext(ctx, `
		SELECT workspace_id, user_id, username, role, added_at
		FROM workspace_members
		WHERE workspace_id = $1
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

func (s *PostgresStore) ListUserWorkspaces(ctx context.Context, userID string) ([]WorkspaceRecord, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return []WorkspaceRecord{}, nil
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT w.id, w.name, w.plan, w.default_entry_mode, w.max_concurrent_runs, w.monthly_ai_credits,
		       w.used_ai_credits, w.used_device_seconds, w.require_borrow_approval, w.created_at
		FROM workspaces w
		INNER JOIN workspace_members m ON m.workspace_id = w.id
		WHERE m.user_id = $1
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

func (s *PostgresStore) DeleteWorkspaceMember(ctx context.Context, workspaceID, userID string) error {
	workspaceID = normalizeWorkspace(workspaceID)
	userID = strings.TrimSpace(userID)
	res, err := s.db.ExecContext(ctx, `
		DELETE FROM workspace_members
		WHERE workspace_id = $1 AND user_id = $2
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

func (s *PostgresStore) CreateDeviceApproval(ctx context.Context, a protocol.DeviceApproval) error {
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
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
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

func (s *PostgresStore) GetDeviceApproval(ctx context.Context, workspaceID, id string) (protocol.DeviceApproval, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	row := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, serial, requester_user_id, requester_name,
		       reason, duration_minutes, status, reviewer_name, reviewed_at, expires_at, created_at
		FROM device_approvals
		WHERE workspace_id = $1 AND id = $2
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

func (s *PostgresStore) ListDeviceApprovals(ctx context.Context, workspaceID, status string) ([]protocol.DeviceApproval, error) {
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
			WHERE workspace_id = $1
			ORDER BY created_at DESC, id DESC
		`, workspaceID)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, serial, requester_user_id, requester_name,
			       reason, duration_minutes, status, reviewer_name, reviewed_at, expires_at, created_at
			FROM device_approvals
			WHERE workspace_id = $1 AND status = $2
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

func (s *PostgresStore) ReviewDeviceApproval(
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
		SET status = $1, reviewer_name = $2, reviewed_at = $3, expires_at = $4
		WHERE workspace_id = $5 AND id = $6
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

func (s *PostgresStore) GetActiveDeviceApproval(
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
		WHERE workspace_id = $1
		  AND serial = $2
		  AND requester_user_id = $3
		  AND status = $4
		  AND expires_at > $5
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

func (s *PostgresStore) AppendAuditLog(ctx context.Context, entry protocol.AuditLogEntry) error {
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
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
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

func (s *PostgresStore) ListAuditLogs(ctx context.Context, workspaceID, action string, limit int) ([]protocol.AuditLogEntry, error) {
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
			WHERE workspace_id = $1
			ORDER BY created_at DESC, id DESC
			LIMIT $2
		`, workspaceID, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, actor_user_id, actor_name, actor_role,
			       action, target_type, target_id, detail, remote_ip, created_at
			FROM audit_logs
			WHERE workspace_id = $1 AND action = $2
			ORDER BY created_at DESC, id DESC
			LIMIT $3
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
