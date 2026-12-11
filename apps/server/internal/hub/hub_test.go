package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

func newTestStore(t *testing.T) *store.SQLiteStore {
	t.Helper()
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "hub-test.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func noopCtrlSender(_ context.Context, _ protocol.ControlEnvelope) (protocol.ControlAckPayload, error) {
	return protocol.ControlAckPayload{OK: true}, nil
}

func sampleDevice(serial string) protocol.DeviceSnapshot {
	return protocol.DeviceSnapshot{
		Serial:         serial,
		WorkspaceID:    protocol.DefaultWorkspaceID,
		AgentID:        "agent-mac-1",
		Brand:          "Qin",
		Model:          "Qin 2 Pro",
		AndroidVersion: "9",
		SDKInt:         28,
		ABI:            "arm64-v8a",
		Width:          576,
		Height:         1440,
		Battery:        85,
		State:          protocol.DeviceStateIdle,
		LastOnlineAt:   time.Now().UnixMilli(),
	}
}

func sampleAgent(id string) protocol.AgentInfo {
	return protocol.AgentInfo{
		ID:          id,
		WorkspaceID: protocol.DefaultWorkspaceID,
		Name:        "Test Agent " + id,
		Host:        "localhost",
		OS:          "darwin",
		Arch:        "arm64",
		Version:     "0.1.0",
		Embedded:    true,
		LastSeenAt:  time.Now().UnixMilli(),
	}
}

func TestHub_StartupHydratesDevicesOfflineAndPreservesAliases(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)

	persisted := sampleDevice("Qin2Pro1911000823")
	persisted.Alias = "兼容性回归专机"
	persisted.State = protocol.DeviceStateBusy
	persisted.Lease = &protocol.LeaseInfo{SessionID: "stale_ses", LeaseID: "stale_lease"}
	if err := st.UpsertDevice(ctx, persisted); err != nil {
		t.Fatalf("seed device: %v", err)
	}

	h, err := NewHub(ctx, Config{Store: st})
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}

	devs := h.ListDevices(protocol.DefaultWorkspaceID)
	if len(devs) != 1 {
		t.Fatalf("len(ListDevices) = %d, want 1", len(devs))
	}
	if devs[0].State != protocol.DeviceStateOffline || devs[0].Lease != nil {
		t.Fatalf("startup device must be OFFLINE with nil Lease, got state=%q lease=%+v", devs[0].State, devs[0].Lease)
	}
	if devs[0].Alias != "兼容性回归专机" {
		t.Fatalf("startup device Alias = %q, want 兼容性回归专机", devs[0].Alias)
	}

	// AcquireLease on offline device must return ErrDeviceOffline
	_, _, err = h.AcquireLease(ctx, AcquireLeaseReq{
		Serial:        "Qin2Pro1911000823",
		OwnerUserID:   "u1",
		OwnerName:     "Alice",
		QualityPreset: protocol.QualityHD,
	})
	if !errors.Is(err, ErrDeviceOffline) {
		t.Fatalf("AcquireLease on offline device = %v, want ErrDeviceOffline", err)
	}

	// AcquireLease on unknown device must return ErrDeviceNotFound
	_, _, err = h.AcquireLease(ctx, AcquireLeaseReq{
		Serial:      "missing-phone",
		OwnerUserID: "u1",
		OwnerName:   "Alice",
	})
	if !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("AcquireLease on missing device = %v, want ErrDeviceNotFound", err)
	}
}

func TestHub_ConnGenReconnectProtectionAndEventPubSub(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)

	var evictedMu sync.Mutex
	var evictedIDs []string

	h, err := NewHub(ctx, Config{
		Store: st,
		OnLeaseEvicted: func(ev EvictedLease) {
			evictedMu.Lock()
			evictedIDs = append(evictedIDs, ev.Session.SessionID)
			evictedMu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}

	eventsCh, unsub := h.SubscribeEvents()
	defer unsub()

	incoming := sampleDevice("Qin2Pro1911000823")
	incoming.Alias = ""
	if err := st.UpsertDevice(ctx, incoming); err != nil {
		t.Fatalf("UpsertDevice: %v", err)
	}
	if err := st.UpdateDeviceAlias(ctx, protocol.DefaultWorkspaceID, incoming.Serial, "持久别名"); err != nil {
		t.Fatalf("UpdateDeviceAlias: %v", err)
	}
	// Reload hub so persisted alias is in memory
	h, err = NewHub(ctx, Config{
		Store: st,
		OnLeaseEvicted: func(ev EvictedLease) {
			evictedMu.Lock()
			evictedIDs = append(evictedIDs, ev.Session.SessionID)
			evictedMu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("NewHub reload: %v", err)
	}
	eventsCh, unsub = h.SubscribeEvents()
	defer unsub()

	// Connection #1 registers
	gen1, err := h.RegisterAgent(ctx, sampleAgent("agent-mac-1"), []protocol.DeviceSnapshot{incoming}, noopCtrlSender)
	if err != nil || gen1 != 1 {
		t.Fatalf("RegisterAgent #1: gen=%d, err=%v", gen1, err)
	}

	select {
	case ev := <-eventsCh:
		if ev.Type != EventDevicesSnapshot || len(ev.Devices) != 1 || ev.Devices[0].Alias != "持久别名" || ev.Devices[0].State != protocol.DeviceStateIdle {
			t.Fatalf("unexpected register event: %+v", ev)
		}
		// Verify JSON contract keys match @aerotest/protocol HubEvent
		rawJSON, err := json.Marshal(ev)
		if err != nil {
			t.Fatalf("marshal HubEvent: %v", err)
		}
		if !strings.Contains(string(rawJSON), `"type":"devices.snapshot"`) || !strings.Contains(string(rawJSON), `"ts":`) {
			t.Fatalf("HubEvent JSON contract mismatch: %s", string(rawJSON))
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for devices.snapshot HubEvent")
	}

	// Connection #2 (instant reconnect before #1 onClose fires) registers -> gen2 = 2
	gen2, err := h.RegisterAgent(ctx, sampleAgent("agent-mac-1"), []protocol.DeviceSnapshot{incoming}, noopCtrlSender)
	if err != nil || gen2 != 2 {
		t.Fatalf("RegisterAgent #2: gen=%d, err=%v", gen2, err)
	}
	<-eventsCh // drain second snapshot

	// Delayed UnregisterAgent for stale gen1 MUST be a no-op!
	h.UnregisterAgent(ctx, "agent-mac-1", gen1)
	devs := h.ListDevices(protocol.DefaultWorkspaceID)
	if len(devs) != 1 || devs[0].State != protocol.DeviceStateIdle {
		t.Fatalf("stale UnregisterAgent(gen1) wrongly offlined device: %+v", devs)
	}

	// Acquire a lease on gen2, then disconnect gen2 -> device goes OFFLINE and lease is evicted!
	sess, _, err := h.AcquireLease(ctx, AcquireLeaseReq{
		Serial:        "Qin2Pro1911000823",
		OwnerUserID:   "u1",
		OwnerName:     "Alice",
		QualityPreset: protocol.QualityHD,
	})
	if err != nil {
		t.Fatalf("AcquireLease: %v", err)
	}
	<-eventsCh // drain lease device.updated

	h.UnregisterAgent(ctx, "agent-mac-1", gen2)

	select {
	case ev := <-eventsCh:
		if ev.Type != EventDeviceOffline || ev.Serial != "Qin2Pro1911000823" {
			t.Fatalf("expected device.offline event, got %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for device.offline HubEvent")
	}

	evictedMu.Lock()
	gotEvicted := append([]string(nil), evictedIDs...)
	evictedMu.Unlock()
	if len(gotEvicted) != 1 || gotEvicted[0] != sess.SessionID {
		t.Fatalf("expected active session %q to be evicted on UnregisterAgent(gen2), got %v", sess.SessionID, gotEvicted)
	}
}

func TestHub_ConcurrentCASLeaseContentionAndTakeover(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)

	var evictedMu sync.Mutex
	var evicted []EvictedLease

	h, err := NewHub(ctx, Config{
		Store: st,
		OnLeaseEvicted: func(ev EvictedLease) {
			evictedMu.Lock()
			evicted = append(evicted, ev)
			evictedMu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}

	if _, err := h.RegisterAgent(ctx, sampleAgent("agent-mac-1"), []protocol.DeviceSnapshot{sampleDevice("Qin2Pro1911000823")}, noopCtrlSender); err != nil {
		t.Fatalf("RegisterAgent: %v", err)
	}

	// 1. 20 goroutines race to AcquireLease simultaneously
	const contenders = 20
	var (
		wg          sync.WaitGroup
		winCount    atomic.Int32
		busyCount   atomic.Int32
		winnerMu    sync.Mutex
		winnerLease SessionRecord
	)

	startGate := make(chan struct{})
	for i := 0; i < contenders; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-startGate
			userID := fmt.Sprintf("user-%02d", idx)
			userName := fmt.Sprintf("Tester-%02d", idx)
			sess, sender, err := h.AcquireLease(ctx, AcquireLeaseReq{
				Serial:        "Qin2Pro1911000823",
				OwnerUserID:   userID,
				OwnerName:     userName,
				QualityPreset: protocol.QualityHD,
			})
			if err == nil {
				if sender == nil {
					t.Errorf("winner got nil ControlSender")
				}
				winCount.Add(1)
				winnerMu.Lock()
				winnerLease = sess
				winnerMu.Unlock()
				return
			}
			if errors.Is(err, ErrDeviceBusy) {
				if !strings.Contains(err.Error(), "Tester-") {
					t.Errorf("ErrDeviceBusy should mention current owner name, got %q", err.Error())
				}
				busyCount.Add(1)
				// Loser tries releasing with bogus leaseID — MUST be a strict CAS no-op!
				if released, _ := h.ReleaseLease("Qin2Pro1911000823", "wrong-lease-"+userID); released {
					t.Errorf("non-owner wrongly released active lease!")
				}
				return
			}
			t.Errorf("unexpected AcquireLease error: %v", err)
		}(i)
	}
	close(startGate)
	wg.Wait()

	if winCount.Load() != 1 || busyCount.Load() != contenders-1 {
		t.Fatalf("CAS race results: wins=%d busy=%d, want 1 win and %d busy", winCount.Load(), busyCount.Load(), contenders-1)
	}

	// 2. Battery refresh UpsertDevice during active session MUST preserve BUSY lease!
	batUpdate := sampleDevice("Qin2Pro1911000823")
	batUpdate.Battery = 99
	updatedSnap, err := h.UpsertDevice(ctx, "agent-mac-1", batUpdate)
	if err != nil {
		t.Fatalf("UpsertDevice during BUSY: %v", err)
	}
	if updatedSnap.State != protocol.DeviceStateBusy || updatedSnap.Lease == nil || updatedSnap.Lease.LeaseID != winnerLease.LeaseID || updatedSnap.Battery != 99 {
		t.Fatalf("UpsertDevice clobbered BUSY lease or battery: %+v", updatedSnap)
	}

	// 3. Different non-admin user trying Takeover=true MUST be rejected with ErrDeviceBusy!
	_, _, err = h.AcquireLease(ctx, AcquireLeaseReq{
		Serial:      "Qin2Pro1911000823",
		OwnerUserID: "intruder-id",
		OwnerName:   "Intruder",
		OwnerRole:   "member",
		Takeover:    true,
	})
	if !errors.Is(err, ErrDeviceBusy) {
		t.Fatalf("unauthorized takeover should return ErrDeviceBusy, got %v", err)
	}

	// 4. Same owner with Takeover=true cleanly evicts old session and mints brand-new SessionID + LeaseID
	takeoverSess, _, err := h.AcquireLease(ctx, AcquireLeaseReq{
		Serial:        "Qin2Pro1911000823",
		OwnerUserID:   winnerLease.OwnerUserID,
		OwnerName:     winnerLease.OwnerName,
		QualityPreset: protocol.QualityOriginal,
		Takeover:      true,
	})
	if err != nil {
		t.Fatalf("same-owner Takeover error: %v", err)
	}
	if takeoverSess.SessionID == winnerLease.SessionID || takeoverSess.LeaseID == winnerLease.LeaseID {
		t.Fatalf("takeover must mint fresh SessionID and LeaseID: old=%+v new=%+v", winnerLease, takeoverSess)
	}

	// Delayed ReleaseLease from old evicted tab using winnerLease.LeaseID MUST be a no-op!
	if released, _ := h.ReleaseLease("Qin2Pro1911000823", winnerLease.LeaseID); released {
		t.Fatal("stale LeaseID from pre-takeover session wrongly released new takeover lease!")
	}

	// 5. Admin forced Takeover=true evicts non-admin user and succeeds
	adminSess, _, err := h.AcquireLease(ctx, AcquireLeaseReq{
		Serial:        "Qin2Pro1911000823",
		OwnerUserID:   "admin-root",
		OwnerName:     "Root Admin",
		OwnerRole:     "admin",
		QualityPreset: protocol.QualityFluent,
		Takeover:      true,
	})
	if err != nil {
		t.Fatalf("admin Takeover error: %v", err)
	}

	evictedMu.Lock()
	evCount := len(evicted)
	evictedMu.Unlock()
	if evCount != 2 {
		t.Fatalf("expected 2 evicted leases (same-user takeover + admin takeover), got %d", evCount)
	}

	// 6. Exact CAS ReleaseLease with matching adminSess.LeaseID transitions BUSY -> IDLE
	released, relSess := h.ReleaseLease("Qin2Pro1911000823", adminSess.LeaseID)
	if !released || relSess.SessionID != adminSess.SessionID {
		t.Fatalf("ReleaseLease(matching) = (%v, %+v)", released, relSess)
	}
	devs := h.ListDevices(protocol.DefaultWorkspaceID)
	if devs[0].State != protocol.DeviceStateIdle || devs[0].Lease != nil {
		t.Fatalf("expected IDLE after CAS release, got %+v", devs[0])
	}
}

func TestHub_WatchdogExpiresAbandonedLeasesOnly(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	st := newTestStore(t)
	evictedCh := make(chan EvictedLease, 4)

	h, err := NewHub(ctx, Config{
		Store: st,
		OnLeaseEvicted: func(ev EvictedLease) {
			evictedCh <- ev
		},
	})
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}

	devActive := sampleDevice("DEV-ACTIVE")
	devAbandoned := sampleDevice("DEV-ABANDONED")
	if _, err := h.RegisterAgent(ctx, sampleAgent("agent-mac-1"), []protocol.DeviceSnapshot{devActive, devAbandoned}, noopCtrlSender); err != nil {
		t.Fatalf("RegisterAgent: %v", err)
	}

	sessActive, _, err := h.AcquireLease(ctx, AcquireLeaseReq{
		Serial:      "DEV-ACTIVE",
		OwnerUserID: "u1",
		OwnerName:   "ActiveUser",
	})
	if err != nil {
		t.Fatalf("AcquireLease(DEV-ACTIVE): %v", err)
	}
	sessAbandoned, _, err := h.AcquireLease(ctx, AcquireLeaseReq{
		Serial:      "DEV-ABANDONED",
		OwnerUserID: "u2",
		OwnerName:   "GhostUser",
	})
	if err != nil {
		t.Fatalf("AcquireLease(DEV-ABANDONED): %v", err)
	}

	// Keep touching sessActive every 20ms while watchdog runs with checkInterval=20ms, maxIdle=80ms
	doneTouch := make(chan struct{})
	defer close(doneTouch)
	go func() {
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-doneTouch:
				return
			case <-ticker.C:
				h.TouchLease(sessActive.SessionID)
			}
		}
	}()

	go h.RunWatchdog(ctx, 20*time.Millisecond, 80*time.Millisecond)

	select {
	case ev := <-evictedCh:
		if ev.Session.SessionID != sessAbandoned.SessionID {
			t.Fatalf("watchdog evicted wrong session %q, want %q", ev.Session.SessionID, sessAbandoned.SessionID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for watchdog to expire abandoned lease")
	}

	// Confirm DEV-ABANDONED is IDLE and DEV-ACTIVE is still BUSY
	snapAbandoned, ok := h.GetDevice(protocol.DefaultWorkspaceID, "DEV-ABANDONED")
	if !ok || snapAbandoned.State != protocol.DeviceStateIdle || snapAbandoned.Lease != nil {
		t.Fatalf("expected DEV-ABANDONED to be IDLE, got %+v", snapAbandoned)
	}
	snapActive, ok := h.GetDevice(protocol.DefaultWorkspaceID, "DEV-ACTIVE")
	if !ok || snapActive.State != protocol.DeviceStateBusy || snapActive.Lease == nil || snapActive.Lease.SessionID != sessActive.SessionID {
		t.Fatalf("expected DEV-ACTIVE to remain BUSY, got %+v", snapActive)
	}
}

func TestHub_WatchdogExpiresDetachedViewerWithinGraceWithoutRefreshingLastActive(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	st := newTestStore(t)
	evictedCh := make(chan EvictedLease, 4)

	var clockMu sync.Mutex
	now := time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)
	nowFn := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		now = now.Add(d)
		clockMu.Unlock()
	}

	h, err := NewHub(ctx, Config{
		Store: st,
		Now:   nowFn,
		OnLeaseEvicted: func(ev EvictedLease) {
			evictedCh <- ev
		},
	})
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}

	if _, err := h.RegisterAgent(ctx, sampleAgent("agent-mac-1"), []protocol.DeviceSnapshot{sampleDevice("DEV-DETACH")}, noopCtrlSender); err != nil {
		t.Fatalf("RegisterAgent: %v", err)
	}

	sess, _, err := h.AcquireLease(ctx, AcquireLeaseReq{
		Serial:      "DEV-DETACH",
		OwnerUserID: "u1",
		OwnerName:   "DetachTester",
	})
	if err != nil {
		t.Fatalf("AcquireLease: %v", err)
	}

	advance(100 * time.Millisecond)
	h.SetViewerAttached(sess.SessionID, true)
	afterAttach, ok := h.GetSession(sess.SessionID)
	if !ok || !afterAttach.HadViewer || !afterAttach.ViewerAttached || afterAttach.ViewerDetachedAt != 0 {
		t.Fatalf("unexpected session state after attach: %+v", afterAttach)
	}
	activeAtAttach := afterAttach.LastActiveAt

	// Detach 500ms later: MUST NOT refresh LastActiveAt, and MUST record ViewerDetachedAt
	advance(500 * time.Millisecond)
	h.SetViewerAttached(sess.SessionID, false)
	afterDetach, ok := h.GetSession(sess.SessionID)
	if !ok || !afterDetach.HadViewer || afterDetach.ViewerAttached || afterDetach.ViewerDetachedAt == 0 {
		t.Fatalf("unexpected session state after detach: %+v", afterDetach)
	}
	if afterDetach.LastActiveAt != activeAtAttach {
		t.Fatalf("SetViewerAttached(false) must not refresh LastActiveAt: got %d, want %d", afterDetach.LastActiveAt, activeAtAttach)
	}

	// Advance 3s (= checkInterval grace, well below maxIdle=12s) and sweep -> lease must expire immediately!
	advance(3 * time.Second)
	h.sweepExpiredLeases(3*time.Second, 12*time.Second)

	select {
	case ev := <-evictedCh:
		if ev.Session.SessionID != sess.SessionID || ev.Reason != "watchdog_viewer_detached" {
			t.Fatalf("unexpected eviction: %+v", ev)
		}
	default:
		t.Fatal("expected detached viewer lease to expire after graceMillis without waiting for 12s maxIdle")
	}
}

func TestHub_ConcurrentClearAliasAndBatteryUpsertNeverResurrectsClearedAlias(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)

	h, err := NewHub(ctx, Config{Store: st})
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}

	initDev := sampleDevice("Qin2Pro1911000823")
	initDev.Alias = "待清除别名"
	if _, err := h.RegisterAgent(ctx, sampleAgent("agent-mac-1"), []protocol.DeviceSnapshot{initDev}, noopCtrlSender); err != nil {
		t.Fatalf("RegisterAgent: %v", err)
	}

	// Race repeated battery UpsertDevice (Alias="") against clearing & setting UpdateDeviceAlias
	for round := 0; round < 25; round++ {
		if _, err := h.UpdateDeviceAlias(ctx, protocol.DefaultWorkspaceID, "Qin2Pro1911000823", "测试备注"); err != nil {
			t.Fatalf("set alias round %d: %v", round, err)
		}

		var wg sync.WaitGroup
		gate := make(chan struct{})
		wg.Add(2)
		go func(r int) {
			defer wg.Done()
			<-gate
			bat := sampleDevice("Qin2Pro1911000823")
			bat.Alias = ""
			bat.Battery = 50 + (r % 40)
			_, _ = h.UpsertDevice(ctx, "agent-mac-1", bat)
		}(round)
		go func() {
			defer wg.Done()
			<-gate
			_, _ = h.UpdateDeviceAlias(ctx, protocol.DefaultWorkspaceID, "Qin2Pro1911000823", "")
		}()
		close(gate)
		wg.Wait()

		// Perform one more post-clear battery upsert to verify cleared alias stays empty
		postBat := sampleDevice("Qin2Pro1911000823")
		postBat.Alias = ""
		postBat.Battery = 99
		if _, err := h.UpsertDevice(ctx, "agent-mac-1", postBat); err != nil {
			t.Fatalf("post-clear UpsertDevice: %v", err)
		}

		memSnap, ok := h.GetDevice(protocol.DefaultWorkspaceID, "Qin2Pro1911000823")
		if !ok || memSnap.Alias != "" {
			t.Fatalf("round %d: cleared alias resurrected in memory: %q", round, memSnap.Alias)
		}
		persisted, err := st.ListDevices(ctx, protocol.DefaultWorkspaceID)
		if err != nil || len(persisted) != 1 || persisted[0].Alias != "" {
			t.Fatalf("round %d: cleared alias resurrected in SQLite: %+v err=%v", round, persisted, err)
		}
	}
}

func TestHub_BatteryThermalWatchdog72hFullChargeWebhookAndHumanTakeover(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)

	var (
		whMu     sync.Mutex
		whEvents []map[string]any
		whCh     = make(chan map[string]any, 8)
	)
	whSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		whMu.Lock()
		whEvents = append(whEvents, body)
		whMu.Unlock()
		select {
		case whCh <- body:
		default:
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer whSrv.Close()

	if err := st.SetSetting(ctx, "thermal_webhook_url", whSrv.URL); err != nil {
		t.Fatalf("SetSetting(thermal_webhook_url): %v", err)
	}

	var clockMu sync.Mutex
	curTime := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	nowFn := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return curTime
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		curTime = curTime.Add(d)
		clockMu.Unlock()
	}

	h, err := NewHub(ctx, Config{
		Store:                  st,
		Now:                    nowFn,
		ThermalWebhookCooldown: 10 * time.Minute,
		AllowLoopbackWebhook:   true,
	})
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}
	defer h.Close()

	evCh, unsub := h.SubscribeEvents()
	defer unsub()

	// 1. Register device at 100% battery, 36.5°C -> FullChargeSince initialized, HealthAlert == ""
	t0Ms := nowFn().UnixMilli()
	dev := sampleDevice("BANK-DEV-01")
	dev.Battery = 100
	dev.BatteryTempC = 36.5
	if _, err := h.RegisterAgent(ctx, sampleAgent("agent-1"), []protocol.DeviceSnapshot{dev}, noopCtrlSender); err != nil {
		t.Fatalf("RegisterAgent: %v", err)
	}
	snap, ok := h.GetDevice(protocol.DefaultWorkspaceID, "BANK-DEV-01")
	if !ok || snap.FullChargeSince != t0Ms || snap.HealthAlert != "" {
		t.Fatalf("expected initial 100%% FullChargeSince=%d HealthAlert='', got %+v", t0Ms, snap)
	}

	// 2. Advance 72h + 1m at continuous 100% battery -> HealthAlert == "prolonged_full_charge" + webhook fires once!
	advance(72*time.Hour + time.Minute)
	up1 := dev
	up1.Battery = 100
	up1.BatteryTempC = 37.0
	snap, err = h.UpsertDevice(ctx, "agent-1", up1)
	if err != nil {
		t.Fatalf("UpsertDevice(72h): %v", err)
	}
	if snap.FullChargeSince != t0Ms || snap.HealthAlert != protocol.HealthAlertProlongedFullCharge {
		t.Fatalf("expected HealthAlert=%q preserving FullChargeSince=%d, got %+v", protocol.HealthAlertProlongedFullCharge, t0Ms, snap)
	}

	select {
	case ev := <-whCh:
		if ev["alert"] != protocol.HealthAlertProlongedFullCharge || ev["serial"] != "BANK-DEV-01" {
			t.Fatalf("unexpected prolonged_full_charge webhook payload: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for prolonged_full_charge thermal webhook")
	}

	// 3. Temperature spikes to 43.2°C (>= 42.0°C) -> escalates to "high_temp" + fires high_temp webhook!
	advance(2 * time.Minute)
	upHot := dev
	upHot.Battery = 100
	upHot.BatteryTempC = 43.2
	snap, err = h.UpsertDevice(ctx, "agent-1", upHot)
	if err != nil {
		t.Fatalf("UpsertDevice(high_temp): %v", err)
	}
	if snap.HealthAlert != protocol.HealthAlertHighTemp {
		t.Fatalf("expected HealthAlert=%q at 43.2°C, got %+v", protocol.HealthAlertHighTemp, snap)
	}

	select {
	case ev := <-whCh:
		if ev["alert"] != protocol.HealthAlertHighTemp || ev["batteryTempC"] != 43.2 {
			t.Fatalf("unexpected high_temp webhook payload: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for high_temp thermal webhook")
	}

	// 4. Battery discharges to 85% and cools to 36.0°C -> FullChargeSince resets to 0 & HealthAlert clears to ""
	advance(5 * time.Minute)
	upCool := dev
	upCool.Battery = 85
	upCool.BatteryTempC = 36.0
	snap, err = h.UpsertDevice(ctx, "agent-1", upCool)
	if err != nil {
		t.Fatalf("UpsertDevice(cooled/discharged): %v", err)
	}
	if snap.FullChargeSince != 0 || snap.HealthAlert != "" {
		t.Fatalf("expected FullChargeSince=0 and HealthAlert='', got %+v", snap)
	}

	// 5. Verify SetHumanTakeover broadcasts device.updated, survives routine Agent battery upserts,
	//    and clears automatically when a human viewer attaches!
	sess, _, err := h.AcquireLease(ctx, AcquireLeaseReq{
		WorkspaceID: protocol.DefaultWorkspaceID,
		Serial:      "BANK-DEV-01",
		OwnerUserID: "ai_agent",
		OwnerName:   "Claude MCP",
	})
	if err != nil {
		t.Fatalf("AcquireLease: %v", err)
	}
	// Drain queued events before SetHumanTakeover
	for len(evCh) > 0 {
		<-evCh
	}

	tkSnap, err := h.SetHumanTakeover(protocol.DefaultWorkspaceID, "BANK-DEV-01", "请协助完成短信验证码与人脸识别")
	if err != nil {
		t.Fatalf("SetHumanTakeover: %v", err)
	}
	if tkSnap.HumanTakeoverReason != "请协助完成短信验证码与人脸识别" || tkSnap.HumanTakeoverAt == 0 {
		t.Fatalf("unexpected SetHumanTakeover snapshot: %+v", tkSnap)
	}
	select {
	case wsEv := <-evCh:
		if wsEv.Type != EventDeviceUpdated || wsEv.Device == nil || wsEv.Device.HumanTakeoverReason != "请协助完成短信验证码与人脸识别" {
			t.Fatalf("expected device.updated event with HumanTakeoverReason, got %+v", wsEv)
		}
	case <-time.After(time.Second):
		t.Fatal("expected WS broadcast on SetHumanTakeover")
	}

	// Routine Agent battery upsert must NOT wipe out active HumanTakeoverReason
	upCool.Battery = 84
	afterUpsert, err := h.UpsertDevice(ctx, "agent-1", upCool)
	if err != nil {
		t.Fatalf("UpsertDevice during takeover request: %v", err)
	}
	if afterUpsert.HumanTakeoverReason != "请协助完成短信验证码与人脸识别" {
		t.Fatalf("expected HumanTakeoverReason preserved across Agent upsert, got %+v", afterUpsert)
	}

	// Human viewer attaches in browser -> HumanTakeoverReason clears automatically!
	h.SetViewerAttached(sess.SessionID, true)
	afterViewer, ok := h.GetDevice(protocol.DefaultWorkspaceID, "BANK-DEV-01")
	if !ok || afterViewer.HumanTakeoverReason != "" || afterViewer.HumanTakeoverAt != 0 {
		t.Fatalf("expected HumanTakeoverReason cleared automatically on viewer attach, got %+v", afterViewer)
	}
}

func TestHub_Watchdog72hPeriodicSweepWithoutUpsertAndSSRFWebhookBlock(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(tmpDir, "hub-sweep-ssrf.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	whCh := make(chan map[string]any, 8)
	whSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		whCh <- body
		w.WriteHeader(http.StatusOK)
	}))
	defer whSrv.Close()

	if err := st.SetSetting(ctx, "thermal_webhook_url", whSrv.URL); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}

	// 1. Default Hub (AllowLoopbackWebhook=false) MUST block SSRF to loopback/internal addresses!
	hStrict, err := NewHub(ctx, Config{
		Store:                  st,
		ThermalWebhookCooldown: time.Second,
	})
	if err != nil {
		t.Fatalf("NewHub(strict): %v", err)
	}
	hotDev := sampleDevice("SSRF-TEST-01")
	hotDev.Battery = 95
	hotDev.BatteryTempC = 44.5
	if _, err := hStrict.RegisterAgent(ctx, sampleAgent("agent-ssrf"), []protocol.DeviceSnapshot{hotDev}, noopCtrlSender); err != nil {
		t.Fatalf("RegisterAgent(strict): %v", err)
	}
	hStrict.Close()
	select {
	case unexpected := <-whCh:
		t.Fatalf("expected default SSRF-safe webhook client to block loopback target, got payload: %+v", unexpected)
	default:
	}

	// 2. Periodic RunWatchdog sweep transitions an idle 100%-battery device to "prolonged_full_charge"
	//    after 72h even when ZERO new UpsertDevice calls arrive!
	var clockMu sync.Mutex
	curTime := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	nowFn := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return curTime
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		curTime = curTime.Add(d)
		clockMu.Unlock()
	}

	hSweep, err := NewHub(ctx, Config{
		Store:                  st,
		Now:                    nowFn,
		ThermalWebhookCooldown: time.Minute,
		AllowLoopbackWebhook:   true,
	})
	if err != nil {
		t.Fatalf("NewHub(sweep): %v", err)
	}
	defer hSweep.Close()

	evCh, unsub := hSweep.SubscribeEvents()
	defer unsub()

	iosDev := sampleDevice("IOS-100PCT-IDLE")
	iosDev.Platform = protocol.PlatformIOS
	iosDev.Battery = 100
	iosDev.BatteryTempC = 0 // iOS devices without thermal sensor still get 72h anti-swelling protection!
	if _, err := hSweep.RegisterAgent(ctx, sampleAgent("agent-ios"), []protocol.DeviceSnapshot{iosDev}, noopCtrlSender); err != nil {
		t.Fatalf("RegisterAgent(ios): %v", err)
	}
	for len(evCh) > 0 {
		<-evCh
	}

	wCtx, wCancel := context.WithCancel(ctx)
	defer wCancel()
	go hSweep.RunWatchdog(wCtx, 15*time.Millisecond, 12*time.Second)

	// Advance virtual clock past 72h with ZERO UpsertDevice calls -> watchdog tick must sweep & fire alert!
	advance(72*time.Hour + 5*time.Minute)

	select {
	case ev := <-whCh:
		if ev["alert"] != protocol.HealthAlertProlongedFullCharge || ev["serial"] != "IOS-100PCT-IDLE" {
			t.Fatalf("unexpected watchdog sweep webhook payload: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for periodic RunWatchdog 72h prolonged_full_charge webhook")
	}

	afterSweep, ok := hSweep.GetDevice(protocol.DefaultWorkspaceID, "IOS-100PCT-IDLE")
	if !ok || afterSweep.HealthAlert != protocol.HealthAlertProlongedFullCharge {
		t.Fatalf("expected HealthAlert=%q after periodic watchdog sweep, got %+v", protocol.HealthAlertProlongedFullCharge, afterSweep)
	}

	foundBroadcast := false
	deadline := time.After(time.Second)
	for !foundBroadcast {
		select {
		case wsEv := <-evCh:
			if wsEv.Type == EventDeviceUpdated && wsEv.Device != nil &&
				wsEv.Device.Serial == "IOS-100PCT-IDLE" &&
				wsEv.Device.HealthAlert == protocol.HealthAlertProlongedFullCharge {
				foundBroadcast = true
			}
		case <-deadline:
			t.Fatal("expected EventDeviceUpdated broadcast from periodic 72h watchdog sweep")
		}
	}
}
