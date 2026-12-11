package hub

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	DefaultWatchdogInterval       = 3 * time.Second
	DefaultWatchdogMaxIdle        = 12 * time.Second
	HighBatteryTempThresholdC     = 42.0
	ProlongedFullChargeThreshold  = 72 * time.Hour
	DefaultThermalWebhookCooldown = 10 * time.Minute
	thermalWebhookSettingKey      = "thermal_webhook_url"
	eventSubscriberBufSize        = 64
	defaultRemoteCtrlTimeout      = 8 * time.Second
	minRemoteCtrlTimeout          = 100 * time.Millisecond
	maxRemoteCtrlTimeout          = 5 * time.Minute
)

var (
	ErrDeviceNotFound  = errors.New("hub: device not found")
	ErrDeviceOffline   = errors.New("hub: device is offline")
	ErrDeviceBusy      = errors.New("hub: device is busy")
	ErrSessionNotFound = errors.New("hub: session not found")
	ErrForbidden       = errors.New("hub: forbidden")
)

// DeviceBusyError wraps ErrDeviceBusy with current lease owner metadata for 409 Conflict responses.
type DeviceBusyError struct {
	Serial      string
	OwnerUserID string
	OwnerName   string
}

func (e *DeviceBusyError) Error() string {
	owner := strings.TrimSpace(e.OwnerName)
	if owner == "" {
		owner = e.OwnerUserID
	}
	return fmt.Sprintf("hub: device %s is currently in use by %s", e.Serial, owner)
}

func (e *DeviceBusyError) Unwrap() error {
	return ErrDeviceBusy
}

// ControlSender dispatches a Server -> Agent ControlEnvelope and awaits its ControlAckPayload.
type ControlSender func(ctx context.Context, env protocol.ControlEnvelope) (protocol.ControlAckPayload, error)

// HubEventType matches @aerotest/protocol HubEventType ("devices.snapshot" | "device.updated" | "device.offline").
type HubEventType string

const (
	EventDevicesSnapshot HubEventType = "devices.snapshot"
	EventDeviceUpdated   HubEventType = "device.updated"
	EventDeviceOffline   HubEventType = "device.offline"
)

// HubEvent matches @aerotest/protocol HubEvent JSON wire contract.
type HubEvent struct {
	Type      HubEventType              `json:"type"`
	Timestamp int64                     `json:"ts"`
	Devices   []protocol.DeviceSnapshot `json:"devices,omitempty"`
	Device    *protocol.DeviceSnapshot  `json:"device,omitempty"`
	Serial    string                    `json:"serial,omitempty"`
}

// AcquireLeaseReq specifies parameters for acquiring an exclusive device control lease.
type AcquireLeaseReq struct {
	WorkspaceID     string
	Serial          string
	OwnerUserID     string
	OwnerName       string
	OwnerRole       string
	QualityPreset   protocol.QualityPresetName
	Takeover        bool
	MaxIdleOverride time.Duration
}

// SessionRecord stores authoritative metadata for an active remote control session lease.
type SessionRecord struct {
	SessionID        string                     `json:"sessionId"`
	LeaseID          string                     `json:"leaseId"`
	Serial           string                     `json:"serial"`
	WorkspaceID      string                     `json:"workspaceId"`
	AgentID          string                     `json:"agentId"`
	OwnerUserID      string                     `json:"ownerUserId"`
	OwnerName        string                     `json:"ownerName"`
	QualityPreset    protocol.QualityPresetName `json:"qualityPreset"`
	Quality          protocol.QualityConfig     `json:"quality"`
	AcquiredAt       int64                      `json:"acquiredAt"`
	LastActiveAt     int64                      `json:"lastActiveAt"`
	ViewerAttached   bool                       `json:"viewerAttached"`
	HadViewer        bool                       `json:"hadViewer"`
	ViewerDetachedAt int64                      `json:"viewerDetachedAt,omitempty"`
	MaxIdleMs        int64                      `json:"maxIdleMs,omitempty"`

	lastCoordRenewAt int64
}

// EvictedLease carries context when an active session lease is evicted due to takeover,
// watchdog inactivity expiration, device unplug, or agent disconnect.
type EvictedLease struct {
	Session     SessionRecord
	SendControl ControlSender
	Reason      string
}

// Config configures Hub.
type Config struct {
	Store                  store.Store
	Coordinator            Coordinator
	InstanceID             string
	LeaseTTL               time.Duration
	ThermalWebhookURL      string
	ThermalWebhookCooldown time.Duration
	AllowLoopbackWebhook   bool
	HTTPClient             *http.Client
	OnLeaseEvicted         func(ev EvictedLease)
	Now                    func() time.Time
}

type agentEntry struct {
	info     protocol.AgentInfo
	connGen  uint64
	online   bool
	sendCtrl ControlSender
}

type leaseReleaseTarget struct {
	workspaceID string
	serial      string
	leaseID     string
}

type remoteCtrlReply struct {
	ack protocol.ControlAckPayload
	err error
}

// Hub maintains the authoritative in-memory registry of connected Agents, device states,
// CAS session leases, distributed multi-replica coordination, watchdog expiration, and frontend event subscriptions.
type Hub struct {
	store                  store.Store
	coord                  Coordinator
	ownsCoord              bool
	instanceID             string
	leaseTTL               time.Duration
	thermalWebhookURL      string
	thermalWebhookCooldown time.Duration
	allowLoopbackWebhook   bool
	httpClient             *http.Client
	nowFn                  func() time.Time

	bgCtx     context.Context
	bgCancel  context.CancelFunc
	closeOnce sync.Once
	webhookWG sync.WaitGroup

	persistMu sync.Mutex
	leaseMu   sync.Mutex

	mu                   sync.RWMutex
	agents               map[string]*agentEntry
	devices              map[string]protocol.DeviceSnapshot
	deviceOwners         map[string]string
	agentOwners          map[string]string
	remoteLeaseSerials   map[string]string
	sessions             map[string]*SessionRecord
	subscribers          map[uint64]chan HubEvent
	nextSubID            uint64
	onLeaseEvicted       func(ev EvictedLease)
	lastThermalWebhookAt map[string]int64

	rpcMu             sync.Mutex
	pendingRemoteCtrl map[string]chan remoteCtrlReply
}

// NewHub initializes Hub, connects to Coordinator (defaulting to MemoryCoordinator),
// and hydrates historical persisted devices from Store in OFFLINE state (never stale BUSY/IDLE).
func NewHub(ctx context.Context, cfg Config) (*Hub, error) {
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	instID := strings.TrimSpace(cfg.InstanceID)
	if instID == "" {
		generated, err := randomHubID("hub_", 8)
		if err != nil {
			return nil, err
		}
		instID = generated
	}

	leaseTTL := cfg.LeaseTTL
	if leaseTTL <= 0 {
		leaseTTL = DefaultLeaseLockTTL
	}

	coord := cfg.Coordinator
	ownsCoord := false
	if coord == nil {
		coord = NewMemoryCoordinatorWithClock(nowFn)
		ownsCoord = true
	}

	bgCtx, bgCancel := context.WithCancel(context.Background())

	webhookCooldown := cfg.ThermalWebhookCooldown
	if webhookCooldown <= 0 {
		webhookCooldown = DefaultThermalWebhookCooldown
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = newSSRFSafeWebhookHTTPClient(cfg.AllowLoopbackWebhook)
	}

	h := &Hub{
		store:                  cfg.Store,
		coord:                  coord,
		ownsCoord:              ownsCoord,
		instanceID:             instID,
		leaseTTL:               leaseTTL,
		thermalWebhookURL:      strings.TrimSpace(cfg.ThermalWebhookURL),
		thermalWebhookCooldown: webhookCooldown,
		allowLoopbackWebhook:   cfg.AllowLoopbackWebhook,
		httpClient:             httpClient,
		nowFn:                  nowFn,
		bgCtx:                  bgCtx,
		bgCancel:               bgCancel,
		agents:                 make(map[string]*agentEntry),
		devices:                make(map[string]protocol.DeviceSnapshot),
		deviceOwners:           make(map[string]string),
		agentOwners:            make(map[string]string),
		remoteLeaseSerials:     make(map[string]string),
		sessions:               make(map[string]*SessionRecord),
		subscribers:            make(map[uint64]chan HubEvent),
		onLeaseEvicted:         cfg.OnLeaseEvicted,
		lastThermalWebhookAt:   make(map[string]int64),
		pendingRemoteCtrl:      make(map[string]chan remoteCtrlReply),
	}

	if cfg.Store != nil {
		persisted, err := cfg.Store.ListDevices(ctx, "")
		if err != nil {
			bgCancel()
			if ownsCoord {
				_ = coord.Close()
			}
			return nil, fmt.Errorf("hub: hydrate persisted devices: %w", err)
		}
		for _, d := range persisted {
			if strings.TrimSpace(d.WorkspaceID) == "" {
				d.WorkspaceID = protocol.DefaultWorkspaceID
			}
			d.Platform = d.EffectivePlatform()
			d.ConnectionType = d.EffectiveConnectionType()
			d.State = protocol.DeviceStateOffline
			d.Lease = nil
			h.devices[d.Serial] = d
		}
	}

	if err := h.coord.SubscribeClusterEvents(bgCtx, h.handleClusterEvent); err != nil {
		bgCancel()
		if ownsCoord {
			_ = coord.Close()
		}
		return nil, fmt.Errorf("hub: subscribe cluster events: %w", err)
	}

	return h, nil
}

// Store returns the underlying persistence Store configured for this Hub (may be nil in pure in-memory tests).
func (h *Hub) Store() store.Store {
	return h.store
}

// Coordinator returns the active Coordinator ("memory" or "redis") backing this Hub.
func (h *Hub) Coordinator() Coordinator {
	return h.coord
}

// InstanceID returns the unique cluster instance identifier of this Hub replica.
func (h *Hub) InstanceID() string {
	return h.instanceID
}

// Close tears down cluster subscriptions and closes the owned Coordinator if created internally.
func (h *Hub) Close() error {
	var closeErr error
	h.closeOnce.Do(func() {
		h.bgCancel()

		h.rpcMu.Lock()
		for id, ch := range h.pendingRemoteCtrl {
			delete(h.pendingRemoteCtrl, id)
			select {
			case ch <- remoteCtrlReply{err: errors.New("hub: closed")}:
			default:
			}
		}
		h.rpcMu.Unlock()

		if h.ownsCoord && h.coord != nil {
			closeErr = h.coord.Close()
		}
		h.webhookWG.Wait()
	})
	return closeErr
}

// SetOnLeaseEvicted registers or updates the lease eviction callback.
func (h *Hub) SetOnLeaseEvicted(fn func(ev EvictedLease)) {
	h.mu.Lock()
	h.onLeaseEvicted = fn
	h.mu.Unlock()
}

// RegisterAgent registers (or re-registers) an Agent connection with a monotonically increasing connGen,
// merges persisted device aliases, updates online states, persists records to Store, and broadcasts devices.snapshot.
func (h *Hub) RegisterAgent(
	ctx context.Context,
	info protocol.AgentInfo,
	devices []protocol.DeviceSnapshot,
	sendCtrlFn ControlSender,
) (uint64, error) {
	agentID := strings.TrimSpace(info.ID)
	if agentID == "" {
		return 0, errors.New("hub: agent id must not be empty")
	}
	if sendCtrlFn == nil {
		return 0, errors.New("hub: ControlSender must not be nil")
	}

	nowMillis := h.nowFn().UnixMilli()
	info.ID = agentID
	if strings.TrimSpace(info.WorkspaceID) == "" {
		info.WorkspaceID = protocol.DefaultWorkspaceID
	}
	info.LastSeenAt = nowMillis

	var (
		connGen         uint64
		toPersistDevs   []protocol.DeviceSnapshot
		clusterOnline   []protocol.DeviceSnapshot
		offlineSerials  []string
		releasesToCoord []leaseReleaseTarget
		evictions       []EvictedLease
		evictCallback   func(EvictedLease)
		snapshotToSend  HubEvent
	)

	incomingSet := make(map[string]struct{}, len(devices))
	for _, d := range devices {
		ser := strings.TrimSpace(d.Serial)
		if ser != "" {
			incomingSet[ser] = struct{}{}
		}
	}

	h.mu.Lock()
	evictCallback = h.onLeaseEvicted

	ag, exists := h.agents[agentID]
	if !exists {
		ag = &agentEntry{}
		h.agents[agentID] = ag
	}
	ag.connGen++
	connGen = ag.connGen
	ag.info = info
	ag.online = true
	ag.sendCtrl = sendCtrlFn
	h.agentOwners[agentID] = h.instanceID

	// Mark any previously online device belonging to this agent that is missing from the new register payload as OFFLINE.
	for ser, prev := range h.devices {
		if prev.AgentID != agentID {
			continue
		}
		if _, stillAttached := incomingSet[ser]; stillAttached {
			continue
		}
		if prev.Lease != nil {
			releasesToCoord = append(releasesToCoord, leaseReleaseTarget{
				workspaceID: prev.WorkspaceID,
				serial:      ser,
				leaseID:     prev.Lease.LeaseID,
			})
			delete(h.remoteLeaseSerials, ser)
			if sess, ok := h.sessions[prev.Lease.SessionID]; ok {
				delete(h.sessions, prev.Lease.SessionID)
				evictions = append(evictions, EvictedLease{
					Session:     *sess,
					SendControl: sendCtrlFn,
					Reason:      "device_missing_on_agent_register",
				})
			}
			prev.Lease = nil
		}
		delete(h.deviceOwners, ser)
		prev.State = protocol.DeviceStateOffline
		prev.HumanTakeoverReason = ""
		prev.HumanTakeoverAt = 0
		h.devices[ser] = prev
		offlineSerials = append(offlineSerials, ser)
	}

	var webhookAlerts []protocol.DeviceSnapshot

	// Merge incoming online devices, preserving persisted aliases and active valid leases on clean control-channel reconnects.
	for _, d := range devices {
		d.Serial = strings.TrimSpace(d.Serial)
		if d.Serial == "" {
			continue
		}
		d.AgentID = agentID
		if strings.TrimSpace(d.WorkspaceID) == "" {
			d.WorkspaceID = info.WorkspaceID
		}
		d.Platform = d.EffectivePlatform()
		d.ConnectionType = d.EffectiveConnectionType()
		d.LastOnlineAt = nowMillis

		var prevPtr *protocol.DeviceSnapshot
		if prev, ok := h.devices[d.Serial]; ok {
			prevCopy := prev
			prevPtr = &prevCopy
			if d.Alias == "" && prev.Alias != "" {
				d.Alias = prev.Alias
			}
			if prev.State == protocol.DeviceStateBusy && prev.Lease != nil {
				sess, localActive := h.sessions[prev.Lease.SessionID]
				remoteActive := h.remoteLeaseSerials[d.Serial] == prev.Lease.LeaseID
				if (localActive || remoteActive) && prev.AgentID == agentID {
					d.State = protocol.DeviceStateBusy
					cpLease := *prev.Lease
					d.Lease = &cpLease
					if localActive {
						sess.AgentID = agentID
					}
				} else {
					releasesToCoord = append(releasesToCoord, leaseReleaseTarget{
						workspaceID: prev.WorkspaceID,
						serial:      d.Serial,
						leaseID:     prev.Lease.LeaseID,
					})
					delete(h.remoteLeaseSerials, d.Serial)
					if localActive {
						delete(h.sessions, prev.Lease.SessionID)
						evictions = append(evictions, EvictedLease{
							Session:     *sess,
							SendControl: nil,
							Reason:      "orphaned_lease_on_agent_register",
						})
					}
					d.State = protocol.DeviceStateIdle
					d.Lease = nil
				}
			} else {
				d.State = protocol.DeviceStateIdle
				d.Lease = nil
			}
		} else {
			d.State = protocol.DeviceStateIdle
			d.Lease = nil
		}

		if h.applyDeviceHealthAndPreservedStateLocked(&d, prevPtr, nowMillis) {
			webhookAlerts = append(webhookAlerts, cloneDeviceSnapshot(d))
		}

		h.devices[d.Serial] = d
		h.deviceOwners[d.Serial] = h.instanceID
		cp := cloneDeviceSnapshot(d)
		toPersistDevs = append(toPersistDevs, cp)
		clusterOnline = append(clusterOnline, cloneDeviceSnapshot(d))
	}

	snapshotToSend = HubEvent{
		Type:      EventDevicesSnapshot,
		Timestamp: nowMillis,
		Devices:   h.listDevicesLocked(""),
	}
	h.broadcastLocked(snapshotToSend)
	h.mu.Unlock()

	for _, alertDev := range webhookAlerts {
		h.maybeDispatchThermalWebhook(alertDev, nowMillis)
	}

	for _, rel := range releasesToCoord {
		_, _ = h.coord.ReleaseLeaseLock(ctx, rel.workspaceID, rel.serial, rel.leaseID)
	}

	_ = h.coord.PublishClusterEvent(ctx, ClusterEvent{
		Type:                ClusterEventDevicesBatch,
		InstanceID:          h.instanceID,
		AgentHostInstanceID: h.instanceID,
		Timestamp:           nowMillis,
		WorkspaceID:         info.WorkspaceID,
		AgentID:             agentID,
		Devices:             clusterOnline,
		OfflineSerials:      offlineSerials,
	})

	if h.store != nil {
		h.persistMu.Lock()
		_ = h.store.UpsertAgent(ctx, info)
		for _, d := range toPersistDevs {
			h.mu.RLock()
			if cur, ok := h.devices[d.Serial]; ok {
				d.Alias = cur.Alias
			}
			h.mu.RUnlock()
			_ = h.store.UpsertDevice(ctx, d)
		}
		h.persistMu.Unlock()
	}

	if evictCallback != nil {
		for _, ev := range evictions {
			evictCallback(ev)
		}
	}

	return connGen, nil
}

// UnregisterAgent disconnects agentID ONLY if connGen matches the agent's current generation.
// Stale disconnects from older superseded connections are guaranteed no-ops.
func (h *Hub) UnregisterAgent(ctx context.Context, agentID string, connGen uint64) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" || connGen == 0 {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}

	nowMillis := h.nowFn().UnixMilli()
	var (
		evictions       []EvictedLease
		evictCallback   func(EvictedLease)
		releasesToCoord []leaseReleaseTarget
		offlineSnaps    []protocol.DeviceSnapshot
	)

	h.mu.Lock()
	ag, exists := h.agents[agentID]
	if !exists || ag.connGen != connGen {
		h.mu.Unlock()
		return
	}
	ag.online = false
	ag.sendCtrl = nil
	if h.agentOwners[agentID] == h.instanceID {
		delete(h.agentOwners, agentID)
	}
	evictCallback = h.onLeaseEvicted

	// Collect serials deterministically
	var serials []string
	for ser, dev := range h.devices {
		if dev.AgentID == agentID && dev.State != protocol.DeviceStateOffline {
			serials = append(serials, ser)
		}
	}
	sort.Strings(serials)

	for _, ser := range serials {
		dev := h.devices[ser]
		if dev.Lease != nil {
			releasesToCoord = append(releasesToCoord, leaseReleaseTarget{
				workspaceID: dev.WorkspaceID,
				serial:      ser,
				leaseID:     dev.Lease.LeaseID,
			})
			delete(h.remoteLeaseSerials, ser)
			if sess, ok := h.sessions[dev.Lease.SessionID]; ok {
				delete(h.sessions, dev.Lease.SessionID)
				evictions = append(evictions, EvictedLease{
					Session:     *sess,
					SendControl: nil,
					Reason:      "agent_disconnected",
				})
			}
			dev.Lease = nil
		}
		if h.deviceOwners[ser] == h.instanceID {
			delete(h.deviceOwners, ser)
		}
		dev.State = protocol.DeviceStateOffline
		dev.HumanTakeoverReason = ""
		dev.HumanTakeoverAt = 0
		h.devices[ser] = dev

		cp := cloneDeviceSnapshot(dev)
		offlineSnaps = append(offlineSnaps, cloneDeviceSnapshot(dev))
		h.broadcastLocked(HubEvent{
			Type:      EventDeviceOffline,
			Timestamp: nowMillis,
			Serial:    ser,
			Device:    &cp,
		})
	}
	h.mu.Unlock()

	for _, rel := range releasesToCoord {
		_, _ = h.coord.ReleaseLeaseLock(ctx, rel.workspaceID, rel.serial, rel.leaseID)
	}
	for i := range offlineSnaps {
		snap := offlineSnaps[i]
		_ = h.coord.PublishClusterEvent(ctx, ClusterEvent{
			Type:        ClusterEventDeviceOffline,
			InstanceID:  h.instanceID,
			Timestamp:   nowMillis,
			WorkspaceID: snap.WorkspaceID,
			AgentID:     agentID,
			Serial:      snap.Serial,
			Device:      &snap,
			Reason:      "agent_disconnected",
		})
	}

	if evictCallback != nil {
		for _, ev := range evictions {
			evictCallback(ev)
		}
	}
}

// HeartbeatAgent updates LastSeenAt for an online agent.
func (h *Hub) HeartbeatAgent(ctx context.Context, agentID string) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return
	}
	nowMillis := h.nowFn().UnixMilli()

	var infoCopy *protocol.AgentInfo
	h.mu.Lock()
	if ag, ok := h.agents[agentID]; ok {
		ag.info.LastSeenAt = nowMillis
		cp := ag.info
		infoCopy = &cp
	}
	h.mu.Unlock()

	if infoCopy != nil && h.store != nil {
		_ = h.store.UpsertAgent(ctx, *infoCopy)
	}
}

// UpsertDevice updates hardware/battery metadata for an online device while preserving custom aliases and active BUSY leases.
func (h *Hub) UpsertDevice(ctx context.Context, agentID string, dev protocol.DeviceSnapshot) (protocol.DeviceSnapshot, error) {
	dev.Serial = strings.TrimSpace(dev.Serial)
	if dev.Serial == "" {
		return protocol.DeviceSnapshot{}, errors.New("hub: device serial must not be empty")
	}
	agentID = strings.TrimSpace(agentID)
	if agentID != "" {
		dev.AgentID = agentID
	}
	if strings.TrimSpace(dev.WorkspaceID) == "" {
		dev.WorkspaceID = protocol.DefaultWorkspaceID
	}
	dev.Platform = dev.EffectivePlatform()
	dev.ConnectionType = dev.EffectiveConnectionType()
	nowMillis := h.nowFn().UnixMilli()
	dev.LastOnlineAt = nowMillis

	var (
		evictions       []EvictedLease
		evictCallback   func(EvictedLease)
		releasesToCoord []leaseReleaseTarget
	)

	h.mu.Lock()
	evictCallback = h.onLeaseEvicted
	var prevPtr *protocol.DeviceSnapshot
	if prev, ok := h.devices[dev.Serial]; ok {
		prevCopy := prev
		prevPtr = &prevCopy
		if dev.Alias == "" && prev.Alias != "" {
			dev.Alias = prev.Alias
		}
		if dev.AgentID == "" {
			dev.AgentID = prev.AgentID
		}
		if prev.State == protocol.DeviceStateBusy && prev.Lease != nil {
			if prev.AgentID == dev.AgentID {
				dev.State = protocol.DeviceStateBusy
				cpLease := *prev.Lease
				dev.Lease = &cpLease
			} else {
				releasesToCoord = append(releasesToCoord, leaseReleaseTarget{
					workspaceID: prev.WorkspaceID,
					serial:      dev.Serial,
					leaseID:     prev.Lease.LeaseID,
				})
				delete(h.remoteLeaseSerials, dev.Serial)
				if sess, exists := h.sessions[prev.Lease.SessionID]; exists {
					delete(h.sessions, prev.Lease.SessionID)
					evictions = append(evictions, EvictedLease{
						Session: *sess,
						Reason:  "device_migrated_agent",
					})
				}
				dev.State = protocol.DeviceStateIdle
				dev.Lease = nil
			}
		} else {
			dev.State = protocol.DeviceStateIdle
			dev.Lease = nil
		}
	} else {
		dev.State = protocol.DeviceStateIdle
		dev.Lease = nil
	}

	shouldWebhook := h.applyDeviceHealthAndPreservedStateLocked(&dev, prevPtr, nowMillis)

	h.devices[dev.Serial] = dev
	h.deviceOwners[dev.Serial] = h.instanceID
	if dev.AgentID != "" {
		h.agentOwners[dev.AgentID] = h.instanceID
	}
	out := cloneDeviceSnapshot(dev)
	evCopy := cloneDeviceSnapshot(dev)
	h.broadcastLocked(HubEvent{
		Type:      EventDeviceUpdated,
		Timestamp: nowMillis,
		Device:    &evCopy,
		Serial:    dev.Serial,
	})
	h.mu.Unlock()

	if shouldWebhook {
		h.maybeDispatchThermalWebhook(out, nowMillis)
	}

	for _, rel := range releasesToCoord {
		_, _ = h.coord.ReleaseLeaseLock(ctx, rel.workspaceID, rel.serial, rel.leaseID)
	}

	clusterSnap := cloneDeviceSnapshot(out)
	_ = h.coord.PublishClusterEvent(ctx, ClusterEvent{
		Type:                ClusterEventDeviceUpdated,
		InstanceID:          h.instanceID,
		AgentHostInstanceID: h.instanceID,
		Timestamp:           nowMillis,
		WorkspaceID:         out.WorkspaceID,
		AgentID:             out.AgentID,
		Serial:              out.Serial,
		Device:              &clusterSnap,
	})

	if h.store != nil {
		h.persistMu.Lock()
		storeSnap := out
		h.mu.RLock()
		if cur, ok := h.devices[dev.Serial]; ok {
			storeSnap.Alias = cur.Alias
		}
		h.mu.RUnlock()
		err := h.store.UpsertDevice(ctx, storeSnap)
		h.persistMu.Unlock()
		if err != nil {
			return out, err
		}
	}
	if evictCallback != nil {
		for _, ev := range evictions {
			evictCallback(ev)
		}
	}
	return out, nil
}

// MarkDeviceOffline marks serial as OFFLINE, evicts any active lease on that device, and broadcasts device.offline.
func (h *Hub) MarkDeviceOffline(ctx context.Context, agentID, serial string) {
	serial = strings.TrimSpace(serial)
	agentID = strings.TrimSpace(agentID)
	if serial == "" {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}

	nowMillis := h.nowFn().UnixMilli()
	var (
		evicted       *EvictedLease
		evictCallback func(EvictedLease)
		releaseTarget *leaseReleaseTarget
	)

	h.mu.Lock()
	dev, ok := h.devices[serial]
	if !ok {
		h.mu.Unlock()
		return
	}
	if agentID != "" && dev.AgentID != "" && dev.AgentID != agentID {
		h.mu.Unlock()
		return
	}
	evictCallback = h.onLeaseEvicted

	var ctrlSender ControlSender
	if ag, exists := h.agents[dev.AgentID]; exists && ag.online {
		ctrlSender = ag.sendCtrl
	}

	if dev.Lease != nil {
		rt := leaseReleaseTarget{
			workspaceID: dev.WorkspaceID,
			serial:      serial,
			leaseID:     dev.Lease.LeaseID,
		}
		releaseTarget = &rt
		delete(h.remoteLeaseSerials, serial)
		if sess, exists := h.sessions[dev.Lease.SessionID]; exists {
			delete(h.sessions, dev.Lease.SessionID)
			ev := EvictedLease{
				Session:     *sess,
				SendControl: ctrlSender,
				Reason:      "device_offline",
			}
			evicted = &ev
		}
		dev.Lease = nil
	}
	if h.deviceOwners[serial] == h.instanceID {
		delete(h.deviceOwners, serial)
	}
	dev.State = protocol.DeviceStateOffline
	dev.HumanTakeoverReason = ""
	dev.HumanTakeoverAt = 0
	h.devices[serial] = dev

	cp := cloneDeviceSnapshot(dev)
	clusterCopy := cloneDeviceSnapshot(dev)
	h.broadcastLocked(HubEvent{
		Type:      EventDeviceOffline,
		Timestamp: nowMillis,
		Serial:    serial,
		Device:    &cp,
	})
	h.mu.Unlock()

	if releaseTarget != nil {
		_, _ = h.coord.ReleaseLeaseLock(ctx, releaseTarget.workspaceID, releaseTarget.serial, releaseTarget.leaseID)
	}
	_ = h.coord.PublishClusterEvent(ctx, ClusterEvent{
		Type:        ClusterEventDeviceOffline,
		InstanceID:  h.instanceID,
		Timestamp:   nowMillis,
		WorkspaceID: clusterCopy.WorkspaceID,
		AgentID:     clusterCopy.AgentID,
		Serial:      serial,
		Device:      &clusterCopy,
		Reason:      "device_offline",
	})

	if evicted != nil && evictCallback != nil {
		evictCallback(*evicted)
	}
}

// UpdateDeviceAlias updates the custom alias of serial atomically in memory and Store, then broadcasts device.updated.
func (h *Hub) UpdateDeviceAlias(ctx context.Context, workspaceID, serial, alias string) (protocol.DeviceSnapshot, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		workspaceID = protocol.DefaultWorkspaceID
	}
	serial = strings.TrimSpace(serial)
	alias = strings.TrimSpace(alias)
	if serial == "" {
		return protocol.DeviceSnapshot{}, ErrDeviceNotFound
	}

	h.persistMu.Lock()
	defer h.persistMu.Unlock()

	h.mu.Lock()
	existing, inMem := h.devices[serial]
	if !inMem || (existing.WorkspaceID != "" && existing.WorkspaceID != workspaceID) {
		h.mu.Unlock()
		return protocol.DeviceSnapshot{}, ErrDeviceNotFound
	}
	prevAlias := existing.Alias
	existing.Alias = alias
	h.devices[serial] = existing
	persistSnap := cloneDeviceSnapshot(existing)
	h.mu.Unlock()

	if h.store != nil {
		if err := h.store.UpdateDeviceAlias(ctx, workspaceID, serial, alias); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				if upErr := h.store.UpsertDevice(ctx, persistSnap); upErr != nil {
					h.mu.Lock()
					if cur, ok := h.devices[serial]; ok && cur.Alias == alias {
						cur.Alias = prevAlias
						h.devices[serial] = cur
					}
					h.mu.Unlock()
					return protocol.DeviceSnapshot{}, upErr
				}
			} else {
				h.mu.Lock()
				if cur, ok := h.devices[serial]; ok && cur.Alias == alias {
					cur.Alias = prevAlias
					h.devices[serial] = cur
				}
				h.mu.Unlock()
				return protocol.DeviceSnapshot{}, err
			}
		}
	}

	nowMillis := h.nowFn().UnixMilli()
	h.mu.Lock()
	dev, ok := h.devices[serial]
	if !ok {
		h.mu.Unlock()
		return protocol.DeviceSnapshot{}, ErrDeviceNotFound
	}
	dev.Alias = alias
	h.devices[serial] = dev
	ownerHost := h.deviceOwners[serial]
	out := cloneDeviceSnapshot(dev)
	evCopy := cloneDeviceSnapshot(dev)
	h.broadcastLocked(HubEvent{
		Type:      EventDeviceUpdated,
		Timestamp: nowMillis,
		Device:    &evCopy,
		Serial:    serial,
	})
	h.mu.Unlock()

	clusterCopy := cloneDeviceSnapshot(out)
	_ = h.coord.PublishClusterEvent(ctx, ClusterEvent{
		Type:                ClusterEventDeviceUpdated,
		InstanceID:          h.instanceID,
		AgentHostInstanceID: ownerHost,
		Timestamp:           nowMillis,
		WorkspaceID:         out.WorkspaceID,
		AgentID:             out.AgentID,
		Serial:              serial,
		Device:              &clusterCopy,
	})

	return out, nil
}

// SetHumanTakeover sets or clears (when reason == "") an AI MCP human-intervention banner on serial
// and broadcasts device.updated immediately to all Web Studio / Device Hub subscribers.
func (h *Hub) SetHumanTakeover(workspaceID, serial, reason string) (protocol.DeviceSnapshot, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		workspaceID = protocol.DefaultWorkspaceID
	}
	serial = strings.TrimSpace(serial)
	reason = strings.TrimSpace(reason)
	if serial == "" {
		return protocol.DeviceSnapshot{}, ErrDeviceNotFound
	}

	nowMillis := h.nowFn().UnixMilli()

	h.mu.Lock()
	dev, ok := h.devices[serial]
	if !ok || (dev.WorkspaceID != "" && dev.WorkspaceID != workspaceID) {
		h.mu.Unlock()
		return protocol.DeviceSnapshot{}, ErrDeviceNotFound
	}
	if reason == "" {
		dev.HumanTakeoverReason = ""
		dev.HumanTakeoverAt = 0
	} else {
		dev.HumanTakeoverReason = reason
		dev.HumanTakeoverAt = nowMillis
	}
	h.devices[serial] = dev
	ownerHost := h.deviceOwners[serial]
	out := cloneDeviceSnapshot(dev)
	evCopy := cloneDeviceSnapshot(dev)
	h.broadcastLocked(HubEvent{
		Type:      EventDeviceUpdated,
		Timestamp: nowMillis,
		Device:    &evCopy,
		Serial:    serial,
	})
	h.mu.Unlock()

	clusterCopy := cloneDeviceSnapshot(out)
	_ = h.coord.PublishClusterEvent(context.Background(), ClusterEvent{
		Type:                ClusterEventDeviceUpdated,
		InstanceID:          h.instanceID,
		AgentHostInstanceID: ownerHost,
		Timestamp:           nowMillis,
		WorkspaceID:         out.WorkspaceID,
		AgentID:             out.AgentID,
		Serial:              serial,
		Device:              &clusterCopy,
	})

	return out, nil
}

func (h *Hub) applyDeviceHealthAndPreservedStateLocked(
	dev *protocol.DeviceSnapshot,
	prev *protocol.DeviceSnapshot,
	nowMillis int64,
) bool {
	if prev != nil && prev.BatteryTempC > 0 && dev.BatteryTempC <= 0 {
		dev.BatteryTempC = prev.BatteryTempC
	}

	// Track continuous 100% full-charge duration for 72h anti-swelling battery protection.
	if dev.Battery >= 100 {
		if dev.FullChargeSince <= 0 {
			if prev != nil && prev.FullChargeSince > 0 {
				dev.FullChargeSince = prev.FullChargeSince
			} else {
				dev.FullChargeSince = nowMillis
			}
		}
	} else if dev.Battery > 0 && dev.Battery < 100 {
		dev.FullChargeSince = 0
	} else if dev.FullChargeSince <= 0 && prev != nil {
		dev.FullChargeSince = prev.FullChargeSince
	}

	// Compute active health alert ("high_temp" >= 42.0°C, else "prolonged_full_charge" >= 72h at 100%).
	prolongedMs := int64(ProlongedFullChargeThreshold / time.Millisecond)
	switch {
	case dev.BatteryTempC >= HighBatteryTempThresholdC:
		dev.HealthAlert = protocol.HealthAlertHighTemp
	case dev.FullChargeSince > 0 && (nowMillis-dev.FullChargeSince) >= prolongedMs:
		dev.HealthAlert = protocol.HealthAlertProlongedFullCharge
	default:
		dev.HealthAlert = protocol.HealthAlertNone
	}

	// Preserve active AI human-takeover request across periodic Agent battery/flagSecure upserts.
	if prev != nil && prev.HumanTakeoverReason != "" && dev.HumanTakeoverReason == "" {
		dev.HumanTakeoverReason = prev.HumanTakeoverReason
		dev.HumanTakeoverAt = prev.HumanTakeoverAt
	}

	prevAlert := ""
	if prev != nil {
		prevAlert = prev.HealthAlert
	}
	return dev.HealthAlert != "" && (prevAlert == "" ||
		(prevAlert == protocol.HealthAlertProlongedFullCharge && dev.HealthAlert == protocol.HealthAlertHighTemp))
}

func (h *Hub) resolveThermalWebhookURL(ctx context.Context) string {
	if h.thermalWebhookURL != "" {
		return h.thermalWebhookURL
	}
	if envURL := strings.TrimSpace(os.Getenv("AEROTEST_THERMAL_WEBHOOK_URL")); envURL != "" {
		return envURL
	}
	if h.store != nil {
		if val, err := h.store.GetSetting(ctx, thermalWebhookSettingKey); err == nil {
			return strings.TrimSpace(val)
		}
	}
	return ""
}

func validateThermalWebhookURL(rawURL string, allowLoopback bool) error {
	isLoopback, err := protocol.ValidateCustomEndpointURL(rawURL)
	if err != nil {
		return err
	}
	if isLoopback && !allowLoopback {
		return errors.New("thermal webhook: loopback target is blocked by SSRF policy")
	}
	return nil
}

func newSSRFSafeWebhookHTTPClient(allowLoopback bool) *http.Client {
	dialer := &net.Dialer{Timeout: 4 * time.Second}
	trans := &http.Transport{
		MaxIdleConnsPerHost: 2,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			host = strings.Trim(host, "[]")
			checkAddr := func(ip netip.Addr) (netip.Addr, error) {
				clean := ip.WithZone("").Unmap()
				if protocol.IsBlockedSSRFAddr(clean) {
					return netip.Addr{}, fmt.Errorf("thermal webhook: target %s blocked by SSRF policy", clean.String())
				}
				if !allowLoopback && clean.IsLoopback() {
					return netip.Addr{}, fmt.Errorf("thermal webhook: loopback target %s blocked by SSRF policy", clean.String())
				}
				return clean, nil
			}

			if parsedIP, pErr := netip.ParseAddr(host); pErr == nil {
				clean, cErr := checkAddr(parsedIP)
				if cErr != nil {
					return nil, cErr
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(clean.String(), port))
			}

			ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("thermal webhook: no IP addresses resolved for %q", host)
			}
			var targetIP netip.Addr
			for _, ip := range ips {
				clean, cErr := checkAddr(ip)
				if cErr != nil {
					return nil, cErr
				}
				if !targetIP.IsValid() {
					targetIP = clean
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(targetIP.String(), port))
		},
	}

	return &http.Client{
		Transport: trans,
		Timeout:   5 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 3 {
				return errors.New("thermal webhook: stopped after 3 redirects")
			}
			return validateThermalWebhookURL(req.URL.String(), allowLoopback)
		},
	}
}

func (h *Hub) maybeDispatchThermalWebhook(dev protocol.DeviceSnapshot, nowMillis int64) {
	if dev.HealthAlert == "" {
		return
	}

	cooldownMs := h.thermalWebhookCooldown.Milliseconds()
	rateKey := dev.Serial + "|" + dev.HealthAlert

	h.mu.Lock()
	if h.bgCtx.Err() != nil {
		h.mu.Unlock()
		return
	}
	if lastAt, exists := h.lastThermalWebhookAt[rateKey]; exists && (nowMillis-lastAt) < cooldownMs {
		h.mu.Unlock()
		return
	}
	h.lastThermalWebhookAt[rateKey] = nowMillis
	h.webhookWG.Add(1)
	h.mu.Unlock()

	go func() {
		defer h.webhookWG.Done()

		reqCtx, cancel := context.WithTimeout(h.bgCtx, 5*time.Second)
		defer cancel()

		webhookURL := h.resolveThermalWebhookURL(reqCtx)
		if webhookURL == "" {
			return
		}
		if err := validateThermalWebhookURL(webhookURL, h.allowLoopbackWebhook); err != nil {
			return
		}

		payload := map[string]any{
			"event":           "device.health_alert",
			"alert":           dev.HealthAlert,
			"serial":          dev.Serial,
			"model":           dev.Model,
			"battery":         dev.Battery,
			"batteryTempC":    dev.BatteryTempC,
			"fullChargeSince": dev.FullChargeSince,
			"timestamp":       nowMillis,
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return
		}

		req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, webhookURL, bytes.NewReader(raw))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json; charset=utf-8")

		resp, err := h.httpClient.Do(req)
		if err != nil {
			return
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()
}

// ListDevices returns deterministic sorted deep-copied snapshots of all devices in workspaceID (or all workspaces if empty).
func (h *Hub) ListDevices(workspaceID string) []protocol.DeviceSnapshot {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.listDevicesLocked(strings.TrimSpace(workspaceID))
}

// GetDevice returns a deep-copied snapshot of serial within workspaceID.
func (h *Hub) GetDevice(workspaceID, serial string) (protocol.DeviceSnapshot, bool) {
	workspaceID = strings.TrimSpace(workspaceID)
	serial = strings.TrimSpace(serial)

	h.mu.RLock()
	defer h.mu.RUnlock()

	d, ok := h.devices[serial]
	if !ok {
		return protocol.DeviceSnapshot{}, false
	}
	if workspaceID != "" && d.WorkspaceID != workspaceID {
		return protocol.DeviceSnapshot{}, false
	}
	return cloneDeviceSnapshot(d), true
}

// OnlineAgentCount returns the count of currently connected Agent nodes in workspaceID.
func (h *Hub) OnlineAgentCount(workspaceID string) int {
	workspaceID = strings.TrimSpace(workspaceID)
	h.mu.RLock()
	defer h.mu.RUnlock()

	count := 0
	for _, ag := range h.agents {
		if !ag.online {
			continue
		}
		if workspaceID != "" && ag.info.WorkspaceID != workspaceID {
			continue
		}
		count++
	}
	return count
}

// AgentControlSender returns the active ControlSender for agentID (local or remote cluster-proxied) if connected.
func (h *Hub) AgentControlSender(agentID string) (ControlSender, bool) {
	trimmed := strings.TrimSpace(agentID)
	h.mu.RLock()
	if ag, ok := h.agents[trimmed]; ok && ag.online && ag.sendCtrl != nil {
		sender := ag.sendCtrl
		h.mu.RUnlock()
		return sender, true
	}
	ownerInst := h.agentOwners[trimmed]
	h.mu.RUnlock()

	if ownerInst != "" && ownerInst != h.instanceID {
		return h.makeRemoteControlSender(ownerInst, trimmed), true
	}
	return nil, false
}

// AgentInfo returns metadata for an online registered agentID.
func (h *Hub) AgentInfo(agentID string) (protocol.AgentInfo, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	ag, ok := h.agents[strings.TrimSpace(agentID)]
	if !ok || !ag.online {
		return protocol.AgentInfo{}, false
	}
	return ag.info, true
}

func (h *Hub) resolveDeviceControlSenderLocked(dev protocol.DeviceSnapshot) (ControlSender, bool) {
	if ag, agOK := h.agents[dev.AgentID]; agOK && ag.online && ag.sendCtrl != nil {
		return ag.sendCtrl, true
	}
	if ownerInst := h.deviceOwners[dev.Serial]; ownerInst != "" && ownerInst != h.instanceID {
		return h.makeRemoteControlSender(ownerInst, dev.AgentID), true
	}
	if ownerInst := h.agentOwners[dev.AgentID]; ownerInst != "" && ownerInst != h.instanceID {
		return h.makeRemoteControlSender(ownerInst, dev.AgentID), true
	}
	return nil, false
}

// AcquireLease atomically transitions an IDLE device to BUSY (or performs authorized same-owner/admin takeover),
// coordinating distributed mutual exclusion via Coordinator, minting unique SessionID + LeaseID tokens,
// and broadcasting device.updated locally and across cluster replicas.
func (h *Hub) AcquireLease(ctx context.Context, req AcquireLeaseReq) (SessionRecord, ControlSender, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if p, ok := auth.PrincipalFromContext(ctx); ok {
		if strings.TrimSpace(req.WorkspaceID) == "" {
			req.WorkspaceID = p.WorkspaceID
		}
		if strings.TrimSpace(req.OwnerUserID) == "" {
			req.OwnerUserID = p.UserID
		}
		if strings.TrimSpace(req.OwnerName) == "" {
			req.OwnerName = p.Username
		}
		if strings.TrimSpace(req.OwnerRole) == "" {
			req.OwnerRole = p.Role
		}
	}

	req.Serial = strings.TrimSpace(req.Serial)
	req.WorkspaceID = strings.TrimSpace(req.WorkspaceID)
	if req.WorkspaceID == "" {
		req.WorkspaceID = protocol.DefaultWorkspaceID
	}
	req.OwnerUserID = strings.TrimSpace(req.OwnerUserID)
	req.OwnerName = strings.TrimSpace(req.OwnerName)
	if req.OwnerName == "" {
		req.OwnerName = req.OwnerUserID
	}
	if req.QualityPreset == "" {
		req.QualityPreset = protocol.QualityHD
	}

	sessionID, err := randomHubID("ses_", 12)
	if err != nil {
		return SessionRecord{}, nil, err
	}
	leaseID, err := randomHubID("lse_", 12)
	if err != nil {
		return SessionRecord{}, nil, err
	}

	h.leaseMu.Lock()
	defer h.leaseMu.Unlock()

	h.mu.RLock()
	dev, exists := h.devices[req.Serial]
	if !exists || (dev.WorkspaceID != "" && dev.WorkspaceID != req.WorkspaceID) {
		h.mu.RUnlock()
		return SessionRecord{}, nil, ErrDeviceNotFound
	}
	if dev.State == protocol.DeviceStateOffline {
		h.mu.RUnlock()
		return SessionRecord{}, nil, ErrDeviceOffline
	}
	ctrlSender, senderOK := h.resolveDeviceControlSenderLocked(dev)
	if !senderOK {
		h.mu.RUnlock()
		return SessionRecord{}, nil, ErrDeviceOffline
	}
	wsID := strings.TrimSpace(dev.WorkspaceID)
	if wsID == "" {
		wsID = req.WorkspaceID
	}
	h.mu.RUnlock()

	nowMillis := h.nowFn().UnixMilli()
	leaseInfo := protocol.LeaseInfo{
		SessionID:    sessionID,
		LeaseID:      leaseID,
		OwnerUserID:  req.OwnerUserID,
		OwnerName:    req.OwnerName,
		AcquiredAt:   nowMillis,
		LastActiveAt: nowMillis,
	}

	isAdmin := isHubAdminRole(req.OwnerRole)
	forceAdmin := req.Takeover && isAdmin
	takeoverOwner := ""
	if req.Takeover && !isAdmin {
		takeoverOwner = req.OwnerUserID
	}

	acquired, existing, lockErr := h.coord.AcquireLeaseLock(ctx, wsID, req.Serial, leaseInfo, h.leaseTTL, forceAdmin, takeoverOwner)
	if lockErr != nil {
		return SessionRecord{}, nil, lockErr
	}
	if !acquired {
		busyErr := &DeviceBusyError{Serial: req.Serial}
		if existing != nil {
			busyErr.OwnerUserID = existing.OwnerUserID
			busyErr.OwnerName = existing.OwnerName
		}
		return SessionRecord{}, nil, busyErr
	}

	var (
		evicted       *EvictedLease
		evictCallback func(EvictedLease)
	)

	h.mu.Lock()
	dev, exists = h.devices[req.Serial]
	if !exists || (dev.WorkspaceID != "" && dev.WorkspaceID != req.WorkspaceID) {
		h.mu.Unlock()
		_, _ = h.coord.ReleaseLeaseLock(ctx, wsID, req.Serial, leaseID)
		return SessionRecord{}, nil, ErrDeviceNotFound
	}
	if dev.State == protocol.DeviceStateOffline {
		h.mu.Unlock()
		_, _ = h.coord.ReleaseLeaseLock(ctx, wsID, req.Serial, leaseID)
		return SessionRecord{}, nil, ErrDeviceOffline
	}
	ctrlSender, senderOK = h.resolveDeviceControlSenderLocked(dev)
	if !senderOK {
		h.mu.Unlock()
		_, _ = h.coord.ReleaseLeaseLock(ctx, wsID, req.Serial, leaseID)
		return SessionRecord{}, nil, ErrDeviceOffline
	}
	evictCallback = h.onLeaseEvicted

	// Evict any superseded local session on this replica (same-replica takeover).
	prevSessionID := ""
	if dev.Lease != nil && dev.Lease.SessionID != "" {
		prevSessionID = dev.Lease.SessionID
	} else if existing != nil && existing.SessionID != "" {
		prevSessionID = existing.SessionID
	}
	if prevSessionID != "" {
		if oldSess, ok := h.sessions[prevSessionID]; ok {
			delete(h.sessions, prevSessionID)
			ev := EvictedLease{
				Session:     *oldSess,
				SendControl: ctrlSender,
				Reason:      "takeover",
			}
			evicted = &ev
		}
	}
	delete(h.remoteLeaseSerials, dev.Serial)

	leasePtr := leaseInfo
	var maxIdleOverrideMs int64
	if req.MaxIdleOverride > 0 {
		maxIdleOverrideMs = req.MaxIdleOverride.Milliseconds()
	}
	sessRec := &SessionRecord{
		SessionID:        sessionID,
		LeaseID:          leaseID,
		Serial:           dev.Serial,
		WorkspaceID:      wsID,
		AgentID:          dev.AgentID,
		OwnerUserID:      req.OwnerUserID,
		OwnerName:        req.OwnerName,
		QualityPreset:    req.QualityPreset,
		Quality:          protocol.ResolveQualityPreset(req.QualityPreset),
		AcquiredAt:       nowMillis,
		LastActiveAt:     nowMillis,
		MaxIdleMs:        maxIdleOverrideMs,
		lastCoordRenewAt: nowMillis,
	}

	dev.State = protocol.DeviceStateBusy
	dev.Lease = &leasePtr
	dev.HumanTakeoverReason = ""
	dev.HumanTakeoverAt = 0
	h.devices[dev.Serial] = dev
	h.sessions[sessionID] = sessRec

	evCopy := cloneDeviceSnapshot(dev)
	clusterCopy := cloneDeviceSnapshot(dev)
	h.broadcastLocked(HubEvent{
		Type:      EventDeviceUpdated,
		Timestamp: nowMillis,
		Device:    &evCopy,
		Serial:    dev.Serial,
	})
	outSess := *sessRec
	h.mu.Unlock()

	reason := ""
	if existing != nil {
		reason = "takeover"
	}
	_ = h.coord.PublishClusterEvent(ctx, ClusterEvent{
		Type:        ClusterEventLeaseAcquired,
		InstanceID:  h.instanceID,
		Timestamp:   nowMillis,
		WorkspaceID: wsID,
		AgentID:     clusterCopy.AgentID,
		Serial:      clusterCopy.Serial,
		LeaseID:     leaseID,
		Device:      &clusterCopy,
		Reason:      reason,
	})

	if evicted != nil && evictCallback != nil {
		evictCallback(*evicted)
	}

	return outSess, ctrlSender, nil
}

// TouchLease refreshes LastActiveAt on an active session lease and renews its distributed Coordinator TTL.
func (h *Hub) TouchLease(sessionID string) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}
	nowMillis := h.nowFn().UnixMilli()
	renewIntervalMs := min(h.leaseTTL/4, time.Second).Milliseconds()

	var renewTarget *leaseReleaseTarget

	h.mu.Lock()
	if sess, ok := h.sessions[sessionID]; ok {
		sess.LastActiveAt = nowMillis
		if dev, devOK := h.devices[sess.Serial]; devOK && dev.Lease != nil && dev.Lease.LeaseID == sess.LeaseID {
			cpLease := *dev.Lease
			cpLease.LastActiveAt = nowMillis
			dev.Lease = &cpLease
			h.devices[sess.Serial] = dev
		}
		if nowMillis-sess.lastCoordRenewAt >= renewIntervalMs {
			sess.lastCoordRenewAt = nowMillis
			rt := leaseReleaseTarget{
				workspaceID: sess.WorkspaceID,
				serial:      sess.Serial,
				leaseID:     sess.LeaseID,
			}
			renewTarget = &rt
		}
	}
	h.mu.Unlock()

	if renewTarget != nil {
		_, _ = h.coord.RenewLeaseLock(context.Background(), renewTarget.workspaceID, renewTarget.serial, renewTarget.leaseID, h.leaseTTL)
	}
}

// SetViewerAttached records whether a frontend Stream WebSocket viewer is currently attached to sessionID.
func (h *Hub) SetViewerAttached(sessionID string, attached bool) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}
	nowMillis := h.nowFn().UnixMilli()

	var (
		renewTarget   *leaseReleaseTarget
		clusterUpdate *protocol.DeviceSnapshot
		ownerHost     string
	)

	h.mu.Lock()
	if sess, ok := h.sessions[sessionID]; ok {
		if attached {
			sess.HadViewer = true
			sess.ViewerAttached = true
			sess.ViewerDetachedAt = 0
			sess.LastActiveAt = nowMillis
			sess.lastCoordRenewAt = nowMillis
			if dev, devOK := h.devices[sess.Serial]; devOK && dev.Lease != nil && dev.Lease.LeaseID == sess.LeaseID {
				cpLease := *dev.Lease
				cpLease.LastActiveAt = nowMillis
				dev.Lease = &cpLease
				takeoverCleared := dev.HumanTakeoverReason != ""
				dev.HumanTakeoverReason = ""
				dev.HumanTakeoverAt = 0
				h.devices[sess.Serial] = dev
				if takeoverCleared {
					ownerHost = h.deviceOwners[sess.Serial]
					evCopy := cloneDeviceSnapshot(dev)
					cpCluster := cloneDeviceSnapshot(dev)
					clusterUpdate = &cpCluster
					h.broadcastLocked(HubEvent{
						Type:      EventDeviceUpdated,
						Timestamp: nowMillis,
						Device:    &evCopy,
						Serial:    sess.Serial,
					})
				}
			}
			rt := leaseReleaseTarget{
				workspaceID: sess.WorkspaceID,
				serial:      sess.Serial,
				leaseID:     sess.LeaseID,
			}
			renewTarget = &rt
		} else {
			sess.ViewerAttached = false
			if sess.ViewerDetachedAt == 0 {
				sess.ViewerDetachedAt = nowMillis
			}
		}
	}
	h.mu.Unlock()

	if renewTarget != nil {
		_, _ = h.coord.RenewLeaseLock(context.Background(), renewTarget.workspaceID, renewTarget.serial, renewTarget.leaseID, h.leaseTTL)
	}
	if clusterUpdate != nil {
		_ = h.coord.PublishClusterEvent(context.Background(), ClusterEvent{
			Type:                ClusterEventDeviceUpdated,
			InstanceID:          h.instanceID,
			AgentHostInstanceID: ownerHost,
			Timestamp:           nowMillis,
			WorkspaceID:         clusterUpdate.WorkspaceID,
			AgentID:             clusterUpdate.AgentID,
			Serial:              clusterUpdate.Serial,
			Device:              clusterUpdate,
		})
	}
}

// GetSession returns a copy of SessionRecord for sessionID if active.
func (h *Hub) GetSession(sessionID string) (SessionRecord, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	sess, ok := h.sessions[strings.TrimSpace(sessionID)]
	if !ok {
		return SessionRecord{}, false
	}
	return *sess, true
}

// ReleaseLease performs a strict Compare-And-Swap release across local state and distributed Coordinator:
// ONLY transitions BUSY -> IDLE if the active leaseID matches leaseID.
// Any non-matching or stale leaseID is a guaranteed safe no-op that never deletes a new takeover owner's lock.
func (h *Hub) ReleaseLease(serial string, leaseID string) (bool, SessionRecord) {
	serial = strings.TrimSpace(serial)
	leaseID = strings.TrimSpace(leaseID)
	if serial == "" || leaseID == "" {
		return false, SessionRecord{}
	}

	h.leaseMu.Lock()
	defer h.leaseMu.Unlock()

	h.mu.RLock()
	dev, ok := h.devices[serial]
	wsID := protocol.DefaultWorkspaceID
	if ok && strings.TrimSpace(dev.WorkspaceID) != "" {
		wsID = dev.WorkspaceID
	}
	h.mu.RUnlock()

	releasedInCoord, coordErr := h.coord.ReleaseLeaseLock(context.Background(), wsID, serial, leaseID)
	if coordErr != nil || !releasedInCoord {
		return false, SessionRecord{}
	}

	nowMillis := h.nowFn().UnixMilli()
	var (
		outSess     SessionRecord
		clusterCopy *protocol.DeviceSnapshot
	)

	h.mu.Lock()
	dev, ok = h.devices[serial]
	if ok && dev.State == protocol.DeviceStateBusy && dev.Lease != nil && dev.Lease.LeaseID == leaseID {
		if sess, exists := h.sessions[dev.Lease.SessionID]; exists {
			outSess = *sess
			delete(h.sessions, dev.Lease.SessionID)
		} else {
			outSess = SessionRecord{
				SessionID:   dev.Lease.SessionID,
				LeaseID:     dev.Lease.LeaseID,
				Serial:      serial,
				WorkspaceID: dev.WorkspaceID,
				AgentID:     dev.AgentID,
				OwnerUserID: dev.Lease.OwnerUserID,
				OwnerName:   dev.Lease.OwnerName,
				AcquiredAt:  dev.Lease.AcquiredAt,
			}
		}
		delete(h.remoteLeaseSerials, serial)
		dev.State = protocol.DeviceStateIdle
		dev.Lease = nil
		dev.HumanTakeoverReason = ""
		dev.HumanTakeoverAt = 0
		h.devices[serial] = dev

		evCopy := cloneDeviceSnapshot(dev)
		cpCluster := cloneDeviceSnapshot(dev)
		clusterCopy = &cpCluster
		h.broadcastLocked(HubEvent{
			Type:      EventDeviceUpdated,
			Timestamp: nowMillis,
			Device:    &evCopy,
			Serial:    serial,
		})
	}
	h.mu.Unlock()

	if clusterCopy != nil {
		_ = h.coord.PublishClusterEvent(context.Background(), ClusterEvent{
			Type:        ClusterEventLeaseReleased,
			InstanceID:  h.instanceID,
			Timestamp:   nowMillis,
			WorkspaceID: wsID,
			AgentID:     clusterCopy.AgentID,
			Serial:      serial,
			LeaseID:     leaseID,
			Device:      clusterCopy,
		})
	}

	return true, outSess
}

// ReleaseSessionByUser authorizes caller (lease owner or admin) and atomically releases sessionID via CAS.
func (h *Hub) ReleaseSessionByUser(sessionID string, caller auth.Principal) (bool, SessionRecord, ControlSender, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return false, SessionRecord{}, nil, ErrSessionNotFound
	}

	h.mu.RLock()
	sess, ok := h.sessions[sessionID]
	if !ok {
		h.mu.RUnlock()
		return false, SessionRecord{}, nil, ErrSessionNotFound
	}
	sessCopy := *sess
	var ctrlSender ControlSender
	if dev, devOK := h.devices[sess.Serial]; devOK {
		ctrlSender, _ = h.resolveDeviceControlSenderLocked(dev)
	} else if ag, exists := h.agents[sess.AgentID]; exists && ag.online {
		ctrlSender = ag.sendCtrl
	}
	h.mu.RUnlock()

	isSysAdmin := isHubSystemAdminRole(caller.Role)
	sameWorkspace := sessCopy.WorkspaceID == "" || caller.WorkspaceID == "" || sessCopy.WorkspaceID == caller.WorkspaceID
	if !isSysAdmin && !sameWorkspace {
		return false, SessionRecord{}, nil, ErrForbidden
	}
	isOwner := caller.UserID != "" && caller.UserID == sessCopy.OwnerUserID
	isAdmin := isHubAdminRole(caller.Role)
	if !isOwner && !isAdmin {
		return false, SessionRecord{}, nil, ErrForbidden
	}

	released, out := h.ReleaseLease(sessCopy.Serial, sessCopy.LeaseID)
	return released, out, ctrlSender, nil
}

// HandleAgentSessionStopped reconciles unexpected Scrcpy termination (`session.stopped`) reported by an Agent.
func (h *Hub) HandleAgentSessionStopped(sessionID, serial, reason string) {
	sessionID = strings.TrimSpace(sessionID)
	serial = strings.TrimSpace(serial)
	if sessionID == "" {
		return
	}

	var (
		evicted       *EvictedLease
		evictCallback func(EvictedLease)
		releaseTarget *leaseReleaseTarget
		clusterCopy   *protocol.DeviceSnapshot
	)
	nowMillis := h.nowFn().UnixMilli()

	h.mu.Lock()
	evictCallback = h.onLeaseEvicted
	sess, ok := h.sessions[sessionID]
	if !ok || (serial != "" && sess.Serial != serial) {
		h.mu.Unlock()
		return
	}
	delete(h.sessions, sessionID)

	rt := leaseReleaseTarget{
		workspaceID: sess.WorkspaceID,
		serial:      sess.Serial,
		leaseID:     sess.LeaseID,
	}
	releaseTarget = &rt

	if dev, devOK := h.devices[sess.Serial]; devOK && dev.Lease != nil && dev.Lease.SessionID == sessionID {
		delete(h.remoteLeaseSerials, sess.Serial)
		dev.Lease = nil
		dev.HumanTakeoverReason = ""
		dev.HumanTakeoverAt = 0
		if dev.State == protocol.DeviceStateBusy {
			dev.State = protocol.DeviceStateIdle
		}
		h.devices[sess.Serial] = dev
		evCopy := cloneDeviceSnapshot(dev)
		cpCluster := cloneDeviceSnapshot(dev)
		clusterCopy = &cpCluster
		h.broadcastLocked(HubEvent{
			Type:      EventDeviceUpdated,
			Timestamp: nowMillis,
			Device:    &evCopy,
			Serial:    sess.Serial,
		})
	}

	ev := EvictedLease{
		Session: *sess,
		Reason:  reason,
	}
	evicted = &ev
	h.mu.Unlock()

	if releaseTarget != nil {
		released, _ := h.coord.ReleaseLeaseLock(context.Background(), releaseTarget.workspaceID, releaseTarget.serial, releaseTarget.leaseID)
		if released && clusterCopy != nil {
			_ = h.coord.PublishClusterEvent(context.Background(), ClusterEvent{
				Type:        ClusterEventLeaseReleased,
				InstanceID:  h.instanceID,
				Timestamp:   nowMillis,
				WorkspaceID: releaseTarget.workspaceID,
				AgentID:     clusterCopy.AgentID,
				Serial:      releaseTarget.serial,
				LeaseID:     releaseTarget.leaseID,
				Device:      clusterCopy,
				Reason:      reason,
			})
		}
	}

	if evicted != nil && evictCallback != nil {
		evictCallback(*evicted)
	}
}

// RunWatchdog periodically scans active leases and expires sessions whose viewer detached past grace
// or whose LastActiveAt exceeds maxIdle (default checkInterval=3s, maxIdle=12s).
func (h *Hub) RunWatchdog(ctx context.Context, checkInterval, maxIdle time.Duration) {
	if checkInterval <= 0 {
		checkInterval = DefaultWatchdogInterval
	}
	if maxIdle <= 0 {
		maxIdle = DefaultWatchdogMaxIdle
	}

	ticker := time.NewTicker(checkInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			h.sweepExpiredLeases(checkInterval, maxIdle)
			h.sweepDeviceHealthAlerts()
		}
	}
}

type healthAlertClusterPublish struct {
	ownerHost string
	device    protocol.DeviceSnapshot
}

func (h *Hub) sweepDeviceHealthAlerts() {
	nowMillis := h.nowFn().UnixMilli()
	prolongedMs := int64(ProlongedFullChargeThreshold / time.Millisecond)

	var (
		clusterPubs   []healthAlertClusterPublish
		webhookAlerts []protocol.DeviceSnapshot
	)

	h.mu.Lock()
	for ser, dev := range h.devices {
		if dev.State == protocol.DeviceStateOffline || dev.FullChargeSince <= 0 || dev.Battery < 100 {
			continue
		}
		var wantAlert string
		switch {
		case dev.BatteryTempC >= HighBatteryTempThresholdC:
			wantAlert = protocol.HealthAlertHighTemp
		case (nowMillis - dev.FullChargeSince) >= prolongedMs:
			wantAlert = protocol.HealthAlertProlongedFullCharge
		default:
			wantAlert = protocol.HealthAlertNone
		}
		if wantAlert == dev.HealthAlert {
			continue
		}

		prevAlert := dev.HealthAlert
		dev.HealthAlert = wantAlert
		h.devices[ser] = dev

		evCopy := cloneDeviceSnapshot(dev)
		h.broadcastLocked(HubEvent{
			Type:      EventDeviceUpdated,
			Timestamp: nowMillis,
			Device:    &evCopy,
			Serial:    ser,
		})

		clusterPubs = append(clusterPubs, healthAlertClusterPublish{
			ownerHost: h.deviceOwners[ser],
			device:    cloneDeviceSnapshot(dev),
		})
		if wantAlert != "" && (prevAlert == "" ||
			(prevAlert == protocol.HealthAlertProlongedFullCharge && wantAlert == protocol.HealthAlertHighTemp)) {
			webhookAlerts = append(webhookAlerts, cloneDeviceSnapshot(dev))
		}
	}
	h.mu.Unlock()

	for i := range clusterPubs {
		pub := clusterPubs[i]
		cp := pub.device
		_ = h.coord.PublishClusterEvent(context.Background(), ClusterEvent{
			Type:                ClusterEventDeviceUpdated,
			InstanceID:          h.instanceID,
			AgentHostInstanceID: pub.ownerHost,
			Timestamp:           nowMillis,
			WorkspaceID:         cp.WorkspaceID,
			AgentID:             cp.AgentID,
			Serial:              cp.Serial,
			Device:              &cp,
		})
	}
	for _, alertDev := range webhookAlerts {
		h.maybeDispatchThermalWebhook(alertDev, nowMillis)
	}
}

type expiredLeasePublish struct {
	target leaseReleaseTarget
	device *protocol.DeviceSnapshot
	reason string
}

func (h *Hub) sweepExpiredLeases(checkInterval, maxIdle time.Duration) {
	nowMillis := h.nowFn().UnixMilli()
	maxIdleMillis := maxIdle.Milliseconds()
	grace := checkInterval
	if maxIdle < grace {
		grace = maxIdle
	}
	graceMillis := grace.Milliseconds()

	var (
		evictions     []EvictedLease
		evictCallback func(EvictedLease)
		expiredPubs   []expiredLeasePublish
	)

	h.mu.Lock()
	evictCallback = h.onLeaseEvicted
	for sessionID, sess := range h.sessions {
		effMaxIdle := maxIdleMillis
		if !sess.HadViewer && sess.MaxIdleMs > effMaxIdle {
			effMaxIdle = sess.MaxIdleMs
		}
		detachedExpired := sess.HadViewer && !sess.ViewerAttached && nowMillis-sess.ViewerDetachedAt >= graceMillis
		idleExpired := nowMillis-sess.LastActiveAt >= effMaxIdle
		if !detachedExpired && !idleExpired {
			continue
		}

		reason := "watchdog_idle_timeout"
		if detachedExpired && !idleExpired {
			reason = "watchdog_viewer_detached"
		}

		delete(h.sessions, sessionID)
		var ctrlSender ControlSender
		if dev, devOK := h.devices[sess.Serial]; devOK {
			ctrlSender, _ = h.resolveDeviceControlSenderLocked(dev)
		} else if ag, ok := h.agents[sess.AgentID]; ok && ag.online {
			ctrlSender = ag.sendCtrl
		}

		pub := expiredLeasePublish{
			target: leaseReleaseTarget{
				workspaceID: sess.WorkspaceID,
				serial:      sess.Serial,
				leaseID:     sess.LeaseID,
			},
			reason: reason,
		}

		if dev, ok := h.devices[sess.Serial]; ok && dev.Lease != nil && dev.Lease.LeaseID == sess.LeaseID {
			delete(h.remoteLeaseSerials, sess.Serial)
			dev.State = protocol.DeviceStateIdle
			dev.Lease = nil
			dev.HumanTakeoverReason = ""
			dev.HumanTakeoverAt = 0
			h.devices[sess.Serial] = dev
			evCopy := cloneDeviceSnapshot(dev)
			cpCluster := cloneDeviceSnapshot(dev)
			pub.device = &cpCluster
			h.broadcastLocked(HubEvent{
				Type:      EventDeviceUpdated,
				Timestamp: nowMillis,
				Device:    &evCopy,
				Serial:    sess.Serial,
			})
		}
		expiredPubs = append(expiredPubs, pub)

		evictions = append(evictions, EvictedLease{
			Session:     *sess,
			SendControl: ctrlSender,
			Reason:      reason,
		})
	}
	h.mu.Unlock()

	for _, pub := range expiredPubs {
		released, _ := h.coord.ReleaseLeaseLock(context.Background(), pub.target.workspaceID, pub.target.serial, pub.target.leaseID)
		if released && pub.device != nil {
			_ = h.coord.PublishClusterEvent(context.Background(), ClusterEvent{
				Type:        ClusterEventLeaseReleased,
				InstanceID:  h.instanceID,
				Timestamp:   nowMillis,
				WorkspaceID: pub.target.workspaceID,
				AgentID:     pub.device.AgentID,
				Serial:      pub.target.serial,
				LeaseID:     pub.target.leaseID,
				Device:      pub.device,
				Reason:      pub.reason,
			})
		}
	}

	if evictCallback != nil {
		for _, ev := range evictions {
			evictCallback(ev)
		}
	}
}

// --- Multi-Replica Cluster Event Synchronization & Remote Agent Control ---

func (h *Hub) handleClusterEvent(ev ClusterEvent) {
	if ev.InstanceID == "" || ev.InstanceID == h.instanceID {
		return
	}
	if ev.TargetInstance != "" && ev.TargetInstance != h.instanceID {
		return
	}

	switch ev.Type {
	case ClusterEventDevicesBatch:
		h.applyRemoteDevicesBatch(ev)
	case ClusterEventDeviceUpdated:
		h.applyRemoteDeviceUpdated(ev)
	case ClusterEventDeviceOffline:
		h.applyRemoteDeviceOffline(ev)
	case ClusterEventLeaseAcquired:
		h.applyRemoteLeaseAcquired(ev)
	case ClusterEventLeaseReleased:
		h.applyRemoteLeaseReleased(ev)
	case ClusterEventControlRequest:
		go h.handleRemoteControlRequest(ev)
	case ClusterEventControlReply:
		h.handleRemoteControlReply(ev)
	}
}

func (h *Hub) isLocalAgentOnlineLocked(agentID string) bool {
	if agentID == "" {
		return false
	}
	ag, ok := h.agents[agentID]
	return ok && ag.online
}

func (h *Hub) applyRemoteDevicesBatch(ev ClusterEvent) {
	nowMillis := ev.Timestamp
	if nowMillis <= 0 {
		nowMillis = h.nowFn().UnixMilli()
	}
	hostInst := ev.AgentHostInstanceID
	if hostInst == "" {
		hostInst = ev.InstanceID
	}

	var (
		evictions     []EvictedLease
		evictCallback func(EvictedLease)
	)

	h.mu.Lock()
	evictCallback = h.onLeaseEvicted
	if ev.AgentID != "" && !h.isLocalAgentOnlineLocked(ev.AgentID) {
		h.agentOwners[ev.AgentID] = hostInst
	}

	for _, ser := range ev.OfflineSerials {
		prev, ok := h.devices[ser]
		if !ok || h.isLocalAgentOnlineLocked(prev.AgentID) {
			continue
		}
		if prev.Lease != nil {
			delete(h.remoteLeaseSerials, ser)
			if sess, localOK := h.sessions[prev.Lease.SessionID]; localOK {
				delete(h.sessions, prev.Lease.SessionID)
				evictions = append(evictions, EvictedLease{
					Session: *sess,
					Reason:  "device_missing_on_agent_register",
				})
			}
			prev.Lease = nil
		}
		delete(h.deviceOwners, ser)
		prev.State = protocol.DeviceStateOffline
		h.devices[ser] = prev
	}

	for _, incoming := range ev.Devices {
		d := cloneDeviceSnapshot(incoming)
		if d.Serial == "" {
			continue
		}
		if prev, ok := h.devices[d.Serial]; ok {
			if d.Alias == "" && prev.Alias != "" {
				d.Alias = prev.Alias
			}
		}
		if !h.isLocalAgentOnlineLocked(d.AgentID) {
			h.deviceOwners[d.Serial] = hostInst
			if d.AgentID != "" {
				h.agentOwners[d.AgentID] = hostInst
			}
		}
		if d.State == protocol.DeviceStateBusy && d.Lease != nil {
			if _, localOK := h.sessions[d.Lease.SessionID]; !localOK {
				h.remoteLeaseSerials[d.Serial] = d.Lease.LeaseID
			}
		} else {
			delete(h.remoteLeaseSerials, d.Serial)
		}
		h.devices[d.Serial] = d
	}

	h.broadcastLocked(HubEvent{
		Type:      EventDevicesSnapshot,
		Timestamp: nowMillis,
		Devices:   h.listDevicesLocked(""),
	})
	h.mu.Unlock()

	if evictCallback != nil {
		for _, item := range evictions {
			evictCallback(item)
		}
	}
}

func (h *Hub) applyRemoteDeviceUpdated(ev ClusterEvent) {
	if ev.Device == nil {
		return
	}
	nowMillis := ev.Timestamp
	if nowMillis <= 0 {
		nowMillis = h.nowFn().UnixMilli()
	}

	h.mu.Lock()
	d := cloneDeviceSnapshot(*ev.Device)
	if d.Serial == "" {
		h.mu.Unlock()
		return
	}
	if prev, ok := h.devices[d.Serial]; ok {
		// Preserve locally known active lease if the remote metadata update had nil lease while device is still BUSY.
		if d.State == protocol.DeviceStateIdle && prev.State == protocol.DeviceStateBusy && prev.Lease != nil && ev.AgentHostInstanceID != "" {
			// Only keep local BUSY state if this replica owns the active session.
			if _, localOK := h.sessions[prev.Lease.SessionID]; localOK {
				d.State = protocol.DeviceStateBusy
				cpLease := *prev.Lease
				d.Lease = &cpLease
			}
		}
	}
	if ev.AgentHostInstanceID != "" && !h.isLocalAgentOnlineLocked(d.AgentID) {
		h.deviceOwners[d.Serial] = ev.AgentHostInstanceID
		if d.AgentID != "" {
			h.agentOwners[d.AgentID] = ev.AgentHostInstanceID
		}
	}
	h.devices[d.Serial] = d
	evCopy := cloneDeviceSnapshot(d)
	h.broadcastLocked(HubEvent{
		Type:      EventDeviceUpdated,
		Timestamp: nowMillis,
		Device:    &evCopy,
		Serial:    d.Serial,
	})
	h.mu.Unlock()
}

func (h *Hub) applyRemoteDeviceOffline(ev ClusterEvent) {
	ser := strings.TrimSpace(ev.Serial)
	if ser == "" && ev.Device != nil {
		ser = strings.TrimSpace(ev.Device.Serial)
	}
	if ser == "" {
		return
	}
	nowMillis := ev.Timestamp
	if nowMillis <= 0 {
		nowMillis = h.nowFn().UnixMilli()
	}

	var (
		evicted       *EvictedLease
		evictCallback func(EvictedLease)
	)

	h.mu.Lock()
	dev, ok := h.devices[ser]
	if !ok {
		if ev.Device == nil {
			h.mu.Unlock()
			return
		}
		dev = cloneDeviceSnapshot(*ev.Device)
	}
	if h.isLocalAgentOnlineLocked(dev.AgentID) {
		h.mu.Unlock()
		return
	}
	evictCallback = h.onLeaseEvicted

	if dev.Lease != nil {
		delete(h.remoteLeaseSerials, ser)
		if sess, localOK := h.sessions[dev.Lease.SessionID]; localOK {
			delete(h.sessions, dev.Lease.SessionID)
			item := EvictedLease{
				Session: *sess,
				Reason:  "device_offline",
			}
			evicted = &item
		}
		dev.Lease = nil
	}
	delete(h.deviceOwners, ser)
	dev.State = protocol.DeviceStateOffline
	h.devices[ser] = dev

	evCopy := cloneDeviceSnapshot(dev)
	h.broadcastLocked(HubEvent{
		Type:      EventDeviceOffline,
		Timestamp: nowMillis,
		Serial:    ser,
		Device:    &evCopy,
	})
	h.mu.Unlock()

	if evicted != nil && evictCallback != nil {
		evictCallback(*evicted)
	}
}

func (h *Hub) applyRemoteLeaseAcquired(ev ClusterEvent) {
	if ev.Device == nil || ev.Device.Lease == nil {
		return
	}
	ser := strings.TrimSpace(ev.Serial)
	if ser == "" {
		ser = strings.TrimSpace(ev.Device.Serial)
	}
	if ser == "" {
		return
	}
	nowMillis := ev.Timestamp
	if nowMillis <= 0 {
		nowMillis = h.nowFn().UnixMilli()
	}

	var (
		evicted       *EvictedLease
		evictCallback func(EvictedLease)
	)

	h.mu.Lock()
	evictCallback = h.onLeaseEvicted
	dev, ok := h.devices[ser]
	if !ok {
		dev = cloneDeviceSnapshot(*ev.Device)
	}

	// If this replica held a superseded local session on the same device, evict it cleanly!
	if dev.Lease != nil && dev.Lease.LeaseID != ev.Device.Lease.LeaseID {
		if oldSess, localOK := h.sessions[dev.Lease.SessionID]; localOK {
			delete(h.sessions, dev.Lease.SessionID)
			ctrlSender, _ := h.resolveDeviceControlSenderLocked(dev)
			reason := ev.Reason
			if reason == "" {
				reason = "takeover"
			}
			item := EvictedLease{
				Session:     *oldSess,
				SendControl: ctrlSender,
				Reason:      reason,
			}
			evicted = &item
		}
	}

	cpLease := *ev.Device.Lease
	dev.State = protocol.DeviceStateBusy
	dev.Lease = &cpLease
	h.devices[ser] = dev
	h.remoteLeaseSerials[ser] = cpLease.LeaseID

	evCopy := cloneDeviceSnapshot(dev)
	h.broadcastLocked(HubEvent{
		Type:      EventDeviceUpdated,
		Timestamp: nowMillis,
		Device:    &evCopy,
		Serial:    ser,
	})
	h.mu.Unlock()

	if evicted != nil && evictCallback != nil {
		evictCallback(*evicted)
	}
}

func (h *Hub) applyRemoteLeaseReleased(ev ClusterEvent) {
	ser := strings.TrimSpace(ev.Serial)
	if ser == "" && ev.Device != nil {
		ser = strings.TrimSpace(ev.Device.Serial)
	}
	if ser == "" {
		return
	}
	nowMillis := ev.Timestamp
	if nowMillis <= 0 {
		nowMillis = h.nowFn().UnixMilli()
	}

	h.mu.Lock()
	dev, ok := h.devices[ser]
	if !ok || dev.State == protocol.DeviceStateOffline {
		h.mu.Unlock()
		return
	}
	// CAS guard against out-of-order release arriving after a newer takeover lease!
	if ev.LeaseID != "" && dev.Lease != nil && dev.Lease.LeaseID != ev.LeaseID {
		h.mu.Unlock()
		return
	}
	delete(h.remoteLeaseSerials, ser)
	dev.State = protocol.DeviceStateIdle
	dev.Lease = nil
	h.devices[ser] = dev

	evCopy := cloneDeviceSnapshot(dev)
	h.broadcastLocked(HubEvent{
		Type:      EventDeviceUpdated,
		Timestamp: nowMillis,
		Device:    &evCopy,
		Serial:    ser,
	})
	h.mu.Unlock()
}

func (h *Hub) makeRemoteControlSender(targetInstanceID, agentID string) ControlSender {
	return func(ctx context.Context, env protocol.ControlEnvelope) (protocol.ControlAckPayload, error) {
		if ctx == nil {
			ctx = context.Background()
		}

		var (
			waitCtx   = ctx
			cancel    context.CancelFunc
			timeoutMs int64
		)
		if deadline, hasDeadline := ctx.Deadline(); hasDeadline {
			rem := time.Until(deadline)
			if rem < minRemoteCtrlTimeout {
				rem = minRemoteCtrlTimeout
			}
			if rem > maxRemoteCtrlTimeout {
				rem = maxRemoteCtrlTimeout
			}
			timeoutMs = rem.Milliseconds()
		} else {
			waitCtx, cancel = context.WithTimeout(ctx, defaultRemoteCtrlTimeout)
			timeoutMs = defaultRemoteCtrlTimeout.Milliseconds()
		}
		if cancel != nil {
			defer cancel()
		}

		corrID, err := randomHubID("rpc_", 8)
		if err != nil {
			return protocol.ControlAckPayload{}, err
		}

		replyCh := make(chan remoteCtrlReply, 1)
		h.rpcMu.Lock()
		h.pendingRemoteCtrl[corrID] = replyCh
		h.rpcMu.Unlock()

		defer func() {
			h.rpcMu.Lock()
			delete(h.pendingRemoteCtrl, corrID)
			h.rpcMu.Unlock()
		}()

		envCopy := env
		if pubErr := h.coord.PublishClusterEvent(waitCtx, ClusterEvent{
			Type:             ClusterEventControlRequest,
			InstanceID:       h.instanceID,
			TargetInstance:   targetInstanceID,
			Timestamp:        h.nowFn().UnixMilli(),
			AgentID:          agentID,
			CorrelationID:    corrID,
			ControlTimeoutMs: timeoutMs,
			ControlEnv:       &envCopy,
		}); pubErr != nil {
			return protocol.ControlAckPayload{}, pubErr
		}

		select {
		case <-waitCtx.Done():
			return protocol.ControlAckPayload{}, waitCtx.Err()
		case <-h.bgCtx.Done():
			return protocol.ControlAckPayload{}, errors.New("hub: shutting down")
		case rep := <-replyCh:
			return rep.ack, rep.err
		}
	}
}

func (h *Hub) handleRemoteControlRequest(ev ClusterEvent) {
	if ev.CorrelationID == "" || ev.ControlEnv == nil {
		return
	}
	h.mu.RLock()
	ag, ok := h.agents[ev.AgentID]
	var sender ControlSender
	if ok && ag.online {
		sender = ag.sendCtrl
	}
	h.mu.RUnlock()

	var (
		ack protocol.ControlAckPayload
		err error
	)
	if sender == nil {
		err = ErrDeviceOffline
	} else {
		timeout := defaultRemoteCtrlTimeout
		if ev.ControlTimeoutMs > 0 {
			timeout = time.Duration(ev.ControlTimeoutMs) * time.Millisecond
			if timeout < minRemoteCtrlTimeout {
				timeout = minRemoteCtrlTimeout
			}
			if timeout > maxRemoteCtrlTimeout {
				timeout = maxRemoteCtrlTimeout
			}
		}
		rpcCtx, cancel := context.WithTimeout(h.bgCtx, timeout)
		ack, err = sender(rpcCtx, *ev.ControlEnv)
		cancel()
	}

	reply := ClusterEvent{
		Type:           ClusterEventControlReply,
		InstanceID:     h.instanceID,
		TargetInstance: ev.InstanceID,
		Timestamp:      h.nowFn().UnixMilli(),
		AgentID:        ev.AgentID,
		CorrelationID:  ev.CorrelationID,
		ControlAck:     &ack,
	}
	if err != nil {
		reply.ControlErr = err.Error()
	}
	_ = h.coord.PublishClusterEvent(h.bgCtx, reply)
}

func (h *Hub) handleRemoteControlReply(ev ClusterEvent) {
	if ev.CorrelationID == "" {
		return
	}
	h.rpcMu.Lock()
	ch, ok := h.pendingRemoteCtrl[ev.CorrelationID]
	if ok {
		delete(h.pendingRemoteCtrl, ev.CorrelationID)
	}
	h.rpcMu.Unlock()
	if !ok {
		return
	}

	var rep remoteCtrlReply
	if ev.ControlAck != nil {
		rep.ack = *ev.ControlAck
	}
	if ev.ControlErr != "" {
		rep.err = errors.New(ev.ControlErr)
	}
	select {
	case ch <- rep:
	default:
	}
}

// SubscribeEvents subscribes to real-time HubEvent broadcasts for /api/v1/events WebSocket clients.
func (h *Hub) SubscribeEvents() (<-chan HubEvent, func()) {
	ch := make(chan HubEvent, eventSubscriberBufSize)

	h.mu.Lock()
	h.nextSubID++
	subID := h.nextSubID
	h.subscribers[subID] = ch
	h.mu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			h.mu.Lock()
			delete(h.subscribers, subID)
			h.mu.Unlock()
		})
	}
	return ch, unsubscribe
}

func (h *Hub) broadcastLocked(ev HubEvent) {
	for _, ch := range h.subscribers {
		select {
		case ch <- ev:
		default:
			// Drop oldest queued event for slow dashboard consumer so latest state still arrives without blocking Hub.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- ev:
			default:
			}
		}
	}
}

func (h *Hub) listDevicesLocked(workspaceID string) []protocol.DeviceSnapshot {
	out := make([]protocol.DeviceSnapshot, 0, len(h.devices))
	for _, d := range h.devices {
		if workspaceID != "" && d.WorkspaceID != workspaceID {
			continue
		}
		out = append(out, cloneDeviceSnapshot(d))
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Serial < out[j].Serial
	})
	return out
}

func cloneDeviceSnapshot(d protocol.DeviceSnapshot) protocol.DeviceSnapshot {
	if d.Lease != nil {
		cpLease := *d.Lease
		d.Lease = &cpLease
	}
	return d
}

func isHubSystemAdminRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "admin", string(protocol.RoleSuperAdmin):
		return true
	default:
		return false
	}
}

func isHubAdminRole(role string) bool {
	if isHubSystemAdminRole(role) {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(role), string(protocol.RoleWorkspaceAdmin))
}

func randomHubID(prefix string, numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("hub: crypto/rand read failed: %w", err)
	}
	return prefix + hex.EncodeToString(buf), nil
}
