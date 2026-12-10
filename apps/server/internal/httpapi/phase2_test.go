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
