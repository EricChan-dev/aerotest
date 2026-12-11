package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/EricChan-dev/aerotest/packages/protocol"
	"github.com/redis/go-redis/v9"
)

const (
	CoordinatorDriverMemory = "memory"
	CoordinatorDriverRedis  = "redis"

	DefaultClusterEventsChannel = "aerotest:cluster:events"
	DefaultLeaseKeyPrefix       = "aerotest:lease"
	DefaultLeaseLockTTL         = 30 * time.Second
)

// ClusterEventType identifies cross-replica synchronization messages published on the cluster bus.
type ClusterEventType string

const (
	ClusterEventDevicesBatch   ClusterEventType = "cluster.devices.batch"
	ClusterEventDeviceUpdated  ClusterEventType = "cluster.device.updated"
	ClusterEventDeviceOffline  ClusterEventType = "cluster.device.offline"
	ClusterEventLeaseAcquired  ClusterEventType = "cluster.lease.acquired"
	ClusterEventLeaseReleased  ClusterEventType = "cluster.lease.released"
	ClusterEventControlRequest ClusterEventType = "cluster.control.request"
	ClusterEventControlReply   ClusterEventType = "cluster.control.reply"
)

// ClusterEvent carries device state transitions, distributed lease updates, and cross-replica control RPCs.
type ClusterEvent struct {
	Type                ClusterEventType            `json:"type"`
	InstanceID          string                      `json:"instanceId"`
	TargetInstance      string                      `json:"targetInstance,omitempty"`
	AgentHostInstanceID string                      `json:"agentHostInstanceId,omitempty"`
	Timestamp           int64                       `json:"ts"`
	WorkspaceID         string                      `json:"workspaceId,omitempty"`
	AgentID             string                      `json:"agentId,omitempty"`
	Serial              string                      `json:"serial,omitempty"`
	LeaseID             string                      `json:"leaseId,omitempty"`
	Device              *protocol.DeviceSnapshot    `json:"device,omitempty"`
	Devices             []protocol.DeviceSnapshot   `json:"devices,omitempty"`
	OfflineSerials      []string                    `json:"offlineSerials,omitempty"`
	Reason              string                      `json:"reason,omitempty"`
	CorrelationID       string                      `json:"correlationId,omitempty"`
	ControlTimeoutMs    int64                       `json:"controlTimeoutMs,omitempty"`
	ControlEnv          *protocol.ControlEnvelope   `json:"controlEnv,omitempty"`
	ControlAck          *protocol.ControlAckPayload `json:"controlAck,omitempty"`
	ControlErr          string                      `json:"controlErr,omitempty"`
}

// Coordinator coordinates distributed device lease mutual exclusion and real-time multi-replica state broadcasts.
type Coordinator interface {
	DriverName() string
	AcquireLeaseLock(ctx context.Context, workspaceID, serial string, lease protocol.LeaseInfo, ttl time.Duration, force bool, takeoverOwnerUserID ...string) (acquired bool, existing *protocol.LeaseInfo, err error)
	RenewLeaseLock(ctx context.Context, workspaceID, serial, leaseID string, ttl time.Duration) (bool, error)
	ReleaseLeaseLock(ctx context.Context, workspaceID, serial, leaseID string) (bool, error)
	PublishClusterEvent(ctx context.Context, ev ClusterEvent) error
	SubscribeClusterEvents(ctx context.Context, handler func(ClusterEvent)) error
	Close() error
}

func formatLeaseKey(prefix, workspaceID, serial string) string {
	ws := strings.TrimSpace(workspaceID)
	if ws == "" {
		ws = protocol.DefaultWorkspaceID
	}
	ser := strings.TrimSpace(serial)
	p := strings.TrimSpace(prefix)
	if p == "" {
		p = DefaultLeaseKeyPrefix
	}
	return p + ":" + ws + ":" + ser
}

// --- MemoryCoordinator (Zero-dependency default for single-node mode) ---

type memoryLeaseEntry struct {
	lease     protocol.LeaseInfo
	expiresAt time.Time
}

// MemoryCoordinator implements Coordinator purely in process memory with zero external dependencies.
type MemoryCoordinator struct {
	nowFn func() time.Time

	mu       sync.Mutex
	closed   bool
	locks    map[string]memoryLeaseEntry
	nextSub  uint64
	handlers map[uint64]func(ClusterEvent)
}

var _ Coordinator = (*MemoryCoordinator)(nil)

// NewMemoryCoordinator constructs a zero-overhead in-memory Coordinator.
func NewMemoryCoordinator() *MemoryCoordinator {
	return NewMemoryCoordinatorWithClock(time.Now)
}

// NewMemoryCoordinatorWithClock constructs a MemoryCoordinator with an injectable clock for deterministic tests.
func NewMemoryCoordinatorWithClock(nowFn func() time.Time) *MemoryCoordinator {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &MemoryCoordinator{
		nowFn:    nowFn,
		locks:    make(map[string]memoryLeaseEntry),
		handlers: make(map[uint64]func(ClusterEvent)),
	}
}

func (m *MemoryCoordinator) DriverName() string {
	return CoordinatorDriverMemory
}

func (m *MemoryCoordinator) AcquireLeaseLock(
	_ context.Context,
	workspaceID, serial string,
	lease protocol.LeaseInfo,
	ttl time.Duration,
	force bool,
	takeoverOwnerUserID ...string,
) (bool, *protocol.LeaseInfo, error) {
	if ttl <= 0 {
		ttl = DefaultLeaseLockTTL
	}
	ownerMatch := ""
	if len(takeoverOwnerUserID) > 0 {
		ownerMatch = strings.TrimSpace(takeoverOwnerUserID[0])
	}
	key := formatLeaseKey(DefaultLeaseKeyPrefix, workspaceID, serial)
	now := m.nowFn()

	m.mu.Lock()
	defer m.mu.Unlock()

	if cur, exists := m.locks[key]; exists && now.Before(cur.expiresAt) {
		prevCopy := cur.lease
		sameOwner := ownerMatch != "" && cur.lease.OwnerUserID == ownerMatch
		if !force && !sameOwner {
			return false, &prevCopy, nil
		}
		m.locks[key] = memoryLeaseEntry{
			lease:     lease,
			expiresAt: now.Add(ttl),
		}
		return true, &prevCopy, nil
	}

	m.locks[key] = memoryLeaseEntry{
		lease:     lease,
		expiresAt: now.Add(ttl),
	}
	return true, nil, nil
}

func (m *MemoryCoordinator) RenewLeaseLock(
	_ context.Context,
	workspaceID, serial, leaseID string,
	ttl time.Duration,
) (bool, error) {
	if ttl <= 0 {
		ttl = DefaultLeaseLockTTL
	}
	leaseID = strings.TrimSpace(leaseID)
	if leaseID == "" {
		return false, nil
	}
	key := formatLeaseKey(DefaultLeaseKeyPrefix, workspaceID, serial)
	now := m.nowFn()

	m.mu.Lock()
	defer m.mu.Unlock()

	cur, exists := m.locks[key]
	if !exists || !now.Before(cur.expiresAt) {
		delete(m.locks, key)
		return false, nil
	}
	if cur.lease.LeaseID != leaseID {
		return false, nil
	}
	cur.expiresAt = now.Add(ttl)
	m.locks[key] = cur
	return true, nil
}

func (m *MemoryCoordinator) ReleaseLeaseLock(
	_ context.Context,
	workspaceID, serial, leaseID string,
) (bool, error) {
	leaseID = strings.TrimSpace(leaseID)
	key := formatLeaseKey(DefaultLeaseKeyPrefix, workspaceID, serial)
	now := m.nowFn()

	m.mu.Lock()
	defer m.mu.Unlock()

	cur, exists := m.locks[key]
	if !exists || !now.Before(cur.expiresAt) {
		delete(m.locks, key)
		return false, nil
	}
	if leaseID != "" && cur.lease.LeaseID != leaseID {
		return false, nil
	}
	delete(m.locks, key)
	return true, nil
}

func (m *MemoryCoordinator) PublishClusterEvent(_ context.Context, ev ClusterEvent) error {
	m.mu.Lock()
	if m.closed || len(m.handlers) == 0 {
		m.mu.Unlock()
		return nil
	}
	snapshot := make([]func(ClusterEvent), 0, len(m.handlers))
	for _, fn := range m.handlers {
		snapshot = append(snapshot, fn)
	}
	m.mu.Unlock()

	for _, fn := range snapshot {
		fn(ev)
	}
	return nil
}

func (m *MemoryCoordinator) SubscribeClusterEvents(ctx context.Context, handler func(ClusterEvent)) error {
	if handler == nil {
		return nil
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return errors.New("hub: memory coordinator is closed")
	}
	m.nextSub++
	subID := m.nextSub
	m.handlers[subID] = handler
	m.mu.Unlock()

	if ctx != nil {
		context.AfterFunc(ctx, func() {
			m.mu.Lock()
			delete(m.handlers, subID)
			m.mu.Unlock()
		})
	}
	return nil
}

func (m *MemoryCoordinator) Close() error {
	m.mu.Lock()
	m.closed = true
	clear(m.handlers)
	m.mu.Unlock()
	return nil
}

// --- RedisCoordinator (Pure-Go redis/go-redis/v9 distributed HA implementation) ---

// Atomic Lua scripts guaranteeing strict CAS leaseId checks on acquire, renew, and release.
const (
	luaAcquireLeaseScript = `
local cur = redis.call("GET", KEYS[1])
if not cur then
	redis.call("SET", KEYS[1], ARGV[1], "PX", tonumber(ARGV[2]))
	return {1, ""}
end
if ARGV[3] == "1" then
	redis.call("SET", KEYS[1], ARGV[1], "PX", tonumber(ARGV[2]))
	return {1, cur}
end
if ARGV[4] and ARGV[4] ~= "" then
	local ok, decoded = pcall(cjson.decode, cur)
	if ok and type(decoded) == "table" and decoded["ownerUserId"] == ARGV[4] then
		redis.call("SET", KEYS[1], ARGV[1], "PX", tonumber(ARGV[2]))
		return {1, cur}
	end
end
return {0, cur}
`

	luaRenewLeaseScript = `
local cur = redis.call("GET", KEYS[1])
if not cur then
	return 0
end
local ok, decoded = pcall(cjson.decode, cur)
if not ok or type(decoded) ~= "table" or decoded["leaseId"] ~= ARGV[1] then
	return 0
end
return redis.call("PEXPIRE", KEYS[1], tonumber(ARGV[2]))
`

	luaReleaseLeaseScript = `
local cur = redis.call("GET", KEYS[1])
if not cur then
	return 0
end
if ARGV[1] ~= "" then
	local ok, decoded = pcall(cjson.decode, cur)
	if not ok or type(decoded) ~= "table" or decoded["leaseId"] ~= ARGV[1] then
		return 0
	end
end
return redis.call("DEL", KEYS[1])
`
)

// RedisCoordinatorConfig configures RedisCoordinator.
type RedisCoordinatorConfig struct {
	RedisURL  string
	Channel   string
	KeyPrefix string
}

// RedisCoordinator implements distributed multi-replica lease locking and cluster pub/sub over Redis.
type RedisCoordinator struct {
	client    *redis.Client
	channel   string
	keyPrefix string

	acquireScript *redis.Script
	renewScript   *redis.Script
	releaseScript *redis.Script

	mu      sync.Mutex
	closed  bool
	pubsubs []*redis.PubSub
	wg      sync.WaitGroup
}

var _ Coordinator = (*RedisCoordinator)(nil)

// NewRedisCoordinator connects to Redis (supporting redis://, rediss://, or host:port), verifies reachability,
// and returns a ready RedisCoordinator.
func NewRedisCoordinator(ctx context.Context, cfg RedisCoordinatorConfig) (*RedisCoordinator, error) {
	raw := strings.TrimSpace(cfg.RedisURL)
	if raw == "" {
		return nil, errors.New("hub: RedisURL must not be empty")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	opts, err := parseRedisOptions(raw)
	if err != nil {
		return nil, fmt.Errorf("hub: invalid redis URL (%s): %w", redactRedisURL(raw), sanitizeRedisError(err))
	}

	client := redis.NewClient(opts)
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := client.Ping(pingCtx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("hub: ping redis (%s): %w", redactRedisURL(raw), sanitizeRedisError(err))
	}

	ch := strings.TrimSpace(cfg.Channel)
	if ch == "" {
		ch = DefaultClusterEventsChannel
	}
	prefix := strings.TrimSpace(cfg.KeyPrefix)
	if prefix == "" {
		prefix = DefaultLeaseKeyPrefix
	}

	return &RedisCoordinator{
		client:        client,
		channel:       ch,
		keyPrefix:     prefix,
		acquireScript: redis.NewScript(luaAcquireLeaseScript),
		renewScript:   redis.NewScript(luaRenewLeaseScript),
		releaseScript: redis.NewScript(luaReleaseLeaseScript),
	}, nil
}

func parseRedisOptions(raw string) (*redis.Options, error) {
	if strings.Contains(raw, "://") {
		return redis.ParseURL(raw)
	}
	return &redis.Options{Addr: raw}, nil
}

var (
	redisAuthorityPattern = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^/\s"'<>?#)` + "`" + `]+)`)
	redisQuotedKVPattern  = regexp.MustCompile(`(?i)(\b[a-z0-9_.-]*(?:password|passwd|pwd|secret|token|api[_-]?key|access[_-]?key)[a-z0-9_.-]*\s*=\s*)(?:"[^"]*"|'[^']*')`)
	redisInlineKVPattern  = regexp.MustCompile(`(?i)((?:[?&;\s]|^)[a-z0-9_.-]*(?:password|passwd|pwd|secret|token|api[_-]?key|access[_-]?key)[a-z0-9_.-]*\s*=\s*)([^\s&"';` + "`" + `]+)`)
)

func redactRedisURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if !strings.Contains(trimmed, "://") {
		return redactRedisText(trimmed)
	}
	u, err := url.Parse(trimmed)
	if err == nil {
		if u.User != nil {
			user := u.User.Username()
			if _, hasPass := u.User.Password(); hasPass {
				u.User = url.UserPassword(user, "REDACTED")
			} else if user != "" {
				u.User = url.User("REDACTED")
			}
		}
		q := u.Query()
		for k := range q {
			lk := strings.ToLower(k)
			if strings.Contains(lk, "pass") || strings.Contains(lk, "secret") || strings.Contains(lk, "token") || strings.Contains(lk, "key") {
				q.Set(k, "REDACTED")
			}
		}
		u.RawQuery = q.Encode()
		return redactRedisText(u.String())
	}
	return redactRedisText(trimmed)
}

func redactRedisText(s string) string {
	if s == "" {
		return ""
	}
	out := redisAuthorityPattern.ReplaceAllStringFunc(s, func(match string) string {
		sepIdx := strings.Index(match, "://")
		if sepIdx < 0 {
			return match
		}
		schemePrefix := match[:sepIdx+3]
		authority := match[sepIdx+3:]
		atIdx := strings.LastIndexByte(authority, '@')
		if atIdx < 0 {
			return match
		}
		userinfo := authority[:atIdx]
		hostPort := authority[atIdx+1:]
		if colonIdx := strings.IndexByte(userinfo, ':'); colonIdx >= 0 {
			return schemePrefix + userinfo[:colonIdx] + ":REDACTED@" + hostPort
		}
		return schemePrefix + "REDACTED@" + hostPort
	})
	out = redisQuotedKVPattern.ReplaceAllString(out, `${1}"REDACTED"`)
	out = redisInlineKVPattern.ReplaceAllString(out, `${1}REDACTED`)
	return out
}

func sanitizeRedisError(err error) error {
	if err == nil {
		return nil
	}
	rawMsg := err.Error()
	cleanMsg := redactRedisText(rawMsg)
	var urlErr *url.Error
	if cleanMsg == rawMsg && !errors.As(err, &urlErr) {
		return err
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%s: %w", cleanMsg, context.DeadlineExceeded)
	case errors.Is(err, context.Canceled):
		return fmt.Errorf("%s: %w", cleanMsg, context.Canceled)
	default:
		return errors.New(cleanMsg)
	}
}

func (r *RedisCoordinator) DriverName() string {
	return CoordinatorDriverRedis
}

func (r *RedisCoordinator) AcquireLeaseLock(
	ctx context.Context,
	workspaceID, serial string,
	lease protocol.LeaseInfo,
	ttl time.Duration,
	force bool,
	takeoverOwnerUserID ...string,
) (bool, *protocol.LeaseInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ttl <= 0 {
		ttl = DefaultLeaseLockTTL
	}
	ttlMs := ttl.Milliseconds()
	if ttlMs <= 0 {
		ttlMs = 1
	}

	leaseBytes, err := json.Marshal(lease)
	if err != nil {
		return false, nil, fmt.Errorf("hub: marshal lease lock payload: %w", err)
	}

	forceArg := "0"
	if force {
		forceArg = "1"
	}
	ownerMatch := ""
	if len(takeoverOwnerUserID) > 0 {
		ownerMatch = strings.TrimSpace(takeoverOwnerUserID[0])
	}
	key := formatLeaseKey(r.keyPrefix, workspaceID, serial)

	res, err := r.acquireScript.Run(ctx, r.client, []string{key}, string(leaseBytes), ttlMs, forceArg, ownerMatch).Slice()
	if err != nil {
		return false, nil, fmt.Errorf("hub: redis acquire lease lock %s: %w", key, err)
	}
	if len(res) < 2 {
		return false, nil, fmt.Errorf("hub: unexpected redis acquire script response len=%d", len(res))
	}

	acquiredFlag, _ := res[0].(int64)
	rawExisting, _ := res[1].(string)

	var existing *protocol.LeaseInfo
	if strings.TrimSpace(rawExisting) != "" {
		var parsed protocol.LeaseInfo
		if err := json.Unmarshal([]byte(rawExisting), &parsed); err == nil {
			existing = &parsed
		}
	}
	return acquiredFlag == 1, existing, nil
}

func (r *RedisCoordinator) RenewLeaseLock(
	ctx context.Context,
	workspaceID, serial, leaseID string,
	ttl time.Duration,
) (bool, error) {
	leaseID = strings.TrimSpace(leaseID)
	if leaseID == "" {
		return false, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ttl <= 0 {
		ttl = DefaultLeaseLockTTL
	}
	ttlMs := ttl.Milliseconds()
	if ttlMs <= 0 {
		ttlMs = 1
	}

	key := formatLeaseKey(r.keyPrefix, workspaceID, serial)
	n, err := r.renewScript.Run(ctx, r.client, []string{key}, leaseID, ttlMs).Int64()
	if err != nil {
		return false, fmt.Errorf("hub: redis renew lease lock %s: %w", key, err)
	}
	return n == 1, nil
}

func (r *RedisCoordinator) ReleaseLeaseLock(
	ctx context.Context,
	workspaceID, serial, leaseID string,
) (bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	key := formatLeaseKey(r.keyPrefix, workspaceID, serial)
	n, err := r.releaseScript.Run(ctx, r.client, []string{key}, strings.TrimSpace(leaseID)).Int64()
	if err != nil {
		return false, fmt.Errorf("hub: redis release lease lock %s: %w", key, err)
	}
	return n == 1, nil
}

func (r *RedisCoordinator) PublishClusterEvent(ctx context.Context, ev ClusterEvent) error {
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	payload, err := json.Marshal(ev)
	if err != nil {
		return fmt.Errorf("hub: marshal cluster event: %w", err)
	}
	if err := r.client.Publish(ctx, r.channel, payload).Err(); err != nil {
		return fmt.Errorf("hub: publish cluster event: %w", err)
	}
	return nil
}

func (r *RedisCoordinator) SubscribeClusterEvents(ctx context.Context, handler func(ClusterEvent)) error {
	if handler == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return errors.New("hub: redis coordinator is closed")
	}
	pubsub := r.client.Subscribe(ctx, r.channel)
	r.pubsubs = append(r.pubsubs, pubsub)
	r.wg.Add(1)
	r.mu.Unlock()

	// Wait synchronously for Redis SUBSCRIBE confirmation so zero initial cluster events are missed.
	subConfirmCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	_, err := pubsub.Receive(subConfirmCtx)
	cancel()
	if err != nil {
		_ = pubsub.Close()
		r.wg.Done()
		return fmt.Errorf("hub: subscribe redis channel %q: %w", r.channel, err)
	}

	stopCancel := context.AfterFunc(ctx, func() {
		_ = pubsub.Close()
	})

	msgCh := pubsub.Channel()
	go func() {
		defer r.wg.Done()
		defer stopCancel()
		for msg := range msgCh {
			if msg == nil || msg.Payload == "" {
				continue
			}
			var ev ClusterEvent
			if err := json.Unmarshal([]byte(msg.Payload), &ev); err != nil {
				continue
			}
			handler(ev)
		}
	}()

	return nil
}

func (r *RedisCoordinator) Close() error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	pubsubs := r.pubsubs
	r.pubsubs = nil
	r.mu.Unlock()

	for _, ps := range pubsubs {
		_ = ps.Close()
	}
	r.wg.Wait()
	return r.client.Close()
}
