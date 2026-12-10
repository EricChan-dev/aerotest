package protocol_test

import (
	"encoding/json"
	"testing"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

func TestControlEnvelopeRoundTrip(t *testing.T) {
	startReq := protocol.SessionStartPayload{
		SessionID: "ses_01JTEST",
		Serial:    "Qin2Pro1911000823",
		MaxSize:   720,
		BitRate:   3_000_000,
		MaxFPS:    60,
	}

	env, err := protocol.NewControlEnvelope(protocol.CtrlSessionStart, "req_1001", 1765363200000, startReq)
	if err != nil {
		t.Fatalf("NewControlEnvelope failed: %v", err)
	}

	raw, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	var decodedEnv protocol.ControlEnvelope
	if err := json.Unmarshal(raw, &decodedEnv); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}

	if decodedEnv.Type != protocol.CtrlSessionStart || decodedEnv.ReqID != "req_1001" {
		t.Fatalf("unexpected envelope metadata: %+v", decodedEnv)
	}

	gotPayload, err := protocol.DecodeControlPayload[protocol.SessionStartPayload](decodedEnv)
	if err != nil {
		t.Fatalf("DecodeControlPayload failed: %v", err)
	}
	if gotPayload != startReq {
		t.Fatalf("decoded payload = %+v, want %+v", gotPayload, startReq)
	}
}

func TestControlEnvelopeErrorBranches(t *testing.T) {
	t.Run("nil payload creates empty payload envelope and fails decode", func(t *testing.T) {
		env, err := protocol.NewControlEnvelope(protocol.CtrlAgentHeartbeat, "", 1765363200000, nil)
		if err != nil {
			t.Fatalf("NewControlEnvelope with nil payload failed: %v", err)
		}
		if len(env.Payload) != 0 {
			t.Fatalf("expected empty payload, got %q", string(env.Payload))
		}
		if _, err := protocol.DecodeControlPayload[protocol.AgentHeartbeatPayload](env); err == nil {
			t.Fatal("expected error when decoding empty payload, got nil")
		}
	})

	t.Run("unmarshalable payload fails NewControlEnvelope", func(t *testing.T) {
		_, err := protocol.NewControlEnvelope(protocol.CtrlAck, "req_bad", 1765363200000, make(chan int))
		if err == nil {
			t.Fatal("expected error for unmarshalable channel payload, got nil")
		}
	})

	t.Run("invalid JSON payload fails DecodeControlPayload", func(t *testing.T) {
		env := protocol.ControlEnvelope{
			Type:      protocol.CtrlSessionStart,
			Timestamp: 1765363200000,
			Payload:   json.RawMessage(`{"maxSize": "not_a_number"}`),
		}
		if _, err := protocol.DecodeControlPayload[protocol.SessionStartPayload](env); err == nil {
			t.Fatal("expected error when decoding invalid JSON payload, got nil")
		}
	})
}
