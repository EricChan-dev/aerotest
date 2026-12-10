package hub

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	DefaultWatchdogInterval = 3 * time.Second
	DefaultWatchdogMaxIdle  = 12 * time.Second
	eventSubscriberBufSize  = 64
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
	WorkspaceID   string
	Serial        string
	OwnerUserID   string
	OwnerName     string
	OwnerRole     string
	QualityPreset protocol.QualityPresetName
	Takeover      bool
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
	Store          store.Store
	OnLeaseEvicted func(ev EvictedLease)
	Now            func() time.Time
}

type agentEntry struct {
	info     protocol.AgentInfo
	connGen  uint64
	online   bool
	sendCtrl ControlSender
}

// Hub maintains the authoritative in-memory registry of connected Agents, device states,
// CAS session leases, watchdog expiration, and frontend event subscriptions.
type Hub struct {
	store store.Store
	nowFn func() time.Time

	persistMu      sync.Mutex
	mu             sync.RWMutex
	agents         map[string]*agentEntry
	devices        map[string]protocol.DeviceSnapshot
	sessions       map[string]*SessionRecord
	subscribers    map[uint64]chan HubEvent
	nextSubID      uint64
	onLeaseEvicted func(ev EvictedLease)
}

// NewHub initializes Hub and hydrates historical persisted devices from Store in OFFLINE state (never stale BUSY/IDLE).
func NewHub(ctx context.Context, cfg Config) (*Hub, error) {
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	h := &Hub{
		store:          cfg.Store,
		nowFn:          nowFn,
		agents:         make(map[string]*agentEntry),
		devices:        make(map[string]protocol.DeviceSnapshot),
		sessions:       make(map[string]*SessionRecord),
		subscribers:    make(map[uint64]chan HubEvent),
		onLeaseEvicted: cfg.OnLeaseEvicted,
	}

	if cfg.Store != nil {
		persisted, err := cfg.Store.ListDevices(ctx, "")
		if err != nil {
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

	return h, nil
}

// Store returns the underlying persistence Store configured for this Hub (may be nil in pure in-memory tests).
func (h *Hub) Store() store.Store {
	return h.store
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
		connGen        uint64
		toPersistDevs  []protocol.DeviceSnapshot
		evictions      []EvictedLease
		evictCallback  func(EvictedLease)
		snapshotToSend HubEvent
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

	// Mark any previously online device belonging to this agent that is missing from the new register payload as OFFLINE.
	for ser, prev := range h.devices {
		if prev.AgentID != agentID {
			continue
		}
		if _, stillAttached := incomingSet[ser]; stillAttached {
			continue
		}
		if prev.Lease != nil {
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
		prev.State = protocol.DeviceStateOffline
		h.devices[ser] = prev
	}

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

		if prev, ok := h.devices[d.Serial]; ok {
			if d.Alias == "" && prev.Alias != "" {
				d.Alias = prev.Alias
			}
			if prev.State == protocol.DeviceStateBusy && prev.Lease != nil {
				if sess, activeOK := h.sessions[prev.Lease.SessionID]; activeOK && prev.AgentID == agentID {
					d.State = protocol.DeviceStateBusy
					cpLease := *prev.Lease
					d.Lease = &cpLease
					sess.AgentID = agentID
				} else {
					if activeOK {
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

		h.devices[d.Serial] = d
		toPersistDevs = append(toPersistDevs, cloneDeviceSnapshot(d))
	}

	snapshotToSend = HubEvent{
		Type:      EventDevicesSnapshot,
		Timestamp: nowMillis,
		Devices:   h.listDevicesLocked(""),
	}
	h.broadcastLocked(snapshotToSend)
	h.mu.Unlock()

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
func (h *Hub) UnregisterAgent(_ context.Context, agentID string, connGen uint64) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" || connGen == 0 {
		return
	}

	nowMillis := h.nowFn().UnixMilli()
	var (
		evictions     []EvictedLease
		evictCallback func(EvictedLease)
	)

	h.mu.Lock()
	ag, exists := h.agents[agentID]
	if !exists || ag.connGen != connGen {
		h.mu.Unlock()
		return
	}
	ag.online = false
	ag.sendCtrl = nil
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
		dev.State = protocol.DeviceStateOffline
		h.devices[ser] = dev

		cp := cloneDeviceSnapshot(dev)
		h.broadcastLocked(HubEvent{
			Type:      EventDeviceOffline,
			Timestamp: nowMillis,
			Serial:    ser,
			Device:    &cp,
		})
	}
	h.mu.Unlock()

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

	var evictions []EvictedLease
	var evictCallback func(EvictedLease)

	h.mu.Lock()
	evictCallback = h.onLeaseEvicted
	if prev, ok := h.devices[dev.Serial]; ok {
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

	h.devices[dev.Serial] = dev
	out := cloneDeviceSnapshot(dev)
	evCopy := cloneDeviceSnapshot(dev)
	h.broadcastLocked(HubEvent{
		Type:      EventDeviceUpdated,
		Timestamp: nowMillis,
		Device:    &evCopy,
		Serial:    dev.Serial,
	})
	h.mu.Unlock()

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
func (h *Hub) MarkDeviceOffline(_ context.Context, agentID, serial string) {
	serial = strings.TrimSpace(serial)
	agentID = strings.TrimSpace(agentID)
	if serial == "" {
		return
	}

	nowMillis := h.nowFn().UnixMilli()
	var (
		evicted       *EvictedLease
		evictCallback func(EvictedLease)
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
	dev.State = protocol.DeviceStateOffline
	h.devices[serial] = dev

	cp := cloneDeviceSnapshot(dev)
	h.broadcastLocked(HubEvent{
		Type:      EventDeviceOffline,
		Timestamp: nowMillis,
		Serial:    serial,
		Device:    &cp,
	})
	h.mu.Unlock()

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
	out := cloneDeviceSnapshot(dev)
	evCopy := cloneDeviceSnapshot(dev)
	h.broadcastLocked(HubEvent{
		Type:      EventDeviceUpdated,
		Timestamp: nowMillis,
		Device:    &evCopy,
		Serial:    serial,
	})
	h.mu.Unlock()

	return out, nil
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

// AgentControlSender returns the active ControlSender for agentID if connected.
func (h *Hub) AgentControlSender(agentID string) (ControlSender, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	ag, ok := h.agents[strings.TrimSpace(agentID)]
	if !ok || !ag.online || ag.sendCtrl == nil {
		return nil, false
	}
	return ag.sendCtrl, true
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

// AcquireLease atomically transitions an IDLE device to BUSY (or performs authorized same-owner/admin takeover),
// minting unique SessionID + LeaseID tokens and broadcasting device.updated.
func (h *Hub) AcquireLease(ctx context.Context, req AcquireLeaseReq) (SessionRecord, ControlSender, error) {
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

	nowMillis := h.nowFn().UnixMilli()
	var (
		evicted       *EvictedLease
		evictCallback func(EvictedLease)
	)

	h.mu.Lock()
	dev, exists := h.devices[req.Serial]
	if !exists || (dev.WorkspaceID != "" && dev.WorkspaceID != req.WorkspaceID) {
		h.mu.Unlock()
		return SessionRecord{}, nil, ErrDeviceNotFound
	}
	if dev.State == protocol.DeviceStateOffline {
		h.mu.Unlock()
		return SessionRecord{}, nil, ErrDeviceOffline
	}
	ag, agOK := h.agents[dev.AgentID]
	if !agOK || !ag.online || ag.sendCtrl == nil {
		h.mu.Unlock()
		return SessionRecord{}, nil, ErrDeviceOffline
	}
	ctrlSender := ag.sendCtrl
	evictCallback = h.onLeaseEvicted

	if dev.State == protocol.DeviceStateBusy && dev.Lease != nil {
		sameOwner := req.OwnerUserID != "" && req.OwnerUserID == dev.Lease.OwnerUserID
		isAdmin := isHubAdminRole(req.OwnerRole)
		if !req.Takeover || (!sameOwner && !isAdmin) {
			busyErr := &DeviceBusyError{
				Serial:      dev.Serial,
				OwnerUserID: dev.Lease.OwnerUserID,
				OwnerName:   dev.Lease.OwnerName,
			}
			h.mu.Unlock()
			return SessionRecord{}, nil, busyErr
		}

		// Authorized takeover: evict previous session and issue fresh SessionID + LeaseID.
		if oldSess, ok := h.sessions[dev.Lease.SessionID]; ok {
			delete(h.sessions, dev.Lease.SessionID)
			ev := EvictedLease{
				Session:     *oldSess,
				SendControl: ctrlSender,
				Reason:      "takeover",
			}
			evicted = &ev
		}
	}

	lease := &protocol.LeaseInfo{
		SessionID:    sessionID,
		LeaseID:      leaseID,
		OwnerUserID:  req.OwnerUserID,
		OwnerName:    req.OwnerName,
		AcquiredAt:   nowMillis,
		LastActiveAt: nowMillis,
	}
	sessRec := &SessionRecord{
		SessionID:     sessionID,
		LeaseID:       leaseID,
		Serial:        dev.Serial,
		WorkspaceID:   dev.WorkspaceID,
		AgentID:       dev.AgentID,
		OwnerUserID:   req.OwnerUserID,
		OwnerName:     req.OwnerName,
		QualityPreset: req.QualityPreset,
		Quality:       protocol.ResolveQualityPreset(req.QualityPreset),
		AcquiredAt:    nowMillis,
		LastActiveAt:  nowMillis,
	}

	dev.State = protocol.DeviceStateBusy
	dev.Lease = lease
	h.devices[dev.Serial] = dev
	h.sessions[sessionID] = sessRec

	evCopy := cloneDeviceSnapshot(dev)
	h.broadcastLocked(HubEvent{
		Type:      EventDeviceUpdated,
		Timestamp: nowMillis,
		Device:    &evCopy,
		Serial:    dev.Serial,
	})
	outSess := *sessRec
	h.mu.Unlock()

	if evicted != nil && evictCallback != nil {
		evictCallback(*evicted)
	}

	return outSess, ctrlSender, nil
}

// TouchLease refreshes LastActiveAt on an active session lease.
func (h *Hub) TouchLease(sessionID string) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}
	nowMillis := h.nowFn().UnixMilli()

	h.mu.Lock()
	if sess, ok := h.sessions[sessionID]; ok {
		sess.LastActiveAt = nowMillis
		if dev, devOK := h.devices[sess.Serial]; devOK && dev.Lease != nil && dev.Lease.LeaseID == sess.LeaseID {
			cpLease := *dev.Lease
			cpLease.LastActiveAt = nowMillis
			dev.Lease = &cpLease
			h.devices[sess.Serial] = dev
		}
	}
	h.mu.Unlock()
}

// SetViewerAttached records whether a frontend Stream WebSocket viewer is currently attached to sessionID.
func (h *Hub) SetViewerAttached(sessionID string, attached bool) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}
	nowMillis := h.nowFn().UnixMilli()

	h.mu.Lock()
	if sess, ok := h.sessions[sessionID]; ok {
		if attached {
			sess.HadViewer = true
			sess.ViewerAttached = true
			sess.ViewerDetachedAt = 0
			sess.LastActiveAt = nowMillis
			if dev, devOK := h.devices[sess.Serial]; devOK && dev.Lease != nil && dev.Lease.LeaseID == sess.LeaseID {
				cpLease := *dev.Lease
				cpLease.LastActiveAt = nowMillis
				dev.Lease = &cpLease
				h.devices[sess.Serial] = dev
			}
		} else {
			sess.ViewerAttached = false
			if sess.ViewerDetachedAt == 0 {
				sess.ViewerDetachedAt = nowMillis
			}
		}
	}
	h.mu.Unlock()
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

// ReleaseLease performs a strict Compare-And-Swap release:
// ONLY transitions BUSY -> IDLE if dev.Lease != nil && dev.Lease.LeaseID == leaseID.
// Any non-matching or stale leaseID is a guaranteed safe no-op.
func (h *Hub) ReleaseLease(serial string, leaseID string) (bool, SessionRecord) {
	serial = strings.TrimSpace(serial)
	leaseID = strings.TrimSpace(leaseID)
	if serial == "" || leaseID == "" {
		return false, SessionRecord{}
	}

	nowMillis := h.nowFn().UnixMilli()

	h.mu.Lock()
	defer h.mu.Unlock()

	dev, ok := h.devices[serial]
	if !ok || dev.State != protocol.DeviceStateBusy || dev.Lease == nil || dev.Lease.LeaseID != leaseID {
		return false, SessionRecord{}
	}

	var outSess SessionRecord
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

	dev.State = protocol.DeviceStateIdle
	dev.Lease = nil
	h.devices[serial] = dev

	evCopy := cloneDeviceSnapshot(dev)
	h.broadcastLocked(HubEvent{
		Type:      EventDeviceUpdated,
		Timestamp: nowMillis,
		Device:    &evCopy,
		Serial:    serial,
	})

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
	if ag, exists := h.agents[sess.AgentID]; exists && ag.online {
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

	if dev, devOK := h.devices[sess.Serial]; devOK && dev.Lease != nil && dev.Lease.SessionID == sessionID {
		dev.Lease = nil
		if dev.State == protocol.DeviceStateBusy {
			dev.State = protocol.DeviceStateIdle
		}
		h.devices[sess.Serial] = dev
		evCopy := cloneDeviceSnapshot(dev)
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
		}
	}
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
	)

	h.mu.Lock()
	evictCallback = h.onLeaseEvicted
	for sessionID, sess := range h.sessions {
		detachedExpired := sess.HadViewer && !sess.ViewerAttached && nowMillis-sess.ViewerDetachedAt >= graceMillis
		idleExpired := nowMillis-sess.LastActiveAt >= maxIdleMillis
		if !detachedExpired && !idleExpired {
			continue
		}

		reason := "watchdog_idle_timeout"
		if detachedExpired && !idleExpired {
			reason = "watchdog_viewer_detached"
		}

		delete(h.sessions, sessionID)
		var ctrlSender ControlSender
		if ag, ok := h.agents[sess.AgentID]; ok && ag.online {
			ctrlSender = ag.sendCtrl
		}

		if dev, ok := h.devices[sess.Serial]; ok && dev.Lease != nil && dev.Lease.LeaseID == sess.LeaseID {
			dev.State = protocol.DeviceStateIdle
			dev.Lease = nil
			h.devices[sess.Serial] = dev
			evCopy := cloneDeviceSnapshot(dev)
			h.broadcastLocked(HubEvent{
				Type:      EventDeviceUpdated,
				Timestamp: nowMillis,
				Device:    &evCopy,
				Serial:    sess.Serial,
			})
		}

		evictions = append(evictions, EvictedLease{
			Session:     *sess,
			SendControl: ctrlSender,
			Reason:      reason,
		})
	}
	h.mu.Unlock()

	if evictCallback != nil {
		for _, ev := range evictions {
			evictCallback(ev)
		}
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
