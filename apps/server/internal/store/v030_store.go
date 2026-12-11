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

const v030SQLiteSchemaDDL = `
CREATE TABLE IF NOT EXISTS mcp_outbound_profiles (
	workspace_id TEXT PRIMARY KEY,
	mode TEXT NOT NULL DEFAULT 'standard',
	allowed_tools_json TEXT NOT NULL DEFAULT '[]',
	expose_plugin_tools INTEGER NOT NULL DEFAULT 1,
	updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS mcp_external_connectors (
	workspace_id TEXT NOT NULL,
	id TEXT NOT NULL,
	payload_json TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (workspace_id, id)
);

CREATE TABLE IF NOT EXISTS installed_plugins (
	workspace_id TEXT NOT NULL,
	plugin_id TEXT NOT NULL,
	source TEXT NOT NULL DEFAULT 'disk',
	dir_path TEXT NOT NULL DEFAULT '',
	enabled INTEGER NOT NULL DEFAULT 1,
	manifest_json TEXT NOT NULL,
	installed_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (workspace_id, plugin_id)
);

CREATE INDEX IF NOT EXISTS idx_mcp_external_connectors_ws ON mcp_external_connectors(workspace_id, created_at ASC, id ASC);
CREATE INDEX IF NOT EXISTS idx_installed_plugins_ws ON installed_plugins(workspace_id, installed_at ASC, plugin_id ASC);
`

func defaultMCPOutboundProfile(workspaceID string) protocol.MCPOutboundProfile {
	return protocol.MCPOutboundProfile{
		WorkspaceID:       normalizeWorkspace(workspaceID),
		Mode:              protocol.MCPProfileStandard,
		ExposePluginTools: true,
		UpdatedAt:         0,
	}
}

func prepareMCPOutboundProfile(profile protocol.MCPOutboundProfile) (protocol.MCPOutboundProfile, string, int, error) {
	profile.WorkspaceID = normalizeWorkspace(profile.WorkspaceID)
	profile.Mode = protocol.NormalizeMCPProfileMode(string(profile.Mode))
	if profile.UpdatedAt <= 0 {
		profile.UpdatedAt = time.Now().UnixMilli()
	}

	allowed := profile.AllowedTools
	if allowed == nil {
		allowed = []string{}
	}
	allowedRaw, err := json.Marshal(allowed)
	if err != nil {
		return protocol.MCPOutboundProfile{}, "", 0, fmt.Errorf("store: marshal MCP allowedTools: %w", err)
	}

	exposeInt := 0
	if profile.ExposePluginTools {
		exposeInt = 1
	}
	return profile, string(allowedRaw), exposeInt, nil
}

func scanMCPOutboundProfileRow(scanner interface{ Scan(dest ...any) error }) (protocol.MCPOutboundProfile, error) {
	var (
		p           protocol.MCPOutboundProfile
		modeStr     string
		allowedJSON string
		exposeInt   int
	)
	if err := scanner.Scan(&p.WorkspaceID, &modeStr, &allowedJSON, &exposeInt, &p.UpdatedAt); err != nil {
		return protocol.MCPOutboundProfile{}, err
	}
	p.Mode = protocol.NormalizeMCPProfileMode(modeStr)
	p.ExposePluginTools = exposeInt != 0

	trimmed := strings.TrimSpace(allowedJSON)
	if trimmed != "" && trimmed != "[]" {
		var list []string
		if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
			return protocol.MCPOutboundProfile{}, fmt.Errorf("store: unmarshal MCP allowedTools: %w", err)
		}
		if len(list) > 0 {
			p.AllowedTools = list
		}
	}
	return p, nil
}

func prepareExternalMCPConnector(conn protocol.ExternalMCPConnector) (protocol.ExternalMCPConnector, string, error) {
	conn.WorkspaceID = normalizeWorkspace(conn.WorkspaceID)
	conn.ID = strings.TrimSpace(conn.ID)
	conn.Name = strings.TrimSpace(conn.Name)
	if conn.ID == "" || conn.Name == "" {
		return protocol.ExternalMCPConnector{}, "", errors.New("store: external MCP connector id and name must not be empty")
	}
	now := time.Now().UnixMilli()
	if conn.CreatedAt <= 0 {
		conn.CreatedAt = now
	}
	if conn.UpdatedAt <= 0 {
		conn.UpdatedAt = now
	}

	raw, err := json.Marshal(conn)
	if err != nil {
		return protocol.ExternalMCPConnector{}, "", fmt.Errorf("store: marshal external MCP connector %q: %w", conn.ID, err)
	}
	return conn, string(raw), nil
}

func scanExternalMCPConnectorRow(scanner interface{ Scan(dest ...any) error }) (protocol.ExternalMCPConnector, error) {
	var (
		wsID        string
		rowID       string
		payloadJSON string
		createdAt   int64
		updatedAt   int64
		conn        protocol.ExternalMCPConnector
	)
	if err := scanner.Scan(&wsID, &rowID, &payloadJSON, &createdAt, &updatedAt); err != nil {
		return protocol.ExternalMCPConnector{}, err
	}
	if err := json.Unmarshal([]byte(payloadJSON), &conn); err != nil {
		return protocol.ExternalMCPConnector{}, fmt.Errorf("store: unmarshal external MCP connector %q: %w", rowID, err)
	}
	conn.WorkspaceID = wsID
	conn.ID = rowID
	conn.CreatedAt = createdAt
	conn.UpdatedAt = updatedAt
	return conn, nil
}

func prepareInstalledPluginRecord(rec protocol.InstalledPluginRecord) (protocol.InstalledPluginRecord, string, int, error) {
	rec.WorkspaceID = normalizeWorkspace(rec.WorkspaceID)
	rec.PluginID = strings.TrimSpace(rec.PluginID)
	if rec.PluginID == "" {
		rec.PluginID = strings.TrimSpace(rec.Manifest.ID)
	}
	if rec.PluginID == "" {
		return protocol.InstalledPluginRecord{}, "", 0, errors.New("store: installed pluginId must not be empty")
	}
	if strings.TrimSpace(rec.Manifest.ID) == "" {
		rec.Manifest.ID = rec.PluginID
	}
	rec.DirPath = strings.TrimSpace(rec.DirPath)
	rec.Source = strings.TrimSpace(rec.Source)
	if rec.Source == "" {
		if rec.DirPath != "" {
			rec.Source = "disk"
		} else {
			rec.Source = "store"
		}
	}

	now := time.Now().UnixMilli()
	if rec.InstalledAt <= 0 {
		rec.InstalledAt = now
	}
	if rec.UpdatedAt <= 0 {
		rec.UpdatedAt = now
	}

	manifestRaw, err := json.Marshal(rec.Manifest)
	if err != nil {
		return protocol.InstalledPluginRecord{}, "", 0, fmt.Errorf("store: marshal plugin manifest %q: %w", rec.PluginID, err)
	}
	enabledInt := 0
	if rec.Enabled {
		enabledInt = 1
	}
	return rec, string(manifestRaw), enabledInt, nil
}

func scanInstalledPluginRow(scanner interface{ Scan(dest ...any) error }) (protocol.InstalledPluginRecord, error) {
	var (
		rec          protocol.InstalledPluginRecord
		enabledInt   int
		manifestJSON string
	)
	if err := scanner.Scan(
		&rec.WorkspaceID,
		&rec.PluginID,
		&rec.Source,
		&rec.DirPath,
		&enabledInt,
		&manifestJSON,
		&rec.InstalledAt,
		&rec.UpdatedAt,
	); err != nil {
		return protocol.InstalledPluginRecord{}, err
	}
	rec.Enabled = enabledInt != 0
	if err := json.Unmarshal([]byte(manifestJSON), &rec.Manifest); err != nil {
		return protocol.InstalledPluginRecord{}, fmt.Errorf("store: unmarshal plugin manifest %q: %w", rec.PluginID, err)
	}
	return rec, nil
}

// --- SQLiteStore v0.3.0 Implementations ---

func (s *SQLiteStore) GetMCPOutboundProfile(ctx context.Context, workspaceID string) (protocol.MCPOutboundProfile, error) {
	wsID := normalizeWorkspace(workspaceID)
	row := s.db.QueryRowContext(ctx, `
		SELECT workspace_id, mode, allowed_tools_json, expose_plugin_tools, updated_at
		FROM mcp_outbound_profiles
		WHERE workspace_id = ?
	`, wsID)
	p, err := scanMCPOutboundProfileRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return defaultMCPOutboundProfile(wsID), nil
	}
	if err != nil {
		return protocol.MCPOutboundProfile{}, fmt.Errorf("store: get MCP outbound profile %q: %w", wsID, err)
	}
	return p, nil
}

func (s *SQLiteStore) UpsertMCPOutboundProfile(ctx context.Context, profile protocol.MCPOutboundProfile) error {
	p, allowedJSON, exposeInt, err := prepareMCPOutboundProfile(profile)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO mcp_outbound_profiles (
			workspace_id, mode, allowed_tools_json, expose_plugin_tools, updated_at
		) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(workspace_id) DO UPDATE SET
			mode = excluded.mode,
			allowed_tools_json = excluded.allowed_tools_json,
			expose_plugin_tools = excluded.expose_plugin_tools,
			updated_at = excluded.updated_at
	`, p.WorkspaceID, string(p.Mode), allowedJSON, exposeInt, p.UpdatedAt)
	if err != nil {
		return fmt.Errorf("store: upsert MCP outbound profile %q: %w", p.WorkspaceID, err)
	}
	return nil
}

func (s *SQLiteStore) UpsertExternalMCPConnector(ctx context.Context, conn protocol.ExternalMCPConnector) error {
	c, payloadJSON, err := prepareExternalMCPConnector(conn)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO mcp_external_connectors (
			workspace_id, id, payload_json, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(workspace_id, id) DO UPDATE SET
			payload_json = excluded.payload_json,
			updated_at = excluded.updated_at
	`, c.WorkspaceID, c.ID, payloadJSON, c.CreatedAt, c.UpdatedAt)
	if err != nil {
		return fmt.Errorf("store: upsert external MCP connector (%s, %s): %w", c.WorkspaceID, c.ID, err)
	}
	return nil
}

func (s *SQLiteStore) GetExternalMCPConnector(ctx context.Context, workspaceID, id string) (protocol.ExternalMCPConnector, error) {
	wsID := normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	row := s.db.QueryRowContext(ctx, `
		SELECT workspace_id, id, payload_json, created_at, updated_at
		FROM mcp_external_connectors
		WHERE workspace_id = ? AND id = ?
	`, wsID, id)
	conn, err := scanExternalMCPConnectorRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.ExternalMCPConnector{}, ErrNotFound
	}
	if err != nil {
		return protocol.ExternalMCPConnector{}, fmt.Errorf("store: get external MCP connector (%s, %s): %w", wsID, id, err)
	}
	return conn, nil
}

func (s *SQLiteStore) ListExternalMCPConnectors(ctx context.Context, workspaceID string) ([]protocol.ExternalMCPConnector, error) {
	wsID := normalizeWorkspace(workspaceID)
	rows, err := s.db.QueryContext(ctx, `
		SELECT workspace_id, id, payload_json, created_at, updated_at
		FROM mcp_external_connectors
		WHERE workspace_id = ?
		ORDER BY created_at ASC, id ASC
	`, wsID)
	if err != nil {
		return nil, fmt.Errorf("store: list external MCP connectors: %w", err)
	}
	defer rows.Close()

	list := make([]protocol.ExternalMCPConnector, 0)
	for rows.Next() {
		conn, scanErr := scanExternalMCPConnectorRow(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("store: scan external MCP connector: %w", scanErr)
		}
		list = append(list, conn)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate external MCP connectors: %w", err)
	}
	return list, nil
}

func (s *SQLiteStore) DeleteExternalMCPConnector(ctx context.Context, workspaceID, id string) error {
	wsID := normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	res, err := s.db.ExecContext(ctx, `
		DELETE FROM mcp_external_connectors
		WHERE workspace_id = ? AND id = ?
	`, wsID, id)
	if err != nil {
		return fmt.Errorf("store: delete external MCP connector (%s, %s): %w", wsID, id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: delete external MCP connector rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *SQLiteStore) UpsertInstalledPlugin(ctx context.Context, rec protocol.InstalledPluginRecord) error {
	r, manifestJSON, enabledInt, err := prepareInstalledPluginRecord(rec)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO installed_plugins (
			workspace_id, plugin_id, source, dir_path, enabled, manifest_json, installed_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(workspace_id, plugin_id) DO UPDATE SET
			source = excluded.source,
			dir_path = excluded.dir_path,
			enabled = excluded.enabled,
			manifest_json = excluded.manifest_json,
			updated_at = excluded.updated_at
	`, r.WorkspaceID, r.PluginID, r.Source, r.DirPath, enabledInt, manifestJSON, r.InstalledAt, r.UpdatedAt)
	if err != nil {
		return fmt.Errorf("store: upsert installed plugin (%s, %s): %w", r.WorkspaceID, r.PluginID, err)
	}
	return nil
}

func (s *SQLiteStore) GetInstalledPlugin(ctx context.Context, workspaceID, pluginID string) (protocol.InstalledPluginRecord, error) {
	wsID := normalizeWorkspace(workspaceID)
	pluginID = strings.TrimSpace(pluginID)
	row := s.db.QueryRowContext(ctx, `
		SELECT workspace_id, plugin_id, source, dir_path, enabled, manifest_json, installed_at, updated_at
		FROM installed_plugins
		WHERE workspace_id = ? AND plugin_id = ?
	`, wsID, pluginID)
	rec, err := scanInstalledPluginRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.InstalledPluginRecord{}, ErrNotFound
	}
	if err != nil {
		return protocol.InstalledPluginRecord{}, fmt.Errorf("store: get installed plugin (%s, %s): %w", wsID, pluginID, err)
	}
	return rec, nil
}

func (s *SQLiteStore) ListInstalledPlugins(ctx context.Context, workspaceID string) ([]protocol.InstalledPluginRecord, error) {
	wsID := normalizeWorkspace(workspaceID)
	rows, err := s.db.QueryContext(ctx, `
		SELECT workspace_id, plugin_id, source, dir_path, enabled, manifest_json, installed_at, updated_at
		FROM installed_plugins
		WHERE workspace_id = ?
		ORDER BY installed_at ASC, plugin_id ASC
	`, wsID)
	if err != nil {
		return nil, fmt.Errorf("store: list installed plugins: %w", err)
	}
	defer rows.Close()

	list := make([]protocol.InstalledPluginRecord, 0)
	for rows.Next() {
		rec, scanErr := scanInstalledPluginRow(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("store: scan installed plugin: %w", scanErr)
		}
		list = append(list, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate installed plugins: %w", err)
	}
	return list, nil
}

func (s *SQLiteStore) DeleteInstalledPlugin(ctx context.Context, workspaceID, pluginID string) error {
	wsID := normalizeWorkspace(workspaceID)
	pluginID = strings.TrimSpace(pluginID)
	res, err := s.db.ExecContext(ctx, `
		DELETE FROM installed_plugins
		WHERE workspace_id = ? AND plugin_id = ?
	`, wsID, pluginID)
	if err != nil {
		return fmt.Errorf("store: delete installed plugin (%s, %s): %w", wsID, pluginID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: delete installed plugin rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- PostgresStore v0.3.0 Implementations ---

func (s *PostgresStore) GetMCPOutboundProfile(ctx context.Context, workspaceID string) (protocol.MCPOutboundProfile, error) {
	wsID := normalizeWorkspace(workspaceID)
	row := s.db.QueryRowContext(ctx, `
		SELECT workspace_id, mode, allowed_tools_json::text, expose_plugin_tools, updated_at
		FROM mcp_outbound_profiles
		WHERE workspace_id = $1
	`, wsID)
	p, err := scanMCPOutboundProfileRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return defaultMCPOutboundProfile(wsID), nil
	}
	if err != nil {
		return protocol.MCPOutboundProfile{}, fmt.Errorf("store: get MCP outbound profile %q: %w", wsID, err)
	}
	return p, nil
}

func (s *PostgresStore) UpsertMCPOutboundProfile(ctx context.Context, profile protocol.MCPOutboundProfile) error {
	p, allowedJSON, exposeInt, err := prepareMCPOutboundProfile(profile)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO mcp_outbound_profiles (
			workspace_id, mode, allowed_tools_json, expose_plugin_tools, updated_at
		) VALUES ($1, $2, $3::jsonb, $4, $5)
		ON CONFLICT (workspace_id) DO UPDATE SET
			mode = EXCLUDED.mode,
			allowed_tools_json = EXCLUDED.allowed_tools_json,
			expose_plugin_tools = EXCLUDED.expose_plugin_tools,
			updated_at = EXCLUDED.updated_at
	`, p.WorkspaceID, string(p.Mode), allowedJSON, exposeInt, p.UpdatedAt)
	if err != nil {
		return fmt.Errorf("store: upsert MCP outbound profile %q: %w", p.WorkspaceID, err)
	}
	return nil
}

func (s *PostgresStore) UpsertExternalMCPConnector(ctx context.Context, conn protocol.ExternalMCPConnector) error {
	c, payloadJSON, err := prepareExternalMCPConnector(conn)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO mcp_external_connectors (
			workspace_id, id, payload_json, created_at, updated_at
		) VALUES ($1, $2, $3::jsonb, $4, $5)
		ON CONFLICT (workspace_id, id) DO UPDATE SET
			payload_json = EXCLUDED.payload_json,
			updated_at = EXCLUDED.updated_at
	`, c.WorkspaceID, c.ID, payloadJSON, c.CreatedAt, c.UpdatedAt)
	if err != nil {
		return fmt.Errorf("store: upsert external MCP connector (%s, %s): %w", c.WorkspaceID, c.ID, err)
	}
	return nil
}

func (s *PostgresStore) GetExternalMCPConnector(ctx context.Context, workspaceID, id string) (protocol.ExternalMCPConnector, error) {
	wsID := normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	row := s.db.QueryRowContext(ctx, `
		SELECT workspace_id, id, payload_json::text, created_at, updated_at
		FROM mcp_external_connectors
		WHERE workspace_id = $1 AND id = $2
	`, wsID, id)
	conn, err := scanExternalMCPConnectorRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.ExternalMCPConnector{}, ErrNotFound
	}
	if err != nil {
		return protocol.ExternalMCPConnector{}, fmt.Errorf("store: get external MCP connector (%s, %s): %w", wsID, id, err)
	}
	return conn, nil
}

func (s *PostgresStore) ListExternalMCPConnectors(ctx context.Context, workspaceID string) ([]protocol.ExternalMCPConnector, error) {
	wsID := normalizeWorkspace(workspaceID)
	rows, err := s.db.QueryContext(ctx, `
		SELECT workspace_id, id, payload_json::text, created_at, updated_at
		FROM mcp_external_connectors
		WHERE workspace_id = $1
		ORDER BY created_at ASC, id ASC
	`, wsID)
	if err != nil {
		return nil, fmt.Errorf("store: list external MCP connectors: %w", err)
	}
	defer rows.Close()

	list := make([]protocol.ExternalMCPConnector, 0)
	for rows.Next() {
		conn, scanErr := scanExternalMCPConnectorRow(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("store: scan external MCP connector: %w", scanErr)
		}
		list = append(list, conn)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate external MCP connectors: %w", err)
	}
	return list, nil
}

func (s *PostgresStore) DeleteExternalMCPConnector(ctx context.Context, workspaceID, id string) error {
	wsID := normalizeWorkspace(workspaceID)
	id = strings.TrimSpace(id)
	res, err := s.db.ExecContext(ctx, `
		DELETE FROM mcp_external_connectors
		WHERE workspace_id = $1 AND id = $2
	`, wsID, id)
	if err != nil {
		return fmt.Errorf("store: delete external MCP connector (%s, %s): %w", wsID, id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: delete external MCP connector rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) UpsertInstalledPlugin(ctx context.Context, rec protocol.InstalledPluginRecord) error {
	r, manifestJSON, enabledInt, err := prepareInstalledPluginRecord(rec)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO installed_plugins (
			workspace_id, plugin_id, source, dir_path, enabled, manifest_json, installed_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8)
		ON CONFLICT (workspace_id, plugin_id) DO UPDATE SET
			source = EXCLUDED.source,
			dir_path = EXCLUDED.dir_path,
			enabled = EXCLUDED.enabled,
			manifest_json = EXCLUDED.manifest_json,
			updated_at = EXCLUDED.updated_at
	`, r.WorkspaceID, r.PluginID, r.Source, r.DirPath, enabledInt, manifestJSON, r.InstalledAt, r.UpdatedAt)
	if err != nil {
		return fmt.Errorf("store: upsert installed plugin (%s, %s): %w", r.WorkspaceID, r.PluginID, err)
	}
	return nil
}

func (s *PostgresStore) GetInstalledPlugin(ctx context.Context, workspaceID, pluginID string) (protocol.InstalledPluginRecord, error) {
	wsID := normalizeWorkspace(workspaceID)
	pluginID = strings.TrimSpace(pluginID)
	row := s.db.QueryRowContext(ctx, `
		SELECT workspace_id, plugin_id, source, dir_path, enabled, manifest_json::text, installed_at, updated_at
		FROM installed_plugins
		WHERE workspace_id = $1 AND plugin_id = $2
	`, wsID, pluginID)
	rec, err := scanInstalledPluginRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.InstalledPluginRecord{}, ErrNotFound
	}
	if err != nil {
		return protocol.InstalledPluginRecord{}, fmt.Errorf("store: get installed plugin (%s, %s): %w", wsID, pluginID, err)
	}
	return rec, nil
}

func (s *PostgresStore) ListInstalledPlugins(ctx context.Context, workspaceID string) ([]protocol.InstalledPluginRecord, error) {
	wsID := normalizeWorkspace(workspaceID)
	rows, err := s.db.QueryContext(ctx, `
		SELECT workspace_id, plugin_id, source, dir_path, enabled, manifest_json::text, installed_at, updated_at
		FROM installed_plugins
		WHERE workspace_id = $1
		ORDER BY installed_at ASC, plugin_id ASC
	`, wsID)
	if err != nil {
		return nil, fmt.Errorf("store: list installed plugins: %w", err)
	}
	defer rows.Close()

	list := make([]protocol.InstalledPluginRecord, 0)
	for rows.Next() {
		rec, scanErr := scanInstalledPluginRow(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("store: scan installed plugin: %w", scanErr)
		}
		list = append(list, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate installed plugins: %w", err)
	}
	return list, nil
}

func (s *PostgresStore) DeleteInstalledPlugin(ctx context.Context, workspaceID, pluginID string) error {
	wsID := normalizeWorkspace(workspaceID)
	pluginID = strings.TrimSpace(pluginID)
	res, err := s.db.ExecContext(ctx, `
		DELETE FROM installed_plugins
		WHERE workspace_id = $1 AND plugin_id = $2
	`, wsID, pluginID)
	if err != nil {
		return fmt.Errorf("store: delete installed plugin (%s, %s): %w", wsID, pluginID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: delete installed plugin rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
