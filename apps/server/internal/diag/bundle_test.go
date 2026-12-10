package diag

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

func TestBuildDiagnosticBundle_StrictRedactionNoSecretsLeakAnywhere(t *testing.T) {
	const (
		plantedJWT        = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJ1c3JfYWRtaW4iLCJyb2xlIjoiYWRtaW4ifQ.SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c"
		plantedAgentToken = "agt_9f8e7d6c5b4a39281726354433221100deadbeefcafebabe"
		plantedAPIKey     = "sk-proj-SuperSecretOpenAIKey998877665544"
		plantedPassword   = "MyUltra$ecretAdminPass!2026"
		plantedCookie     = "aerotest_session=cookie_secret_val_123456"
	)

	logBuf := NewRingLogBuffer(64 * 1024)
	_, _ = logBuf.Write([]byte("time=2026-12-10T16:00:00Z level=INFO msg=\"aerotest-server listening\" addr=127.0.0.1:8080 agentToken=" + plantedAgentToken + "\n"))
	_, _ = logBuf.Write([]byte("time=2026-12-10T16:01:00Z level=DEBUG Authorization: Bearer " + plantedJWT + "\n"))
	_, _ = logBuf.Write([]byte("time=2026-12-10T16:02:00Z level=WARN login failed password=" + plantedPassword + " Cookie: " + plantedCookie + "\n"))
	_, _ = logBuf.Write([]byte("time=2026-12-10T16:03:00Z level=INFO device Qin2Pro1911000823 online (576x1440)\n"))

	zipBytes, err := BuildBundle(BundleInput{
		Version: "0.2.0",
		Mode:    "server",
		Devices: []protocol.DeviceSnapshot{
			{
				Serial:         "Qin2Pro1911000823",
				WorkspaceID:    protocol.DefaultWorkspaceID,
				Brand:          "Qin",
				Model:          "Qin 2 Pro",
				AndroidVersion: "9",
				Width:          576,
				Height:         1440,
				WDAURL:         "http://127.0.0.1:8100?token=" + plantedAgentToken,
			},
		},
		Agents: []protocol.AgentInfo{
			{
				ID:      "local-agent",
				Name:    "Mac Studio",
				Host:    "localhost",
				OS:      "darwin",
				Arch:    "arm64",
				Version: "0.2.0",
			},
		},
		RecentRuns: []protocol.TestRun{
			{
				ID:               "run_diag_1",
				CaseID:           "tc_1",
				CaseName:         "Smoke Login",
				DeviceSerial:     "Qin2Pro1911000823",
				Status:           protocol.TestRunStatusFailed,
				Steps: []protocol.StepRunResult{
					{
						StepID: "s1",
						Name:   "Auth Header Check",
						Status: protocol.StepStatusFail,
						Error:  "upstream failed with api_key=" + plantedAPIKey + " and jwt=" + plantedJWT,
					},
				},
			},
		},
		Environ: []string{
			"AEROTEST_LISTEN=0.0.0.0:8080",
			"AEROTEST_MODE=server",
			"AEROTEST_AGENT_TOKEN=" + plantedAgentToken,
			"AEROTEST_JWT_SECRET=" + plantedPassword,
			"OPENAI_API_KEY=" + plantedAPIKey,
			"SESSION_COOKIE=" + plantedCookie,
			"CUSTOM_BEARER_HEADER=Bearer " + plantedJWT,
			"PATH=/usr/local/bin:/usr/bin",
		},
		Logs: logBuf.String(),
	})
	if err != nil {
		t.Fatalf("BuildBundle() error: %v", err)
	}

	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("zip.NewReader() error: %v", err)
	}

	wantFiles := map[string]bool{
		"manifest.json":     false,
		"devices.json":      false,
		"agents.json":       false,
		"recent-runs.json":  false,
		"env-redacted.json": false,
		"logs-redacted.txt": false,
	}

	forbiddenSecrets := []string{
		plantedJWT,
		plantedAgentToken,
		plantedAPIKey,
		plantedPassword,
		plantedCookie,
		"SuperSecretOpenAIKey",
		"Ultra$ecretAdminPass",
		"cookie_secret_val_123456",
		"deadbeefcafebabe",
	}

	for _, f := range zr.File {
		if _, expected := wantFiles[f.Name]; expected {
			wantFiles[f.Name] = true
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open zip entry %s: %v", f.Name, err)
		}
		raw, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read zip entry %s: %v", f.Name, err)
		}
		content := string(raw)

		for _, secret := range forbiddenSecrets {
			if strings.Contains(content, secret) {
				t.Fatalf("SECURITY LEAK: secret %q leaked inside diagnostic zip entry %s:\n%s", secret, f.Name, content)
			}
		}

		if f.Name == "env-redacted.json" && !strings.Contains(content, "***REDACTED***") {
			t.Fatalf("expected ***REDACTED*** placeholder in env-redacted.json:\n%s", content)
		}
		if f.Name == "logs-redacted.txt" {
			if !strings.Contains(content, "***REDACTED***") {
				t.Fatalf("expected ***REDACTED*** placeholder in logs-redacted.txt:\n%s", content)
			}
			if !strings.Contains(content, "Qin2Pro1911000823 online") {
				t.Fatalf("expected benign diagnostic log line preserved in logs-redacted.txt:\n%s", content)
			}
		}
	}

	for name, seen := range wantFiles {
		if !seen {
			t.Fatalf("missing required diagnostic zip entry %q", name)
		}
	}
}
