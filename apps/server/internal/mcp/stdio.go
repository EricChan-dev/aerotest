package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/ee"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	DefaultStdioServerURL = "http://127.0.0.1:8080"
	maxStdioLineBytes     = 16 << 20 // 16 MiB
	stdioHTTPTimeout      = 110 * time.Second
)

// StdioProxyConfig configures `aerotest-server mcp` JSON-RPC 2.0 stdio <-> HTTP Streamable proxy.
type StdioProxyConfig struct {
	ServerURL   string
	APIToken    string
	WorkspaceID string
	HTTPClient  *http.Client
}

// ParseStdioFlags parses CLI flags and AEROTEST_* environment variables for `aerotest-server mcp`.
// Any flag usage/help output is directed strictly to errOut (never stdout).
func ParseStdioFlags(args []string, errOut io.Writer) (StdioProxyConfig, error) {
	if errOut == nil {
		errOut = io.Discard
	}
	defaultServer := strings.TrimSpace(os.Getenv("AEROTEST_SERVER_URL"))
	if defaultServer == "" {
		defaultServer = DefaultStdioServerURL
	}
	defaultToken := strings.TrimSpace(os.Getenv("AEROTEST_API_TOKEN"))
	defaultWS := strings.TrimSpace(os.Getenv("AEROTEST_WORKSPACE"))
	if defaultWS == "" {
		defaultWS = protocol.DefaultWorkspaceID
	}

	fs := flag.NewFlagSet("aerotest-server mcp", flag.ContinueOnError)
	fs.SetOutput(errOut)

	serverURL := fs.String("server", defaultServer, "AeroTest Server base URL (env: AEROTEST_SERVER_URL)")
	token := fs.String("token", defaultToken, "AeroTest Bearer API/JWT token (env: AEROTEST_API_TOKEN)")
	workspace := fs.String("workspace", defaultWS, "Target workspace ID (env: AEROTEST_WORKSPACE)")

	if err := fs.Parse(args); err != nil {
		return StdioProxyConfig{}, err
	}

	cleanServer := strings.TrimRight(strings.TrimSpace(*serverURL), "/")
	if cleanServer == "" {
		cleanServer = DefaultStdioServerURL
	}
	parsed, err := url.Parse(cleanServer)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return StdioProxyConfig{}, fmt.Errorf("invalid --server URL %q: expected http:// or https://", cleanServer)
	}

	ws := strings.TrimSpace(*workspace)
	if ws == "" {
		ws = protocol.DefaultWorkspaceID
	}

	return StdioProxyConfig{
		ServerURL:   cleanServer,
		APIToken:    strings.TrimSpace(*token),
		WorkspaceID: ws,
	}, nil
}

// RunStdioProxy reads line-delimited MCP JSON-RPC 2.0 messages from stdin, forwards them to `<ServerURL>/api/v1/mcp`,
// and writes single-line JSON-RPC 2.0 responses to stdout (diagnostics strictly to stderr).
func RunStdioProxy(ctx context.Context, cfg StdioProxyConfig, stdin io.Reader, stdout, stderr io.Writer) error {
	if stdin == nil || stdout == nil {
		return errors.New("mcp stdio: stdin and stdout must not be nil")
	}
	if stderr == nil {
		stderr = io.Discard
	}

	baseURL := strings.TrimRight(strings.TrimSpace(cfg.ServerURL), "/")
	if baseURL == "" {
		baseURL = DefaultStdioServerURL
	}
	endpoint := baseURL
	if !strings.HasSuffix(endpoint, "/api/v1/mcp") {
		endpoint += "/api/v1/mcp"
	}
	wsID := strings.TrimSpace(cfg.WorkspaceID)
	if wsID == "" {
		wsID = protocol.DefaultWorkspaceID
	}

	hc := cfg.HTTPClient
	if hc == nil {
		hc = buildStdioHTTPClient(endpoint)
	}

	br := bufio.NewReaderSize(stdin, 64*1024)
	outW := bufio.NewWriter(stdout)
	defer outW.Flush()

	for {
		if err := ctx.Err(); err != nil {
			return nil
		}

		line, readErr := readBoundedLine(br, maxStdioLineBytes)
		if len(bytes.TrimSpace(line)) > 0 {
			if err := forwardSingleStdioFrame(ctx, hc, endpoint, cfg.APIToken, wsID, bytes.TrimSpace(line), outW, stderr); err != nil {
				return err
			}
		}

		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return nil
			}
			return readErr
		}
	}
}

func forwardSingleStdioFrame(
	ctx context.Context,
	hc *http.Client,
	endpoint, token, workspaceID string,
	payload []byte,
	outW *bufio.Writer,
	stderr io.Writer,
) error {
	reqID, isNotification := inspectRequestID(payload)

	reqCtx, cancel := context.WithTimeout(ctx, stdioHTTPTimeout)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return writeTransportErrorIfRequest(outW, stderr, reqID, isNotification, err)
	}
	httpReq.Header.Set("Content-Type", "application/json; charset=utf-8")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set(ee.WorkspaceHeaderName, workspaceID)
	if strings.TrimSpace(token) != "" {
		httpReq.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	}

	resp, err := hc.Do(httpReq)
	if err != nil {
		return writeTransportErrorIfRequest(outW, stderr, reqID, isNotification, fmt.Errorf("connect to %s: %w", endpoint, err))
	}
	defer resp.Body.Close()

	respBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, maxStdioLineBytes))
	if readErr != nil {
		return writeTransportErrorIfRequest(outW, stderr, reqID, isNotification, fmt.Errorf("read response from %s: %w", endpoint, readErr))
	}

	trimmedResp := bytes.TrimSpace(respBytes)
	if resp.StatusCode == http.StatusAccepted || len(trimmedResp) == 0 || isNotification {
		return nil
	}

	// If server returned a valid JSON-RPC 2.0 frame (even on HTTP 403 RBAC errors), compact onto a single line and emit.
	if looksLikeJSONRPCMessage(trimmedResp) {
		var compactBuf bytes.Buffer
		if cErr := json.Compact(&compactBuf, trimmedResp); cErr == nil {
			compactBuf.WriteByte('\n')
			if _, wErr := outW.Write(compactBuf.Bytes()); wErr != nil {
				return wErr
			}
			return outW.Flush()
		}
	}

	// Non-JSON-RPC HTTP error (e.g. 401 Unauthorized when token is missing in password mode): wrap cleanly as JSON-RPC error!
	errMsg := fmt.Sprintf("AeroTest Server HTTP %d: %s", resp.StatusCode, summarizeErrorBody(trimmedResp))
	return writeTransportErrorIfRequest(outW, stderr, reqID, isNotification, errors.New(errMsg))
}

func writeTransportErrorIfRequest(
	outW *bufio.Writer,
	stderr io.Writer,
	reqID json.RawMessage,
	isNotification bool,
	err error,
) error {
	_, _ = fmt.Fprintf(stderr, "[aerotest-mcp] %v\n", err)
	if isNotification {
		return nil
	}
	errResp := RPCResponse{
		JSONRPC: "2.0",
		ID:      normalizeRPCID(reqID),
		Error: &RPCError{
			Code:    -32000,
			Message: err.Error(),
		},
	}
	raw, mErr := json.Marshal(errResp)
	if mErr != nil {
		return nil
	}
	if _, wErr := outW.Write(raw); wErr != nil {
		return wErr
	}
	if wErr := outW.WriteByte('\n'); wErr != nil {
		return wErr
	}
	return outW.Flush()
}

func inspectRequestID(raw []byte) (id json.RawMessage, isNotification bool) {
	if len(raw) > 0 && raw[0] == '[' {
		var batch []RPCRequest
		if err := json.Unmarshal(raw, &batch); err == nil && len(batch) > 0 {
			for _, item := range batch {
				if len(bytes.TrimSpace(item.ID)) > 0 {
					return normalizeRPCID(item.ID), false
				}
			}
			return nil, true
		}
	}
	var req RPCRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		// Malformed JSON still gets a JSON-RPC parse error frame with id: null.
		return json.RawMessage("null"), false
	}
	if len(bytes.TrimSpace(req.ID)) == 0 {
		return nil, true
	}
	return normalizeRPCID(req.ID), false
}

func looksLikeJSONRPCMessage(raw []byte) bool {
	if len(raw) == 0 {
		return false
	}
	if raw[0] == '[' {
		var arr []map[string]any
		if err := json.Unmarshal(raw, &arr); err == nil && len(arr) > 0 {
			_, ok := arr[0]["jsonrpc"]
			return ok
		}
		return false
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return false
	}
	_, ok := obj["jsonrpc"]
	return ok
}

func summarizeErrorBody(raw []byte) string {
	var obj struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil && strings.TrimSpace(obj.Error) != "" {
		return strings.TrimSpace(obj.Error)
	}
	s := strings.TrimSpace(string(raw))
	if len(s) > 200 {
		return s[:200] + "..."
	}
	if s == "" {
		return "empty response"
	}
	return s
}

func readBoundedLine(br *bufio.Reader, maxBytes int) ([]byte, error) {
	var line []byte
	for {
		frag, isPrefix, err := br.ReadLine()
		if len(frag) > 0 {
			if len(line)+len(frag) > maxBytes {
				// Drain remainder of oversized line before returning error.
				for isPrefix && err == nil {
					_, isPrefix, err = br.ReadLine()
				}
				return nil, fmt.Errorf("mcp stdio: input line exceeded %d bytes", maxBytes)
			}
			line = append(line, frag...)
		}
		if err != nil {
			return line, err
		}
		if !isPrefix {
			return line, nil
		}
	}
}

func buildStdioHTTPClient(endpoint string) *http.Client {
	trans := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		MaxIdleConnsPerHost: 4,
	}
	if u, err := url.Parse(endpoint); err == nil {
		host := strings.ToLower(strings.Trim(u.Hostname(), "[]"))
		if host == "127.0.0.1" || host == "localhost" || host == "::1" {
			// Bypass corporate HTTP_PROXY when connecting to local AeroTest Server loopback.
			trans.Proxy = nil
		}
	}
	return &http.Client{
		Transport: trans,
		Timeout:   stdioHTTPTimeout,
	}
}
