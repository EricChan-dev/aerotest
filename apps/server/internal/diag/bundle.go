package diag

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const RedactedPlaceholder = "***REDACTED***"

var (
	// sensitiveKeywordPattern matches any key or log line containing credentials, tokens, cookies, DB/Redis DSNs, or secrets.
	sensitiveKeywordPattern = regexp.MustCompile(`(?i)(token|secret|password|api[_-]?key|authorization|cookie|jwt|credential|passwd|pwd|database[_-]?url|redis[_-]?url|db[_-]?dsn)`)

	// embeddedJSONDoubleQuotedSecretPattern scrubs `"password": "secret"`, `"agentToken": "..."`, `"Cookie": "a=1; b=2"`.
	embeddedJSONDoubleQuotedSecretPattern = regexp.MustCompile(`(?i)("((?:[^"\\]|\\.)*(?:token|secret|password|api[_-]?key|authorization|cookie|jwt|credential|passwd|pwd|database[_-]?url|redis[_-]?url|db[_-]?dsn)(?:[^"\\]|\\.)*)"\s*:\s*)"((?:[^"\\]|\\.)*)"`)

	// embeddedJSONSingleQuotedSecretPattern scrubs `'password': 'secret'`, `'api_key': 'sk-123'`.
	embeddedJSONSingleQuotedSecretPattern = regexp.MustCompile(`(?i)('((?:[^'\\]|\\.)*(?:token|secret|password|api[_-]?key|authorization|cookie|jwt|credential|passwd|pwd|database[_-]?url|redis[_-]?url|db[_-]?dsn)(?:[^'\\]|\\.)*)'\s*:\s*)'((?:[^'\\]|\\.)*)'`)

	// quotedDoubleKeyValueSecretPattern scrubs slog.TextHandler & logfmt double-quoted values (`password="My Secret Pass"`).
	quotedDoubleKeyValueSecretPattern = regexp.MustCompile(`(?i)([a-z0-9_.-]*(?:token|secret|password|api[_-]?key|authorization|cookie|jwt|credential|passwd|pwd|database[_-]?url|redis[_-]?url|db[_-]?dsn)[a-z0-9_.-]*\s*[:=]\s*)"(?:[^"\\]|\\.)*"`)

	// quotedSingleKeyValueSecretPattern scrubs single-quoted key=value secrets (`api_key='sk-123'`).
	quotedSingleKeyValueSecretPattern = regexp.MustCompile(`(?i)([a-z0-9_.-]*(?:token|secret|password|api[_-]?key|authorization|cookie|jwt|credential|passwd|pwd|database[_-]?url|redis[_-]?url|db[_-]?dsn)[a-z0-9_.-]*\s*[:=]\s*)'(?:[^'\\]|\\.)*'`)

	// httpSensitiveHeaderLinePattern scrubs entire Cookie:, Set-Cookie:, and Authorization: header values (including multi-segment cookies).
	httpSensitiveHeaderLinePattern = regexp.MustCompile(`(?im)(^|[\s,;\[({])((?:set-cookie|cookie|authorization)\s*:\s*)([^\r\n]+)`)

	// urlAuthorityPattern matches `<scheme>://<authority>` so userinfo credentials (`https://user:secret@host`) are scrubbed.
	urlAuthorityPattern = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^/\s"'<>?#)]+)`)

	// inlineKeyValueSecretPattern scrubs unquoted key=value, key: value, and URL query param secrets inside strings.
	inlineKeyValueSecretPattern = regexp.MustCompile(`(?i)([a-z0-9_.-]*(?:token|secret|password|api[_-]?key|authorization|cookie|jwt|credential|passwd|pwd|database[_-]?url|redis[_-]?url|db[_-]?dsn)[a-z0-9_.-]*\s*[:=]\s*)(?:(?:Bearer|Basic)\s+)?([^\s"&',;]+)`)

	// bearerValuePattern scrubs standalone `Bearer <token>` sequences even when the field name is non-standard.
	bearerValuePattern = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/-]+=*`)

	// jwtTokenPattern scrubs 3-part base64url JWT tokens (`eyJ...`).
	jwtTokenPattern = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{4,}\.[A-Za-z0-9_-]{4,}\.[A-Za-z0-9_-]{4,}\b`)

	// prefixedTokenPattern scrubs AeroTest agent tokens (`agt_...`) and common LLM/cloud API keys (`sk-...`, `AIza...`).
	prefixedTokenPattern = regexp.MustCompile(`\b(?:agt_[A-Za-z0-9_-]{3,}|sk-[A-Za-z0-9_-]{3,}|AIza[A-Za-z0-9_-]{12,})\b`)

	// alreadyRedactedSuffixPattern checks whether a sensitive keyword match is already followed by an assignment to ***REDACTED***.
	alreadyRedactedSuffixPattern = regexp.MustCompile(`^\s*["']?\s*[:=]\s*(?:(?i:bearer|basic)\s+)?["']?\*\*\*REDACTED\*\*\*`)
)

// BundleInput supplies control-plane metadata for building an in-memory desensitized diagnostic .zip archive.
type BundleInput struct {
	Version    string
	Mode       string
	Devices    []protocol.DeviceSnapshot
	Agents     []protocol.AgentInfo
	RecentRuns []protocol.TestRun
	Environ    []string
	Logs       string
}

// BuildBundle constructs an in-memory archive/zip diagnostic bundle containing
// manifest.json, devices.json, agents.json, recent-runs.json, env-redacted.json, and logs-redacted.txt,
// strictly scrubbing all sensitive keys, tokens, JWTs, API keys, passwords, and cookies.
func BuildBundle(in BundleInput) ([]byte, error) {
	now := time.Now().UTC()
	environ := in.Environ
	if environ == nil {
		environ = os.Environ()
	}

	devices := in.Devices
	if devices == nil {
		devices = []protocol.DeviceSnapshot{}
	}
	agents := in.Agents
	if agents == nil {
		agents = []protocol.AgentInfo{}
	}
	compactRuns := compactRunsForDiagnostics(in.RecentRuns)

	manifest := map[string]any{
		"version":     strings.TrimSpace(in.Version),
		"mode":        strings.TrimSpace(in.Mode),
		"generatedAt": now.Format(time.RFC3339),
		"timestampMs": now.UnixMilli(),
		"goVersion":   runtime.Version(),
		"os":          runtime.GOOS,
		"arch":        runtime.GOARCH,
		"deviceCount": len(devices),
		"agentCount":  len(agents),
		"runCount":    len(compactRuns),
	}

	envMap := redactEnvironment(environ)
	redactedLogs := RedactLogs(in.Logs)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	jsonFiles := []struct {
		name  string
		value any
	}{
		{"manifest.json", manifest},
		{"devices.json", devices},
		{"agents.json", agents},
		{"recent-runs.json", compactRuns},
		{"env-redacted.json", envMap},
	}

	for _, jf := range jsonFiles {
		scrubbedBytes, err := marshalRedactedJSON(jf.value)
		if err != nil {
			_ = zw.Close()
			return nil, fmt.Errorf("diag: encode %s: %w", jf.name, err)
		}
		if err := writeZipFile(zw, jf.name, now, scrubbedBytes); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}

	if err := writeZipFile(zw, "logs-redacted.txt", now, []byte(redactedLogs)); err != nil {
		_ = zw.Close()
		return nil, err
	}

	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("diag: finalize zip bundle: %w", err)
	}
	return buf.Bytes(), nil
}

func compactRunsForDiagnostics(runs []protocol.TestRun) []protocol.TestRun {
	if len(runs) == 0 {
		return []protocol.TestRun{}
	}
	out := make([]protocol.TestRun, len(runs))
	for i, r := range runs {
		cp := r
		if len(r.Steps) > 0 {
			cp.Steps = make([]protocol.StepRunResult, len(r.Steps))
			for j, s := range r.Steps {
				sc := s
				if len(sc.ScreenshotBase64) > 128 {
					sc.ScreenshotBase64 = fmt.Sprintf("[omitted %d base64 chars]", len(sc.ScreenshotBase64))
				}
				cp.Steps[j] = sc
			}
		}
		out[i] = cp
	}
	return out
}

func redactEnvironment(environ []string) map[string]string {
	out := make(map[string]string, len(environ))
	for _, entry := range environ {
		k, v, hasEq := strings.Cut(entry, "=")
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if !hasEq {
			out[k] = ""
			continue
		}
		if sensitiveKeywordPattern.MatchString(k) || sensitiveKeywordPattern.MatchString(v) {
			out[k] = RedactedPlaceholder
			continue
		}
		out[k] = RedactString(v)
	}
	return out
}

// RedactLogs scrubs every line of rawLogs, redacting any line or key=value matching sensitive credentials or tokens.
func RedactLogs(rawLogs string) string {
	if rawLogs == "" {
		return ""
	}
	lines := strings.Split(rawLogs, "\n")
	for i, line := range lines {
		lines[i] = redactSingleLogLine(line)
	}
	return strings.Join(lines, "\n")
}

func redactSingleLogLine(line string) string {
	if strings.TrimSpace(line) == "" {
		return line
	}
	scrubbed := RedactString(line)
	// Inspect EVERY sensitive keyword match on the line so an earlier `***REDACTED***` token
	// never short-circuits redaction of a second unredacted secret later on the same line.
	locs := sensitiveKeywordPattern.FindAllStringIndex(scrubbed, -1)
	for _, loc := range locs {
		identEnd := loc[1]
		for identEnd < len(scrubbed) && isIdentifierContinuationByte(scrubbed[identEnd]) {
			identEnd++
		}
		if alreadyRedactedSuffixPattern.MatchString(scrubbed[identEnd:]) {
			continue
		}
		kw := scrubbed[loc[0]:identEnd]
		scrubbed = scrubbed[:loc[0]] + kw + "=" + RedactedPlaceholder
		break
	}
	return scrubbed
}

func isIdentifierContinuationByte(b byte) bool {
	return (b >= 'a' && b <= 'z') ||
		(b >= 'A' && b <= 'Z') ||
		(b >= '0' && b <= '9') ||
		b == '_' || b == '-' || b == '.'
}

// RedactString scrubs embedded JSON fields, quoted slog values, Cookie/Set-Cookie/Authorization headers,
// URL userinfo credentials, inline key=value pairs, Bearer headers, JWTs, Agent tokens, and API keys from s.
func RedactString(s string) string {
	if s == "" {
		return s
	}
	out := embeddedJSONDoubleQuotedSecretPattern.ReplaceAllString(s, `${1}"`+RedactedPlaceholder+`"`)
	out = embeddedJSONSingleQuotedSecretPattern.ReplaceAllString(out, `${1}'`+RedactedPlaceholder+`'`)
	out = quotedDoubleKeyValueSecretPattern.ReplaceAllString(out, `${1}"`+RedactedPlaceholder+`"`)
	out = quotedSingleKeyValueSecretPattern.ReplaceAllString(out, `${1}'`+RedactedPlaceholder+`'`)
	out = httpSensitiveHeaderLinePattern.ReplaceAllString(out, "${1}${2}"+RedactedPlaceholder)
	out = scrubURLUserinfo(out)
	out = inlineKeyValueSecretPattern.ReplaceAllString(out, "${1}"+RedactedPlaceholder)
	out = bearerValuePattern.ReplaceAllString(out, "Bearer "+RedactedPlaceholder)
	out = jwtTokenPattern.ReplaceAllString(out, RedactedPlaceholder)
	out = prefixedTokenPattern.ReplaceAllString(out, RedactedPlaceholder)
	return out
}

func scrubURLUserinfo(s string) string {
	if !strings.Contains(s, "://") || !strings.Contains(s, "@") {
		return s
	}
	return urlAuthorityPattern.ReplaceAllStringFunc(s, func(match string) string {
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
		if hostPort == "" {
			return match
		}
		if colonIdx := strings.IndexByte(userinfo, ':'); colonIdx >= 0 {
			user := userinfo[:colonIdx]
			return schemePrefix + user + ":" + RedactedPlaceholder + "@" + hostPort
		}
		return schemePrefix + RedactedPlaceholder + "@" + hostPort
	})
}

func marshalRedactedJSON(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return nil, err
	}
	scrubbed := scrubJSONValue(generic)
	pretty, err := json.MarshalIndent(scrubbed, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(pretty, '\n'), nil
}

func scrubJSONValue(v any) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, child := range val {
			if sensitiveKeywordPattern.MatchString(k) {
				out[k] = RedactedPlaceholder
				continue
			}
			out[k] = scrubJSONValue(child)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = scrubJSONValue(item)
		}
		return out
	case string:
		return RedactLogs(val)
	default:
		return val
	}
}

func writeZipFile(zw *zip.Writer, name string, modTime time.Time, data []byte) error {
	hdr := &zip.FileHeader{
		Name:   name,
		Method: zip.Deflate,
	}
	hdr.Modified = modTime
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return fmt.Errorf("diag: create zip entry %s: %w", name, err)
	}
	if _, err := w.Write(data); err != nil {
		return fmt.Errorf("diag: write zip entry %s: %w", name, err)
	}
	return nil
}

// RingLogBuffer is a bounded thread-safe in-memory io.Writer for capturing recent server logs for diagnostic bundles.
type RingLogBuffer struct {
	mu       sync.Mutex
	maxBytes int
	buf      []byte
}

// NewRingLogBuffer creates a RingLogBuffer capped at maxBytes (default 256 KiB if <= 0).
func NewRingLogBuffer(maxBytes int) *RingLogBuffer {
	if maxBytes <= 0 {
		maxBytes = 256 * 1024
	}
	return &RingLogBuffer{
		maxBytes: maxBytes,
		buf:      make([]byte, 0, min(maxBytes, 16*1024)),
	}
}

func (r *RingLogBuffer) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if len(p) >= r.maxBytes {
		r.buf = append(r.buf[:0], p[len(p)-r.maxBytes:]...)
		return len(p), nil
	}
	if len(r.buf)+len(p) > r.maxBytes {
		drop := (len(r.buf) + len(p)) - r.maxBytes
		if nl := bytes.IndexByte(r.buf[drop:], '\n'); nl >= 0 && drop+nl+1 < len(r.buf) {
			drop = drop + nl + 1
		}
		copy(r.buf, r.buf[drop:])
		r.buf = r.buf[:len(r.buf)-drop]
	}
	r.buf = append(r.buf, p...)
	return len(p), nil
}

// String returns the buffered log snapshot.
func (r *RingLogBuffer) String() string {
	if r == nil {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return string(r.buf)
}
