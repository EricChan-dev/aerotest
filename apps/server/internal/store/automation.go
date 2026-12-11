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
)

const automationSchemaDDL = `
CREATE TABLE IF NOT EXISTS projects (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL DEFAULT 'default',
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	variables_json TEXT NOT NULL DEFAULT '{}',
	popup_watchers_json TEXT NOT NULL DEFAULT '[]',
	archived INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS elements (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL DEFAULT 'default',
	project_id TEXT NOT NULL DEFAULT 'proj_default',
	name TEXT NOT NULL,
	platform TEXT NOT NULL DEFAULT 'android',
	strategy TEXT NOT NULL,
	selector TEXT NOT NULL DEFAULT '',
	semantic_json TEXT NOT NULL DEFAULT '{}',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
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
	tags_json TEXT NOT NULL DEFAULT '[]',
	steps_json TEXT NOT NULL DEFAULT '[]',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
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
	steps_result_json TEXT NOT NULL DEFAULT '[]',
	ai_summary TEXT NOT NULL DEFAULT '',
	started_at INTEGER NOT NULL,
	finished_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS test_suites (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL DEFAULT 'default',
	project_id TEXT NOT NULL DEFAULT 'proj_default',
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	setup_case_id TEXT NOT NULL DEFAULT '',
	case_ids_json TEXT NOT NULL DEFAULT '[]',
	teardown_case_id TEXT NOT NULL DEFAULT '',
	webhook_token TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS test_suite_runs (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL DEFAULT 'default',
	project_id TEXT NOT NULL DEFAULT 'proj_default',
	suite_id TEXT NOT NULL,
	suite_name TEXT NOT NULL DEFAULT '',
	trigger_source TEXT NOT NULL DEFAULT 'manual',
	device_serials_json TEXT NOT NULL DEFAULT '[]',
	status TEXT NOT NULL,
	total_runs INTEGER NOT NULL DEFAULT 0,
	passed_runs INTEGER NOT NULL DEFAULT 0,
	failed_runs INTEGER NOT NULL DEFAULT 0,
	healed_steps INTEGER NOT NULL DEFAULT 0,
	run_ids_json TEXT NOT NULL DEFAULT '[]',
	started_at INTEGER NOT NULL,
	finished_at INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_projects_workspace ON projects(workspace_id);
CREATE INDEX IF NOT EXISTS idx_elements_workspace_project ON elements(workspace_id, project_id);
CREATE INDEX IF NOT EXISTS idx_test_cases_workspace_project ON test_cases(workspace_id, project_id);
CREATE INDEX IF NOT EXISTS idx_test_runs_workspace ON test_runs(workspace_id, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_test_runs_case ON test_runs(workspace_id, case_id, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_test_suites_workspace_project ON test_suites(workspace_id, project_id);
CREATE INDEX IF NOT EXISTS idx_test_suite_runs_workspace ON test_suite_runs(workspace_id, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_test_suite_runs_suite ON test_suite_runs(workspace_id, suite_id, started_at DESC);
`

type sqliteColumnMigration struct {
	table      string
	column     string
	definition string
}

var idempotentColumnMigrations = []sqliteColumnMigration{
	// devices v0.2.0 three-platform & WDA/OSVersion persistence
	{table: "devices", column: "platform", definition: "TEXT NOT NULL DEFAULT ''"},
	{table: "devices", column: "connection_type", definition: "TEXT NOT NULL DEFAULT ''"},
	{table: "devices", column: "wda_url", definition: "TEXT NOT NULL DEFAULT ''"},
	{table: "devices", column: "os_version", definition: "TEXT NOT NULL DEFAULT ''"},

	// projects v0.2.0 variables, popup watchers, archive state & updated_at
	{table: "projects", column: "variables_json", definition: "TEXT NOT NULL DEFAULT '{}'"},
	{table: "projects", column: "popup_watchers_json", definition: "TEXT NOT NULL DEFAULT '[]'"},
	{table: "projects", column: "archived", definition: "INTEGER NOT NULL DEFAULT 0"},
	{table: "projects", column: "updated_at", definition: "INTEGER NOT NULL DEFAULT 0"},

	// test_cases v0.2.0 folder hierarchy, priority & tags
	{table: "test_cases", column: "folder", definition: "TEXT NOT NULL DEFAULT ''"},
	{table: "test_cases", column: "priority", definition: "TEXT NOT NULL DEFAULT 'P1'"},
	{table: "test_cases", column: "tags_json", definition: "TEXT NOT NULL DEFAULT '[]'"},
}

func (s *SQLiteStore) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, schemaDDL); err != nil {
		return fmt.Errorf("store: migrate base sqlite schema: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, automationSchemaDDL); err != nil {
		return fmt.Errorf("store: migrate automation sqlite schema: %w", err)
	}
	for _, m := range idempotentColumnMigrations {
		if err := s.ensureColumnExists(ctx, m.table, m.column, m.definition); err != nil {
			return err
		}
	}
	if err := s.migrateEnterprise(ctx); err != nil {
		return err
	}

	var projCount int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM projects`).Scan(&projCount); err != nil {
		return fmt.Errorf("store: check projects seed state: %w", err)
	}
	if projCount == 0 {
		now := time.Now().UnixMilli()
		_, err := s.db.ExecContext(ctx, `
			INSERT INTO projects (
				id, workspace_id, name, description, variables_json, popup_watchers_json, archived, created_at, updated_at
			) VALUES (?, ?, ?, ?, '{}', '[]', 0, ?, ?)
			ON CONFLICT(id) DO NOTHING
		`, protocol.DefaultProjectID, protocol.DefaultWorkspaceID, protocol.DefaultProjectName, "默认自动化测试项目", now, now)
		if err != nil {
			return fmt.Errorf("store: seed default project: %w", err)
		}
	}
	return nil
}

func (s *SQLiteStore) ensureColumnExists(ctx context.Context, table, column, definition string) error {
	switch table {
	case "devices", "projects", "test_cases", "workspaces":
	default:
		return fmt.Errorf("store: unexpected migration table %q", table)
	}

	rows, err := s.db.QueryContext(ctx, fmt.Sprintf("PRAGMA table_info(%s);", table))
	if err != nil {
		return fmt.Errorf("store: inspect table_info(%s): %w", table, err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			cid       int
			name      string
			colType   string
			notNull   int
			dfltValue sql.NullString
			pk        int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dfltValue, &pk); err != nil {
			return fmt.Errorf("store: scan table_info(%s): %w", table, err)
		}
		if strings.EqualFold(name, column) {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: iterate table_info(%s): %w", table, err)
	}

	alterSQL := fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s;", table, column, definition)
	if _, err := s.db.ExecContext(ctx, alterSQL); err != nil {
		return fmt.Errorf("store: add column %s.%s: %w", table, column, err)
	}
	return nil
}

func normalizeWorkspace(ws string) string {
	ws = strings.TrimSpace(ws)
	if ws == "" {
		return protocol.DefaultWorkspaceID
	}
	return ws
}

func normalizeProjectID(projID string) string {
	projID = strings.TrimSpace(projID)
	if projID == "" {
		return protocol.DefaultProjectID
	}
	return projID
}

func normalizeCasePriority(p string) string {
	switch strings.ToUpper(strings.TrimSpace(p)) {
	case "P0", "P1", "P2", "P3":
		return strings.ToUpper(strings.TrimSpace(p))
	default:
		return "P1"
	}
}

// --- Projects ---

func marshalProjectExtras(proj protocol.Project) (string, string, int, error) {
	vars := proj.Variables
	if vars == nil {
		vars = map[string]string{}
	}
	varsRaw, err := json.Marshal(vars)
	if err != nil {
		return "", "", 0, fmt.Errorf("store: marshal project variables: %w", err)
	}
	watchers := proj.PopupWatchers
	if watchers == nil {
		watchers = []protocol.PopupWatcherRule{}
	}
	watchersRaw, err := json.Marshal(watchers)
	if err != nil {
		return "", "", 0, fmt.Errorf("store: marshal project popup watchers: %w", err)
	}
	archivedInt := 0
	if proj.Archived {
		archivedInt = 1
	}
	return string(varsRaw), string(watchersRaw), archivedInt, nil
}

func scanProjectRow(scanner interface{ Scan(dest ...any) error }) (protocol.Project, error) {
	var (
		p            protocol.Project
		varsJSON     string
		watchersJSON string
		archivedInt  int
	)
	if err := scanner.Scan(
		&p.ID, &p.WorkspaceID, &p.Name, &p.Description,
		&varsJSON, &watchersJSON, &archivedInt,
		&p.CreatedAt, &p.UpdatedAt,
	); err != nil {
		return protocol.Project{}, err
	}
	p.Archived = archivedInt != 0
	if varsJSON != "" && varsJSON != "{}" {
		_ = json.Unmarshal([]byte(varsJSON), &p.Variables)
	}
	if watchersJSON != "" && watchersJSON != "[]" {
		_ = json.Unmarshal([]byte(watchersJSON), &p.PopupWatchers)
	}
	return p, nil
}

func (s *SQLiteStore) CreateProject(ctx context.Context, proj protocol.Project) error {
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
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, proj.ID, proj.WorkspaceID, proj.Name, strings.TrimSpace(proj.Description),
		varsJSON, watchersJSON, archivedInt, proj.CreatedAt, proj.UpdatedAt)
	if err != nil {
		return fmt.Errorf("store: create project %q: %w", proj.ID, err)
	}
	return nil
}

func (s *SQLiteStore) GetProject(ctx context.Context, workspaceID, id string) (protocol.Project, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	row := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, name, description, variables_json, popup_watchers_json, archived, created_at, updated_at
		FROM projects
		WHERE workspace_id = ? AND id = ?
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

func (s *SQLiteStore) UpdateProject(ctx context.Context, proj protocol.Project) error {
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
		SET name = ?,
		    description = ?,
		    variables_json = ?,
		    popup_watchers_json = ?,
		    archived = ?,
		    updated_at = ?
		WHERE workspace_id = ? AND id = ?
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

func (s *SQLiteStore) DeleteProject(ctx context.Context, workspaceID, id string) error {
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

	res, err := tx.ExecContext(ctx, `DELETE FROM projects WHERE workspace_id = ? AND id = ?`, workspaceID, id)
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
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM %s WHERE workspace_id = ? AND project_id = ?`, table), workspaceID, id); err != nil {
			return fmt.Errorf("store: cascade delete %s for project %q: %w", table, id, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit delete project %q: %w", id, err)
	}
	return nil
}

func (s *SQLiteStore) ListProjects(ctx context.Context, workspaceID string) ([]protocol.Project, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, workspace_id, name, description, variables_json, popup_watchers_json, archived, created_at, updated_at
		FROM projects
		WHERE workspace_id = ?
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

func (s *SQLiteStore) UpsertElement(ctx context.Context, el protocol.SavedElement) error {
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
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			project_id = excluded.project_id,
			name = excluded.name,
			platform = excluded.platform,
			strategy = excluded.strategy,
			selector = excluded.selector,
			semantic_json = excluded.semantic_json,
			updated_at = excluded.updated_at
		WHERE elements.workspace_id = excluded.workspace_id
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

func (s *SQLiteStore) GetElement(ctx context.Context, workspaceID, id string) (protocol.SavedElement, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	var (
		el       protocol.SavedElement
		strategy string
		semJSON  string
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, project_id, name, platform, strategy, selector, semantic_json, created_at, updated_at
		FROM elements
		WHERE workspace_id = ? AND id = ?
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

func (s *SQLiteStore) ListElements(ctx context.Context, workspaceID, projectID string) ([]protocol.SavedElement, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	projectID = strings.TrimSpace(projectID)

	var (
		rows *sql.Rows
		err  error
	)
	if projectID == "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, project_id, name, platform, strategy, selector, semantic_json, created_at, updated_at
			FROM elements
			WHERE workspace_id = ?
			ORDER BY updated_at DESC, id ASC
		`, workspaceID)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, project_id, name, platform, strategy, selector, semantic_json, created_at, updated_at
			FROM elements
			WHERE workspace_id = ? AND project_id = ?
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

func (s *SQLiteStore) DeleteElement(ctx context.Context, workspaceID, id string) error {
	workspaceID = normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	res, err := s.db.ExecContext(ctx, `DELETE FROM elements WHERE workspace_id = ? AND id = ?`, workspaceID, id)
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

func scanTestCaseRow(scanner interface{ Scan(dest ...any) error }) (protocol.TestCase, error) {
	var (
		tc        protocol.TestCase
		tagsJSON  string
		stepsJSON string
	)
	if err := scanner.Scan(
		&tc.ID, &tc.WorkspaceID, &tc.ProjectID, &tc.Name, &tc.Description, &tc.Platform,
		&tc.Folder, &tc.Priority, &tagsJSON, &stepsJSON, &tc.CreatedAt, &tc.UpdatedAt,
	); err != nil {
		return protocol.TestCase{}, err
	}
	if tagsJSON != "" && tagsJSON != "[]" {
		_ = json.Unmarshal([]byte(tagsJSON), &tc.Tags)
	}
	if stepsJSON != "" {
		_ = json.Unmarshal([]byte(stepsJSON), &tc.Steps)
	}
	if tc.Steps == nil {
		tc.Steps = []protocol.TestStep{}
	}
	return tc, nil
}

func (s *SQLiteStore) CreateOrUpdateTestCase(ctx context.Context, tc protocol.TestCase) error {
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
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			project_id = excluded.project_id,
			name = excluded.name,
			description = excluded.description,
			platform = excluded.platform,
			folder = excluded.folder,
			priority = excluded.priority,
			tags_json = excluded.tags_json,
			steps_json = excluded.steps_json,
			updated_at = excluded.updated_at
		WHERE test_cases.workspace_id = excluded.workspace_id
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

func (s *SQLiteStore) GetTestCase(ctx context.Context, workspaceID, id string) (protocol.TestCase, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	row := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, project_id, name, description, platform, folder, priority, tags_json, steps_json, created_at, updated_at
		FROM test_cases
		WHERE workspace_id = ? AND id = ?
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

func (s *SQLiteStore) ListTestCases(ctx context.Context, workspaceID, projectID string) ([]protocol.TestCase, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	projectID = strings.TrimSpace(projectID)

	var (
		rows *sql.Rows
		err  error
	)
	if projectID == "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, project_id, name, description, platform, folder, priority, tags_json, steps_json, created_at, updated_at
			FROM test_cases
			WHERE workspace_id = ?
			ORDER BY updated_at DESC, id ASC
		`, workspaceID)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, project_id, name, description, platform, folder, priority, tags_json, steps_json, created_at, updated_at
			FROM test_cases
			WHERE workspace_id = ? AND project_id = ?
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

func (s *SQLiteStore) DeleteTestCase(ctx context.Context, workspaceID, id string) error {
	workspaceID = normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	res, err := s.db.ExecContext(ctx, `DELETE FROM test_cases WHERE workspace_id = ? AND id = ?`, workspaceID, id)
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

func (s *SQLiteStore) CreateTestRun(ctx context.Context, run protocol.TestRun) error {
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
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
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

func (s *SQLiteStore) UpdateTestRun(ctx context.Context, run protocol.TestRun) error {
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
		SET status = ?,
		    total_steps = ?,
		    passed_steps = ?,
		    failed_steps = ?,
		    healed_steps = ?,
		    steps_result_json = ?,
		    ai_summary = ?,
		    finished_at = ?
		WHERE workspace_id = ? AND id = ?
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

func (s *SQLiteStore) GetTestRun(ctx context.Context, workspaceID, id string) (protocol.TestRun, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	var (
		run       protocol.TestRun
		stepsJSON string
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, project_id, case_id, case_name, device_serial, device_model,
		       status, total_steps, passed_steps, failed_steps, healed_steps,
		       steps_result_json, ai_summary, started_at, finished_at
		FROM test_runs
		WHERE workspace_id = ? AND id = ?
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

func (s *SQLiteStore) ListTestRuns(ctx context.Context, workspaceID, caseID string, limit int) ([]protocol.TestRun, error) {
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
			       steps_result_json, ai_summary, started_at, finished_at
			FROM test_runs
			ORDER BY started_at DESC, id DESC
			LIMIT ?
		`, limit)
	case caseID == "":
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, project_id, case_id, case_name, device_serial, device_model,
			       status, total_steps, passed_steps, failed_steps, healed_steps,
			       steps_result_json, ai_summary, started_at, finished_at
			FROM test_runs
			WHERE workspace_id = ?
			ORDER BY started_at DESC, id DESC
			LIMIT ?
		`, workspaceID, limit)
	default:
		ws := normalizeWorkspace(workspaceID)
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, project_id, case_id, case_name, device_serial, device_model,
			       status, total_steps, passed_steps, failed_steps, healed_steps,
			       steps_result_json, ai_summary, started_at, finished_at
			FROM test_runs
			WHERE workspace_id = ? AND case_id = ?
			ORDER BY started_at DESC, id DESC
			LIMIT ?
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

func scanTestSuiteRow(scanner interface{ Scan(dest ...any) error }) (protocol.TestSuite, error) {
	var (
		suite       protocol.TestSuite
		caseIDsJSON string
	)
	if err := scanner.Scan(
		&suite.ID, &suite.WorkspaceID, &suite.ProjectID, &suite.Name, &suite.Description,
		&suite.SetupCaseID, &caseIDsJSON, &suite.TeardownCaseID, &suite.WebhookToken,
		&suite.CreatedAt, &suite.UpdatedAt,
	); err != nil {
		return protocol.TestSuite{}, err
	}
	if caseIDsJSON != "" {
		_ = json.Unmarshal([]byte(caseIDsJSON), &suite.CaseIDs)
	}
	if suite.CaseIDs == nil {
		suite.CaseIDs = []string{}
	}
	return suite, nil
}

func (s *SQLiteStore) CreateOrUpdateTestSuite(ctx context.Context, suite protocol.TestSuite) error {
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
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			project_id = excluded.project_id,
			name = excluded.name,
			description = excluded.description,
			setup_case_id = excluded.setup_case_id,
			case_ids_json = excluded.case_ids_json,
			teardown_case_id = excluded.teardown_case_id,
			webhook_token = CASE WHEN excluded.webhook_token <> '' THEN excluded.webhook_token ELSE test_suites.webhook_token END,
			updated_at = excluded.updated_at
		WHERE test_suites.workspace_id = excluded.workspace_id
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

func (s *SQLiteStore) GetTestSuite(ctx context.Context, workspaceID, id string) (protocol.TestSuite, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	row := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, project_id, name, description,
		       setup_case_id, case_ids_json, teardown_case_id, webhook_token, created_at, updated_at
		FROM test_suites
		WHERE workspace_id = ? AND id = ?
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

func (s *SQLiteStore) GetTestSuiteByIDGlobal(ctx context.Context, id string) (protocol.TestSuite, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return protocol.TestSuite{}, ErrNotFound
	}
	row := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, project_id, name, description,
		       setup_case_id, case_ids_json, teardown_case_id, webhook_token, created_at, updated_at
		FROM test_suites
		WHERE id = ?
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

func (s *SQLiteStore) ListTestSuites(ctx context.Context, workspaceID, projectID string) ([]protocol.TestSuite, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	projectID = strings.TrimSpace(projectID)

	var (
		rows *sql.Rows
		err  error
	)
	if projectID == "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, project_id, name, description,
			       setup_case_id, case_ids_json, teardown_case_id, webhook_token, created_at, updated_at
			FROM test_suites
			WHERE workspace_id = ?
			ORDER BY updated_at DESC, id ASC
		`, workspaceID)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, project_id, name, description,
			       setup_case_id, case_ids_json, teardown_case_id, webhook_token, created_at, updated_at
			FROM test_suites
			WHERE workspace_id = ? AND project_id = ?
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

func (s *SQLiteStore) DeleteTestSuite(ctx context.Context, workspaceID, id string) error {
	workspaceID = normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	res, err := s.db.ExecContext(ctx, `DELETE FROM test_suites WHERE workspace_id = ? AND id = ?`, workspaceID, id)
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

func scanTestSuiteRunRow(scanner interface{ Scan(dest ...any) error }) (protocol.TestSuiteRun, error) {
	var (
		sr                protocol.TestSuiteRun
		deviceSerialsJSON string
		runIDsJSON        string
	)
	if err := scanner.Scan(
		&sr.ID, &sr.WorkspaceID, &sr.ProjectID, &sr.SuiteID, &sr.SuiteName,
		&sr.TriggerSource, &deviceSerialsJSON, &sr.Status,
		&sr.TotalRuns, &sr.PassedRuns, &sr.FailedRuns, &sr.HealedSteps,
		&runIDsJSON, &sr.StartedAt, &sr.FinishedAt,
	); err != nil {
		return protocol.TestSuiteRun{}, err
	}
	if deviceSerialsJSON != "" {
		_ = json.Unmarshal([]byte(deviceSerialsJSON), &sr.DeviceSerials)
	}
	if sr.DeviceSerials == nil {
		sr.DeviceSerials = []string{}
	}
	if runIDsJSON != "" {
		_ = json.Unmarshal([]byte(runIDsJSON), &sr.RunIDs)
	}
	if sr.RunIDs == nil {
		sr.RunIDs = []string{}
	}
	return sr, nil
}

func (s *SQLiteStore) CreateTestSuiteRun(ctx context.Context, sr protocol.TestSuiteRun) error {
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
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		sr.ID, sr.WorkspaceID, sr.ProjectID, sr.SuiteID, sr.SuiteName, sr.TriggerSource, string(serialsRaw),
		sr.Status, sr.TotalRuns, sr.PassedRuns, sr.FailedRuns, sr.HealedSteps, string(runIDsRaw), sr.StartedAt, sr.FinishedAt,
	)
	if err != nil {
		return fmt.Errorf("store: create test suite run %q: %w", sr.ID, err)
	}
	return nil
}

func (s *SQLiteStore) UpdateTestSuiteRun(ctx context.Context, sr protocol.TestSuiteRun) error {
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
		SET status = ?,
		    total_runs = ?,
		    passed_runs = ?,
		    failed_runs = ?,
		    healed_steps = ?,
		    run_ids_json = ?,
		    finished_at = ?
		WHERE workspace_id = ? AND id = ?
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

func (s *SQLiteStore) GetTestSuiteRun(ctx context.Context, workspaceID, id string) (protocol.TestSuiteRun, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	row := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, project_id, suite_id, suite_name, trigger_source, device_serials_json,
		       status, total_runs, passed_runs, failed_runs, healed_steps, run_ids_json, started_at, finished_at
		FROM test_suite_runs
		WHERE workspace_id = ? AND id = ?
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

func (s *SQLiteStore) ListTestSuiteRuns(ctx context.Context, workspaceID, projectID, suiteID string, limit int) ([]protocol.TestSuiteRun, error) {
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
		SELECT id, workspace_id, project_id, suite_id, suite_name, trigger_source, device_serials_json,
		       status, total_runs, passed_runs, failed_runs, healed_steps, run_ids_json, started_at, finished_at
		FROM test_suite_runs
		WHERE workspace_id = ?
	`)
	args = append(args, workspaceID)

	if projectID != "" {
		query.WriteString(` AND project_id = ?`)
		args = append(args, projectID)
	}
	if suiteID != "" {
		query.WriteString(` AND suite_id = ?`)
		args = append(args, suiteID)
	}
	query.WriteString(` ORDER BY started_at DESC, id DESC LIMIT ?`)
	args = append(args, limit)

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
