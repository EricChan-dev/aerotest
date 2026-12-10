package protocol

import (
	"encoding/json"
	"fmt"
)

type ControlType string

const (
	// Agent -> Server
	CtrlAgentRegister  ControlType = "agent.register"
	CtrlAgentHeartbeat ControlType = "agent.heartbeat"
	CtrlDeviceUpsert   ControlType = "device.upsert"
	CtrlDeviceOffline  ControlType = "device.offline"
	CtrlSessionStopped ControlType = "session.stopped"

	// Server -> Agent
	CtrlSessionStart    ControlType = "session.start"
	CtrlSessionStop     ControlType = "session.stop"
	CtrlSessionKeyframe ControlType = "session.keyframe"
	CtrlSessionQuality  ControlType = "session.quality"

	// Bidirectional response
	CtrlAck ControlType = "control.ack"
)

type ControlEnvelope struct {
	Type      ControlType     `json:"type"`
	ReqID     string          `json:"reqId,omitempty"`
	Timestamp int64           `json:"ts"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

func NewControlEnvelope(ctrlType ControlType, reqID string, tsMillis int64, payload any) (ControlEnvelope, error) {
	var raw json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return ControlEnvelope{}, fmt.Errorf("marshal control payload: %w", err)
		}
		raw = b
	}
	return ControlEnvelope{
		Type:      ctrlType,
		ReqID:     reqID,
		Timestamp: tsMillis,
		Payload:   raw,
	}, nil
}

func DecodeControlPayload[T any](env ControlEnvelope) (T, error) {
	var out T
	if len(env.Payload) == 0 {
		return out, fmt.Errorf("empty payload for control type %q", env.Type)
	}
	if err := json.Unmarshal(env.Payload, &out); err != nil {
		return out, fmt.Errorf("decode payload for %q: %w", env.Type, err)
	}
	return out, nil
}

type AgentRegisterPayload struct {
	Agent   AgentInfo        `json:"agent"`
	Devices []DeviceSnapshot `json:"devices"`
}

type AgentHeartbeatPayload struct {
	AgentID string `json:"agentId"`
}

type DeviceOfflinePayload struct {
	AgentID string `json:"agentId"`
	Serial  string `json:"serial"`
}

type SessionStartPayload struct {
	SessionID   string `json:"sessionId"`
	Serial      string `json:"serial"`
	MaxSize     uint16 `json:"maxSize"`
	BitRate     uint32 `json:"bitRate"`
	MaxFPS      uint16 `json:"maxFps"`
	SyncGroupID string `json:"syncGroupId,omitempty"` // 预留后续语义级 1控N 多真机同步测试会话分组钩子
}

type SessionStopPayload struct {
	SessionID string `json:"sessionId"`
	Reason    string `json:"reason,omitempty"`
}

type SessionStoppedPayload struct {
	SessionID string `json:"sessionId"`
	Serial    string `json:"serial"`
	ErrMsg    string `json:"errMsg,omitempty"`
}

type SessionKeyframePayload struct {
	SessionID string `json:"sessionId"`
}

type SessionQualityPayload struct {
	SessionID string `json:"sessionId"`
	MaxSize   uint16 `json:"maxSize"`
	BitRate   uint32 `json:"bitRate"`
	MaxFPS    uint16 `json:"maxFps"`
}

type ControlAckPayload struct {
	OK    bool            `json:"ok"`
	Error string          `json:"error,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
}
