package hub

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/packages/protocol"
	"github.com/alicebob/miniredis/v2"
)

func waitUntil(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !cond() {
		t.Fatalf("timed out after %s waiting for %s", timeout, desc)
	}
}

func TestRedisCoordinator_LuaAtomicLeaseAcquireRenewRelease(t *testing.T) {
	ctx := context.Background()
	mr := miniredis.RunT(t)

	coord, err := NewRedisCoordinator(ctx, RedisCoordinatorConfig{
		RedisURL: "redis://" + mr.Addr(),
	})
	if err != nil {
		t.Fatalf("NewRedisCoordinator: %v", err)
	}
	defer func() { _ = coord.Close() }()

	if coord.DriverName() != CoordinatorDriverRedis {
		t.Fatalf("DriverName() = %q, want %q", coord.DriverName(), CoordinatorDriverRedis)
	}

	const (
		ws     = "default"
		serial = "HMW_MATE60_01"
		key    = "aerotest:lease:default:HMW_MATE60_01"
	)

	alice := protocol.LeaseInfo{
		SessionID:    "ses_alice",
		LeaseID:      "lse_alice",
		OwnerUserID:  "usr_alice",
		OwnerName:    "Alice",
		AcquiredAt:   1700000000000,
		LastActiveAt: 1700000000000,
	}

	// 1. Initial acquire succeeds and populates aerotest:lease:<workspaceID>:<serial>
	acquired, existing, err := coord.AcquireLeaseLock(ctx, ws, serial, alice, 5*time.Second, false)
	if err != nil || !acquired || existing != nil {
		t.Fatalf("initial AcquireLeaseLock = (%v, %+v, %v), want (true, nil, nil)", acquired, existing, err)
	}
	if !mr.Exists(key) {
		t.Fatalf("expected Redis key %q to exist", key)
	}

	// 2. Competing non-force acquire returns acquired=false + existing Alice lease
	bob := protocol.LeaseInfo{
		SessionID:   "ses_bob",
		LeaseID:     "lse_bob",
		OwnerUserID: "usr_bob",
		OwnerName:   "Bob",
	}
	acquired, existing, err = coord.AcquireLeaseLock(ctx, ws, serial, bob, 5*time.Second, false)
	if err != nil || acquired || existing == nil || existing.LeaseID != alice.LeaseID || existing.OwnerName != "Alice" {
		t.Fatalf("competing non-force AcquireLeaseLock = (%v, %+v, %v), want conflict with Alice", acquired, existing, err)
	}

	// 3. RenewLeaseLock rejects wrong leaseID, accepts matching leaseID and extends TTL
	if ok, err := coord.RenewLeaseLock(ctx, ws, serial, "lse_wrong", 10*time.Second); err != nil || ok {
		t.Fatalf("RenewLeaseLock(wrong) = (%v, %v), want (false, nil)", ok, err)
	}
	mr.FastForward(3 * time.Second)
	if ok, err := coord.RenewLeaseLock(ctx, ws, serial, alice.LeaseID, 10*time.Second); err != nil || !ok {
		t.Fatalf("RenewLeaseLock(alice) = (%v, %v), want (true, nil)", ok, err)
	}
	mr.FastForward(4 * time.Second) // 7s total > original 5s TTL; must still exist thanks to renew!
	if !mr.Exists(key) {
		t.Fatal("expected renewed lease key to survive past initial 5s TTL")
	}

	// 4. Force takeover atomically overwrites key and returns superseded Alice lease
	admin := protocol.LeaseInfo{
		SessionID:   "ses_admin",
		LeaseID:     "lse_admin",
		OwnerUserID: "usr_admin",
		OwnerName:   "Admin",
	}
	acquired, existing, err = coord.AcquireLeaseLock(ctx, ws, serial, admin, 10*time.Second, true)
	if err != nil || !acquired || existing == nil || existing.LeaseID != alice.LeaseID {
		t.Fatalf("force AcquireLeaseLock = (%v, %+v, %v), want (true, alice, nil)", acquired, existing, err)
	}

	// 5. Alice's delayed ReleaseLeaseLock MUST NOT delete Admin's active takeover lock
	if released, err := coord.ReleaseLeaseLock(ctx, ws, serial, alice.LeaseID); err != nil || released {
		t.Fatalf("stale ReleaseLeaseLock(alice) = (%v, %v), want (false, nil)", released, err)
	}
	rawVal, err := mr.Get(key)
	if err != nil || !strings.Contains(rawVal, `"leaseId":"lse_admin"`) {
		t.Fatalf("Admin's Redis lock corrupted or deleted after stale release: val=%q err=%v", rawVal, err)
	}

	// 6. Matching Admin ReleaseLeaseLock deletes key cleanly
	if released, err := coord.ReleaseLeaseLock(ctx, ws, serial, admin.LeaseID); err != nil || !released {
		t.Fatalf("ReleaseLeaseLock(admin) = (%v, %v), want (true, nil)", released, err)
	}
	if mr.Exists(key) {
		t.Fatalf("expected Redis key %q deleted after owner release", key)
	}
}

func TestHub_MultiReplicaRedisCoordination_DeviceSyncLeaseConflictTakeoverAndCleanShutdown(t *testing.T) {
	ctx := context.Background()
	mr := miniredis.RunT(t)

	// Warm up runtime and capture baseline goroutines to verify clean teardown with zero pub/sub leaks.
	runtime.GC()
	time.Sleep(20 * time.Millisecond)
	baselineGoroutines := runtime.NumGoroutine()

	coord1, err := NewRedisCoordinator(ctx, RedisCoordinatorConfig{
		RedisURL: "redis://" + mr.Addr(),
	})
	if err != nil {
		t.Fatalf("NewRedisCoordinator(1): %v", err)
	}
	coord2, err := NewRedisCoordinator(ctx, RedisCoordinatorConfig{
		RedisURL: "redis://" + mr.Addr(),
	})
	if err != nil {
		_ = coord1.Close()
		t.Fatalf("NewRedisCoordinator(2): %v", err)
	}

	var (
		hub1EvictedMu sync.Mutex
		hub1Evicted   []EvictedLease
	)
	hub1, err := NewHub(ctx, Config{
		Coordinator: coord1,
		InstanceID:  "replica-1",
		LeaseTTL:    20 * time.Second,
		OnLeaseEvicted: func(ev EvictedLease) {
			hub1EvictedMu.Lock()
			hub1Evicted = append(hub1Evicted, ev)
			hub1EvictedMu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("NewHub(hub1): %v", err)
	}

	hub2, err := NewHub(ctx, Config{
		Coordinator: coord2,
		InstanceID:  "replica-2",
		LeaseTTL:    20 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewHub(hub2): %v", err)
	}

	sub2Ch, unsub2 := hub2.SubscribeEvents()
	var ctrlCallsOnHub1 atomic.Int32

	// 1. Register device on hub1 -> hub2 receives cluster broadcast and lists the device!
	const serial = "Qin2Pro_HA_001"
	dev := sampleDevice(serial)
	dev.Platform = protocol.PlatformHarmonyOS
	dev.OSVersion = "HarmonyOS NEXT 5.0.0"

	gen1, err := hub1.RegisterAgent(ctx, sampleAgent("agent-ha-1"), []protocol.DeviceSnapshot{dev}, func(_ context.Context, _ protocol.ControlEnvelope) (protocol.ControlAckPayload, error) {
		ctrlCallsOnHub1.Add(1)
		return protocol.ControlAckPayload{OK: true}, nil
	})
	if err != nil {
		t.Fatalf("hub1.RegisterAgent: %v", err)
	}

	select {
	case ev := <-sub2Ch:
		if ev.Type != EventDevicesSnapshot || len(ev.Devices) != 1 || ev.Devices[0].Serial != serial {
			t.Fatalf("hub2 subscriber received unexpected event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for hub2 to receive devices.snapshot cluster broadcast from hub1")
	}

	hub2Devs := hub2.ListDevices(protocol.DefaultWorkspaceID)
	if len(hub2Devs) != 1 || hub2Devs[0].Serial != serial || hub2Devs[0].State != protocol.DeviceStateIdle {
		t.Fatalf("hub2.ListDevices() = %+v, want 1 IDLE device synced from hub1", hub2Devs)
	}

	// Cross-replica AgentControlSender forwarding works transparently from hub2 -> hub1!
	remoteSender, ok := hub2.AgentControlSender("agent-ha-1")
	if !ok || remoteSender == nil {
		t.Fatal("expected hub2.AgentControlSender(agent-ha-1) to return cluster-proxied ControlSender")
	}
	pingEnv, _ := protocol.NewControlEnvelope(protocol.CtrlSessionStop, "req_ha_rpc", time.Now().UnixMilli(), protocol.SessionStopPayload{SessionID: "noop"})
	ack, err := remoteSender(ctx, pingEnv)
	if err != nil || !ack.OK || ctrlCallsOnHub1.Load() != 1 {
		t.Fatalf("cross-replica control RPC failed: ack=%+v err=%v calls=%d", ack, err, ctrlCallsOnHub1.Load())
	}

	// 2. Alice acquires lease on hub1 -> hub2 sees device BUSY (owner Alice) AND Bob non-force AcquireLease on hub2 is rejected!
	aliceSess, _, err := hub1.AcquireLease(ctx, AcquireLeaseReq{
		WorkspaceID:   protocol.DefaultWorkspaceID,
		Serial:        serial,
		OwnerUserID:   "usr_alice",
		OwnerName:     "Alice",
		OwnerRole:     "member",
		QualityPreset: protocol.QualityHD,
	})
	if err != nil {
		t.Fatalf("hub1.AcquireLease(Alice): %v", err)
	}

	waitUntil(t, 2*time.Second, "hub2 device state BUSY owned by Alice", func() bool {
		snap, exists := hub2.GetDevice(protocol.DefaultWorkspaceID, serial)
		return exists && snap.State == protocol.DeviceStateBusy && snap.Lease != nil && snap.Lease.OwnerName == "Alice" && snap.Lease.LeaseID == aliceSess.LeaseID
	})

	// Bob attempts non-force AcquireLease on hub2 -> MUST fail with ErrDeviceBusy naming Alice!
	_, _, bobErr := hub2.AcquireLease(ctx, AcquireLeaseReq{
		WorkspaceID: protocol.DefaultWorkspaceID,
		Serial:      serial,
		OwnerUserID: "usr_bob",
		OwnerName:   "Bob",
		OwnerRole:   "member",
		Takeover:    false,
	})
	if !errors.Is(bobErr, ErrDeviceBusy) {
		t.Fatalf("Bob non-force AcquireLease on hub2 = %v, want ErrDeviceBusy", bobErr)
	}
	var busyDetail *DeviceBusyError
	if !errors.As(bobErr, &busyDetail) || busyDetail.OwnerName != "Alice" {
		t.Fatalf("expected DeviceBusyError with OwnerName=Alice, got %v", bobErr)
	}

	// Bob attempting unauthorized Takeover=true (non-admin, different user) on hub2 MUST also be rejected!
	_, _, bobTakeoverErr := hub2.AcquireLease(ctx, AcquireLeaseReq{
		WorkspaceID: protocol.DefaultWorkspaceID,
		Serial:      serial,
		OwnerUserID: "usr_bob",
		OwnerName:   "Bob",
		OwnerRole:   "member",
		Takeover:    true,
	})
	if !errors.Is(bobTakeoverErr, ErrDeviceBusy) {
		t.Fatalf("Bob unauthorized takeover on hub2 = %v, want ErrDeviceBusy", bobTakeoverErr)
	}

	// 3. Admin performs force=true (Takeover=true) on hub2 -> hub1 sees new lease owner Admin,
	//    evicts Alice locally on hub1, and Alice's stale ReleaseLease cannot delete Admin's active Redis lock!
	adminSess, adminSender, err := hub2.AcquireLease(ctx, AcquireLeaseReq{
		WorkspaceID:   protocol.DefaultWorkspaceID,
		Serial:        serial,
		OwnerUserID:   "usr_admin",
		OwnerName:     "Admin",
		OwnerRole:     "admin",
		QualityPreset: protocol.QualityOriginal,
		Takeover:      true,
	})
	if err != nil || adminSender == nil {
		t.Fatalf("Admin takeover AcquireLease on hub2 failed: sender=%v err=%v", adminSender, err)
	}

	waitUntil(t, 2*time.Second, "hub1 device lease updated to Admin and Alice session evicted", func() bool {
		snap, exists := hub1.GetDevice(protocol.DefaultWorkspaceID, serial)
		if !exists || snap.State != protocol.DeviceStateBusy || snap.Lease == nil || snap.Lease.OwnerName != "Admin" || snap.Lease.LeaseID != adminSess.LeaseID {
			return false
		}
		hub1EvictedMu.Lock()
		evCount := len(hub1Evicted)
		hub1EvictedMu.Unlock()
		return evCount == 1
	})

	hub1EvictedMu.Lock()
	if hub1Evicted[0].Session.SessionID != aliceSess.SessionID || hub1Evicted[0].Reason != "takeover" {
		hub1EvictedMu.Unlock()
		t.Fatalf("unexpected hub1 eviction record: %+v", hub1Evicted[0])
	}
	hub1EvictedMu.Unlock()

	// Alice's stale cleanup attempts (using LeaseID, SessionID, or ReleaseSessionByUser on hub1 & hub2) MUST all fail to touch Admin's lock!
	if released, _ := hub1.ReleaseLease(serial, aliceSess.LeaseID); released {
		t.Fatal("stale hub1.ReleaseLease(aliceLeaseID) wrongly released Admin's takeover lock")
	}
	if released, _ := hub1.ReleaseLease(serial, aliceSess.SessionID); released {
		t.Fatal("stale hub1.ReleaseLease(aliceSessionID) wrongly released Admin's takeover lock")
	}
	if released, _ := hub2.ReleaseLease(serial, aliceSess.LeaseID); released {
		t.Fatal("stale hub2.ReleaseLease(aliceLeaseID) wrongly released Admin's takeover lock")
	}
	if released, _, _, _ := hub1.ReleaseSessionByUser(aliceSess.SessionID, auth.Principal{
		UserID:      "usr_alice",
		Username:    "Alice",
		Role:        "member",
		WorkspaceID: protocol.DefaultWorkspaceID,
	}); released {
		t.Fatal("stale hub1.ReleaseSessionByUser(aliceSessionID) wrongly released Admin's takeover lock")
	}

	// Verify Redis key directly in miniredis still holds Admin's active lock!
	const redisLeaseKey = "aerotest:lease:default:" + serial
	rawLock, err := mr.Get(redisLeaseKey)
	if err != nil {
		t.Fatalf("expected active Redis lock %q to remain in miniredis: %v", redisLeaseKey, err)
	}
	var activeRedisLease protocol.LeaseInfo
	if err := json.Unmarshal([]byte(rawLock), &activeRedisLease); err != nil {
		t.Fatalf("unmarshal active Redis lock: %v", err)
	}
	if activeRedisLease.LeaseID != adminSess.LeaseID || activeRedisLease.OwnerName != "Admin" {
		t.Fatalf("Redis lock mutated by stale release: got %+v, want Admin (%s)", activeRedisLease, adminSess.LeaseID)
	}

	// Admin releases active lease on hub2 -> both hub2 and hub1 transition back to IDLE and Redis key is deleted!
	if released, _ := hub2.ReleaseLease(serial, adminSess.LeaseID); !released {
		t.Fatal("expected Admin ReleaseLease on hub2 to succeed")
	}
	if mr.Exists(redisLeaseKey) {
		t.Fatalf("expected Redis lock %q deleted after Admin release", redisLeaseKey)
	}
	waitUntil(t, 2*time.Second, "hub1 device state returns to IDLE after Admin release on hub2", func() bool {
		snap, exists := hub1.GetDevice(protocol.DefaultWorkspaceID, serial)
		return exists && snap.State == protocol.DeviceStateIdle && snap.Lease == nil
	})

	// Agent disconnects from hub1 -> hub2 transitions device to OFFLINE!
	hub1.UnregisterAgent(ctx, "agent-ha-1", gen1)
	waitUntil(t, 2*time.Second, "hub2 device state transitions to OFFLINE on hub1 agent disconnect", func() bool {
		snap, exists := hub2.GetDevice(protocol.DefaultWorkspaceID, serial)
		return exists && snap.State == protocol.DeviceStateOffline && snap.Lease == nil
	})

	// 4. Clean teardown: Close() shuts down all Redis pub/sub goroutines cleanly with zero leaks.
	unsub2()
	if err := hub1.Close(); err != nil {
		t.Fatalf("hub1.Close(): %v", err)
	}
	if err := hub2.Close(); err != nil {
		t.Fatalf("hub2.Close(): %v", err)
	}
	if err := coord1.Close(); err != nil {
		t.Fatalf("coord1.Close(): %v", err)
	}
	if err := coord2.Close(); err != nil {
		t.Fatalf("coord2.Close(): %v", err)
	}
	// Idempotent double-close check
	if err := coord1.Close(); err != nil {
		t.Fatalf("idempotent coord1.Close(): %v", err)
	}

	waitUntil(t, 2*time.Second, "all Redis pub/sub goroutines to exit cleanly", func() bool {
		runtime.GC()
		// Allow small +/- 2 variance for Go runtime background GC/timer workers.
		return runtime.NumGoroutine() <= baselineGoroutines+2
	})
}

func TestHub_MultiReplicaConcurrentContentionAndAliasSync(t *testing.T) {
	ctx := context.Background()
	mr := miniredis.RunT(t)

	coord1, err := NewRedisCoordinator(ctx, RedisCoordinatorConfig{RedisURL: mr.Addr()})
	if err != nil {
		t.Fatalf("NewRedisCoordinator(1): %v", err)
	}
	defer func() { _ = coord1.Close() }()

	coord2, err := NewRedisCoordinator(ctx, RedisCoordinatorConfig{RedisURL: mr.Addr()})
	if err != nil {
		t.Fatalf("NewRedisCoordinator(2): %v", err)
	}
	defer func() { _ = coord2.Close() }()

	hub1, err := NewHub(ctx, Config{Coordinator: coord1, InstanceID: "node-a"})
	if err != nil {
		t.Fatalf("NewHub(1): %v", err)
	}
	defer func() { _ = hub1.Close() }()

	hub2, err := NewHub(ctx, Config{Coordinator: coord2, InstanceID: "node-b"})
	if err != nil {
		t.Fatalf("NewHub(2): %v", err)
	}
	defer func() { _ = hub2.Close() }()

	const serial = "PIXEL_9_CLUSTER_RACE"
	if _, err := hub1.RegisterAgent(ctx, sampleAgent("agent-race-1"), []protocol.DeviceSnapshot{sampleDevice(serial)}, noopCtrlSender); err != nil {
		t.Fatalf("hub1.RegisterAgent: %v", err)
	}
	waitUntil(t, 2*time.Second, "hub2 sees registered device", func() bool {
		_, ok := hub2.GetDevice(protocol.DefaultWorkspaceID, serial)
		return ok
	})

	// Update alias on hub2 -> hub1 receives cluster broadcast
	if _, err := hub2.UpdateDeviceAlias(ctx, protocol.DefaultWorkspaceID, serial, "集群共享旗舰机"); err != nil {
		t.Fatalf("hub2.UpdateDeviceAlias: %v", err)
	}
	waitUntil(t, 2*time.Second, "hub1 receives alias update from hub2", func() bool {
		d, ok := hub1.GetDevice(protocol.DefaultWorkspaceID, serial)
		return ok && d.Alias == "集群共享旗舰机"
	})

	// 20 goroutines race across hub1 (even) and hub2 (odd) simultaneously
	const totalContenders = 20
	var (
		wg      sync.WaitGroup
		wins    atomic.Int32
		busies  atomic.Int32
		startCh = make(chan struct{})
	)
	for i := 0; i < totalContenders; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-startCh
			targetHub := hub1
			if idx%2 == 1 {
				targetHub = hub2
			}
			_, _, acqErr := targetHub.AcquireLease(ctx, AcquireLeaseReq{
				WorkspaceID: protocol.DefaultWorkspaceID,
				Serial:      serial,
				OwnerUserID: "usr_" + string(rune('A'+idx)),
				OwnerName:   "Contender",
			})
			if acqErr == nil {
				wins.Add(1)
				return
			}
			if errors.Is(acqErr, ErrDeviceBusy) {
				busies.Add(1)
				return
			}
			t.Errorf("unexpected AcquireLease error on idx %d: %v", idx, acqErr)
		}(i)
	}
	close(startCh)
	wg.Wait()

	if wins.Load() != 1 || busies.Load() != totalContenders-1 {
		t.Fatalf("cross-replica CAS contention: wins=%d busies=%d, want 1 win and %d busy", wins.Load(), busies.Load(), totalContenders-1)
	}
}

func TestCoordinator_AtomicSameOwnerTakeoverAndMalformedURLRedaction(t *testing.T) {
	ctx := context.Background()

	// 1. Malformed '%' escape inside Redis password or query param MUST NEVER leak in NewRedisCoordinator error
	for _, badRedisURL := range []string{
		"redis://:MySecret%2Pass@127.0.0.1:6379/0",
		"rediss://default:MySecret%2Pass@127.0.0.1:6380/0?token=MyQuerySecret%2Tok",
		"redis://127.0.0.1:1/0?password=MySecret%2Pass",
	} {
		shortCtx, cancel := context.WithTimeout(ctx, time.Second)
		_, err := NewRedisCoordinator(shortCtx, RedisCoordinatorConfig{RedisURL: badRedisURL})
		cancel()
		if err == nil {
			t.Fatalf("expected error for malformed Redis URL %q, got nil", redactRedisURL(badRedisURL))
		}
		if strings.Contains(err.Error(), "MySecret") || strings.Contains(err.Error(), "MyQuerySecret") {
			t.Fatalf("SECURITY LEAK: Redis secret leaked in NewRedisCoordinator error: %v", err)
		}
	}

	// 2. Verify single-call atomic takeoverOwnerUserID (ARGV[4]) on both MemoryCoordinator and RedisCoordinator
	mr := miniredis.RunT(t)
	rc, err := NewRedisCoordinator(ctx, RedisCoordinatorConfig{RedisURL: "redis://" + mr.Addr()})
	if err != nil {
		t.Fatalf("NewRedisCoordinator: %v", err)
	}
	defer func() { _ = rc.Close() }()

	mc := NewMemoryCoordinator()
	defer func() { _ = mc.Close() }()

	for _, coord := range []Coordinator{mc, rc} {
		alice1 := protocol.LeaseInfo{
			SessionID:   "ses_a1",
			LeaseID:     "lse_a1",
			OwnerUserID: "usr_alice",
			OwnerName:   "Alice",
		}
		acq, prev, err := coord.AcquireLeaseLock(ctx, "default", "DEV_SAME_OWNER", alice1, 10*time.Second, false)
		if err != nil || !acq || prev != nil {
			t.Fatalf("[%s] initial acquire = (%v, %+v, %v)", coord.DriverName(), acq, prev, err)
		}

		// Bob (non-admin: force=false, takeoverOwnerUserID="usr_bob") MUST be atomically rejected!
		bobTry := protocol.LeaseInfo{
			SessionID:   "ses_b1",
			LeaseID:     "lse_b1",
			OwnerUserID: "usr_bob",
			OwnerName:   "Bob",
		}
		acq, prev, err = coord.AcquireLeaseLock(ctx, "default", "DEV_SAME_OWNER", bobTry, 10*time.Second, false, "usr_bob")
		if err != nil || acq || prev == nil || prev.LeaseID != "lse_a1" {
			t.Fatalf("[%s] non-owner takeover should fail with Alice lease, got (%v, %+v, %v)", coord.DriverName(), acq, prev, err)
		}

		// Alice (non-admin: force=false, takeoverOwnerUserID="usr_alice") MUST atomically succeed in 1 roundtrip!
		alice2 := protocol.LeaseInfo{
			SessionID:   "ses_a2",
			LeaseID:     "lse_a2",
			OwnerUserID: "usr_alice",
			OwnerName:   "Alice",
		}
		acq, prev, err = coord.AcquireLeaseLock(ctx, "default", "DEV_SAME_OWNER", alice2, 10*time.Second, false, "usr_alice")
		if err != nil || !acq || prev == nil || prev.LeaseID != "lse_a1" {
			t.Fatalf("[%s] atomic same-owner takeover failed: got (%v, %+v, %v)", coord.DriverName(), acq, prev, err)
		}
	}

	// 3. End-to-end Hub multi-replica non-admin same-owner takeover vs non-owner rejection
	coord1, err := NewRedisCoordinator(ctx, RedisCoordinatorConfig{RedisURL: "redis://" + mr.Addr()})
	if err != nil {
		t.Fatalf("coord1: %v", err)
	}
	defer func() { _ = coord1.Close() }()
	coord2, err := NewRedisCoordinator(ctx, RedisCoordinatorConfig{RedisURL: "redis://" + mr.Addr()})
	if err != nil {
		t.Fatalf("coord2: %v", err)
	}
	defer func() { _ = coord2.Close() }()

	hub1, err := NewHub(ctx, Config{Coordinator: coord1, InstanceID: "toctou-1"})
	if err != nil {
		t.Fatalf("hub1: %v", err)
	}
	defer func() { _ = hub1.Close() }()
	hub2, err := NewHub(ctx, Config{Coordinator: coord2, InstanceID: "toctou-2"})
	if err != nil {
		t.Fatalf("hub2: %v", err)
	}
	defer func() { _ = hub2.Close() }()

	const serial = "DEV_HUB_TOCTOU"
	if _, err := hub1.RegisterAgent(ctx, sampleAgent("agent-toctou"), []protocol.DeviceSnapshot{sampleDevice(serial)}, noopCtrlSender); err != nil {
		t.Fatalf("RegisterAgent: %v", err)
	}
	waitUntil(t, 2*time.Second, "hub2 sees DEV_HUB_TOCTOU", func() bool {
		_, ok := hub2.GetDevice(protocol.DefaultWorkspaceID, serial)
		return ok
	})

	sess1, _, err := hub1.AcquireLease(ctx, AcquireLeaseReq{
		Serial:      serial,
		OwnerUserID: "usr_alice",
		OwnerName:   "Alice",
		OwnerRole:   "member",
	})
	if err != nil {
		t.Fatalf("hub1 Alice acquire: %v", err)
	}

	// Non-admin Alice on hub2 performs Takeover: true -> succeeds atomically!
	sess2, _, err := hub2.AcquireLease(ctx, AcquireLeaseReq{
		Serial:      serial,
		OwnerUserID: "usr_alice",
		OwnerName:   "Alice",
		OwnerRole:   "member",
		Takeover:    true,
	})
	if err != nil || sess2.LeaseID == sess1.LeaseID {
		t.Fatalf("hub2 non-admin same-owner takeover failed: sess2=%+v err=%v", sess2, err)
	}

	// Non-admin Bob on hub1 performs Takeover: true -> rejected with ErrDeviceBusy!
	if _, _, err := hub1.AcquireLease(ctx, AcquireLeaseReq{
		Serial:      serial,
		OwnerUserID: "usr_bob",
		OwnerName:   "Bob",
		OwnerRole:   "member",
		Takeover:    true,
	}); !errors.Is(err, ErrDeviceBusy) {
		t.Fatalf("hub1 non-admin Bob takeover = %v, want ErrDeviceBusy", err)
	}
}

func TestHub_CrossReplicaControlDeadlinePropagation(t *testing.T) {
	ctx := context.Background()
	mr := miniredis.RunT(t)

	coord1, err := NewRedisCoordinator(ctx, RedisCoordinatorConfig{RedisURL: "redis://" + mr.Addr()})
	if err != nil {
		t.Fatalf("coord1: %v", err)
	}
	defer func() { _ = coord1.Close() }()
	coord2, err := NewRedisCoordinator(ctx, RedisCoordinatorConfig{RedisURL: "redis://" + mr.Addr()})
	if err != nil {
		t.Fatalf("coord2: %v", err)
	}
	defer func() { _ = coord2.Close() }()

	hub1, err := NewHub(ctx, Config{Coordinator: coord1, InstanceID: "deadline-1"})
	if err != nil {
		t.Fatalf("hub1: %v", err)
	}
	defer func() { _ = hub1.Close() }()
	hub2, err := NewHub(ctx, Config{Coordinator: coord2, InstanceID: "deadline-2"})
	if err != nil {
		t.Fatalf("hub2: %v", err)
	}
	defer func() { _ = hub2.Close() }()

	observedRemainingCh := make(chan time.Duration, 2)
	const serial = "DEV_LONG_APK_INSTALL"
	if _, err := hub1.RegisterAgent(ctx, sampleAgent("agent-deadline"), []protocol.DeviceSnapshot{sampleDevice(serial)}, func(rpcCtx context.Context, _ protocol.ControlEnvelope) (protocol.ControlAckPayload, error) {
		if dl, ok := rpcCtx.Deadline(); ok {
			observedRemainingCh <- time.Until(dl)
		} else {
			observedRemainingCh <- 0
		}
		return protocol.ControlAckPayload{OK: true}, nil
	}); err != nil {
		t.Fatalf("RegisterAgent: %v", err)
	}

	waitUntil(t, 2*time.Second, "hub2 sees DEV_LONG_APK_INSTALL", func() bool {
		_, ok := hub2.GetDevice(protocol.DefaultWorkspaceID, serial)
		return ok
	})

	sender, ok := hub2.AgentControlSender("agent-deadline")
	if !ok || sender == nil {
		t.Fatal("expected remote ControlSender on hub2")
	}

	// Simulate a 95s APK/HAP install deadline (> default 8s)
	longCtx, cancel := context.WithTimeout(ctx, 95*time.Second)
	defer cancel()
	env, _ := protocol.NewControlEnvelope(protocol.CtrlSessionStop, "req_long_install", time.Now().UnixMilli(), protocol.SessionStopPayload{SessionID: "s1"})
	ack, err := sender(longCtx, env)
	if err != nil || !ack.OK {
		t.Fatalf("cross-replica long control call failed: ack=%+v err=%v", ack, err)
	}

	select {
	case rem := <-observedRemainingCh:
		if rem < 80*time.Second {
			t.Fatalf("expected propagated deadline > 80s on hub1 for 95s caller deadline, got %s", rem)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for observed rpcCtx deadline on hub1")
	}
}
