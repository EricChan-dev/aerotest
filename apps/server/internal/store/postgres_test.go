package store

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/packages/protocol"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestIsPostgresURL(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{"postgres://aerotest:pass@127.0.0.1:5432/aerotest?sslmode=disable", true},
		{"postgresql://aerotest:pass@postgres.internal:5432/aerotest", true},
		{"  POSTGRES://localhost/aerotest  ", true},
		{"POSTGRESQL://localhost:5432/db", true},
		{"", false},
		{"/var/lib/aerotest/aerotest.db", false},
		{":memory:", false},
		{"sqlite:///tmp/aerotest.db", false},
		{"mysql://root:pass@127.0.0.1:3306/aerotest", false},
	}

	for _, tc := range cases {
		if got := IsPostgresURL(tc.raw); got != tc.want {
			t.Fatalf("IsPostgresURL(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestOpen_FactoryRoutingAndErrorRedaction(t *testing.T) {
	ctx := context.Background()

	// 1. Default SQLite routing via SQLitePath
	sqliteFile := filepath.Join(t.TempDir(), "factory.db")
	st, driver, err := Open(ctx, OpenConfig{
		SQLitePath: sqliteFile,
	})
	if err != nil {
		t.Fatalf("Open(SQLitePath) error: %v", err)
	}
	if driver != DriverSQLite {
		t.Fatalf("driver = %q, want %q", driver, DriverSQLite)
	}
	if err := st.SetSetting(ctx, "factory.probe", "ok"); err != nil {
		t.Fatalf("SetSetting on factory sqlite store: %v", err)
	}
	_ = st.Close()

	// 2. sqlite:// URL routing via DatabaseURL
	sqliteURLFile := filepath.Join(t.TempDir(), "from-url.db")
	st2, driver2, err := Open(ctx, OpenConfig{
		DatabaseURL: "sqlite://" + sqliteURLFile,
	})
	if err != nil || driver2 != DriverSQLite {
		t.Fatalf("Open(sqlite://) driver=%q err=%v", driver2, err)
	}
	_ = st2.Close()

	// 3. Unreachable PostgreSQL port routes to "postgres", fails fast, and never leaks password in error
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve closed ephemeral port: %v", err)
	}
	closedAddr := ln.Addr().String()
	_ = ln.Close()

	const secretPass = "PgUltraSecretPass_998877"
	shortCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	pgStore, pgDriver, pgErr := Open(shortCtx, OpenConfig{
		DatabaseURL:  fmt.Sprintf("postgres://aerotest:%s@%s/aerotest?sslmode=disable&connect_timeout=1", secretPass, closedAddr),
		SQLitePath:   sqliteFile,
		MaxOpenConns: 10,
		MaxIdleConns: 2,
	})
	if pgErr == nil {
		_ = pgStore.Close()
		t.Fatal("expected error connecting to closed PostgreSQL port, got nil")
	}
	if pgDriver != DriverPostgres {
		t.Fatalf("driver on postgres error = %q, want %q", pgDriver, DriverPostgres)
	}
	if strings.Contains(pgErr.Error(), secretPass) {
		t.Fatalf("SECURITY LEAK: database password leaked in Open error: %v", pgErr)
	}

	// 4. Unsupported URL scheme rejects and redacts credentials
	_, _, schemeErr := Open(ctx, OpenConfig{
		DatabaseURL: "mysql://admin:" + secretPass + "@127.0.0.1:3306/aerotest",
	})
	if schemeErr == nil {
		t.Fatal("expected unsupported scheme error for mysql://")
	}
	if strings.Contains(schemeErr.Error(), secretPass) {
		t.Fatalf("SECURITY LEAK: password leaked in unsupported scheme error: %v", schemeErr)
	}
}

func TestPostgres_MalformedPercentURLRedactionAndUppercaseSchemeNormalization(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// 1. Malformed '%' escape inside password & query token MUST NOT leak via *url.Error or pgconn.ParseConfigError
	malformedDSNs := []string{
		"postgres://u:MySecret%2Pass@127.0.0.1:5432/db",
		"POSTGRESQL://u:MySecret%2Pass@127.0.0.1:5432/db?token=MyQuerySecret%2Tok",
		"postgres://127.0.0.1:5432/db?password=MySecret%2Pass",
	}
	for _, rawDSN := range malformedDSNs {
		_, _, err := Open(ctx, OpenConfig{DatabaseURL: rawDSN})
		if err == nil {
			t.Fatalf("expected error for malformed DSN %q, got nil", redactDSN(rawDSN))
		}
		errMsg := err.Error()
		if strings.Contains(errMsg, "MySecret") || strings.Contains(errMsg, "MyQuerySecret") {
			t.Fatalf("SECURITY LEAK: malformed URL secret leaked in Open error: %s", errMsg)
		}
	}

	// 2. Uppercase POSTGRES:// and POSTGRESQL:// normalize scheme so pgx dials TCP instead of failing keyword-value parse
	for _, scheme := range []string{"POSTGRES", "POSTGRESQL"} {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("net.Listen: %v", err)
		}
		var accepted atomic.Bool
		done := make(chan struct{})
		go func() {
			defer close(done)
			conn, accErr := ln.Accept()
			if accErr == nil {
				accepted.Store(true)
				_ = conn.Close()
			}
		}()

		upperDSN := fmt.Sprintf("%s://aerotest:MyUpperSecretPass@%s/aerotest?sslmode=disable&connect_timeout=1", scheme, ln.Addr().String())
		_, driver, openErr := Open(ctx, OpenConfig{DatabaseURL: upperDSN})
		_ = ln.Close()
		<-done

		if driver != DriverPostgres {
			t.Fatalf("%s:// driver = %q, want %q", scheme, driver, DriverPostgres)
		}
		if openErr == nil {
			t.Fatalf("expected handshake EOF error against dummy TCP listener for %s://", scheme)
		}
		if !accepted.Load() {
			t.Fatalf("%s:// failed before TCP dial (scheme was not normalized for pgx): %v", scheme, openErr)
		}
		if strings.Contains(openErr.Error(), "failed to parse as keyword/value") {
			t.Fatalf("%s:// fell back to keyword/value parser: %v", scheme, openErr)
		}
		if strings.Contains(openErr.Error(), "MyUpperSecretPass") {
			t.Fatalf("SECURITY LEAK: uppercase DSN secret leaked in error: %v", openErr)
		}
	}
}

func TestPostgresDDLAndUniqueViolationClassification(t *testing.T) {
	requiredTables := []string{
		"CREATE TABLE IF NOT EXISTS system_settings",
		"CREATE TABLE IF NOT EXISTS users",
		"CREATE TABLE IF NOT EXISTS agents",
		"CREATE TABLE IF NOT EXISTS devices",
		"CREATE TABLE IF NOT EXISTS projects",
		"CREATE TABLE IF NOT EXISTS elements",
		"CREATE TABLE IF NOT EXISTS test_cases",
		"CREATE TABLE IF NOT EXISTS test_runs",
		"CREATE TABLE IF NOT EXISTS test_suites",
		"CREATE TABLE IF NOT EXISTS test_suite_runs",
		"CREATE TABLE IF NOT EXISTS workspaces",
		"CREATE TABLE IF NOT EXISTS workspace_members",
		"CREATE TABLE IF NOT EXISTS device_approvals",
		"CREATE TABLE IF NOT EXISTS audit_logs",
		"CREATE TABLE IF NOT EXISTS mcp_outbound_profiles",
		"CREATE TABLE IF NOT EXISTS mcp_external_connectors",
		"CREATE TABLE IF NOT EXISTS installed_plugins",
		"ALTER TABLE workspaces ADD COLUMN IF NOT EXISTS default_entry_mode",
	}
	for _, needle := range requiredTables {
		if !strings.Contains(postgresSchemaDDL, needle) {
			t.Fatalf("postgresSchemaDDL missing %q", needle)
		}
	}

	// Ensure 64-bit millisecond epoch timestamps use BIGINT (never 32-bit INTEGER which overflows UnixMilli).
	for _, tsCol := range []string{
		"updated_at BIGINT",
		"created_at BIGINT",
		"last_seen_at BIGINT",
		"last_online_at BIGINT",
		"started_at BIGINT",
		"finished_at BIGINT",
		"used_device_seconds BIGINT",
		"added_at BIGINT",
		"reviewed_at BIGINT",
		"expires_at BIGINT",
		"installed_at BIGINT",
	} {
		if !strings.Contains(postgresSchemaDDL, tsCol) {
			t.Fatalf("postgresSchemaDDL must declare %q as 64-bit BIGINT", tsCol)
		}
	}

	// Verify SQLSTATE 23505 unique-violation classification
	pgUnique := &pgconn.PgError{Code: "23505", ConstraintName: "users_username_key", Message: "duplicate key value violates unique constraint"}
	if !isPostgresUniqueViolation(pgUnique) {
		t.Fatal("expected raw *pgconn.PgError(23505) to classify as unique violation")
	}
	if !isPostgresUniqueViolation(fmt.Errorf("wrapped driver error: %w", pgUnique)) {
		t.Fatal("expected wrapped *pgconn.PgError(23505) to classify as unique violation")
	}
	pgFK := &pgconn.PgError{Code: "23503", Message: "foreign key violation"}
	if isPostgresUniqueViolation(pgFK) {
		t.Fatal("expected SQLSTATE 23503 NOT to classify as unique violation")
	}
	if isPostgresUniqueViolation(nil) || isPostgresUniqueViolation(errors.New("network timeout")) {
		t.Fatal("expected nil and generic errors NOT to classify as unique violation")
	}
}

func TestStoreContract_SQLite(t *testing.T) {
	ctx := context.Background()
	st, driver, err := Open(ctx, OpenConfig{
		SQLitePath: filepath.Join(t.TempDir(), "contract-sqlite.db"),
	})
	if err != nil {
		t.Fatalf("Open(sqlite) error: %v", err)
	}
	defer st.Close()
	if driver != DriverSQLite {
		t.Fatalf("driver = %q, want %q", driver, DriverSQLite)
	}
	runSharedStoreContractSuite(t, st)
}

func TestStoreContract_LivePostgres(t *testing.T) {
	rawURL := strings.TrimSpace(os.Getenv("AEROTEST_TEST_POSTGRES_URL"))
	if rawURL == "" {
		t.Skip("AEROTEST_TEST_POSTGRES_URL not set; skipping live PostgreSQL contract suite")
	}

	ctx := context.Background()
	schemaName := fmt.Sprintf("aerotest_test_%d", time.Now().UnixNano())

	adminStore, err := OpenPostgres(ctx, rawURL)
	if err != nil {
		t.Fatalf("OpenPostgres(admin) error: %v", err)
	}
	if _, err := adminStore.db.ExecContext(ctx, fmt.Sprintf(`CREATE SCHEMA "%s"`, schemaName)); err != nil {
		_ = adminStore.Close()
		t.Fatalf("create isolated test schema %q: %v", schemaName, err)
	}
	t.Cleanup(func() {
		_, _ = adminStore.db.ExecContext(context.Background(), fmt.Sprintf(`DROP SCHEMA IF EXISTS "%s" CASCADE`, schemaName))
		_ = adminStore.Close()
	})

	scopedURL := withPostgresSearchPath(t, rawURL, schemaName)
	st, driver, err := Open(ctx, OpenConfig{
		DatabaseURL:  scopedURL,
		MaxOpenConns: 8,
		MaxIdleConns: 2,
	})
	if err != nil {
		t.Fatalf("Open(postgres scoped) error: %v", err)
	}
	defer st.Close()
	if driver != DriverPostgres {
		t.Fatalf("driver = %q, want %q", driver, DriverPostgres)
	}

	runSharedStoreContractSuite(t, st)
}

func withPostgresSearchPath(t *testing.T, rawURL, schemaName string) string {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("parse AEROTEST_TEST_POSTGRES_URL: %v", err)
	}
	q := u.Query()
	q.Set("search_path", schemaName)
	u.RawQuery = q.Encode()
	return u.String()
}

func runSharedStoreContractSuite(t *testing.T, st Store) {
	t.Helper()
	ctx := context.Background()

	// 1. Seeded default workspace & default project
	defWS, err := st.GetWorkspace(ctx, protocol.DefaultWorkspaceID)
	if err != nil {
		t.Fatalf("GetWorkspace(default): %v", err)
	}
	if defWS.ID != protocol.DefaultWorkspaceID {
		t.Fatalf("default workspace ID = %q, want %q", defWS.ID, protocol.DefaultWorkspaceID)
	}
	defProj, err := st.GetProject(ctx, protocol.DefaultWorkspaceID, protocol.DefaultProjectID)
	if err != nil {
		t.Fatalf("GetProject(proj_default): %v", err)
	}
	if defProj.ID != protocol.DefaultProjectID {
		t.Fatalf("default project ID = %q, want %q", defProj.ID, protocol.DefaultProjectID)
	}
	if err := st.DeleteProject(ctx, protocol.DefaultWorkspaceID, protocol.DefaultProjectID); !errors.Is(err, ErrCannotDeleteDefaultProject) {
		t.Fatalf("DeleteProject(proj_default) = %v, want ErrCannotDeleteDefaultProject", err)
	}

	// 2. Settings
	if _, err := st.GetSetting(ctx, "ha.missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetSetting(missing) = %v, want ErrNotFound", err)
	}
	if err := st.SetSetting(ctx, "ha.cluster_mode", "v1"); err != nil {
		t.Fatalf("SetSetting(v1): %v", err)
	}
	if err := st.SetSetting(ctx, "ha.cluster_mode", "v2"); err != nil {
		t.Fatalf("SetSetting(v2): %v", err)
	}
	if val, err := st.GetSetting(ctx, "ha.cluster_mode"); err != nil || val != "v2" {
		t.Fatalf("GetSetting(ha.cluster_mode) = %q, err=%v; want v2", val, err)
	}

	// 3. Users & unique username constraint -> ErrDuplicateUser
	u1 := User{
		ID:           "usr_contract_1",
		WorkspaceID:  protocol.DefaultWorkspaceID,
		Username:     "contract_alice",
		PasswordHash: "$2a$10$dummyhash1",
		Role:         "admin",
		CreatedAt:    1700001000000,
	}
	if err := st.CreateUser(ctx, u1); err != nil {
		t.Fatalf("CreateUser(u1): %v", err)
	}
	if err := st.CreateUser(ctx, User{
		ID:           "usr_contract_2",
		Username:     "contract_alice",
		PasswordHash: "$2a$10$dummyhash2",
		Role:         "member",
	}); !errors.Is(err, ErrDuplicateUser) {
		t.Fatalf("duplicate username CreateUser() = %v, want ErrDuplicateUser", err)
	}
	if cnt, err := st.CountUsers(ctx); err != nil || cnt != 1 {
		t.Fatalf("CountUsers() = %d, err=%v; want 1", cnt, err)
	}
	if gotU, err := st.GetUserByUsername(ctx, "contract_alice"); err != nil || gotU.ID != u1.ID {
		t.Fatalf("GetUserByUsername() = %+v, err=%v", gotU, err)
	}
	if gotU, err := st.GetUserByID(ctx, u1.ID); err != nil || gotU.Username != u1.Username {
		t.Fatalf("GetUserByID() = %+v, err=%v", gotU, err)
	}

	// 4. Agents & three-platform Devices (including HarmonyOS fields & alias preservation)
	ag := protocol.AgentInfo{
		ID:          "agent_ha_1",
		WorkspaceID: protocol.DefaultWorkspaceID,
		Name:        "HA Node 1",
		Host:        "10.0.1.15",
		OS:          "linux",
		Arch:        "amd64",
		Version:     "0.2.0",
		Embedded:    false,
		LastSeenAt:  1700001005000,
	}
	if err := st.UpsertAgent(ctx, ag); err != nil {
		t.Fatalf("UpsertAgent: %v", err)
	}
	if agents, err := st.ListAgents(ctx, protocol.DefaultWorkspaceID); err != nil || len(agents) != 1 || agents[0].Host != "10.0.1.15" {
		t.Fatalf("ListAgents() = %+v, err=%v", agents, err)
	}

	harmonyDev := protocol.DeviceSnapshot{
		Serial:         "HMW_MATE60_NEXT_01",
		WorkspaceID:    protocol.DefaultWorkspaceID,
		AgentID:        "agent_ha_1",
		Alias:          "鸿蒙回归主力机",
		Platform:       protocol.PlatformHarmonyOS,
		ConnectionType: "usb",
		WDAURL:         "",
		Brand:          "HUAWEI",
		Model:          "ALN-AL00",
		AndroidVersion: "",
		OSVersion:      "HarmonyOS NEXT 5.0.0",
		SDKInt:         0,
		ABI:            "arm64-v8a",
		Width:          1260,
		Height:         2720,
		Battery:        88,
		State:          protocol.DeviceStateBusy,
		LastOnlineAt:   1700001010000,
	}
	if err := st.UpsertDevice(ctx, harmonyDev); err != nil {
		t.Fatalf("UpsertDevice(harmony): %v", err)
	}
	// Refresh battery with empty Alias -> must preserve "鸿蒙回归主力机"
	harmonyRefresh := harmonyDev
	harmonyRefresh.Alias = ""
	harmonyRefresh.Battery = 95
	if err := st.UpsertDevice(ctx, harmonyRefresh); err != nil {
		t.Fatalf("UpsertDevice(refresh): %v", err)
	}
	devs, err := st.ListDevices(ctx, protocol.DefaultWorkspaceID)
	if err != nil || len(devs) != 1 {
		t.Fatalf("ListDevices() = %+v, err=%v", devs, err)
	}
	if devs[0].Alias != "鸿蒙回归主力机" || devs[0].Platform != protocol.PlatformHarmonyOS || devs[0].OSVersion != "HarmonyOS NEXT 5.0.0" || devs[0].Battery != 95 || devs[0].State != protocol.DeviceStateOffline {
		t.Fatalf("unexpected persisted HarmonyOS device: %+v", devs[0])
	}
	if err := st.UpdateDeviceAlias(ctx, protocol.DefaultWorkspaceID, harmonyDev.Serial, "鸿蒙NEXT-A"); err != nil {
		t.Fatalf("UpdateDeviceAlias: %v", err)
	}
	if err := st.UpdateDeviceAlias(ctx, "ws_other", harmonyDev.Serial, "Hijack"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-workspace UpdateDeviceAlias = %v, want ErrNotFound", err)
	}

	// 5. Projects, Elements, TestCases, TestSuites, Multi-Tenant Conflict Guard, and Cascade Delete
	proj := protocol.Project{
		ID:          "proj_ha_suite",
		WorkspaceID: protocol.DefaultWorkspaceID,
		Name:        "高可用核心回归工程",
		Description: "跨端核心链路",
		Variables:   map[string]string{"ENV": "staging", "APP_BUNDLE": "com.aerotest.demo"},
		PopupWatchers: []protocol.PopupWatcherRule{
			{ID: "pw_allow", Name: "系统权限允许", MatchText: "允许", Enabled: true},
		},
		CreatedAt: 1700001020000,
		UpdatedAt: 1700001020000,
	}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	proj.Archived = true
	proj.Variables["ENV"] = "prod"
	if err := st.UpdateProject(ctx, proj); err != nil {
		t.Fatalf("UpdateProject: %v", err)
	}
	gotProj, err := st.GetProject(ctx, protocol.DefaultWorkspaceID, proj.ID)
	if err != nil || !gotProj.Archived || gotProj.Variables["ENV"] != "prod" || len(gotProj.PopupWatchers) != 1 {
		t.Fatalf("GetProject() = %+v, err=%v", gotProj, err)
	}

	el := protocol.SavedElement{
		ID:          "el_ha_1",
		WorkspaceID: protocol.DefaultWorkspaceID,
		ProjectID:   proj.ID,
		Name:        "提交按钮",
		Platform:    protocol.PlatformHarmonyOS,
		Strategy:    protocol.LocatorSemantic,
		Selector:    "btn_submit",
		Semantic:    protocol.SemanticTarget{ResourceID: "id/btn_submit", Text: "提交"},
	}
	if err := st.UpsertElement(ctx, el); err != nil {
		t.Fatalf("UpsertElement: %v", err)
	}
	// Cross-tenant UpsertElement on same ID must return ErrNotFound!
	crossEl := el
	crossEl.WorkspaceID = "ws_attacker"
	crossEl.Name = "Tampered"
	if err := st.UpsertElement(ctx, crossEl); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-workspace UpsertElement = %v, want ErrNotFound", err)
	}

	tc := protocol.TestCase{
		ID:          "tc_ha_1",
		WorkspaceID: protocol.DefaultWorkspaceID,
		ProjectID:   proj.ID,
		Name:        "登录冒烟",
		Platform:    protocol.PlatformHarmonyOS,
		Folder:      "核心/认证",
		Priority:    "P0",
		Tags:        []string{"smoke", "harmony"},
		Steps: []protocol.TestStep{
			{ID: "st_1", Order: 1, Name: "Click Submit", Type: protocol.StepTap, Strategy: protocol.LocatorID, Selector: "btn_submit"},
		},
	}
	if err := st.CreateOrUpdateTestCase(ctx, tc); err != nil {
		t.Fatalf("CreateOrUpdateTestCase: %v", err)
	}
	crossTC := tc
	crossTC.WorkspaceID = "ws_attacker"
	if err := st.CreateOrUpdateTestCase(ctx, crossTC); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-workspace CreateOrUpdateTestCase = %v, want ErrNotFound", err)
	}

	suite := protocol.TestSuite{
		ID:           "suite_ha_1",
		WorkspaceID:  protocol.DefaultWorkspaceID,
		ProjectID:    proj.ID,
		Name:         "每日构建回归套件",
		CaseIDs:      []string{tc.ID},
		WebhookToken: "whk_secret_123",
	}
	if err := st.CreateOrUpdateTestSuite(ctx, suite); err != nil {
		t.Fatalf("CreateOrUpdateTestSuite: %v", err)
	}
	// Update suite with empty WebhookToken -> existing token must be preserved
	suiteUpdate := suite
	suiteUpdate.Name = "每日构建回归套件 v2"
	suiteUpdate.WebhookToken = ""
	if err := st.CreateOrUpdateTestSuite(ctx, suiteUpdate); err != nil {
		t.Fatalf("CreateOrUpdateTestSuite(update): %v", err)
	}
	gotSuiteGlobal, err := st.GetTestSuiteByIDGlobal(ctx, suite.ID)
	if err != nil || gotSuiteGlobal.WebhookToken != "whk_secret_123" || gotSuiteGlobal.Name != "每日构建回归套件 v2" {
		t.Fatalf("GetTestSuiteByIDGlobal() = %+v, err=%v", gotSuiteGlobal, err)
	}
	crossSuite := suite
	crossSuite.WorkspaceID = "ws_attacker"
	if err := st.CreateOrUpdateTestSuite(ctx, crossSuite); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-workspace CreateOrUpdateTestSuite = %v, want ErrNotFound", err)
	}

	// TestRun & TestSuiteRun lifecycle
	tr := protocol.TestRun{
		ID:           "run_ha_1",
		WorkspaceID:  protocol.DefaultWorkspaceID,
		ProjectID:    proj.ID,
		CaseID:       tc.ID,
		CaseName:     tc.Name,
		DeviceSerial: harmonyDev.Serial,
		Status:       protocol.TestRunStatusRunning,
		TotalSteps:   1,
		StartedAt:    1700001050000,
	}
	if err := st.CreateTestRun(ctx, tr); err != nil {
		t.Fatalf("CreateTestRun: %v", err)
	}
	tr.Status = protocol.TestRunStatusPassed
	tr.PassedSteps = 1
	tr.FinishedAt = 1700001051000
	if err := st.UpdateTestRun(ctx, tr); err != nil {
		t.Fatalf("UpdateTestRun: %v", err)
	}
	if gotRun, err := st.GetTestRun(ctx, protocol.DefaultWorkspaceID, tr.ID); err != nil || gotRun.Status != protocol.TestRunStatusPassed {
		t.Fatalf("GetTestRun() = %+v, err=%v", gotRun, err)
	}

	sr := protocol.TestSuiteRun{
		ID:            "srun_ha_1",
		WorkspaceID:   protocol.DefaultWorkspaceID,
		ProjectID:     proj.ID,
		SuiteID:       suite.ID,
		SuiteName:     suiteUpdate.Name,
		TriggerSource: "webhook",
		DeviceSerials: []string{harmonyDev.Serial},
		Status:        protocol.TestRunStatusRunning,
		TotalRuns:     1,
		StartedAt:     1700001050000,
	}
	if err := st.CreateTestSuiteRun(ctx, sr); err != nil {
		t.Fatalf("CreateTestSuiteRun: %v", err)
	}
	sr.Status = protocol.TestRunStatusPassed
	sr.PassedRuns = 1
	sr.RunIDs = []string{tr.ID}
	sr.FinishedAt = 1700001052000
	if err := st.UpdateTestSuiteRun(ctx, sr); err != nil {
		t.Fatalf("UpdateTestSuiteRun: %v", err)
	}
	if gotSR, err := st.GetTestSuiteRun(ctx, protocol.DefaultWorkspaceID, sr.ID); err != nil || len(gotSR.RunIDs) != 1 || gotSR.Status != protocol.TestRunStatusPassed {
		t.Fatalf("GetTestSuiteRun() = %+v, err=%v", gotSR, err)
	}
	if srList, err := st.ListTestSuiteRuns(ctx, protocol.DefaultWorkspaceID, proj.ID, suite.ID, 10); err != nil || len(srList) != 1 {
		t.Fatalf("ListTestSuiteRuns() = %+v, err=%v", srList, err)
	}

	// Cascade DeleteProject must delete project + its elements, test_cases, and test_suites
	if err := st.DeleteProject(ctx, protocol.DefaultWorkspaceID, proj.ID); err != nil {
		t.Fatalf("DeleteProject: %v", err)
	}
	if _, err := st.GetElement(ctx, protocol.DefaultWorkspaceID, el.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected element cascade-deleted, got %v", err)
	}
	if _, err := st.GetTestCase(ctx, protocol.DefaultWorkspaceID, tc.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected test case cascade-deleted, got %v", err)
	}
	if _, err := st.GetTestSuite(ctx, protocol.DefaultWorkspaceID, suite.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected test suite cascade-deleted, got %v", err)
	}

	// 6. Enterprise Workspaces, Members, Quota, Approvals & Audit Logs
	ws := WorkspaceRecord{
		WorkspaceInfo: protocol.WorkspaceInfo{
			ID:                "ws_ha_enterprise",
			Name:              "企业高可用工作区",
			Plan:              protocol.WorkspacePlanEnterprise,
			MaxConcurrentRuns: 8,
			MonthlyAICredits:  2,
		},
		RequireBorrowApproval: true,
	}
	if err := st.CreateWorkspace(ctx, ws); err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	if err := st.CreateWorkspace(ctx, ws); !errors.Is(err, ErrDuplicateWorkspace) {
		t.Fatalf("duplicate CreateWorkspace = %v, want ErrDuplicateWorkspace", err)
	}
	if _, err := st.ConsumeWorkspaceAICredit(ctx, ws.ID, 2); err != nil {
		t.Fatalf("ConsumeWorkspaceAICredit(2): %v", err)
	}
	if _, err := st.ConsumeWorkspaceAICredit(ctx, ws.ID, 1); !errors.Is(err, ErrAIQuotaExceeded) {
		t.Fatalf("ConsumeWorkspaceAICredit(exceeded) = %v, want ErrAIQuotaExceeded", err)
	}
	if updatedWS, err := st.AddWorkspaceDeviceSeconds(ctx, ws.ID, 125); err != nil || updatedWS.UsedDeviceMinutes != 3 {
		t.Fatalf("AddWorkspaceDeviceSeconds() = %+v, err=%v", updatedWS, err)
	}
	if err := st.UpsertWorkspaceMember(ctx, protocol.WorkspaceMember{
		WorkspaceID: ws.ID,
		UserID:      u1.ID,
		Username:    u1.Username,
		Role:        protocol.RoleWorkspaceAdmin,
	}); err != nil {
		t.Fatalf("UpsertWorkspaceMember: %v", err)
	}
	if uws, err := st.ListUserWorkspaces(ctx, u1.ID); err != nil || len(uws) != 1 || uws[0].ID != ws.ID {
		t.Fatalf("ListUserWorkspaces() = %+v, err=%v", uws, err)
	}

	apr := protocol.DeviceApproval{
		ID:              "apr_ha_1",
		WorkspaceID:     ws.ID,
		Serial:          harmonyDev.Serial,
		RequesterUserID: u1.ID,
		RequesterName:   u1.Username,
		Reason:          "HA regression",
		DurationMinutes: 15,
		CreatedAt:       1700002000000,
	}
	if err := st.CreateDeviceApproval(ctx, apr); err != nil {
		t.Fatalf("CreateDeviceApproval: %v", err)
	}
	if _, err := st.ReviewDeviceApproval(ctx, ws.ID, apr.ID, protocol.ApprovalStatusApproved, "admin", 1700002005000, 1700002905000); err != nil {
		t.Fatalf("ReviewDeviceApproval: %v", err)
	}
	if activeApr, err := st.GetActiveDeviceApproval(ctx, ws.ID, harmonyDev.Serial, u1.ID, 1700002100000); err != nil || activeApr.ID != apr.ID {
		t.Fatalf("GetActiveDeviceApproval() = %+v, err=%v", activeApr, err)
	}

	if err := st.AppendAuditLog(ctx, protocol.AuditLogEntry{
		ID:          "aud_ha_1",
		WorkspaceID: ws.ID,
		ActorUserID: u1.ID,
		ActorName:   u1.Username,
		ActorRole:   string(protocol.RoleWorkspaceAdmin),
		Action:      "ha.verify",
		TargetType:  "workspace",
		TargetID:    ws.ID,
		Detail:      "verified contract",
		RemoteIP:    "10.0.0.1",
	}); err != nil {
		t.Fatalf("AppendAuditLog: %v", err)
	}
	if logs, err := st.ListAuditLogs(ctx, ws.ID, "ha.verify", 10); err != nil || len(logs) != 1 {
		t.Fatalf("ListAuditLogs() = %+v, err=%v", logs, err)
	}

	// 7. v0.3.0 Workspace DefaultEntryMode, Outbound MCP Profile, External MCP Connectors & Installed Plugins
	if defWS.DefaultEntryMode != protocol.EntryModeWorkbench {
		t.Fatalf("default workspace DefaultEntryMode = %q, want %q", defWS.DefaultEntryMode, protocol.EntryModeWorkbench)
	}
	updatedEntryWS, err := st.SetWorkspaceDefaultEntryMode(ctx, ws.ID, "  AUTOMATION ")
	if err != nil || updatedEntryWS.DefaultEntryMode != protocol.EntryModeAutomation {
		t.Fatalf("SetWorkspaceDefaultEntryMode() = %+v, err=%v", updatedEntryWS, err)
	}
	if _, err := st.SetWorkspaceDefaultEntryMode(ctx, "ws_missing_v030", protocol.EntryModeHub); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SetWorkspaceDefaultEntryMode(missing) = %v, want ErrNotFound", err)
	}

	unconfProfile, err := st.GetMCPOutboundProfile(ctx, ws.ID)
	if err != nil || unconfProfile.Mode != protocol.MCPProfileStandard || !unconfProfile.ExposePluginTools || unconfProfile.UpdatedAt != 0 {
		t.Fatalf("GetMCPOutboundProfile(default fallback) = %+v, err=%v", unconfProfile, err)
	}
	if err := st.UpsertMCPOutboundProfile(ctx, protocol.MCPOutboundProfile{
		WorkspaceID:       ws.ID,
		Mode:              protocol.MCPProfileCustom,
		AllowedTools:      []string{"list_devices", "dump_ui"},
		ExposePluginTools: false,
		UpdatedAt:         1700003000000,
	}); err != nil {
		t.Fatalf("UpsertMCPOutboundProfile: %v", err)
	}
	savedProfile, err := st.GetMCPOutboundProfile(ctx, ws.ID)
	if err != nil || savedProfile.Mode != protocol.MCPProfileCustom || savedProfile.ExposePluginTools || len(savedProfile.AllowedTools) != 2 {
		t.Fatalf("GetMCPOutboundProfile(saved) = %+v, err=%v", savedProfile, err)
	}

	if emptyConns, err := st.ListExternalMCPConnectors(ctx, ws.ID); err != nil || emptyConns == nil || len(emptyConns) != 0 {
		t.Fatalf("ListExternalMCPConnectors(empty) = %#v, err=%v", emptyConns, err)
	}
	extConn := protocol.ExternalMCPConnector{
		ID:          "conn_ha_1",
		WorkspaceID: ws.ID,
		Name:        "HA Jira MCP",
		Enabled:     true,
		Transport:   protocol.ExternalMCPTransportHTTP,
		EndpointURL: "https://mcp.ha.internal/sse",
		TimeoutMs:   10000,
		CreatedAt:   1700003100000,
		UpdatedAt:   1700003100000,
	}
	if err := st.UpsertExternalMCPConnector(ctx, extConn); err != nil {
		t.Fatalf("UpsertExternalMCPConnector: %v", err)
	}
	if gotConn, err := st.GetExternalMCPConnector(ctx, ws.ID, extConn.ID); err != nil || gotConn.Name != extConn.Name {
		t.Fatalf("GetExternalMCPConnector() = %+v, err=%v", gotConn, err)
	}
	if conns, err := st.ListExternalMCPConnectors(ctx, ws.ID); err != nil || len(conns) != 1 {
		t.Fatalf("ListExternalMCPConnectors() = %+v, err=%v", conns, err)
	}
	if err := st.DeleteExternalMCPConnector(ctx, ws.ID, extConn.ID); err != nil {
		t.Fatalf("DeleteExternalMCPConnector: %v", err)
	}
	if err := st.DeleteExternalMCPConnector(ctx, ws.ID, extConn.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteExternalMCPConnector(already deleted) = %v, want ErrNotFound", err)
	}

	if emptyPlugins, err := st.ListInstalledPlugins(ctx, ws.ID); err != nil || emptyPlugins == nil || len(emptyPlugins) != 0 {
		t.Fatalf("ListInstalledPlugins(empty) = %#v, err=%v", emptyPlugins, err)
	}
	instPlugin := protocol.InstalledPluginRecord{
		WorkspaceID: ws.ID,
		PluginID:    "crash-triage",
		Source:      "store",
		Enabled:     true,
		Manifest: protocol.PluginManifest{
			ID:          "crash-triage",
			Name:        "Crash Triage",
			Version:     "0.3.0",
			Kind:        protocol.PluginKindPresetSkill,
			Enabled:     true,
			ExposeToMCP: true,
		},
		InstalledAt: 1700003200000,
		UpdatedAt:   1700003200000,
	}
	if err := st.UpsertInstalledPlugin(ctx, instPlugin); err != nil {
		t.Fatalf("UpsertInstalledPlugin: %v", err)
	}
	if gotPlugin, err := st.GetInstalledPlugin(ctx, ws.ID, instPlugin.PluginID); err != nil || gotPlugin.Manifest.Name != "Crash Triage" {
		t.Fatalf("GetInstalledPlugin() = %+v, err=%v", gotPlugin, err)
	}
	if plugins, err := st.ListInstalledPlugins(ctx, ws.ID); err != nil || len(plugins) != 1 {
		t.Fatalf("ListInstalledPlugins() = %+v, err=%v", plugins, err)
	}
	if err := st.DeleteInstalledPlugin(ctx, ws.ID, instPlugin.PluginID); err != nil {
		t.Fatalf("DeleteInstalledPlugin: %v", err)
	}
	if err := st.DeleteInstalledPlugin(ctx, ws.ID, instPlugin.PluginID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteInstalledPlugin(already deleted) = %v, want ErrNotFound", err)
	}
}
