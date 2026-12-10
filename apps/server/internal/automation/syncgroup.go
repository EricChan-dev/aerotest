package automation

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

var ErrSyncGroupNotFound = errors.New("automation: sync group not found")

// SyncGroupManager manages 1-to-N Master -> Followers semantic synchronization groups
// and dispatches concurrent element-semantic UI actions across heterogeneous resolutions and OS platforms.
type SyncGroupManager struct {
	ctrl DeviceController

	mu     sync.RWMutex
	groups map[string]protocol.SyncGroup
}

// NewSyncGroupManager creates a new SyncGroupManager backed by ctrl.
func NewSyncGroupManager(ctrl DeviceController) *SyncGroupManager {
	return &SyncGroupManager{
		ctrl:   ctrl,
		groups: make(map[string]protocol.SyncGroup),
	}
}

// Create registers a new workspace-scoped 1-to-N SyncGroup.
func (m *SyncGroupManager) Create(
	workspaceID, ownerUserID, masterSerial string,
	followerSerials []string,
	coordinateFallback bool,
) (protocol.SyncGroup, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		workspaceID = protocol.DefaultWorkspaceID
	}
	masterSerial = strings.TrimSpace(masterSerial)
	if masterSerial == "" {
		return protocol.SyncGroup{}, errors.New("automation: masterSerial must not be empty")
	}

	cleanedFollowers := make([]string, 0, len(followerSerials))
	seen := map[string]struct{}{masterSerial: {}}
	for _, raw := range followerSerials {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		cleanedFollowers = append(cleanedFollowers, s)
	}
	if len(cleanedFollowers) == 0 {
		return protocol.SyncGroup{}, errors.New("automation: followerSerials must contain at least one follower distinct from masterSerial")
	}

	id, err := randomAutoID("sg_", 8)
	if err != nil {
		return protocol.SyncGroup{}, err
	}
	grp := protocol.SyncGroup{
		ID:                 id,
		WorkspaceID:        workspaceID,
		OwnerUserID:        strings.TrimSpace(ownerUserID),
		MasterSerial:       masterSerial,
		FollowerSerials:    cleanedFollowers,
		CoordinateFallback: coordinateFallback,
		CreatedAt:          time.Now().UnixMilli(),
	}

	m.mu.Lock()
	m.groups[id] = grp
	m.mu.Unlock()
	return cloneSyncGroup(grp), nil
}

// List returns all SyncGroups belonging to workspaceID ordered by CreatedAt DESC.
func (m *SyncGroupManager) List(workspaceID string) []protocol.SyncGroup {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		workspaceID = protocol.DefaultWorkspaceID
	}

	m.mu.RLock()
	out := make([]protocol.SyncGroup, 0, len(m.groups))
	for _, g := range m.groups {
		if g.WorkspaceID == workspaceID {
			out = append(out, cloneSyncGroup(g))
		}
	}
	m.mu.RUnlock()

	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt == out[j].CreatedAt {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt > out[j].CreatedAt
	})
	return out
}

// Get fetches a SyncGroup by ID within workspaceID.
func (m *SyncGroupManager) Get(workspaceID, groupID string) (protocol.SyncGroup, bool) {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		workspaceID = protocol.DefaultWorkspaceID
	}
	groupID = strings.TrimSpace(groupID)

	m.mu.RLock()
	g, ok := m.groups[groupID]
	m.mu.RUnlock()
	if !ok || g.WorkspaceID != workspaceID {
		return protocol.SyncGroup{}, false
	}
	return cloneSyncGroup(g), true
}

// Delete removes groupID if it exists in workspaceID.
func (m *SyncGroupManager) Delete(workspaceID, groupID string) bool {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		workspaceID = protocol.DefaultWorkspaceID
	}
	groupID = strings.TrimSpace(groupID)

	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.groups[groupID]
	if !ok || g.WorkspaceID != workspaceID {
		return false
	}
	delete(m.groups, groupID)
	return true
}

// Dispatch fans out req concurrently across all FollowerSerials in groupID, performing real-time UI dump +
// FindBestSemanticMatch for tap/longPress (with optional coordinateFallback) and scaled/direct actions for swipe/inputText/keyEvent.
func (m *SyncGroupManager) Dispatch(
	ctx context.Context,
	workspaceID, groupID string,
	req protocol.SyncDispatchRequest,
) ([]protocol.FollowerSyncOutcome, error) {
	if m.ctrl == nil {
		return nil, errors.New("automation: SyncGroupManager controller must not be nil")
	}
	grp, ok := m.Get(workspaceID, groupID)
	if !ok {
		return nil, ErrSyncGroupNotFound
	}

	action := strings.TrimSpace(req.Action)
	switch action {
	case protocol.AutomationActionTap,
		protocol.AutomationActionLongPress,
		protocol.AutomationActionSwipe,
		protocol.AutomationActionInputText,
		protocol.AutomationActionKeyEvent:
	default:
		return nil, fmt.Errorf("automation: unsupported sync dispatch action %q", req.Action)
	}

	outcomes := make([]protocol.FollowerSyncOutcome, len(grp.FollowerSerials))
	var wg sync.WaitGroup
	for idx, followerSerial := range grp.FollowerSerials {
		wg.Add(1)
		go func(i int, serial string) {
			defer wg.Done()
			outcomes[i] = m.dispatchToSingleFollower(ctx, grp, serial, action, req)
		}(idx, followerSerial)
	}
	wg.Wait()
	return outcomes, nil
}

func (m *SyncGroupManager) dispatchToSingleFollower(
	ctx context.Context,
	grp protocol.SyncGroup,
	serial string,
	action string,
	req protocol.SyncDispatchRequest,
) protocol.FollowerSyncOutcome {
	t0 := time.Now()
	out := protocol.FollowerSyncOutcome{
		Serial: serial,
	}

	dev, err := m.ctrl.GetDevice(ctx, grp.WorkspaceID, serial)
	if err != nil {
		out.MatchedBy = protocol.SyncMatchedByNotFound
		out.Error = err.Error()
		out.LatencyMs = time.Since(t0).Milliseconds()
		return out
	}

	devW, devH := dev.Width, dev.Height
	if devW <= 0 {
		devW = 1080
	}
	if devH <= 0 {
		devH = 2400
	}

	switch action {
	case protocol.AutomationActionTap, protocol.AutomationActionLongPress:
		if hasSemanticAttributes(req.Target) {
			target := *req.Target
			if target.NormX == 0 && target.NormY == 0 && (req.NormX > 0 || req.NormY > 0) {
				target.NormX = req.NormX
				target.NormY = req.NormY
			}
			tree, dumpErr := m.ctrl.DumpUIHierarchy(ctx, grp.WorkspaceID, serial)
			if dumpErr == nil {
				if tree.Width > 0 {
					devW = tree.Width
				}
				if tree.Height > 0 {
					devH = tree.Height
				}
				matchedNode, reason, score := FindBestSemanticMatchInTree(tree, target)
				if matchedNode != nil && score >= MinSemanticMatchScore {
					cx, cy := boundsCenter(matchedNode.Bounds)
					_, actErr := m.ctrl.ExecuteAction(ctx, grp.WorkspaceID, serial, protocol.AutomationActionPayload{
						Serial:     serial,
						Action:     action,
						X:          cx,
						Y:          cy,
						DurationMs: req.DurationMs,
					})
					out.OK = actErr == nil
					out.MatchedBy = reason
					out.MatchedNode = summarizeMatchedNode(*matchedNode)
					out.ClickedX = cx
					out.ClickedY = cy
					if actErr != nil {
						out.Error = actErr.Error()
					}
					out.LatencyMs = time.Since(t0).Milliseconds()
					return out
				}
			}

			if !grp.CoordinateFallback {
				out.OK = false
				out.MatchedBy = protocol.SyncMatchedByNotFound
				if dumpErr != nil {
					out.Error = fmt.Sprintf("ui dump failed: %v", dumpErr)
				} else {
					out.Error = "semantic target not found on follower screen (coordinateFallback disabled)"
				}
				out.LatencyMs = time.Since(t0).Milliseconds()
				return out
			}
		}

		// Either req.Target == nil (pure canvas gesture) or grp.CoordinateFallback == true
		normX, normY := req.NormX, req.NormY
		if normX == 0 && normY == 0 && req.Target != nil {
			normX = req.Target.NormX
			normY = req.Target.NormY
		}
		cx, cy := scaleNormPoint(normX, normY, devW, devH)
		_, actErr := m.ctrl.ExecuteAction(ctx, grp.WorkspaceID, serial, protocol.AutomationActionPayload{
			Serial:     serial,
			Action:     action,
			X:          cx,
			Y:          cy,
			DurationMs: req.DurationMs,
		})
		out.OK = actErr == nil
		out.MatchedBy = protocol.SyncMatchedByCoordinateFallback
		out.ClickedX = cx
		out.ClickedY = cy
		if actErr != nil {
			out.Error = actErr.Error()
		}
		out.LatencyMs = time.Since(t0).Milliseconds()
		return out

	case protocol.AutomationActionSwipe:
		x1, y1 := scaleNormPoint(req.NormX, req.NormY, devW, devH)
		x2, y2 := scaleNormPoint(req.EndNormX, req.EndNormY, devW, devH)
		dur := req.DurationMs
		if dur <= 0 {
			dur = 300
		}
		_, actErr := m.ctrl.ExecuteAction(ctx, grp.WorkspaceID, serial, protocol.AutomationActionPayload{
			Serial:     serial,
			Action:     protocol.AutomationActionSwipe,
			X:          x1,
			Y:          y1,
			EndX:       x2,
			EndY:       y2,
			DurationMs: dur,
		})
		out.OK = actErr == nil
		out.MatchedBy = protocol.SyncMatchedByDirectAction
		out.ClickedX = x1
		out.ClickedY = y1
		if actErr != nil {
			out.Error = actErr.Error()
		}
		out.LatencyMs = time.Since(t0).Milliseconds()
		return out

	case protocol.AutomationActionInputText:
		_, actErr := m.ctrl.ExecuteAction(ctx, grp.WorkspaceID, serial, protocol.AutomationActionPayload{
			Serial: serial,
			Action: protocol.AutomationActionInputText,
			Text:   req.Text,
		})
		out.OK = actErr == nil
		out.MatchedBy = protocol.SyncMatchedByDirectAction
		if actErr != nil {
			out.Error = actErr.Error()
		}
		out.LatencyMs = time.Since(t0).Milliseconds()
		return out

	case protocol.AutomationActionKeyEvent:
		_, actErr := m.ctrl.ExecuteAction(ctx, grp.WorkspaceID, serial, protocol.AutomationActionPayload{
			Serial:  serial,
			Action:  protocol.AutomationActionKeyEvent,
			KeyCode: req.KeyCode,
		})
		out.OK = actErr == nil
		out.MatchedBy = protocol.SyncMatchedByDirectAction
		if actErr != nil {
			out.Error = actErr.Error()
		}
		out.LatencyMs = time.Since(t0).Milliseconds()
		return out

	default:
		out.MatchedBy = protocol.SyncMatchedByNotFound
		out.Error = fmt.Sprintf("unsupported sync action %q", action)
		out.LatencyMs = time.Since(t0).Milliseconds()
		return out
	}
}

func hasSemanticAttributes(t *protocol.SemanticTarget) bool {
	if t == nil {
		return false
	}
	return strings.TrimSpace(t.ResourceID) != "" ||
		strings.TrimSpace(t.ResourceIDTail) != "" ||
		strings.TrimSpace(t.Text) != "" ||
		strings.TrimSpace(t.ContentDesc) != "" ||
		strings.TrimSpace(t.SemanticFingerprint) != ""
}

func summarizeMatchedNode(n protocol.UINode) string {
	if n.Locators.SemanticFingerprint != "" {
		return n.Locators.SemanticFingerprint
	}
	label := n.Text
	if label == "" {
		label = n.ContentDesc
	}
	return fmt.Sprintf("%s|%s|%s|%s", n.PackageName, n.ResourceID, n.ClassName, label)
}

func cloneSyncGroup(g protocol.SyncGroup) protocol.SyncGroup {
	cp := g
	if g.FollowerSerials != nil {
		cp.FollowerSerials = make([]string, len(g.FollowerSerials))
		copy(cp.FollowerSerials, g.FollowerSerials)
	}
	return cp
}
