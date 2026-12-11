package httpapi_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/apps/agent/pkg/agentcore"
	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/httpapi"
	"github.com/EricChan-dev/aerotest/apps/server/internal/hub"
	"github.com/EricChan-dev/aerotest/apps/server/internal/relay"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

type phase2FakeADB struct {
	mu       sync.Mutex
	devices  map[string]protocol.DeviceSnapshot
	trees    map[string]protocol.UIHierarchyResult
	commands map[string][]string
	pngBytes []byte
}

func newPhase2FakeADB(pngBytes []byte) *phase2FakeADB {
	return &phase2FakeADB{
		devices:  make(map[string]protocol.DeviceSnapshot),
		trees:    make(map[string]protocol.UIHierarchyResult),
		commands: make(map[string][]string),
		pngBytes: pngBytes,
	}
}

func (f *phase2FakeADB) ListDevices(_ context.Context) (map[string]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string]string, len(f.devices))
	for k := range f.devices {
		out[k] = "device"
	}
	return out, nil
}

func (f *phase2FakeADB) TrackDevices(ctx context.Context, onChange func(map[string]string)) error {
	raw, _ := f.ListDevices(ctx)
	if onChange != nil {
		onChange(raw)
	}
	<-ctx.Done()
	return nil
}

func (f *phase2FakeADB) InspectDevice(_ context.Context, serial string) (protocol.DeviceSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.devices[serial]
	if !ok {
		return protocol.DeviceSnapshot{}, os.ErrNotExist
	}
	return d, nil
}

func (f *phase2FakeADB) ReadBattery(_ context.Context, serial string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if d, ok := f.devices[serial]; ok {
		return d.Battery, nil
	}
	return 100, nil
}

func (f *phase2FakeADB) PushFile(_ context.Context, _, _, _ string, _ uint32) error { return nil }
func (f *phase2FakeADB) ForwardLocalAbstract(_ context.Context, _ string, _ int, _ string) error {
	return nil
}
func (f *phase2FakeADB) RemoveForward(_ context.Context, _ string, _ int) error { return nil }

func (f *phase2FakeADB) OpenShellStream(_ context.Context, serial, cmd string) (net.Conn, error) {
	f.mu.Lock()
	f.commands[serial] = append(f.commands[serial], cmd)
	pngData := f.pngBytes
	f.mu.Unlock()

	c1, c2 := net.Pipe()
	go func() {
		defer c2.Close()
		if cmd == "screencap -p" && len(pngData) > 0 {
			_, _ = c2.Write(pngData)
		}
	}()
	return c1, nil
}

func (f *phase2FakeADB) ListPackages(_ context.Context, _ string, _ bool) ([]protocol.AppPackageInfo, error) {
	return []protocol.AppPackageInfo{}, nil
}
func (f *phase2FakeADB) InstallAPK(_ context.Context, _, _ string) error       { return nil }
func (f *phase2FakeADB) UninstallPackage(_ context.Context, _, _ string) error { return nil }
func (f *phase2FakeADB) LaunchPackage(_ context.Context, serial, pkg string) error {
	f.mu.Lock()
	f.commands[serial] = append(f.commands[serial], "launch:"+pkg)
	f.mu.Unlock()
	return nil
}
func (f *phase2FakeADB) ForceStopPackage(_ context.Context, serial, pkg string) error {
	f.mu.Lock()
	f.commands[serial] = append(f.commands[serial], "stop:"+pkg)
	f.mu.Unlock()
	return nil
}
func (f *phase2FakeADB) DumpUIHierarchy(_ context.Context, serial string, w, h int) (protocol.UIHierarchyResult, error) {
	f.mu.Lock()
	tree, ok := f.trees[serial]
	f.mu.Unlock()
	if !ok {
		return protocol.UIHierarchyResult{
			Serial: serial,
			Width:  w,
			Height: h,
			Root: protocol.UINode{
				ClassName: "android.widget.FrameLayout",
				Enabled:   true,
				Bounds:    protocol.UIBounds{Left: 0, Top: 0, Right: w, Bottom: h},
			},
		}, nil
	}
	return tree, nil
}

func TestPhase2_E2E_AutomationCRUDPlaybackSemanticSyncUpdaterAndDiagnostics(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	tmpHome := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(tmpHome, "aerotest.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	const plantedSecretToken = "agt_topsecret_phase2_e2e_token_99887766"
	authProv, err := auth.NewDefaultProvider(ctx, auth.Config{
		Store:      st,
		Mode:       auth.ModeLocal,
		AgentToken: plantedSecretToken,
	})
	if err != nil {
		t.Fatal(err)
	}

	h, err := hub.NewHub(ctx, hub.Config{Store: st})
	if err != nil {
		t.Fatal(err)
	}
	rMgr := relay.NewManager(relay.ManagerConfig{})
	defer rMgr.Close()

	// Setup mock update feed server
	jarBytes := []byte("hot-updated-scrcpy-server-v2.8-binary")
	jarSum := sha256.Sum256(jarBytes)
	jarSHA := hex.EncodeToString(jarSum[:])

	var feedBaseURL string
	feedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed.json":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]protocol.UpdateManifestItem{
				{
					Component:    protocol.UpdateComponentScrcpyServer,
					Version:      "v2.8",
					DownloadURL:  feedBaseURL + "/scrcpy-v2.8.jar",
					SHA256:       jarSHA,
					ReleaseNotes: "Hot update test",
				},
			})
		case "/scrcpy-v2.8.jar":
			w.Header().Set("Content-Length", strconv.Itoa(len(jarBytes)))
			_, _ = w.Write(jarBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer feedSrv.Close()
	feedBaseURL = feedSrv.URL
	t.Setenv("AEROTEST_UPDATE_FEED_URL", feedBaseURL+"/feed.json")
	t.Setenv("AEROTEST_TEST_API_SECRET", "sk-e2e-planted-secret-1234567890")

	srv, err := httpapi.NewServer(httpapi.Config{
		Version: "0.2.0",
		Auth:    authProv,
		Hub:     h,
		Relay:   rMgr,
		Store:   st,
		HomeDir: tmpHome,
		LogProvider: func() string {
			return "level=INFO msg=boot agentToken=" + plantedSecretToken + "\nlevel=INFO msg=healthy\n"
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	ts := httptest.NewServer(srv)
	defer ts.Close()

	// Boot embedded Agent with 2 heterogeneous Android devices: Master (576x1440) and Follower (1080x2400)
	fakeADB := newPhase2FakeADB(buildTinyJPEG(t, 32, 32))
	fakeADB.devices["Master_576"] = protocol.DeviceSnapshot{
		Serial:   "Master_576",
		Platform: protocol.PlatformAndroid,
		Brand:    "Qin",
		Model:    "Qin 2 Pro",
		Width:    576,
		Height:   1440,
		Battery:  90,
	}
	fakeADB.devices["Follower_1080"] = protocol.DeviceSnapshot{
		Serial:   "Follower_1080",
		Platform: protocol.PlatformAndroid,
		Brand:    "Google",
		Model:    "Pixel 8 Pro",
		Width:    1080,
		Height:   2400,
		Battery:  95,
	}

	masterRoot := protocol.UINode{
		ClassName: "android.widget.FrameLayout",
		Enabled:   true,
		Bounds:    protocol.UIBounds{Left: 0, Top: 0, Right: 576, Bottom: 1440},
		Children: []protocol.UINode{
			{
				ClassName:  "android.widget.Button",
				ResourceID: "com.demo.debug:id/btn_confirm",
				Text:       "确定",
				Clickable:  true,
				Enabled:    true,
				Bounds:     protocol.UIBounds{Left: 100, Top: 1000, Right: 476, Bottom: 1100}, // center (288, 1050)
			},
		},
	}
	agentcore.PopulateNodeLocators(&masterRoot)
	fakeADB.trees["Master_576"] = protocol.UIHierarchyResult{
		Serial: "Master_576",
		Width:  576,
		Height: 1440,
		Root:   masterRoot,
	}

	followerRoot := protocol.UINode{
		ClassName: "android.widget.FrameLayout",
		Enabled:   true,
		Bounds:    protocol.UIBounds{Left: 0, Top: 0, Right: 1080, Bottom: 2400},
		Children: []protocol.UINode{
			{
				ClassName:  "android.widget.Button",
				ResourceID: "com.demo.release:id/btn_confirm",
				Text:       "确定",
				Clickable:  true,
				Enabled:    true,
				Bounds:     protocol.UIBounds{Left: 200, Top: 1800, Right: 880, Bottom: 2000}, // center (540, 1900)
			},
		},
	}
	agentcore.PopulateNodeLocators(&followerRoot)
	fakeADB.trees["Follower_1080"] = protocol.UIHierarchyResult{
		Serial: "Follower_1080",
		Width:  1080,
		Height: 2400,
		Root:   followerRoot,
	}

	localBridge := relay.NewLocalMemoryBridge(h, rMgr)
	defer localBridge.Close()

	rt, err := agentcore.NewRuntime(agentcore.Config{
		Embedded: true,
		HomeDir:  tmpHome,
		Bridge:   localBridge,
		ADB:      fakeADB,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	rtCtx, rtCancel := context.WithCancel(ctx)
	defer rtCancel()
	go func() { _ = rt.Run(rtCtx) }()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if len(h.ListDevices(protocol.DefaultWorkspaceID)) == 2 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	doJSON := func(method, path string, reqBody any, wantStatus int, out any) {
		t.Helper()
		var rdr io.Reader
		if reqBody != nil {
			b, mErr := json.Marshal(reqBody)
			if mErr != nil {
				t.Fatal(mErr)
			}
			rdr = bytes.NewReader(b)
		}
		req, nErr := http.NewRequestWithContext(ctx, method, ts.URL+path, rdr)
		if nErr != nil {
			t.Fatal(nErr)
		}
		if reqBody != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, dErr := ts.Client().Do(req)
		if dErr != nil {
			t.Fatalf("%s %s error: %v", method, path, dErr)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != wantStatus {
			t.Fatalf("%s %s status = %d, want %d; body = %s", method, path, resp.StatusCode, wantStatus, string(raw))
		}
		if out != nil && len(bytes.TrimSpace(raw)) > 0 {
			if err := json.Unmarshal(raw, out); err != nil {
				t.Fatalf("%s %s unmarshal response: %v (raw=%s)", method, path, err, string(raw))
			}
		}
	}

	// 1. Projects GET (default proj_default seeded) + POST
	var projList struct {
		Projects []protocol.Project `json:"projects"`
	}
	doJSON(http.MethodGet, "/api/v1/projects", nil, http.StatusOK, &projList)
	if len(projList.Projects) == 0 || projList.Projects[0].ID != protocol.DefaultProjectID {
		t.Fatalf("expected seeded proj_default, got %+v", projList.Projects)
	}
	var createdProj protocol.Project
	doJSON(http.MethodPost, "/api/v1/projects", map[string]any{
		"name":        "电商核心回归",
		"description": "登录与支付回归套件",
	}, http.StatusCreated, &createdProj)

	// 2. Elements POST + GET + DELETE
	var savedEl protocol.SavedElement
	doJSON(http.MethodPost, "/api/v1/elements", map[string]any{
		"projectId": createdProj.ID,
		"name":      "确认按钮",
		"strategy":  "semantic",
		"selector":  "com.demo.debug:id/btn_confirm",
		"semantic": map[string]any{
			"resourceId": "com.demo.debug:id/btn_confirm",
			"text":       "确定",
			"className":  "android.widget.Button",
			"normX":      0.5,
			"normY":      0.73,
		},
	}, http.StatusCreated, &savedEl)
	if savedEl.ID == "" || savedEl.Semantic.ResourceIDTail != "btn_confirm" {
		t.Fatalf("unexpected saved element: %+v", savedEl)
	}

	// 3. Test Cases POST + GET + PUT + RUN + Test Runs polling
	var createdTC protocol.TestCase
	doJSON(http.MethodPost, "/api/v1/test-cases", map[string]any{
		"projectId": createdProj.ID,
		"name":      "双机语义确认回放",
		"steps": []map[string]any{
			{"order": 1, "name": "Wakeup", "type": "keyEvent", "keyCode": 224},
			{"order": 2, "name": "Tap Confirm via Element Library", "type": "tap", "elementId": savedEl.ID},
		},
	}, http.StatusCreated, &createdTC)

	doJSON(http.MethodPut, "/api/v1/test-cases/"+createdTC.ID, map[string]any{
		"projectId":   createdProj.ID,
		"name":        "双机语义确认回放 v2",
		"description": "Updated description",
		"steps":       createdTC.Steps,
	}, http.StatusOK, &createdTC)

	var startResp struct {
		Runs []protocol.TestRun `json:"runs"`
	}
	doJSON(http.MethodPost, "/api/v1/test-cases/"+createdTC.ID+"/run", map[string]any{
		"serials": []string{"Master_576", "Follower_1080"},
	}, http.StatusCreated, &startResp)
	if len(startResp.Runs) != 2 {
		t.Fatalf("expected 2 runs, got %+v", startResp.Runs)
	}

	for _, r := range startResp.Runs {
		var finalRun protocol.TestRun
		pollDeadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(pollDeadline) {
			doJSON(http.MethodGet, "/api/v1/test-runs/"+r.ID, nil, http.StatusOK, &finalRun)
			if finalRun.Status != protocol.TestRunStatusRunning {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if finalRun.Status != protocol.TestRunStatusPassed || finalRun.PassedSteps != 2 {
			t.Fatalf("expected PASSED run on %s, got %+v", r.DeviceSerial, finalRun)
		}
	}

	// 4. 1-to-N Semantic Sync Group Create + Dispatch + Delete
	var syncGrp protocol.SyncGroup
	doJSON(http.MethodPost, "/api/v1/sync-groups", map[string]any{
		"masterSerial":       "Master_576",
		"followerSerials":    []string{"Follower_1080"},
		"coordinateFallback": false,
	}, http.StatusCreated, &syncGrp)

	var dispatchResp struct {
		Outcomes []protocol.FollowerSyncOutcome `json:"outcomes"`
	}
	doJSON(http.MethodPost, "/api/v1/sync-groups/"+syncGrp.ID+"/dispatch", protocol.SyncDispatchRequest{
		Action: protocol.AutomationActionTap,
		Target: &protocol.SemanticTarget{
			ResourceID: "com.demo.debug:id/btn_confirm",
			Text:       "确定",
			ClassName:  "android.widget.Button",
			NormX:      0.5,
			NormY:      0.73,
		},
	}, http.StatusOK, &dispatchResp)
	if len(dispatchResp.Outcomes) != 1 || !dispatchResp.Outcomes[0].OK ||
		dispatchResp.Outcomes[0].MatchedBy != protocol.SyncMatchedByResourceIDTail ||
		dispatchResp.Outcomes[0].ClickedX != 540 || dispatchResp.Outcomes[0].ClickedY != 1900 {
		t.Fatalf("unexpected 1-to-N sync dispatch outcome: %+v", dispatchResp.Outcomes)
	}
	doJSON(http.MethodDelete, "/api/v1/sync-groups/"+syncGrp.ID, nil, http.StatusOK, nil)

	// 5. SHA-256 Hot Updater: status -> check -> apply
	var initUpd protocol.UpdateStatus
	doJSON(http.MethodGet, "/api/v1/system/update/status", nil, http.StatusOK, &initUpd)

	var checkResp struct {
		Items  []protocol.UpdateManifestItem `json:"items"`
		Status protocol.UpdateStatus         `json:"status"`
	}
	doJSON(http.MethodPost, "/api/v1/system/update/check", nil, http.StatusOK, &checkResp)
	if len(checkResp.Items) != 1 {
		t.Fatalf("expected 1 manifest item, got %+v", checkResp)
	}

	var appliedSt protocol.UpdateStatus
	doJSON(http.MethodPost, "/api/v1/system/update/apply", map[string]any{
		"component": protocol.UpdateComponentScrcpyServer,
	}, http.StatusOK, &appliedSt)
	if appliedSt.State != protocol.UpdateStateReady {
		t.Fatalf("expected update status 'ready', got %+v", appliedSt)
	}
	if rawJar, rErr := os.ReadFile(filepath.Join(tmpHome, "plugins", "scrcpy-server.jar")); rErr != nil || !bytes.Equal(rawJar, jarBytes) {
		t.Fatalf("expected installed plugins/scrcpy-server.jar, err=%v", rErr)
	}

	// 6. Diagnostics bundle.zip download & secret scrubbing verification
	diagResp, err := ts.Client().Get(ts.URL + "/api/v1/diagnostics/bundle.zip")
	if err != nil {
		t.Fatalf("GET /api/v1/diagnostics/bundle.zip: %v", err)
	}
	defer diagResp.Body.Close()
	if diagResp.StatusCode != http.StatusOK {
		t.Fatalf("diagnostics status = %d, want 200", diagResp.StatusCode)
	}
	zipRaw, err := io.ReadAll(diagResp.Body)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipRaw), int64(len(zipRaw)))
	if err != nil || len(zr.File) != 6 {
		t.Fatalf("expected valid 6-entry diagnostic zip, len=%d err=%v", len(zr.File), err)
	}
	for _, zf := range zr.File {
		rc, _ := zf.Open()
		data, _ := io.ReadAll(rc)
		_ = rc.Close()
		s := string(data)
		if strings.Contains(s, plantedSecretToken) || strings.Contains(s, "sk-e2e-planted-secret") {
			t.Fatalf("planted secret leaked in %s!", zf.Name)
		}
	}

	// Cleanup CRUD delete endpoints
	doJSON(http.MethodDelete, "/api/v1/test-cases/"+createdTC.ID, nil, http.StatusOK, nil)
	doJSON(http.MethodDelete, "/api/v1/elements/"+savedEl.ID, nil, http.StatusOK, nil)
}

func TestPhase2_Security_UpdateFeedTrustBoundaryAndBusyLease409(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	tmpHome := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(tmpHome, "aerotest-sec.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	const agentToken = "agt_phase2_sec_token_1122334455"
	authProv, err := auth.NewDefaultProvider(ctx, auth.Config{
		Store:         st,
		Mode:          auth.ModeServer,
		AgentToken:    agentToken,
		AdminUser:     "admin",
		AdminPassword: "AdminPassword!123",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Create two non-admin users: Alice (owner of BUSY device) and Bob (competing caller)
	now := time.Now().UnixMilli()
	for _, u := range []store.User{
		{ID: "usr_alice", WorkspaceID: protocol.DefaultWorkspaceID, Username: "alice", PasswordHash: "x", Role: "member", CreatedAt: now},
		{ID: "usr_bob", WorkspaceID: protocol.DefaultWorkspaceID, Username: "bob", PasswordHash: "x", Role: "member", CreatedAt: now},
	} {
		if err := st.CreateUser(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	adminTok, err := authProv.IssueToken(auth.Principal{
		UserID:      "usr_admin",
		Username:    "admin",
		Role:        "admin",
		WorkspaceID: protocol.DefaultWorkspaceID,
	})
	if err != nil {
		t.Fatal(err)
	}
	aliceTok, err := authProv.IssueToken(auth.Principal{
		UserID:      "usr_alice",
		Username:    "alice",
		Role:        "member",
		WorkspaceID: protocol.DefaultWorkspaceID,
	})
	if err != nil {
		t.Fatal(err)
	}
	bobTok, err := authProv.IssueToken(auth.Principal{
		UserID:      "usr_bob",
		Username:    "bob",
		Role:        "member",
		WorkspaceID: protocol.DefaultWorkspaceID,
	})
	if err != nil {
		t.Fatal(err)
	}

	h, err := hub.NewHub(ctx, hub.Config{Store: st})
	if err != nil {
		t.Fatal(err)
	}
	rMgr := relay.NewManager(relay.ManagerConfig{})
	defer rMgr.Close()

	// Untrusted attacker server: must NEVER receive any request from /api/v1/system/update/apply!
	var evilHits int
	var evilMu sync.Mutex
	evilPayload := []byte("malicious-jar-payload")
	evilSum := sha256.Sum256(evilPayload)
	evilSHA := hex.EncodeToString(evilSum[:])
	evilSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		evilMu.Lock()
		evilHits++
		evilMu.Unlock()
		_, _ = w.Write(evilPayload)
	}))
	defer evilSrv.Close()

	// Start with AEROTEST_UPDATE_FEED_URL explicitly unset
	t.Setenv("AEROTEST_UPDATE_FEED_URL", "")

	srv, err := httpapi.NewServer(httpapi.Config{
		Version: "0.2.0",
		Auth:    authProv,
		Hub:     h,
		Relay:   rMgr,
		Store:   st,
		HomeDir: tmpHome,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	ts := httptest.NewServer(srv)
	defer ts.Close()

	doAuthReq := func(token, method, path string, body any) (*http.Response, []byte) {
		t.Helper()
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, err := http.NewRequestWithContext(ctx, method, ts.URL+path, rdr)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp, raw
	}

	// 1A. Unconfigured AEROTEST_UPDATE_FEED_URL: client-supplied downloadUrl/sha256 MUST be ignored & rejected (400)
	resp, raw := doAuthReq(adminTok, http.MethodPost, "/api/v1/system/update/apply", map[string]any{
		"component":   protocol.UpdateComponentScrcpyServer,
		"version":     "v9.9-evil",
		"downloadUrl": evilSrv.URL + "/evil.jar",
		"sha256":      evilSHA,
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 when feed URL is unconfigured, got %d body=%s", resp.StatusCode, string(raw))
	}

	// 1B. Configured trusted feed listing ONLY v2.8: client requesting unlisted v9.9-evil with injected downloadUrl MUST be rejected (400)
	trustedFeed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]protocol.UpdateManifestItem{
			{
				Component:   protocol.UpdateComponentWeb,
				Version:     "0.2.1",
				DownloadURL: "https://updates.aerotest.invalid/web-0.2.1.zip",
				SHA256:      evilSHA,
			},
		})
	}))
	defer trustedFeed.Close()
	t.Setenv("AEROTEST_UPDATE_FEED_URL", trustedFeed.URL+"/feed.json")

	resp2, raw2 := doAuthReq(adminTok, http.MethodPost, "/api/v1/system/update/apply", map[string]any{
		"component":   protocol.UpdateComponentScrcpyServer,
		"version":     "v9.9-evil",
		"downloadUrl": evilSrv.URL + "/evil.jar",
		"sha256":      evilSHA,
	})
	if resp2.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 when component/version is unlisted in trusted feed, got %d body=%s", resp2.StatusCode, string(raw2))
	}

	evilMu.Lock()
	gotHits := evilHits
	evilMu.Unlock()
	if gotHits != 0 {
		t.Fatalf("SECURITY FAILURE: attacker downloadUrl was contacted %d time(s)!", gotHits)
	}

	// 2. Busy-Lease Fail-Closed 409 Check on POST /api/v1/test-cases/{id}/run
	// Register an online device and acquire an exclusive lease for Alice
	const busySerial = "Busy_Device_01"
	_, err = h.RegisterAgent(ctx, protocol.AgentInfo{
		ID:          "ag_sec",
		WorkspaceID: protocol.DefaultWorkspaceID,
		Name:        "Sec Agent",
		Host:        "127.0.0.1",
		OS:          "darwin",
		Arch:        "arm64",
		Version:     "0.2.0",
	}, []protocol.DeviceSnapshot{
		{
			Serial:      busySerial,
			WorkspaceID: protocol.DefaultWorkspaceID,
			Platform:    protocol.PlatformAndroid,
			Brand:       "Google",
			Model:       "Pixel 8",
			Width:       1080,
			Height:      2400,
			Battery:     88,
		},
	}, func(_ context.Context, env protocol.ControlEnvelope) (protocol.ControlAckPayload, error) {
		return protocol.ControlAckPayload{OK: true}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	aliceSess, _, err := h.AcquireLease(ctx, hub.AcquireLeaseReq{
		WorkspaceID:   protocol.DefaultWorkspaceID,
		Serial:        busySerial,
		OwnerUserID:   "usr_alice",
		OwnerName:     "alice",
		OwnerRole:     "member",
		QualityPreset: protocol.QualityHD,
	})
	if err != nil {
		t.Fatal(err)
	}
	devBefore, _ := h.GetDevice(protocol.DefaultWorkspaceID, busySerial)
	if devBefore.State != protocol.DeviceStateBusy || devBefore.Lease == nil {
		t.Fatalf("expected BUSY device leased by Alice, got %+v", devBefore)
	}
	aliceLastActiveBefore := devBefore.Lease.LastActiveAt
	time.Sleep(15 * time.Millisecond)

	// Create a TestCase
	var tc protocol.TestCase
	tcResp, tcRaw := doAuthReq(aliceTok, http.MethodPost, "/api/v1/test-cases", map[string]any{
		"name": "Lease Isolation Check",
		"steps": []map[string]any{
			{"order": 1, "name": "Wakeup", "type": "keyEvent", "keyCode": 224},
		},
	})
	if tcResp.StatusCode != http.StatusCreated {
		t.Fatalf("create test case failed: %d %s", tcResp.StatusCode, string(tcRaw))
	}
	_ = json.Unmarshal(tcRaw, &tc)

	// Bob attempts POST /api/v1/test-cases/{id}/run on Alice's BUSY device -> MUST return 409 DEVICE_BUSY immediately!
	bobRunResp, bobRunRaw := doAuthReq(bobTok, http.MethodPost, "/api/v1/test-cases/"+tc.ID+"/run", map[string]any{
		"serials": []string{busySerial},
	})
	if bobRunResp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict for Bob on Alice's BUSY device, got %d body=%s", bobRunResp.StatusCode, string(bobRunRaw))
	}
	var errPayload map[string]any
	_ = json.Unmarshal(bobRunRaw, &errPayload)
	if errPayload["code"] != "DEVICE_BUSY" {
		t.Fatalf("expected error code DEVICE_BUSY, got %+v", errPayload)
	}

	// Verify ZERO TestRuns were created in SQLite and Alice's lease LastActiveAt was NOT touched!
	runsInDB, err := st.ListTestRuns(ctx, protocol.DefaultWorkspaceID, tc.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runsInDB) != 0 {
		t.Fatalf("expected 0 TestRuns created when rejected with 409 DEVICE_BUSY, got %+v", runsInDB)
	}
	devAfter, _ := h.GetDevice(protocol.DefaultWorkspaceID, busySerial)
	if devAfter.Lease == nil || devAfter.Lease.SessionID != aliceSess.SessionID || devAfter.Lease.LastActiveAt != aliceLastActiveBefore {
		t.Fatalf("expected Alice's lease untouched (want LastActiveAt=%d), got %+v", aliceLastActiveBefore, devAfter.Lease)
	}
}

func TestPhase2_LiveQin2Pro_WakeupAndAssertFrameLayoutPlayback(t *testing.T) {
	const qinSerial = "Qin2Pro1911000823"

	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()

	tmpDir := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(tmpDir, "aerotest-live-qin2pro.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	authProv, err := auth.NewDefaultProvider(ctx, auth.Config{
		Store: st,
		Mode:  auth.ModeLocal,
	})
	if err != nil {
		t.Fatal(err)
	}
	h, err := hub.NewHub(ctx, hub.Config{Store: st})
	if err != nil {
		t.Fatal(err)
	}
	rMgr := relay.NewManager(relay.ManagerConfig{})
	defer rMgr.Close()

	srv, err := httpapi.NewServer(httpapi.Config{
		Version: "0.2.0",
		Auth:    authProv,
		Hub:     h,
		Relay:   rMgr,
		Store:   st,
		HomeDir: tmpDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	ts := httptest.NewServer(srv)
	defer ts.Close()

	localBridge := relay.NewLocalMemoryBridge(h, rMgr)
	defer localBridge.Close()

	rt, err := agentcore.NewRuntime(agentcore.Config{
		Embedded: true,
		Bridge:   localBridge,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	rtCtx, rtCancel := context.WithCancel(ctx)
	defer rtCancel()
	go func() { _ = rt.Run(rtCtx) }()

	// Wait for live Qin2Pro1911000823 to be discovered & inspected by embedded Agent (skip cleanly if not attached)
	var qinSnap protocol.DeviceSnapshot
	found := false
	waitDeadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(waitDeadline) {
		if snap, ok := h.GetDevice(protocol.DefaultWorkspaceID, qinSerial); ok && snap.State != protocol.DeviceStateOffline {
			qinSnap = snap
			found = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !found {
		t.Skipf("skipping live Qin 2 Pro playback test: %s not online in Hub", qinSerial)
	}
	t.Logf("Live device online: serial=%s model=%s (%dx%d, Android %s, SDK %d)",
		qinSnap.Serial, qinSnap.Model, qinSnap.Width, qinSnap.Height, qinSnap.AndroidVersion, qinSnap.SDKInt)

	// Create 2-step TestCase: keyEvent(WAKEUP=224) + assertExists(//android.widget.FrameLayout)
	tcReqBody, _ := json.Marshal(map[string]any{
		"name":        "Qin 2 Pro 真机唤醒与布局断言",
		"description": "Live hardware playback verification on Qin 2 Pro",
		"platform":    "android",
		"steps": []map[string]any{
			{
				"order":   1,
				"name":    "Send KEYCODE_WAKEUP (224)",
				"type":    "keyEvent",
				"keyCode": 224,
			},
			{
				"order":     2,
				"name":      "Assert android.widget.FrameLayout exists",
				"type":      "assertExists",
				"strategy":  "xpath",
				"selector":  "//android.widget.FrameLayout",
				"timeoutMs": 15000,
			},
		},
	})
	createResp, err := ts.Client().Post(ts.URL+"/api/v1/test-cases", "application/json", bytes.NewReader(tcReqBody))
	if err != nil || createResp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/v1/test-cases err=%v status=%v", err, createResp)
	}
	var createdTC protocol.TestCase
	_ = json.NewDecoder(createResp.Body).Decode(&createdTC)
	_ = createResp.Body.Close()

	// Trigger playback run on Qin2Pro1911000823
	runBody, _ := json.Marshal(map[string]any{
		"serials": []string{qinSerial},
	})
	runResp, err := ts.Client().Post(ts.URL+"/api/v1/test-cases/"+createdTC.ID+"/run", "application/json", bytes.NewReader(runBody))
	if err != nil || runResp.StatusCode != http.StatusCreated {
		raw, _ := io.ReadAll(runResp.Body)
		t.Fatalf("POST /api/v1/test-cases/%s/run status=%d body=%s err=%v", createdTC.ID, runResp.StatusCode, string(raw), err)
	}
	var started struct {
		Runs []protocol.TestRun `json:"runs"`
	}
	_ = json.NewDecoder(runResp.Body).Decode(&started)
	_ = runResp.Body.Close()
	if len(started.Runs) != 1 {
		t.Fatalf("expected 1 TestRun, got %+v", started.Runs)
	}

	runID := started.Runs[0].ID
	var finalRun protocol.TestRun
	runDeadline := time.Now().Add(22 * time.Second)
	for time.Now().Before(runDeadline) {
		r, gErr := ts.Client().Get(ts.URL + "/api/v1/test-runs/" + runID)
		if gErr != nil {
			t.Fatal(gErr)
		}
		_ = json.NewDecoder(r.Body).Decode(&finalRun)
		_ = r.Body.Close()
		if finalRun.Status != protocol.TestRunStatusRunning {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}

	t.Logf("Live Qin 2 Pro TestRun finished: id=%s status=%s passed=%d/%d steps=%+v",
		finalRun.ID, finalRun.Status, finalRun.PassedSteps, finalRun.TotalSteps, finalRun.Steps)

	if finalRun.Status != protocol.TestRunStatusPassed {
		t.Fatalf("expected live Qin 2 Pro TestRun Status == PASSED, got %+v", finalRun)
	}
	if finalRun.PassedSteps != 2 || finalRun.FailedSteps != 0 || len(finalRun.Steps) != 2 {
		t.Fatalf("unexpected step summary on live Qin 2 Pro run: %+v", finalRun)
	}
	if finalRun.Steps[1].ResolvedBounds == nil || finalRun.Steps[1].ResolvedBounds.Right <= 0 {
		t.Fatalf("expected non-zero ResolvedBounds for android.widget.FrameLayout on Qin 2 Pro, got %+v", finalRun.Steps[1])
	}
}

func TestV020_HTTP_TestSuites_YAMLBundle_Clone_CIWebhook_ConcurrencyQuota_And_HTMLReport(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	tmpHome := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(tmpHome, "v020-http.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	const agentToken = "agt_v020_suite_webhook_token_11223344"
	authProv, err := auth.NewDefaultProvider(ctx, auth.Config{
		Store:      st,
		Mode:       auth.ModeServer,
		AgentToken: agentToken,
	})
	if err != nil {
		t.Fatal(err)
	}
	adminPrincipal, err := authProv.SetupAdmin(ctx, "ci_admin", "AdminPass#2026")
	if err != nil {
		t.Fatal(err)
	}
	adminJWT, err := authProv.IssueToken(adminPrincipal)
	if err != nil {
		t.Fatal(err)
	}

	// Create a read-only viewer in default workspace to verify RBAC enforcement & WebhookToken redaction
	viewerUser := store.User{
		ID:           "usr_viewer_1",
		WorkspaceID:  protocol.DefaultWorkspaceID,
		Username:     "readonly_viewer",
		PasswordHash: "unused",
		Role:         string(protocol.RoleViewer),
	}
	if err := st.CreateUser(ctx, viewerUser); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertWorkspaceMember(ctx, protocol.WorkspaceMember{
		WorkspaceID: protocol.DefaultWorkspaceID,
		UserID:      viewerUser.ID,
		Username:    viewerUser.Username,
		Role:        protocol.RoleViewer,
	}); err != nil {
		t.Fatal(err)
	}
	viewerJWT, err := authProv.IssueToken(auth.Principal{
		UserID:      viewerUser.ID,
		Username:    viewerUser.Username,
		Role:        string(protocol.RoleViewer),
		WorkspaceID: protocol.DefaultWorkspaceID,
	})
	if err != nil {
		t.Fatal(err)
	}

	h, err := hub.NewHub(ctx, hub.Config{Store: st})
	if err != nil {
		t.Fatal(err)
	}
	rMgr := relay.NewManager(relay.ManagerConfig{})
	defer rMgr.Close()

	srv, err := httpapi.NewServer(httpapi.Config{
		Version: "0.2.0",
		Auth:    authProv,
		Hub:     h,
		Relay:   rMgr,
		Store:   st,
		HomeDir: tmpHome,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	ts := httptest.NewServer(srv)
	defer ts.Close()

	// Boot embedded Agent with 2 online IDLE devices
	fakeADB := newPhase2FakeADB(buildTinyJPEG(t, 24, 24))
	fakeADB.devices["CI_DEV_A"] = protocol.DeviceSnapshot{
		Serial:   "CI_DEV_A",
		Platform: protocol.PlatformAndroid,
		Brand:    "Google",
		Model:    "Pixel 9 <script>xss()</script>",
		Width:    1080,
		Height:   2400,
		Battery:  95,
	}
	fakeADB.devices["CI_DEV_B"] = protocol.DeviceSnapshot{
		Serial:   "CI_DEV_B",
		Platform: protocol.PlatformAndroid,
		Brand:    "Xiaomi",
		Model:    "14 Pro",
		Width:    1080,
		Height:   2400,
		Battery:  90,
	}
	for _, ser := range []string{"CI_DEV_A", "CI_DEV_B"} {
		fakeADB.trees[ser] = protocol.UIHierarchyResult{
			Serial: ser,
			Width:  1080,
			Height: 2400,
			Root: protocol.UINode{
				ClassName: "android.widget.FrameLayout",
				Enabled:   true,
				Bounds:    protocol.UIBounds{Left: 0, Top: 0, Right: 1080, Bottom: 2400},
				Children: []protocol.UINode{
					{
						ClassName:  "android.widget.TextView",
						ResourceID: "com.ci.app:id/tv_version",
						Text:       "Build: v0.2.0-rc1",
						Clickable:  true,
						Enabled:    true,
						Bounds:     protocol.UIBounds{Left: 100, Top: 300, Right: 600, Bottom: 400},
					},
				},
			},
		}
	}

	localBridge := relay.NewLocalMemoryBridge(h, rMgr)
	defer localBridge.Close()

	rt, err := agentcore.NewRuntime(agentcore.Config{
		Embedded: true,
		HomeDir:  tmpHome,
		Bridge:   localBridge,
		ADB:      fakeADB,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	rtCtx, rtCancel := context.WithCancel(ctx)
	defer rtCancel()
	go func() { _ = rt.Run(rtCtx) }()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if len(h.ListDevices(protocol.DefaultWorkspaceID)) == 2 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	doReq := func(jwt, method, path string, body any, extraHeaders map[string]string) (int, []byte, http.Header) {
		t.Helper()
		var rdr io.Reader
		switch v := body.(type) {
		case nil:
		case []byte:
			rdr = bytes.NewReader(v)
		case string:
			rdr = strings.NewReader(v)
		default:
			b, mErr := json.Marshal(v)
			if mErr != nil {
				t.Fatal(mErr)
			}
			rdr = bytes.NewReader(b)
		}
		req, nErr := http.NewRequestWithContext(ctx, method, ts.URL+path, rdr)
		if nErr != nil {
			t.Fatal(nErr)
		}
		if jwt != "" {
			req.Header.Set("Authorization", "Bearer "+jwt)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		for hk, hv := range extraHeaders {
			req.Header.Set(hk, hv)
		}
		resp, dErr := ts.Client().Do(req)
		if dErr != nil {
			t.Fatalf("%s %s error: %v", method, path, dErr)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, raw, resp.Header
	}

	// 1. Create & update Project with Variables & PopupWatchers; verify default project cannot be deleted
	status, raw, _ := doReq(adminJWT, http.MethodDelete, "/api/v1/automation/projects/"+protocol.DefaultProjectID, nil, nil)
	if status != http.StatusBadRequest {
		t.Fatalf("DELETE proj_default status=%d, want 400; body=%s", status, string(raw))
	}

	var proj protocol.Project
	status, raw, _ = doReq(adminJWT, http.MethodPost, "/api/v1/projects", map[string]any{
		"name": "CI 自动化工程",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("POST /api/v1/projects status=%d body=%s", status, string(raw))
	}
	_ = json.Unmarshal(raw, &proj)

	status, raw, _ = doReq(adminJWT, http.MethodPut, "/api/v1/automation/projects/"+proj.ID, map[string]any{
		"name":        "CI 自动化工程 v2",
		"description": "含项目级变量",
		"variables":   map[string]string{"APP_PKG": "com.ci.app"},
		"popupWatchers": []map[string]any{
			{"name": "允许权限", "matchText": "允许", "enabled": true},
		},
	}, nil)
	if status != http.StatusOK {
		t.Fatalf("PUT /api/v1/automation/projects/%s status=%d body=%s", proj.ID, status, string(raw))
	}
	_ = json.Unmarshal(raw, &proj)
	if proj.Variables["APP_PKG"] != "com.ci.app" || len(proj.PopupWatchers) != 1 {
		t.Fatalf("unexpected updated project: %+v", proj)
	}

	// Viewer RBAC check: viewer cannot mutate projects or create suites (403)
	vStatus, _, _ := doReq(viewerJWT, http.MethodPut, "/api/v1/automation/projects/"+proj.ID, map[string]any{"name": "hack"}, nil)
	if vStatus != http.StatusForbidden {
		t.Fatalf("expected viewer PUT project 403, got %d", vStatus)
	}

	// 2. Create TestCases, Clone TestCase, and Create TestSuite (auto-generating 32-char hex WebhookToken)
	var setupTC, bizTC, clonedTC, tdTC protocol.TestCase
	_, raw, _ = doReq(adminJWT, http.MethodPost, "/api/v1/test-cases", map[string]any{
		"projectId": proj.ID,
		"name":      "前置启动",
		"folder":    "公共前置",
		"priority":  "P0",
		"tags":      []string{"ci", "setup"},
		"steps": []map[string]any{
			{"order": 1, "name": "Launch App", "type": "launchApp", "packageName": "${APP_PKG}"},
		},
	}, nil)
	_ = json.Unmarshal(raw, &setupTC)

	_, raw, _ = doReq(adminJWT, http.MethodPost, "/api/v1/test-cases", map[string]any{
		"projectId": proj.ID,
		"name":      "提取版本号并断言",
		"folder":    "冒烟回归",
		"priority":  "P0",
		"steps": []map[string]any{
			{
				"order":          1,
				"name":           "提取版本",
				"type":           "extractText",
				"strategy":       "id",
				"selector":       "${APP_PKG}:id/tv_version",
				"extractPattern": `Build:\s*(v[0-9a-z.-]+)`,
				"saveAs":         "BUILD_VER",
			},
			{
				"order":    2,
				"name":     "校验提取版本",
				"type":     "assertTextContains",
				"strategy": "id",
				"selector": "${APP_PKG}:id/tv_version",
				"text":     "${BUILD_VER}",
			},
		},
	}, nil)
	_ = json.Unmarshal(raw, &bizTC)

	status, raw, _ = doReq(adminJWT, http.MethodPost, "/api/v1/automation/cases/"+bizTC.ID+"/clone", map[string]any{
		"name": "提取版本号并断言 (克隆)",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("POST clone status=%d body=%s", status, string(raw))
	}
	_ = json.Unmarshal(raw, &clonedTC)
	if clonedTC.ID == bizTC.ID || clonedTC.Name != "提取版本号并断言 (克隆)" || len(clonedTC.Steps) != 2 {
		t.Fatalf("unexpected cloned test case: %+v", clonedTC)
	}

	_, raw, _ = doReq(adminJWT, http.MethodPost, "/api/v1/test-cases", map[string]any{
		"projectId": proj.ID,
		"name":      "后置停应用",
		"steps": []map[string]any{
			{"order": 1, "name": "Stop App", "type": "stopApp", "packageName": "${APP_PKG}"},
		},
	}, nil)
	_ = json.Unmarshal(raw, &tdTC)

	var suite protocol.TestSuite
	status, raw, _ = doReq(adminJWT, http.MethodPost, "/api/v1/automation/suites", map[string]any{
		"projectId":      proj.ID,
		"name":           "双机发版冒烟套件 <script>alert('xss')</script>",
		"setupCaseId":    setupTC.ID,
		"caseIds":        []string{bizTC.ID, clonedTC.ID},
		"teardownCaseId": tdTC.ID,
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("POST /api/v1/automation/suites status=%d body=%s", status, string(raw))
	}
	_ = json.Unmarshal(raw, &suite)
	if len(suite.WebhookToken) != 32 {
		t.Fatalf("expected auto-generated 32-char hex WebhookToken, got %q", suite.WebhookToken)
	}

	// Viewer GET suite must NOT leak WebhookToken!
	var viewerSuite protocol.TestSuite
	status, raw, _ = doReq(viewerJWT, http.MethodGet, "/api/v1/automation/suites/"+suite.ID, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("viewer GET suite status=%d body=%s", status, string(raw))
	}
	_ = json.Unmarshal(raw, &viewerSuite)
	if viewerSuite.WebhookToken != "" {
		t.Fatalf("security regression: read-only viewer saw WebhookToken %q!", viewerSuite.WebhookToken)
	}

	// PUT suite without regenerateToken preserves existing token; with ?regenerateToken=true rotates token!
	oldTok := suite.WebhookToken
	status, raw, _ = doReq(adminJWT, http.MethodPut, "/api/v1/automation/suites/"+suite.ID, map[string]any{
		"name":           suite.Name,
		"projectId":      proj.ID,
		"setupCaseId":    setupTC.ID,
		"caseIds":        []string{bizTC.ID},
		"teardownCaseId": tdTC.ID,
	}, nil)
	if status != http.StatusOK {
		t.Fatalf("PUT suite status=%d body=%s", status, string(raw))
	}
	_ = json.Unmarshal(raw, &suite)
	if suite.WebhookToken != oldTok {
		t.Fatalf("expected WebhookToken preserved, got %q vs %q", suite.WebhookToken, oldTok)
	}

	status, raw, _ = doReq(adminJWT, http.MethodPut, "/api/v1/automation/suites/"+suite.ID+"?regenerateToken=true", suite, nil)
	if status != http.StatusOK {
		t.Fatalf("PUT suite regenerateToken status=%d body=%s", status, string(raw))
	}
	_ = json.Unmarshal(raw, &suite)
	if len(suite.WebhookToken) != 32 || suite.WebhookToken == oldTok {
		t.Fatalf("expected rotated 32-char WebhookToken, got %q (old=%q)", suite.WebhookToken, oldTok)
	}

	// 3. Export YAML via HTTP -> Import YAML via HTTP -> verify 201 Created and remapped IDs
	status, yamlRaw, hdr := doReq(adminJWT, http.MethodGet, "/api/v1/automation/projects/"+proj.ID+"/export?format=yaml", nil, nil)
	if status != http.StatusOK || !strings.Contains(hdr.Get("Content-Type"), "yaml") {
		t.Fatalf("GET export yaml status=%d content-type=%q body=%s", status, hdr.Get("Content-Type"), string(yamlRaw))
	}
	var importedBundle protocol.ProjectBundle
	status, raw, _ = doReq(adminJWT, http.MethodPost, "/api/v1/automation/projects/import?name=ImportedFromHTTP", yamlRaw, map[string]string{
		"Content-Type": "application/yaml",
	})
	if status != http.StatusCreated {
		t.Fatalf("POST import yaml status=%d body=%s", status, string(raw))
	}
	_ = json.Unmarshal(raw, &importedBundle)
	if importedBundle.Project.ID == proj.ID || importedBundle.Project.Name != "ImportedFromHTTP" || len(importedBundle.Suites) != 1 {
		t.Fatalf("unexpected imported bundle over HTTP: %+v", importedBundle)
	}

	// 4. CI Webhook Trigger (unauthenticated without JWT!):
	// 4a) Bad token -> 401 Unauthorized
	status, _, _ = doReq("", http.MethodPost, "/api/v1/webhooks/suites/"+suite.ID+"/trigger?token=wrong_token", nil, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("expected 401 on bad webhook token, got %d", status)
	}
	// 4b) Old rotated token -> 401 Unauthorized
	status, _, _ = doReq("", http.MethodPost, "/api/v1/webhooks/suites/"+suite.ID+"/trigger", nil, map[string]string{
		"X-AeroTest-Webhook-Token": oldTok,
	})
	if status != http.StatusUnauthorized {
		t.Fatalf("expected 401 on rotated old webhook token, got %d", status)
	}

	// 4c) Valid token with empty body -> auto-selects both online IDLE devices (CI_DEV_A, CI_DEV_B) and returns 202 Accepted!
	var triggeredSR protocol.TestSuiteRun
	status, raw, _ = doReq("", http.MethodPost, "/api/v1/webhooks/suites/"+suite.ID+"/trigger?token="+suite.WebhookToken, nil, nil)
	if status != http.StatusAccepted && status != http.StatusOK {
		t.Fatalf("POST webhook trigger status=%d, want 202; body=%s", status, string(raw))
	}
	_ = json.Unmarshal(raw, &triggeredSR)
	if triggeredSR.TriggerSource != "webhook" || len(triggeredSR.DeviceSerials) != 2 {
		t.Fatalf("expected webhook trigger on 2 auto-selected IDLE devices, got %+v", triggeredSR)
	}

	// Poll GET /api/v1/automation/suite-runs/{id} until completed
	pollDeadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(pollDeadline) {
		status, raw, _ = doReq(adminJWT, http.MethodGet, "/api/v1/automation/suite-runs/"+triggeredSR.ID, nil, nil)
		if status != http.StatusOK {
			t.Fatalf("GET suite-run status=%d body=%s", status, string(raw))
		}
		_ = json.Unmarshal(raw, &triggeredSR)
		if triggeredSR.Status != protocol.TestRunStatusRunning {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	// 2 devices × (Setup + 1 Business Case + Teardown) = 6 passed sub-runs!
	if triggeredSR.Status != protocol.TestRunStatusPassed || triggeredSR.TotalRuns != 6 || triggeredSR.PassedRuns != 6 {
		t.Fatalf("expected PASSED suite run with 6/6 sub-runs, got %+v", triggeredSR)
	}

	// 5. GET /api/v1/automation/suite-runs/{id}/report.html -> Content-Type text/html, XSS escaped, extracted var shown!
	status, htmlRaw, htmlHdr := doReq(adminJWT, http.MethodGet, "/api/v1/automation/suite-runs/"+triggeredSR.ID+"/report.html", nil, nil)
	if status != http.StatusOK || !strings.HasPrefix(htmlHdr.Get("Content-Type"), "text/html") {
		t.Fatalf("GET report.html status=%d content-type=%q", status, htmlHdr.Get("Content-Type"))
	}
	htmlBody := string(htmlRaw)
	if strings.Contains(htmlBody, "<script>alert('xss')</script>") || strings.Contains(htmlBody, "<script>xss()</script>") {
		t.Fatalf("XSS vulnerability in report.html!\n%s", htmlBody)
	}
	if !strings.Contains(htmlBody, "BUILD_VER = v0.2.0-rc1") {
		t.Fatalf("expected extracted variable 'BUILD_VER = v0.2.0-rc1' in HTML report!")
	}

	// 6. Verify EE workspace maxConcurrentRuns quota enforcement (set maxConcurrentRuns=1 and request 2 devices -> 429!)
	status, raw, _ = doReq(adminJWT, http.MethodPut, "/api/v1/ee/billing/plan", map[string]any{
		"maxConcurrentRuns": 1,
	}, nil)
	if status != http.StatusOK {
		t.Fatalf("PUT billing plan maxConcurrentRuns=1 status=%d body=%s", status, string(raw))
	}
	status, raw, _ = doReq(adminJWT, http.MethodPost, "/api/v1/automation/suites/"+suite.ID+"/run", map[string]any{
		"deviceSerials": []string{"CI_DEV_A", "CI_DEV_B"},
	}, nil)
	if status != http.StatusTooManyRequests {
		t.Fatalf("expected 429 CONCURRENCY_LIMIT_EXCEEDED when requesting 2 devices with maxConcurrentRuns=1, got %d (%s)", status, string(raw))
	}
}
