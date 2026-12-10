package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

func TestSQLiteStore_SettingsAndUsersLifecycle(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "nested", "aerotest.db")

	st, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite() error: %v", err)
	}
	defer st.Close()

	// Verify WAL journal_mode, busy_timeout=5000, foreign_keys=ON pragmas
	var journalMode string
	if err := st.db.QueryRowContext(ctx, "PRAGMA journal_mode;").Scan(&journalMode); err != nil {
		t.Fatalf("query journal_mode: %v", err)
	}
	if journalMode != "wal" {
		t.Fatalf("journal_mode = %q, want wal", journalMode)
	}
	var busyTimeout int
	if err := st.db.QueryRowContext(ctx, "PRAGMA busy_timeout;").Scan(&busyTimeout); err != nil {
		t.Fatalf("query busy_timeout: %v", err)
	}
	if busyTimeout != 5000 {
		t.Fatalf("busy_timeout = %d, want 5000", busyTimeout)
	}
	var foreignKeys int
	if err := st.db.QueryRowContext(ctx, "PRAGMA foreign_keys;").Scan(&foreignKeys); err != nil {
		t.Fatalf("query foreign_keys: %v", err)
	}
	if foreignKeys != 1 {
		t.Fatalf("foreign_keys = %d, want 1", foreignKeys)
	}

	// 1. Settings CRUD
	if _, err := st.GetSetting(ctx, "jwt_secret"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetSetting(missing) = %v, want ErrNotFound", err)
	}
	if err := st.SetSetting(ctx, "jwt_secret", "sec-1"); err != nil {
		t.Fatalf("SetSetting() error: %v", err)
	}
	if err := st.SetSetting(ctx, "jwt_secret", "sec-2"); err != nil {
		t.Fatalf("SetSetting() overwrite error: %v", err)
	}
	gotSecret, err := st.GetSetting(ctx, "jwt_secret")
	if err != nil || gotSecret != "sec-2" {
		t.Fatalf("GetSetting() = %q, err=%v; want sec-2", gotSecret, err)
	}

	// 2. Users CRUD & duplicate username guard
	count, err := st.CountUsers(ctx)
	if err != nil || count != 0 {
		t.Fatalf("initial CountUsers() = %d, err=%v; want 0", count, err)
	}

	now := time.Now().UnixMilli()
	admin := User{
		ID:           "usr_admin_1",
		WorkspaceID:  "", // should default to "default"
		Username:     "admin",
		PasswordHash: "$2a$10$hashvalue",
		Role:         "admin",
		CreatedAt:    now,
	}
	if err := st.CreateUser(ctx, admin); err != nil {
		t.Fatalf("CreateUser() error: %v", err)
	}

	// Duplicate username must return ErrDuplicateUser
	dupErr := st.CreateUser(ctx, User{
		ID:           "usr_admin_2",
		Username:     "admin",
		PasswordHash: "$2a$10$other",
		Role:         "admin",
		CreatedAt:    now,
	})
	if !errors.Is(dupErr, ErrDuplicateUser) {
		t.Fatalf("duplicate CreateUser() = %v, want ErrDuplicateUser", dupErr)
	}

	count, err = st.CountUsers(ctx)
	if err != nil || count != 1 {
		t.Fatalf("CountUsers() = %d, err=%v; want 1", count, err)
	}

	byName, err := st.GetUserByUsername(ctx, "admin")
	if err != nil {
		t.Fatalf("GetUserByUsername() error: %v", err)
	}
	if byName.ID != "usr_admin_1" || byName.WorkspaceID != protocol.DefaultWorkspaceID || byName.PasswordHash != "$2a$10$hashvalue" || byName.Role != "admin" {
		t.Fatalf("unexpected GetUserByUsername: %+v", byName)
	}

	byID, err := st.GetUserByID(ctx, "usr_admin_1")
	if err != nil || byID.Username != "admin" {
		t.Fatalf("unexpected GetUserByID: %+v, err=%v", byID, err)
	}

	if _, err := st.GetUserByUsername(ctx, "nobody"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetUserByUsername(nobody) = %v, want ErrNotFound", err)
	}
	if _, err := st.GetUserByID(ctx, "missing_id"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetUserByID(missing_id) = %v, want ErrNotFound", err)
	}
}

func TestSQLiteStore_AgentsDevicesAliasPreservationAndRestartOfflineReset(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "aerotest.db")

	st, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite() error: %v", err)
	}

	// 1. UpsertAgent & ListAgents
	agent1 := protocol.AgentInfo{
		ID:          "local-agent",
		WorkspaceID: protocol.DefaultWorkspaceID,
		Name:        "Mac Studio (Embedded)",
		Host:        "mac-studio.local",
		OS:          "darwin",
		Arch:        "arm64",
		Version:     "0.1.0",
		Embedded:    true,
		LastSeenAt:  1700000001000,
	}
	if err := st.UpsertAgent(ctx, agent1); err != nil {
		t.Fatalf("UpsertAgent() error: %v", err)
	}
	agent1.LastSeenAt = 1700000005000
	agent1.Version = "0.1.1"
	if err := st.UpsertAgent(ctx, agent1); err != nil {
		t.Fatalf("UpsertAgent() update error: %v", err)
	}

	agents, err := st.ListAgents(ctx, protocol.DefaultWorkspaceID)
	if err != nil || len(agents) != 1 {
		t.Fatalf("ListAgents() = %+v, err=%v", agents, err)
	}
	if !agents[0].Embedded || agents[0].Version != "0.1.1" || agents[0].LastSeenAt != 1700000005000 {
		t.Fatalf("unexpected agent record: %+v", agents[0])
	}

	// 2. UpsertDevice, UpdateDeviceAlias, and alias preservation across subsequent hardware upserts
	qin := protocol.DeviceSnapshot{
		Serial:         "Qin2Pro1911000823",
		WorkspaceID:    protocol.DefaultWorkspaceID,
		AgentID:        "local-agent",
		Brand:          "Qin",
		Model:          "Qin 2 Pro",
		AndroidVersion: "9",
		SDKInt:         28,
		ABI:            "arm64-v8a",
		Width:          576,
		Height:         1440,
		Battery:        85,
		State:          protocol.DeviceStateBusy, // must NOT persist BUSY; reload resets to OFFLINE
		Lease: &protocol.LeaseInfo{
			SessionID: "ses_1",
			LeaseID:   "lease_1",
		},
		LastOnlineAt: 1700000002000,
	}
	if err := st.UpsertDevice(ctx, qin); err != nil {
		t.Fatalf("UpsertDevice() error: %v", err)
	}

	if err := st.UpdateDeviceAlias(ctx, protocol.DefaultWorkspaceID, "Qin2Pro1911000823", "研发公共测试机-A"); err != nil {
		t.Fatalf("UpdateDeviceAlias() error: %v", err)
	}
	if err := st.UpdateDeviceAlias(ctx, protocol.DefaultWorkspaceID, "unknown-serial", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateDeviceAlias(unknown) = %v, want ErrNotFound", err)
	}

	// Agent sends subsequent hardware/battery refresh without Alias; existing non-empty alias MUST be preserved!
	qinRefresh := qin
	qinRefresh.Alias = ""
	qinRefresh.Battery = 96
	qinRefresh.Width = 720
	qinRefresh.Height = 1600
	qinRefresh.LastOnlineAt = 1700000010000
	if err := st.UpsertDevice(ctx, qinRefresh); err != nil {
		t.Fatalf("UpsertDevice() refresh error: %v", err)
	}

	// Also insert a device in another workspace to verify workspace_id isolation
	otherWS := qin
	otherWS.Serial = "EnterprisePixel9"
	otherWS.WorkspaceID = "ws-enterprise"
	if err := st.UpsertDevice(ctx, otherWS); err != nil {
		t.Fatalf("UpsertDevice(ws-enterprise) error: %v", err)
	}

	// Close and reopen SQLite DB to simulate Server restart
	if err := st.Close(); err != nil {
		t.Fatalf("Close() error: %v", err)
	}

	reopened, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("reopen OpenSQLite() error: %v", err)
	}
	defer reopened.Close()

	defaultDevs, err := reopened.ListDevices(ctx, protocol.DefaultWorkspaceID)
	if err != nil {
		t.Fatalf("ListDevices(default) error: %v", err)
	}
	if len(defaultDevs) != 1 {
		t.Fatalf("len(defaultDevs) = %d, want 1", len(defaultDevs))
	}
	got := defaultDevs[0]
	if got.Alias != "研发公共测试机-A" {
		t.Fatalf("Alias = %q, want 研发公共测试机-A (alias lost during hardware upsert!)", got.Alias)
	}
	if got.Battery != 96 || got.Width != 720 || got.Height != 1600 || got.LastOnlineAt != 1700000010000 {
		t.Fatalf("hardware fields not updated: %+v", got)
	}
	if got.State != protocol.DeviceStateOffline || got.Lease != nil {
		t.Fatalf("persisted device must load as OFFLINE with nil Lease, got state=%q lease=%+v", got.State, got.Lease)
	}

	// Verify explicit clearing of alias via UpdateDeviceAlias("", ...) works
	if err := reopened.UpdateDeviceAlias(ctx, protocol.DefaultWorkspaceID, "Qin2Pro1911000823", ""); err != nil {
		t.Fatalf("clear UpdateDeviceAlias() error: %v", err)
	}
	clearedDevs, err := reopened.ListDevices(ctx, protocol.DefaultWorkspaceID)
	if err != nil || clearedDevs[0].Alias != "" {
		t.Fatalf("expected cleared empty alias, got %+v (err=%v)", clearedDevs, err)
	}

	// Verify empty workspaceID returns all persisted devices across workspaces for startup hydration
	allDevs, err := reopened.ListDevices(ctx, "")
	if err != nil || len(allDevs) != 2 {
		t.Fatalf("ListDevices('') len = %d, err=%v; want 2", len(allDevs), err)
	}
}

func TestSQLiteStore_ConcurrentAccessNoBusyError(t *testing.T) {
	ctx := context.Background()
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "concurrent.db"))
	if err != nil {
		t.Fatalf("OpenSQLite() error: %v", err)
	}
	defer st.Close()

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			serial := fmt.Sprintf("DEV-%02d", idx%4)
			err := st.UpsertDevice(ctx, protocol.DeviceSnapshot{
				Serial:         serial,
				WorkspaceID:    protocol.DefaultWorkspaceID,
				AgentID:        "local-agent",
				Brand:          "Google",
				Model:          "Pixel",
				AndroidVersion: "14",
				SDKInt:         34,
				ABI:            "arm64-v8a",
				Width:          1080,
				Height:         2400,
				Battery:        50 + idx,
				LastOnlineAt:   time.Now().UnixMilli(),
			})
			if err != nil {
				t.Errorf("concurrent UpsertDevice(%s) error: %v", serial, err)
			}
			if _, err := st.ListDevices(ctx, protocol.DefaultWorkspaceID); err != nil {
				t.Errorf("concurrent ListDevices error: %v", err)
			}
		}(i)
	}
	wg.Wait()
}
