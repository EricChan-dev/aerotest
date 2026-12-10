package protocol

import "context"

// StreamPipe 表示单路活跃远控会话（Agent <-> Server 或 Server <-> Web）的双向二进制帧流。
type StreamPipe interface {
	SessionID() string
	SendBinaryFrame(ctx context.Context, frame []byte) error
	RecvBinaryFrame(ctx context.Context) ([]byte, error)
	Close() error
}

// ControlHandler 由 agentcore 实现，用于处理来自 Server 的控制信令。
type ControlHandler interface {
	HandleControl(ctx context.Context, env ControlEnvelope) (ControlAckPayload, error)
}

// AgentBridge 隔离 agentcore 与底层传输：
// - 单二进制合体模式注入 LocalMemoryBridge（零本地 TCP 开销）
// - 独立分布式模式注入 WSAgentBridge（反向 Control WS + Per-Session Stream WS）
type AgentBridge interface {
	SendControl(ctx context.Context, env ControlEnvelope) error
	OpenSessionStream(ctx context.Context, sessionID string) (StreamPipe, error)
	Run(ctx context.Context, handler ControlHandler) error
	Close() error
}

// StreamTransport 预留媒体流传输抽象：M1 实现 BinaryWSRelayTransport，后续 Cloud 版无缝扩展 WebRTCTransport。
type StreamTransport interface {
	Name() string
	AttachViewer(ctx context.Context, sessionID string, pipe StreamPipe) error
}
