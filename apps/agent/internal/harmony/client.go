package harmony

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	DefaultScreenWidth    = 1260
	DefaultScreenHeight   = 2720
	DefaultCommandTimeout = 8 * time.Second
	DefaultCaptureTimeout = 6 * time.Second
)

var (
	// ErrHDCNotFound indicates no hdc binary is installed or discoverable on the host.
	ErrHDCNotFound = errors.New("harmony: hdc binary not found")

	udidPattern       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{1,127}$`)
	resolutionPattern = regexp.MustCompile(`(\d{3,4})\s*[xX*]\s*(\d{3,4})`)
	batteryCapPattern = regexp.MustCompile(`(?i)(?:capacity|level)\s*[:=]\s*(\d{1,3})`)
	semverPattern     = regexp.MustCompile(`\d+\.\d+(?:\.\d+)?`)
	oneshotCapSeq     atomic.Uint64
)

// Runner abstracts executing HarmonyOS `hdc` CLI commands and interactive streams for 100% unit-testable mocking.
type Runner interface {
	Run(ctx context.Context, args ...string) ([]byte, error)
	StartStream(ctx context.Context, args ...string) (io.ReadWriteCloser, error)
}

// ValidateUDID strictly validates a HarmonyOS target UDID / IP:port and prevents CLI option or shell injection.
func ValidateUDID(udid string) error {
	trimmed := strings.TrimSpace(udid)
	if trimmed == "" || udid != trimmed || strings.HasPrefix(trimmed, "-") || !udidPattern.MatchString(trimmed) {
		return fmt.Errorf("harmony: invalid device udid %q", udid)
	}
	return nil
}

// ResolveHDCBinary locates the HarmonyOS `hdc` binary across environment override, system PATH,
// macOS/Linux DevEco Studio SDK paths, and Windows Huawei SDK paths.
func ResolveHDCBinary() (string, error) {
	if explicit := strings.TrimSpace(os.Getenv("AEROTEST_HDC_PATH")); explicit != "" {
		if isExecutableFile(explicit) {
			return explicit, nil
		}
	}

	if pathBin, err := exec.LookPath("hdc"); err == nil && strings.TrimSpace(pathBin) != "" {
		return pathBin, nil
	}

	candidates := candidateHDCGlobs(runtime.GOOS, userHomeDir(), os.Getenv("LOCALAPPDATA"), os.Getenv("ProgramFiles"))
	for _, pattern := range candidates {
		if strings.ContainsAny(pattern, "*?[]") {
			matches, err := filepath.Glob(pattern)
			if err != nil || len(matches) == 0 {
				continue
			}
			// Prefer lexicographically latest SDK version directory
			sort.Sort(sort.Reverse(sort.StringSlice(matches)))
			for _, m := range matches {
				if isExecutableFile(m) {
					return m, nil
				}
			}
			continue
		}
		if isExecutableFile(pattern) {
			return pattern, nil
		}
	}

	return "", ErrHDCNotFound
}

func candidateHDCGlobs(goos, homeDir, localAppData, programFiles string) []string {
	var patterns []string
	binName := "hdc"
	if goos == "windows" {
		binName = "hdc.exe"
	}

	switch goos {
	case "darwin":
		patterns = append(patterns,
			"/Applications/DevEco-Studio.app/Contents/sdk/default/openharmony/toolchains/hdc",
			"/Applications/DevEco-Studio.app/Contents/sdk/*/openharmony/toolchains/hdc",
			"/Applications/DevEco-Studio.app/Contents/sdk/*/hms/toolchains/hdc",
		)
		if homeDir != "" {
			patterns = append(patterns,
				filepath.Join(homeDir, "Library", "Huawei", "Sdk", "openharmony", "*", "toolchains", "hdc"),
				filepath.Join(homeDir, "Library", "Huawei", "Sdk", "*", "toolchains", "hdc"),
				filepath.Join(homeDir, "Library", "OpenHarmony", "Sdk", "*", "toolchains", "hdc"),
			)
		}
	case "windows":
		if localAppData != "" {
			patterns = append(patterns,
				filepath.Join(localAppData, "Huawei", "Sdk", "openharmony", "*", "toolchains", binName),
				filepath.Join(localAppData, "Huawei", "Sdk", "*", "toolchains", binName),
				filepath.Join(localAppData, "OpenHarmony", "Sdk", "*", "toolchains", binName),
			)
		}
		if programFiles != "" {
			patterns = append(patterns,
				filepath.Join(programFiles, "Huawei", "DevEco Studio", "sdk", "default", "openharmony", "toolchains", binName),
				filepath.Join(programFiles, "Huawei", "DevEco Studio", "sdk", "*", "openharmony", "toolchains", binName),
			)
		}
	default:
		if homeDir != "" {
			patterns = append(patterns,
				filepath.Join(homeDir, "Huawei", "Sdk", "openharmony", "*", "toolchains", binName),
				filepath.Join(homeDir, "Huawei", "Sdk", "*", "toolchains", binName),
				filepath.Join(homeDir, "OpenHarmony", "Sdk", "*", "toolchains", binName),
			)
		}
	}
	return patterns
}

func userHomeDir() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return h
}

func isExecutableFile(p string) bool {
	info, err := os.Stat(p)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0o111 != 0
}

// ExecRunner is the default production Runner backed by `os/exec` and `ResolveHDCBinary`.
type ExecRunner struct {
	ExplicitBinary string
}

func (r *ExecRunner) binary() (string, error) {
	if explicit := strings.TrimSpace(r.ExplicitBinary); explicit != "" {
		if isExecutableFile(explicit) {
			return explicit, nil
		}
		return "", fmt.Errorf("%w: %s", ErrHDCNotFound, explicit)
	}
	return ResolveHDCBinary()
}

// Run executes `hdc <args...>` and returns combined stdout/stderr output.
func (r *ExecRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	bin, err := r.binary()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	out, runErr := cmd.CombinedOutput()
	if runErr != nil {
		return out, fmt.Errorf("hdc %s: %w (%s)", strings.Join(args, " "), runErr, summarizeOutput(out))
	}
	return out, nil
}

// StartStream launches a long-lived `hdc <args...>` subprocess (e.g. `hilog` or interactive `shell`)
// and exposes bidirectional stdin/stdout+stderr via an io.ReadWriteCloser.
func (r *ExecRunner) StartStream(ctx context.Context, args ...string) (io.ReadWriteCloser, error) {
	bin, err := r.binary()
	if err != nil {
		return nil, err
	}

	streamCtx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(streamCtx, bin, args...)

	stdinW, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("hdc stream stdin pipe: %w", err)
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		_ = stdinW.Close()
		cancel()
		return nil, fmt.Errorf("hdc stream stdout pipe: %w", err)
	}
	cmd.Stdout = outW
	cmd.Stderr = outW

	if err := cmd.Start(); err != nil {
		_ = stdinW.Close()
		_ = outR.Close()
		_ = outW.Close()
		cancel()
		return nil, fmt.Errorf("hdc stream start %s: %w", strings.Join(args, " "), err)
	}
	// Close parent's write end so outR receives EOF promptly when child exits.
	_ = outW.Close()

	ps := &procStream{
		cancel: cancel,
		cmd:    cmd,
		stdin:  stdinW,
		stdout: outR,
		doneCh: make(chan struct{}),
	}
	go func() {
		defer close(ps.doneCh)
		_ = cmd.Wait()
		_ = outR.Close()
	}()
	return ps, nil
}

type procStream struct {
	cancel    context.CancelFunc
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	stdout    *os.File
	doneCh    chan struct{}
	closeOnce sync.Once
}

func (p *procStream) Read(b []byte) (int, error) {
	return p.stdout.Read(b)
}

func (p *procStream) Write(b []byte) (int, error) {
	return p.stdin.Write(b)
}

func (p *procStream) Close() error {
	p.closeOnce.Do(func() {
		p.cancel()
		_ = p.stdin.Close()
		_ = p.stdout.Close()
		if p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
		<-p.doneCh
	})
	return nil
}

// TargetRecord represents a single online target parsed from `hdc list targets -v`.
type TargetRecord struct {
	UDID           string
	ConnectionType string
}

// ParseListTargets parses `hdc list targets -v` output, ignoring `[Empty]` and offline entries.
func ParseListTargets(raw string) []TargetRecord {
	var targets []TargetRecord
	seen := make(map[string]bool)

	for _, rawLine := range strings.Split(raw, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.EqualFold(line, "[Empty]") || strings.Contains(strings.ToLower(line), "empty") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		udid := strings.TrimSpace(fields[0])
		if ValidateUDID(udid) != nil {
			continue
		}

		// Standard `hdc list targets -v` columns: <udid> <USB|TCP|WLAN> <Connected|Offline> <host> <type>
		connType := protocol.ConnectionUSB
		if strings.Contains(udid, ":") {
			connType = protocol.ConnectionWiFi
		}
		if len(fields) >= 2 {
			transport := strings.ToUpper(strings.TrimSpace(fields[1]))
			switch transport {
			case "TCP", "WLAN", "WIFI", "NETWORK":
				connType = protocol.ConnectionWiFi
			case "USB":
				connType = protocol.ConnectionUSB
			}
		}
		if len(fields) >= 3 {
			state := strings.ToLower(strings.TrimSpace(fields[2]))
			if state != "connected" && state != "device" && state != "online" {
				continue
			}
		}

		if seen[udid] {
			continue
		}
		seen[udid] = true
		targets = append(targets, TargetRecord{
			UDID:           udid,
			ConnectionType: connType,
		})
	}
	return targets
}

// Client manages HarmonyOS NEXT device discovery, metadata inspection, screen capture, `.hap` apps, and `uitest` UI dumps.
type Client struct {
	runner         Runner
	commandTimeout time.Duration
}

// NewClient constructs a HarmonyOS Client using an optional explicit `hdc` binary path.
func NewClient(explicitBinary string) *Client {
	return &Client{
		runner:         &ExecRunner{ExplicitBinary: strings.TrimSpace(explicitBinary)},
		commandTimeout: DefaultCommandTimeout,
	}
}

// NewClientWithRunner constructs a HarmonyOS Client backed by a custom Runner (for unit testing).
func NewClientWithRunner(runner Runner) *Client {
	if runner == nil {
		runner = &ExecRunner{}
	}
	return &Client{
		runner:         runner,
		commandTimeout: DefaultCommandTimeout,
	}
}

// Runner returns the underlying Runner instance.
func (c *Client) Runner() Runner {
	return c.runner
}

func (c *Client) runTimeout(ctx context.Context, timeout time.Duration, args ...string) ([]byte, error) {
	if timeout <= 0 {
		timeout = c.commandTimeout
	}
	rCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return c.runner.Run(rCtx, args...)
}

// DiscoverDevices enumerates connected HarmonyOS NEXT devices via `hdc list targets -v` and inspects their metadata.
// When `hdc` is not installed on the host, DiscoverDevices returns `nil, nil` silently.
func (c *Client) DiscoverDevices(ctx context.Context) ([]protocol.DeviceSnapshot, error) {
	out, err := c.runTimeout(ctx, 4*time.Second, "list", "targets", "-v")
	if err != nil {
		if errors.Is(err, ErrHDCNotFound) {
			return nil, nil
		}
		return nil, err
	}

	targets := ParseListTargets(string(out))
	if len(targets) == 0 {
		return nil, nil
	}

	snaps := make([]protocol.DeviceSnapshot, 0, len(targets))
	for _, tgt := range targets {
		if ctx.Err() != nil {
			return snaps, ctx.Err()
		}
		snap, inspErr := c.InspectDevice(ctx, tgt.UDID, tgt.ConnectionType)
		if inspErr != nil {
			continue
		}
		snaps = append(snaps, snap)
	}
	return snaps, nil
}

// InspectDevice queries `param get` and `hidumper` on `udid` to build a normalized HarmonyOS DeviceSnapshot.
func (c *Client) InspectDevice(ctx context.Context, udid string, connType string) (protocol.DeviceSnapshot, error) {
	if err := ValidateUDID(udid); err != nil {
		return protocol.DeviceSnapshot{}, err
	}

	paramOut, err := c.runTimeout(ctx, c.commandTimeout, "-t", udid, "shell", "param get")
	if err != nil {
		return protocol.DeviceSnapshot{}, fmt.Errorf("harmony inspect %s param get: %w", udid, err)
	}
	props := ParseHarmonyParams(string(paramOut))

	brand := firstNonEmpty(props["const.product.brand"], props["const.product.manufacturer"], "HUAWEI")
	model := firstNonEmpty(props["const.product.model"], props["const.product.name"], "HarmonyOS Device")
	osVersion := FormatHarmonyOSVersion(props, brand)

	sdkInt := 12
	if apiRaw := strings.TrimSpace(props["const.ohos.apiversion"]); apiRaw != "" {
		if parsed, pErr := strconv.Atoi(apiRaw); pErr == nil && parsed > 0 {
			sdkInt = parsed
		}
	}

	abi := "arm64-v8a"
	if abiList := strings.TrimSpace(props["const.product.cpu.abilist"]); abiList != "" {
		parts := strings.Split(abiList, ",")
		if first := strings.TrimSpace(parts[0]); first != "" {
			abi = first
		}
	}

	width, height := DefaultScreenWidth, DefaultScreenHeight
	if dispOut, dErr := c.runTimeout(ctx, 3*time.Second, "-t", udid, "shell", "hidumper -s RenderService -a screen"); dErr == nil {
		if w, h, ok := ParseHarmonyResolution(string(dispOut)); ok {
			width, height = w, h
		}
	}

	battery := 100
	if bat, bErr := c.ReadBattery(ctx, udid); bErr == nil {
		battery = bat
	}

	if connType == "" {
		if strings.Contains(udid, ":") {
			connType = protocol.ConnectionWiFi
		} else {
			connType = protocol.ConnectionUSB
		}
	}

	return protocol.DeviceSnapshot{
		Serial:         udid,
		WorkspaceID:    protocol.DefaultWorkspaceID,
		Platform:       protocol.PlatformHarmonyOS,
		ConnectionType: connType,
		Brand:          brand,
		Model:          model,
		AndroidVersion: osVersion,
		OSVersion:      osVersion,
		SDKInt:         sdkInt,
		ABI:            abi,
		Width:          width,
		Height:         height,
		Battery:        battery,
		State:          protocol.DeviceStateIdle,
		LastOnlineAt:   time.Now().UnixMilli(),
	}, nil
}

// ReadBattery queries `hidumper -s 3302` on `udid` and extracts battery capacity percentage (defaulting to 100 if unavailable).
func (c *Client) ReadBattery(ctx context.Context, udid string) (int, error) {
	if err := ValidateUDID(udid); err != nil {
		return 0, err
	}
	out, err := c.runTimeout(ctx, 3*time.Second, "-t", udid, "shell", "hidumper -s 3302")
	if err != nil {
		return 100, err
	}
	if capVal, ok := ParseHarmonyBattery(string(out)); ok {
		return capVal, nil
	}
	return 100, nil
}

// ClearHilog clears the HarmonyOS device hilog ring buffer via `hdc -t <udid> shell hilog -r`.
func (c *Client) ClearHilog(ctx context.Context, udid string) error {
	if err := ValidateUDID(udid); err != nil {
		return err
	}
	out, err := c.runTimeout(ctx, 5*time.Second, "-t", udid, "shell", "hilog -r")
	if err != nil {
		return fmt.Errorf("harmony hilog -r on %s: %w (%s)", udid, err, summarizeOutput(out))
	}
	return nil
}

// DumpHilog reads a bounded non-blocking snapshot of recent HarmonyOS device logs via `hdc -t <udid> shell hilog -x`.
func (c *Client) DumpHilog(ctx context.Context, udid string, maxLines int) ([]string, error) {
	if err := ValidateUDID(udid); err != nil {
		return nil, err
	}
	if maxLines <= 0 {
		maxLines = 200
	}
	out, err := c.runTimeout(ctx, 6*time.Second, "-t", udid, "shell", "hilog -x")
	if err != nil && len(out) == 0 {
		return nil, fmt.Errorf("harmony hilog -x on %s: %w", udid, err)
	}
	var lines []string
	for _, rawLine := range strings.Split(string(out), "\n") {
		trimmed := strings.TrimRight(rawLine, "\r")
		if strings.TrimSpace(trimmed) == "" {
			continue
		}
		lines = append(lines, trimmed)
	}
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return lines, nil
}

// OpenHilogStream opens a live `hdc -t <udid> shell hilog` stream, translating validated `<tag>:<priority>` filter tokens safely.
func (c *Client) OpenHilogStream(ctx context.Context, udid string, filterSpec string) (io.ReadWriteCloser, error) {
	if err := ValidateUDID(udid); err != nil {
		return nil, err
	}
	tokens, err := protocol.ValidateLogcatFilterSpec(filterSpec)
	if err != nil {
		return nil, err
	}
	cmd := buildHilogShellCmd(tokens)
	return c.runner.StartStream(ctx, "-t", udid, "shell", cmd)
}

func buildHilogShellCmd(tokens []string) string {
	if len(tokens) == 0 {
		return "hilog"
	}
	var tags []string
	var level string
	for _, tok := range tokens {
		parts := strings.SplitN(tok, ":", 2)
		if len(parts) != 2 {
			continue
		}
		tag, prio := parts[0], strings.ToUpper(parts[1])
		if prio == "S" {
			continue
		}
		if tag != "*" && tag != "" && !strings.ContainsAny(tag, "*.") {
			tags = append(tags, tag)
		}
		switch prio {
		case "D", "I", "W", "E", "F":
			level = prio
		case "V":
			level = "D"
		}
	}
	cmd := "hilog"
	if len(tags) > 0 {
		cmd += " -T " + shellSingleQuote(strings.Join(tags, ","))
	}
	if level != "" {
		cmd += " -L " + level
	}
	return cmd
}

// OpenShellStream opens an interactive `hdc -t <udid> shell` stream.
func (c *Client) OpenShellStream(ctx context.Context, udid string) (io.ReadWriteCloser, error) {
	if err := ValidateUDID(udid); err != nil {
		return nil, err
	}
	return c.runner.StartStream(ctx, "-t", udid, "shell")
}

// ExecShellAction runs a bounded shell command (such as `uitest uiInput ...`) on `udid`.
func (c *Client) ExecShellAction(ctx context.Context, udid string, shellCmd string) error {
	if err := ValidateUDID(udid); err != nil {
		return err
	}
	out, err := c.runTimeout(ctx, c.commandTimeout, "-t", udid, "shell", shellCmd)
	if err != nil {
		return fmt.Errorf("harmony shell %q on %s: %w (%s)", shellCmd, udid, err, summarizeOutput(out))
	}
	return nil
}

// ParseHarmonyParams parses `param get` key-value lines (`key = value` or `key: value`).
func ParseHarmonyParams(raw string) map[string]string {
	props := make(map[string]string)
	for _, rawLine := range strings.Split(raw, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		sepIdx := strings.IndexByte(line, '=')
		if sepIdx <= 0 {
			sepIdx = strings.IndexByte(line, ':')
		}
		if sepIdx <= 0 {
			continue
		}
		k := strings.TrimSpace(line[:sepIdx])
		v := strings.TrimSpace(line[sepIdx+1:])
		if k != "" && v != "" {
			props[k] = v
		}
	}
	return props
}

// FormatHarmonyOSVersion formats a clean, user-friendly OSVersion display label from `param get` properties.
func FormatHarmonyOSVersion(props map[string]string, brand string) string {
	swVer := strings.TrimSpace(props["const.product.software.version"])
	fullName := strings.TrimSpace(props["const.ohos.fullname"])

	lowerSW := strings.ToLower(swVer)
	if strings.Contains(lowerSW, "harmonyos") {
		return swVer
	}
	if strings.Contains(strings.ToLower(fullName), "openharmony") {
		ver := semverPattern.FindString(fullName)
		if strings.EqualFold(strings.TrimSpace(brand), "HUAWEI") {
			if ver != "" && (strings.HasPrefix(ver, "5.") || strings.HasPrefix(ver, "6.")) {
				return "HarmonyOS NEXT " + ver
			}
			if swMatch := semverPattern.FindString(swVer); swMatch != "" {
				return "HarmonyOS NEXT " + swMatch
			}
		}
		if ver != "" {
			return "OpenHarmony " + ver
		}
		return strings.ReplaceAll(fullName, "-", " ")
	}
	if swMatch := semverPattern.FindString(swVer); swMatch != "" {
		return "HarmonyOS NEXT " + swMatch
	}
	if fullName != "" {
		return fullName
	}
	return "HarmonyOS NEXT 5.0"
}

// ParseHarmonyResolution extracts physical width x height from `hidumper -s RenderService -a screen` output.
func ParseHarmonyResolution(raw string) (int, int, bool) {
	// Prefer explicit physical / active resolution lines before generic WxH fallback
	for _, line := range strings.Split(raw, "\n") {
		lower := strings.ToLower(line)
		if strings.Contains(lower, "physical") || strings.Contains(lower, "resolution") || strings.Contains(lower, "activemode") {
			if w, h, ok := matchResPair(line); ok {
				return w, h, true
			}
		}
	}
	return matchResPair(raw)
}

func matchResPair(s string) (int, int, bool) {
	m := resolutionPattern.FindStringSubmatch(s)
	if len(m) != 3 {
		return 0, 0, false
	}
	w, err1 := strconv.Atoi(m[1])
	h, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil || w < 120 || h < 120 {
		return 0, 0, false
	}
	return w, h, true
}

// ParseHarmonyBattery extracts battery capacity 0..100 from `hidumper -s 3302` output.
func ParseHarmonyBattery(raw string) (int, bool) {
	m := batteryCapPattern.FindStringSubmatch(raw)
	if len(m) != 2 {
		return 0, false
	}
	val, err := strconv.Atoi(m[1])
	if err != nil {
		return 0, false
	}
	if val < 0 {
		val = 0
	} else if val > 100 {
		val = 100
	}
	return val, true
}

// CaptureScreenJPEG captures a screen frame on `udid` using `snapshot_display` (with `uitest screenCap` fallback)
// and pulls it binary-safely via `hdc file recv` (with `shell cat` SOI..EOI fallback), returning validated JPEG bytes.
// When `slotID` is empty (one-shot screenshot), a unique remote temp filename is generated and automatically removed.
func (c *Client) CaptureScreenJPEG(ctx context.Context, udid string, slotID string) ([]byte, error) {
	if err := ValidateUDID(udid); err != nil {
		return nil, err
	}
	safeSlot := sanitizeFileToken(slotID)
	oneShot := safeSlot == ""
	if oneShot {
		safeSlot = fmt.Sprintf("oneshot_%d_%d", time.Now().UnixNano(), oneshotCapSeq.Add(1))
	}
	remotePath := fmt.Sprintf("/data/local/tmp/aerotest_cap_%s.jpeg", safeSlot)
	if oneShot {
		defer func() {
			cleanCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_, _ = c.runTimeout(cleanCtx, 2*time.Second, "-t", udid, "shell", "rm -f "+remotePath)
			cancel()
		}()
	}

	capCmd := fmt.Sprintf("snapshot_display -f %s", remotePath)
	out, err := c.runTimeout(ctx, DefaultCaptureTimeout, "-t", udid, "shell", capCmd)
	if err != nil || looksLikeHarmonyCaptureFailure(out) {
		fbCmd := fmt.Sprintf("uitest screenCap -p %s", remotePath)
		fbOut, fbErr := c.runTimeout(ctx, DefaultCaptureTimeout, "-t", udid, "shell", fbCmd)
		if fbErr != nil {
			return nil, fmt.Errorf("harmony screen capture failed on %s (snapshot_display: %v; uitest: %w: %s)", udid, err, fbErr, summarizeOutput(fbOut))
		}
	}

	rawBytes, recvErr := c.pullRemoteBinaryFile(ctx, udid, remotePath)
	if recvErr != nil {
		return nil, fmt.Errorf("harmony read screen capture %s on %s: %w", remotePath, udid, recvErr)
	}

	return normalizeToJPEGBytes(rawBytes)
}

func (c *Client) pullRemoteBinaryFile(ctx context.Context, udid, remotePath string) ([]byte, error) {
	tmpFile, err := os.CreateTemp("", "aerotest-harmony-recv-*")
	if err == nil {
		localPath := tmpFile.Name()
		_ = tmpFile.Close()
		defer os.Remove(localPath)

		if _, recvErr := c.runTimeout(ctx, DefaultCaptureTimeout, "-t", udid, "file", "recv", remotePath, localPath); recvErr == nil {
			if data, readErr := os.ReadFile(localPath); readErr == nil && len(data) > 0 {
				return data, nil
			}
		}
	}

	catOut, catErr := c.runTimeout(ctx, DefaultCaptureTimeout, "-t", udid, "shell", "cat "+remotePath)
	if catErr != nil {
		return nil, catErr
	}
	if len(catOut) == 0 {
		return nil, errors.New("empty file payload")
	}
	return catOut, nil
}

func normalizeToJPEGBytes(raw []byte) ([]byte, error) {
	// Check PNG first (including legacy PTY CRLF-mangled PNG header)
	if crlfIdx := bytes.Index(raw, []byte{0x89, 'P', 'N', 'G', '\r', '\r', '\n'}); crlfIdx >= 0 {
		raw = bytes.ReplaceAll(raw[crlfIdx:], []byte("\r\n"), []byte("\n"))
	}
	if pngIdx := bytes.Index(raw, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}); pngIdx >= 0 {
		img, err := png.Decode(bytes.NewReader(raw[pngIdx:]))
		if err != nil {
			return nil, fmt.Errorf("decode harmony png capture: %w", err)
		}
		var out bytes.Buffer
		if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 80}); err != nil {
			return nil, fmt.Errorf("encode harmony jpeg capture: %w", err)
		}
		return out.Bytes(), nil
	}

	// Locate JPEG SOI (FF D8) .. EOI (FF D9)
	soi := bytes.Index(raw, []byte{0xff, 0xd8})
	eoi := bytes.LastIndex(raw, []byte{0xff, 0xd9})
	if soi >= 0 && eoi > soi {
		candidate := raw[soi : eoi+2]
		if _, err := jpeg.DecodeConfig(bytes.NewReader(candidate)); err == nil {
			return candidate, nil
		}
		// Fallback for shell `cat` PTY CRLF translation corrupting JPEG stream bytes
		normalized := bytes.ReplaceAll(candidate, []byte("\r\n"), []byte("\n"))
		if _, err := jpeg.DecodeConfig(bytes.NewReader(normalized)); err == nil {
			return normalized, nil
		}
	}
	return nil, errors.New("harmony capture payload is not a valid JPEG or PNG image")
}

func looksLikeHarmonyCaptureFailure(out []byte) bool {
	lower := strings.ToLower(string(out))
	return strings.Contains(lower, "not found") ||
		strings.Contains(lower, "inaccessible") ||
		strings.Contains(lower, "error:") ||
		strings.Contains(lower, "failed")
}

func sanitizeFileToken(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if len(out) > 48 {
		out = out[:48]
	}
	return out
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func summarizeOutput(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 160 {
		return s[:160] + "..."
	}
	if s == "" {
		return "no output"
	}
	return s
}
