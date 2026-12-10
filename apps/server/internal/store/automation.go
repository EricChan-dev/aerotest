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
	created_at INTEGER NOT NULL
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

CREATE INDEX IF NOT EXISTS idx_projects_workspace ON projects(workspace_id);
CREATE INDEX IF NOT EXISTS idx_elements_workspace_project ON elements(workspace_id, project_id);
CREATE INDEX IF NOT EXISTS idx_test_cases_workspace_project ON test_cases(workspace_id, project_id);
CREATE INDEX IF NOT EXISTS idx_test_runs_workspace ON test_runs(workspace_id, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_test_runs_case ON test_runs(workspace_id, case_id, started_at DESC);
`

func (s *SQLiteStore) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, schemaDDL); err != nil {
		return fmt.Errorf("store: migrate base sqlite schema: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, automationSchemaDDL); err != nil {
		return fmt.Errorf("store: migrate automation sqlite schema: %w", err)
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
			INSERT INTO projects (id, workspace_id, name, description, created_at)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(id) DO NOTHING
		`, protocol.DefaultProjectID, protocol.DefaultWorkspaceID, protocol.DefaultProjectName, "默认自动化测试项目", now)
		if err != nil {
			return fmt.Errorf("store: seed default project: %w", err)
		}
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

// --- Projects ---

func (s *SQLiteStore) CreateProject(ctx context.Context, proj protocol.Project) error {
	proj.ID = strings.TrimSpace(proj.ID)
	proj.Name = strings.TrimSpace(proj.Name)
	if proj.ID == "" || proj.Name == "" {
		return errors.New("store: project id and name must not be empty")
	}
	proj.WorkspaceID = normalizeWorkspace(proj.WorkspaceID)
	if proj.CreatedAt <= 0 {
		proj.CreatedAt = time.Now().UnixMilli()
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO projects (id, workspace_id, name, description, created_at)
		VALUES (?, ?, ?, ?, ?)
	`, proj.ID, proj.WorkspaceID, proj.Name, strings.TrimSpace(proj.Description), proj.CreatedAt)
	if err != nil {
		return fmt.Errorf("store: create project %q: %w", proj.ID, err)
	}
	return nil
}

func (s *SQLiteStore) ListProjects(ctx context.Context, workspaceID string) ([]protocol.Project, error) {
	workspaceID = normalizeWorkspace(workspaceID)
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, workspace_id, name, description, created_at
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
		var p protocol.Project
		if err := rows.Scan(&p.ID, &p.WorkspaceID, &p.Name, &p.Description, &p.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan project row: %w", err)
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

	stepsRaw, err := json.Marshal(tc.Steps)
	if err != nil {
		return fmt.Errorf("store: marshal test case steps: %w", err)
	}

	res, err := s.db.ExecContext(ctx, `
		INSERT INTO test_cases (
			id, workspace_id, project_id, name, description, platform, steps_json, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			project_id = excluded.project_id,
			name = excluded.name,
			description = excluded.description,
			platform = excluded.platform,
			steps_json = excluded.steps_json,
			updated_at = excluded.updated_at
		WHERE test_cases.workspace_id = excluded.workspace_id
	`, tc.ID, tc.WorkspaceID, tc.ProjectID, tc.Name, tc.Description, tc.Platform, string(stepsRaw), tc.CreatedAt, tc.UpdatedAt)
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
	var (
		tc        protocol.TestCase
		stepsJSON string
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, project_id, name, description, platform, steps_json, created_at, updated_at
		FROM test_cases
		WHERE workspace_id = ? AND id = ?
	`, workspaceID, id).Scan(
		&tc.ID, &tc.WorkspaceID, &tc.ProjectID, &tc.Name, &tc.Description, &tc.Platform,
		&stepsJSON, &tc.CreatedAt, &tc.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.TestCase{}, ErrNotFound
	}
	if err != nil {
		return protocol.TestCase{}, fmt.Errorf("store: get test case %q: %w", id, err)
	}
	if stepsJSON != "" {
		_ = json.Unmarshal([]byte(stepsJSON), &tc.Steps)
	}
	if tc.Steps == nil {
		tc.Steps = []protocol.TestStep{}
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
			SELECT id, workspace_id, project_id, name, description, platform, steps_json, created_at, updated_at
			FROM test_cases
			WHERE workspace_id = ?
			ORDER BY updated_at DESC, id ASC
		`, workspaceID)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, project_id, name, description, platform, steps_json, created_at, updated_at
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
		var (
			tc        protocol.TestCase
			stepsJSON string
		)
		if err := rows.Scan(
			&tc.ID, &tc.WorkspaceID, &tc.ProjectID, &tc.Name, &tc.Description, &tc.Platform,
			&stepsJSON, &tc.CreatedAt, &tc.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("store: scan test case row: %w", err)
		}
		if stepsJSON != "" {
			_ = json.Unmarshal([]byte(stepsJSON), &tc.Steps)
		}
		if tc.Steps == nil {
			tc.Steps = []protocol.TestStep{}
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
