package adb

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/EricChan-dev/aerotest/apps/agent/internal/deps"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	DefaultServerAddr         = "127.0.0.1:5037"
	DefaultCommandTimeout     = 3 * time.Second
	DefaultStartServerTimeout = 5 * time.Second

	syncMaxChunkBytes = 64 * 1024 // AOSP SYNC_DATA_MAX (64 KiB)
	maxFailMsgBytes   = 64 * 1024
)

var wmSizePattern = regexp.MustCompile(`(\d+)\s*x\s*(\d+)`)

// Config configures the pure-Go ADB Smart Socket client.
type Config struct {
	Addr               string
	Deps               *deps.Manager
	CommandTimeout     time.Duration
	StartServerTimeout time.Duration
}

// Client speaks the ADB 5037 Smart Socket and SYNC protocols directly over TCP.
// By design it never stops or disrupts an existing host ADB server.
type Client struct {
	cfg     Config
	deps    *deps.Manager
	startMu sync.Mutex
}

// NewClient creates an ADB Smart Socket client backed by depsMgr (or a default Manager if nil).
func NewClient(depsMgr *deps.Manager) *Client {
	if depsMgr == nil {
		depsMgr = deps.NewManager()
	}
	return &Client{
		cfg:  Config{Deps: depsMgr},
		deps: depsMgr,
	}
}

// NewClientWithConfig creates an ADB Smart Socket client with explicit configuration.
func NewClientWithConfig(cfg Config) *Client {
	depsMgr := cfg.Deps
	if depsMgr == nil {
		depsMgr = deps.NewManager()
	}
	return &Client{
		cfg:  cfg,
		deps: depsMgr,
	}
}

// Addr returns the target ADB daemon TCP address (`Config.Addr`, `AEROTEST_ADB_SERVER_ADDR`, or `127.0.0.1:5037`).
func (c *Client) Addr() string {
	if explicit := strings.TrimSpace(c.cfg.Addr); explicit != "" {
		return explicit
	}
	if envAddr := strings.TrimSpace(os.Getenv("AEROTEST_ADB_SERVER_ADDR")); envAddr != "" {
		return envAddr
	}
	return DefaultServerAddr
}

func (c *Client) commandTimeout() time.Duration {
	if c.cfg.CommandTimeout > 0 {
		return c.cfg.CommandTimeout
	}
	return DefaultCommandTimeout
}

func (c *Client) startServerTimeout() time.Duration {
	if c.cfg.StartServerTimeout > 0 {
		return c.cfg.StartServerTimeout
	}
	return DefaultStartServerTimeout
}

// ListDevices queries `host:devices` and returns a map of serial -> state (e.g. "device", "offline", "unauthorized").
func (c *Client) ListDevices(ctx context.Context) (map[string]string, error) {
	conn, ioCtx, cancel, err := c.dialForCommand(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer conn.Close()

	if err := sendRequestExpectOkay(conn, "host:devices"); err != nil {
		return nil, wrapCtxErr(ioCtx, err)
	}
	payload, err := readLengthPrefixedString(conn)
	if err != nil {
		return nil, wrapCtxErr(ioCtx, err)
	}
	return parseDeviceLines(payload), nil
}

// TrackDevices opens a persistent `host:track-devices` stream and invokes onChange on each `%04x` snapshot.
// When ctx is canceled, TrackDevices closes the socket and returns nil cleanly.
func (c *Client) TrackDevices(ctx context.Context, onChange func(devices map[string]string)) error {
	if err := ctx.Err(); err != nil {
		if errors.Is(err, context.Canceled) {
			return nil
		}
		return err
	}

	rawConn, err := c.dial(ctx)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil
		}
		return wrapCtxErr(ctx, err)
	}

	conn := newTrackedConn(ctx, rawConn)
	defer conn.Close()

	hsDeadline := time.Now().Add(c.commandTimeout())
	if dl, ok := ctx.Deadline(); ok && dl.Before(hsDeadline) {
		hsDeadline = dl
	}
	_ = conn.SetDeadline(hsDeadline)
	if err := sendRequestExpectOkay(conn, "host:track-devices"); err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil
		}
		return wrapCtxErr(ctx, err)
	}

	// Clear handshake deadline for the long-lived event stream (respecting outer ctx deadline if set).
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Time{})
	}

	for {
		payload, err := readLengthPrefixedString(conn)
		if err != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				return nil
			}
			return wrapCtxErr(ctx, fmt.Errorf("adb track-devices stream read: %w", err))
		}
		if onChange != nil {
			onChange(parseDeviceLines(payload))
		}
	}
}

// DialDeviceService switches transport to `serial` (`host:transport:<serial>`) and opens `service`
// (such as `shell:...`, `sync:`, or `localabstract:scrcpy_...`), returning the live upgraded connection.
// The returned net.Conn closes automatically if ctx is canceled.
func (c *Client) DialDeviceService(ctx context.Context, serial string, service string) (net.Conn, error) {
	serial = strings.TrimSpace(serial)
	if serial == "" {
		return nil, errors.New("adb: device serial must not be empty")
	}
	if service == "" {
		return nil, errors.New("adb: device service must not be empty")
	}

	rawConn, err := c.dial(ctx)
	if err != nil {
		return nil, wrapCtxErr(ctx, err)
	}

	tc := newTrackedConn(ctx, rawConn)
	hsDeadline := time.Now().Add(c.commandTimeout())
	if dl, ok := ctx.Deadline(); ok && dl.Before(hsDeadline) {
		hsDeadline = dl
	}
	_ = tc.SetDeadline(hsDeadline)

	if err := sendRequestExpectOkay(tc, "host:transport:"+serial); err != nil {
		_ = tc.Close()
		return nil, wrapCtxErr(ctx, err)
	}
	if err := sendRequestExpectOkay(tc, service); err != nil {
		_ = tc.Close()
		return nil, wrapCtxErr(ctx, err)
	}

	if dl, ok := ctx.Deadline(); ok {
		_ = tc.SetDeadline(dl)
	} else {
		_ = tc.SetDeadline(time.Time{})
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		_ = tc.Close()
		return nil, ctxErr
	}
	return tc, nil
}

// OpenShellStream returns a live upgraded `shell:<cmd>` stream on `serial` that closes automatically when ctx is canceled.
func (c *Client) OpenShellStream(ctx context.Context, serial string, cmd string) (net.Conn, error) {
	return c.DialDeviceService(ctx, serial, "shell:"+cmd)
}

// ShellCommand executes a non-interactive `shell:<cmd>` on `serial` with a 3s default post-dial timeout and reads output until EOF.
func (c *Client) ShellCommand(ctx context.Context, serial string, cmd string) (string, error) {
	return c.ShellCommandWithTimeout(ctx, serial, cmd, c.commandTimeout())
}

// ShellCommandWithTimeout executes a non-interactive `shell:<cmd>` on `serial` bounded by `timeout` (or default commandTimeout if <= 0).
func (c *Client) ShellCommandWithTimeout(ctx context.Context, serial string, cmd string, timeout time.Duration) (string, error) {
	if timeout <= 0 {
		timeout = c.commandTimeout()
	}
	conn, err := c.OpenShellStream(ctx, serial, cmd)
	if err != nil {
		return "", wrapCtxErr(ctx, err)
	}
	defer conn.Close()

	ioCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	stopWatch := context.AfterFunc(ioCtx, func() {
		_ = conn.Close()
	})
	defer stopWatch()
	if dl, ok := ioCtx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}

	out, err := io.ReadAll(conn)
	if err != nil {
		return "", wrapCtxErr(ioCtx, fmt.Errorf("adb shell %q on %s: %w", cmd, serial, err))
	}
	if ctxErr := ioCtx.Err(); ctxErr != nil {
		return "", fmt.Errorf("adb shell %q on %s: %w", cmd, serial, ctxErr)
	}
	return string(out), nil
}

// InspectDevice queries hardware properties, active screen resolution, and battery level for `serial`.
// Every individual query's post-dial I/O is bounded by the 3s command timeout so a wedged device never blocks goroutines.
func (c *Client) InspectDevice(ctx context.Context, serial string) (protocol.DeviceSnapshot, error) {
	queryProp := func(command string) (string, error) {
		out, err := c.ShellCommand(ctx, serial, command)
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(out), nil
	}

	brand, err := queryProp("getprop ro.product.brand")
	if err != nil {
		return protocol.DeviceSnapshot{}, err
	}
	model, err := queryProp("getprop ro.product.model")
	if err != nil {
		return protocol.DeviceSnapshot{}, err
	}
	release, err := queryProp("getprop ro.build.version.release")
	if err != nil {
		return protocol.DeviceSnapshot{}, err
	}
	sdkRaw, err := queryProp("getprop ro.build.version.sdk")
	if err != nil {
		return protocol.DeviceSnapshot{}, err
	}
	sdkInt, err := strconv.Atoi(strings.TrimSpace(sdkRaw))
	if err != nil {
		return protocol.DeviceSnapshot{}, fmt.Errorf("adb inspect %s: parse sdk %q: %w", serial, sdkRaw, err)
	}
	abi, err := queryProp("getprop ro.product.cpu.abi")
	if err != nil {
		return protocol.DeviceSnapshot{}, err
	}
	wmOut, err := queryProp("wm size")
	if err != nil {
		return protocol.DeviceSnapshot{}, err
	}
	width, height, err := parseWMSize(wmOut)
	if err != nil {
		return protocol.DeviceSnapshot{}, fmt.Errorf("adb inspect %s: %w", serial, err)
	}
	battery, batteryTempC, err := c.ReadBatteryInfo(ctx, serial)
	if err != nil {
		return protocol.DeviceSnapshot{}, err
	}

	// Best-effort HarmonyOS 2.0–4.2 dual-framework fingerprint probe.
	harmonyVer, _ := queryProp("getprop hw_sc.build.platform.version")
	if harmonyVer == "" {
		harmonyVer, _ = queryProp("getprop ro.build.version.harmony")
	}
	osVersion := formatADBOSVersion(release, harmonyVer)

	// Best-effort initial FLAG_SECURE detection for financial/high-security foreground windows.
	flagSecure, _ := c.DetectFlagSecure(ctx, serial)

	connType := protocol.ConnectionUSB
	if strings.Contains(serial, ":") {
		connType = protocol.ConnectionWiFi
	}

	return protocol.DeviceSnapshot{
		Serial:         serial,
		WorkspaceID:    protocol.DefaultWorkspaceID,
		Platform:       protocol.PlatformAndroid,
		ConnectionType: connType,
		Brand:          brand,
		Model:          model,
		AndroidVersion: release,
		OSVersion:      osVersion,
		SDKInt:         sdkInt,
		ABI:            abi,
		Width:          width,
		Height:         height,
		Battery:        battery,
		BatteryTempC:   batteryTempC,
		FlagSecure:     flagSecure,
		State:          protocol.DeviceStateIdle,
		LastOnlineAt:   time.Now().UnixMilli(),
	}, nil
}

func formatADBOSVersion(androidRelease, harmonyVer string) string {
	hv := strings.TrimSpace(harmonyVer)
	if hv != "" {
		if strings.HasPrefix(strings.ToLower(hv), "harmonyos") {
			return hv
		}
		return "HarmonyOS " + hv
	}
	ar := strings.TrimSpace(androidRelease)
	if ar != "" {
		if strings.HasPrefix(strings.ToLower(ar), "android") {
			return ar
		}
		return "Android " + ar
	}
	return ""
}

const (
	flagSecureProbeTimeout  = 2 * time.Second
	maxWindowDumpReadBytes  = 1 << 20 // 1 MiB cap for dumpsys window output on devices with many windows
	androidWindowFlagSecure = 0x2000  // WindowManager.LayoutParams.FLAG_SECURE
)

var windowBlockHeaderPattern = regexp.MustCompile(`^\s*Window\s+#\d+\s+(Window\{[^}]+\})`)

// ReadBattery queries `dumpsys battery` on `serial` (bounded by 3s post-dial timeout) and parses `level: N`.
func (c *Client) ReadBattery(ctx context.Context, serial string) (int, error) {
	level, _, err := c.ReadBatteryInfo(ctx, serial)
	return level, err
}

// ReadBatteryInfo queries `dumpsys battery` on `serial` and parses both battery percentage (`level: N`)
// and battery temperature in Celsius (`temperature: 385` -> `38.5` °C).
func (c *Client) ReadBatteryInfo(ctx context.Context, serial string) (int, float64, error) {
	out, err := c.ShellCommand(ctx, serial, "dumpsys battery")
	if err != nil {
		return 0, 0, err
	}
	level, tempC, err := parseBatteryInfo(out)
	if err != nil {
		return 0, 0, fmt.Errorf("adb inspect %s: %w", serial, err)
	}
	return level, tempC, nil
}

// DetectFlagSecure inspects `dumpsys window windows` (falling back to `dumpsys window displays` if empty),
// bounded to 2s and 256 KiB, and reports whether the currently focused/visible top window has FLAG_SECURE enabled.
func (c *Client) DetectFlagSecure(ctx context.Context, serial string) (bool, error) {
	out, err := c.readBoundedShell(ctx, serial, "dumpsys window windows", flagSecureProbeTimeout, maxWindowDumpReadBytes)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(out) == "" {
		out, err = c.readBoundedShell(ctx, serial, "dumpsys window displays", flagSecureProbeTimeout, maxWindowDumpReadBytes)
		if err != nil {
			return false, err
		}
	}
	return ParseWindowDumpFlagSecure(out), nil
}

func (c *Client) readBoundedShell(ctx context.Context, serial, cmd string, timeout time.Duration, maxBytes int64) (string, error) {
	if timeout <= 0 {
		timeout = flagSecureProbeTimeout
	}
	ioCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	conn, err := c.OpenShellStream(ioCtx, serial, cmd)
	if err != nil {
		return "", wrapCtxErr(ioCtx, err)
	}
	defer conn.Close()

	stopWatch := context.AfterFunc(ioCtx, func() {
		_ = conn.Close()
	})
	defer stopWatch()
	if dl, ok := ioCtx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}

	out, err := io.ReadAll(io.LimitReader(conn, maxBytes))
	if err != nil {
		return "", wrapCtxErr(ioCtx, fmt.Errorf("adb shell %q on %s: %w", cmd, serial, err))
	}
	return string(out), nil
}

type parsedWindowBlock struct {
	windowToken string
	headerLine  string
	body        string
}

// ParseWindowDumpFlagSecure parses `dumpsys window windows` / `dumpsys window displays` output
// and returns true when the currently focused foreground window (or a currently visible InputMethod / secure keyboard overlay)
// carries WindowManager.LayoutParams.FLAG_SECURE.
func ParseWindowDumpFlagSecure(output string) bool {
	if strings.TrimSpace(output) == "" {
		return false
	}

	var (
		currentFocus    string
		focusedWindow   string
		sawNullFocus    bool
		blocks          []parsedWindowBlock
		activeBlockIdx  = -1
		activeBodyLines []string
	)

	flushBlock := func() {
		if activeBlockIdx >= 0 && activeBlockIdx < len(blocks) {
			blocks[activeBlockIdx].body = strings.Join(activeBodyLines, "\n")
			activeBodyLines = nil
			activeBlockIdx = -1
		}
	}

	for _, rawLine := range strings.Split(output, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" {
			continue
		}

		if tok, isNull, matched := extractFocusWindowToken(trimmed, "mCurrentFocus="); matched {
			if isNull {
				sawNullFocus = true
			} else if tok != "" {
				currentFocus = tok
			}
		} else if tok, isNull, matched := extractFocusWindowToken(trimmed, "mFocusedWindow="); matched {
			if isNull {
				sawNullFocus = true
			} else if tok != "" && focusedWindow == "" {
				focusedWindow = tok
			}
		}

		if m := windowBlockHeaderPattern.FindStringSubmatch(rawLine); len(m) == 2 {
			flushBlock()
			blocks = append(blocks, parsedWindowBlock{
				windowToken: m[1],
				headerLine:  trimmed,
			})
			activeBlockIdx = len(blocks) - 1
			continue
		}

		if activeBlockIdx >= 0 {
			// Stop accumulating into the last Window # block once global footer sections begin.
			if strings.HasPrefix(trimmed, "mGlobalConfiguration=") ||
				strings.HasPrefix(trimmed, "mCurrentFocus=") ||
				strings.HasPrefix(trimmed, "mFocusedWindow=") ||
				strings.HasPrefix(trimmed, "mFocusedApp=") {
				flushBlock()
				continue
			}
			activeBodyLines = append(activeBodyLines, rawLine)
		}
	}
	flushBlock()

	focusTarget := currentFocus
	if focusTarget == "" {
		focusTarget = focusedWindow
	}

	if len(blocks) == 0 {
		if sawNullFocus && focusTarget == "" {
			return false
		}
		return windowBlockHasFlagSecure(output)
	}

	// Check visible secure InputMethod (custom financial password keyboard overlay) first,
	// as well as the block matching mCurrentFocus / mFocusedWindow.
	for _, blk := range blocks {
		if isVisibleInputMethodWindow(blk.body) && windowBlockHasFlagSecure(blk.body) {
			return true
		}
		if focusTarget != "" && windowTokensMatch(blk.windowToken, focusTarget) {
			if windowBlockHasFlagSecure(blk.body) {
				return true
			}
		}
	}

	if focusTarget != "" {
		return false
	}
	if sawNullFocus {
		return false
	}

	// Fallback when dump lists Window # blocks without an mCurrentFocus summary line:
	// skip system decor bars (NavigationBar / StatusBar / Wallpaper) and return true if ANY visible window has FLAG_SECURE.
	for _, blk := range blocks {
		if !isWindowBlockExplicitlyVisible(blk.body) {
			continue
		}
		if isSystemDecorWindowBlock(blk.headerLine, blk.body) {
			continue
		}
		if windowBlockHasFlagSecure(blk.body) {
			return true
		}
	}
	return false
}

func isSystemDecorWindowBlock(headerLine, body string) bool {
	for _, sysType := range []string{
		"ty=NAVIGATION_BAR",
		"ty=STATUS_BAR",
		"ty=WALLPAPER",
		"ty=NAVIGATION_BAR_PANEL",
	} {
		if strings.Contains(body, sysType) {
			return true
		}
	}
	lowerHdr := strings.ToLower(headerLine)
	return strings.Contains(lowerHdr, "navigationbar") ||
		strings.Contains(lowerHdr, "statusbar") ||
		strings.Contains(lowerHdr, "imagewallpaper")
}

func extractFocusWindowToken(line, key string) (token string, isNull bool, matched bool) {
	idx := strings.Index(line, key)
	if idx < 0 {
		return "", false, false
	}
	rest := strings.TrimSpace(line[idx+len(key):])
	if strings.HasPrefix(rest, "null") {
		return "", true, true
	}
	wStart := strings.Index(rest, "Window{")
	if wStart < 0 {
		return "", false, true
	}
	sub := rest[wStart:]
	wEnd := strings.IndexByte(sub, '}')
	if wEnd < 0 {
		return "", false, true
	}
	return sub[:wEnd+1], false, true
}

func windowTokensMatch(blockToken, focusToken string) bool {
	if blockToken == "" || focusToken == "" {
		return false
	}
	if blockToken == focusToken {
		return true
	}
	bInner := strings.TrimSuffix(strings.TrimPrefix(blockToken, "Window{"), "}")
	fInner := strings.TrimSuffix(strings.TrimPrefix(focusToken, "Window{"), "}")
	bFields := strings.Fields(bInner)
	fFields := strings.Fields(fInner)
	if len(bFields) > 0 && len(fFields) > 0 && bFields[0] == fFields[0] {
		return true
	}
	if len(bFields) >= 3 && len(fFields) >= 3 && bFields[2] == fFields[2] {
		return true
	}
	return false
}

func isWindowBlockExplicitlyVisible(body string) bool {
	if strings.Contains(body, "isVisible=false") ||
		strings.Contains(body, "isOnScreen=false") ||
		strings.Contains(body, "mHasSurface=false") ||
		strings.Contains(body, "mViewVisibility=0x8") ||
		strings.Contains(body, "mViewVisibility=0x4") {
		return false
	}
	return strings.Contains(body, "isVisible=true") ||
		strings.Contains(body, "isOnScreen=true") ||
		(strings.Contains(body, "mHasSurface=true") && strings.Contains(body, "mViewVisibility=0x0"))
}

func isVisibleInputMethodWindow(body string) bool {
	if !isWindowBlockExplicitlyVisible(body) {
		return false
	}
	return strings.Contains(body, "ty=INPUT_METHOD")
}

func windowBlockHasFlagSecure(body string) bool {
	upper := strings.ToUpper(body)
	if strings.Contains(upper, "FLAG_SECURE") {
		return true
	}
	for _, rawLine := range strings.Split(body, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		for _, prefix := range []string{"fl=", "flags="} {
			idx := strings.Index(line, prefix)
			if idx < 0 {
				continue
			}
			// Ensure we matched standalone `fl=` / `flags=` and not `pfl=` / `vsysui=`.
			if idx > 0 {
				prev := line[idx-1]
				if (prev >= 'a' && prev <= 'z') || (prev >= 'A' && prev <= 'Z') || prev == '_' {
					continue
				}
			}
			seg := line[idx+len(prefix):]
			for _, tok := range strings.FieldsFunc(seg, func(r rune) bool {
				return r == ' ' || r == '\t' || r == '|' || r == ',' || r == '}' || r == ')'
			}) {
				if strings.Contains(tok, "=") {
					break
				}
				if tok == "SECURE" || tok == "FLAG_SECURE" {
					return true
				}
				if strings.HasPrefix(tok, "0x") || strings.HasPrefix(tok, "0X") {
					if val, err := strconv.ParseUint(tok[2:], 16, 64); err == nil {
						if (val & androidWindowFlagSecure) != 0 {
							return true
						}
					}
				}
			}
		}
	}
	return false
}

// ForwardLocalAbstract establishes `host-serial:<serial>:forward:tcp:<localPort>;localabstract:<abstractName>`.
func (c *Client) ForwardLocalAbstract(ctx context.Context, serial string, localPort int, abstractName string) error {
	if strings.TrimSpace(serial) == "" {
		return errors.New("adb forward: serial must not be empty")
	}
	if localPort <= 0 || localPort > 65535 {
		return fmt.Errorf("adb forward: invalid localPort %d", localPort)
	}
	if strings.TrimSpace(abstractName) == "" {
		return errors.New("adb forward: abstractName must not be empty")
	}

	cmd := fmt.Sprintf("host-serial:%s:forward:tcp:%d;localabstract:%s", serial, localPort, abstractName)
	return c.execHostSerialControl(ctx, cmd)
}

// RemoveForward removes a TCP forward via `host-serial:<serial>:killforward:tcp:<localPort>`.
func (c *Client) RemoveForward(ctx context.Context, serial string, localPort int) error {
	if strings.TrimSpace(serial) == "" {
		return errors.New("adb killforward: serial must not be empty")
	}
	if localPort <= 0 || localPort > 65535 {
		return fmt.Errorf("adb killforward: invalid localPort %d", localPort)
	}

	cmd := fmt.Sprintf("host-serial:%s:killforward:tcp:%d", serial, localPort)
	return c.execHostSerialControl(ctx, cmd)
}

func (c *Client) execHostSerialControl(ctx context.Context, cmd string) error {
	conn, ioCtx, cancel, err := c.dialForCommand(ctx)
	if err != nil {
		return err
	}
	defer cancel()
	defer conn.Close()

	if err := sendRequestExpectOkay(conn, cmd); err != nil {
		return wrapCtxErr(ioCtx, err)
	}

	// ADB 1.0.41+ emits a second status ("OKAY" + optional port payload, or "FAIL" + reason) after host-serial transport selection.
	var secondStatus [4]byte
	if _, err := io.ReadFull(conn, secondStatus[:]); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return wrapCtxErr(ioCtx, fmt.Errorf("adb %q read secondary status: %w", cmd, err))
	}
	switch string(secondStatus[:]) {
	case "OKAY":
		_, _ = io.Copy(io.Discard, io.LimitReader(conn, 256))
		return nil
	case "FAIL":
		reason, readErr := readLengthPrefixedString(conn)
		if readErr != nil {
			return wrapCtxErr(ioCtx, fmt.Errorf("adb %q failed", cmd))
		}
		return fmt.Errorf("adb %q failed: %s", cmd, reason)
	default:
		return fmt.Errorf("adb %q: unexpected secondary status %q", cmd, string(secondStatus[:]))
	}
}

// PushFile uploads localPath to remotePath on `serial` using the pure-Go ADB `sync:` `SEND` protocol.
func (c *Client) PushFile(ctx context.Context, serial string, localPath string, remotePath string, perm uint32) error {
	if strings.TrimSpace(remotePath) == "" {
		return errors.New("adb sync push: remotePath must not be empty")
	}

	f, err := os.Open(localPath)
	if err != nil {
		return fmt.Errorf("adb sync push: open local file %q: %w", localPath, err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("adb sync push: stat local file %q: %w", localPath, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("adb sync push: %q is not a regular file", localPath)
	}

	conn, err := c.DialDeviceService(ctx, serial, "sync:")
	if err != nil {
		return wrapCtxErr(ctx, err)
	}
	defer conn.Close()

	ioCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		ioCtx, cancel = context.WithTimeout(ctx, c.commandTimeout())
		defer cancel()
	}
	stopWatch := context.AfterFunc(ioCtx, func() {
		_ = conn.Close()
	})
	defer stopWatch()
	if dl, ok := ioCtx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}

	mode := perm
	if mode == 0 {
		mode = 0o644
	}
	// Populate POSIX regular-file S_IFREG bit (0100000) if caller passed plain permission bits like 0644.
	if mode&0o170000 == 0 {
		mode |= 0o100000
	}

	spec := fmt.Sprintf("%s,%d", remotePath, mode)
	if err := writeSyncHeader(conn, "SEND", uint32(len(spec))); err != nil {
		return wrapCtxErr(ioCtx, fmt.Errorf("adb sync push %q write SEND header: %w", remotePath, err))
	}
	if err := writeAll(conn, []byte(spec)); err != nil {
		return wrapCtxErr(ioCtx, fmt.Errorf("adb sync push %q write SEND spec: %w", remotePath, err))
	}

	chunkBuf := make([]byte, syncMaxChunkBytes)
	for {
		n, readErr := f.Read(chunkBuf)
		if n > 0 {
			if err := writeSyncHeader(conn, "DATA", uint32(n)); err != nil {
				return wrapCtxErr(ioCtx, fmt.Errorf("adb sync push %q write DATA header: %w", remotePath, err))
			}
			if err := writeAll(conn, chunkBuf[:n]); err != nil {
				return wrapCtxErr(ioCtx, fmt.Errorf("adb sync push %q write DATA chunk: %w", remotePath, err))
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return fmt.Errorf("adb sync push: read local file %q: %w", localPath, readErr)
		}
	}

	mtime := uint32(info.ModTime().Unix())
	if err := writeSyncHeader(conn, "DONE", mtime); err != nil {
		return wrapCtxErr(ioCtx, fmt.Errorf("adb sync push %q write DONE: %w", remotePath, err))
	}

	var respHdr [8]byte
	if _, err := io.ReadFull(conn, respHdr[:]); err != nil {
		return wrapCtxErr(ioCtx, fmt.Errorf("adb sync push %q read status: %w", remotePath, err))
	}
	statusTag := string(respHdr[:4])
	argLen := binary.LittleEndian.Uint32(respHdr[4:8])

	switch statusTag {
	case "OKAY":
		// Best-effort polite QUIT packet before socket teardown.
		_ = writeSyncHeader(conn, "QUIT", 0)
		return nil
	case "FAIL":
		if argLen > maxFailMsgBytes {
			argLen = maxFailMsgBytes
		}
		msgBuf := make([]byte, argLen)
		if argLen > 0 {
			_, _ = io.ReadFull(conn, msgBuf)
		}
		return fmt.Errorf("adb sync push %q failed: %s", remotePath, string(msgBuf))
	default:
		return fmt.Errorf("adb sync push %q: unexpected response tag %q", remotePath, statusTag)
	}
}

func (c *Client) dialForCommand(ctx context.Context) (*trackedConn, context.Context, context.CancelFunc, error) {
	rawConn, err := c.dial(ctx)
	if err != nil {
		return nil, nil, nil, wrapCtxErr(ctx, err)
	}
	ioCtx, cancel := context.WithTimeout(ctx, c.commandTimeout())
	tc := newTrackedConn(ioCtx, rawConn)
	if dl, ok := ioCtx.Deadline(); ok {
		_ = tc.SetDeadline(dl)
	}
	return tc, ioCtx, cancel, nil
}

func (c *Client) dial(parentCtx context.Context) (net.Conn, error) {
	if err := parentCtx.Err(); err != nil {
		return nil, err
	}

	addr := c.Addr()
	var dialer net.Dialer

	firstDialCtx, firstCancel := context.WithTimeout(parentCtx, c.commandTimeout())
	conn, err := dialer.DialContext(firstDialCtx, "tcp", addr)
	firstCancel()
	if err == nil {
		return conn, nil
	}
	if !isConnectionRefused(err) || !isLocalServerAddr(addr) {
		return nil, fmt.Errorf("adb dial %s: %w", addr, err)
	}

	if startErr := c.startLocalADBServer(parentCtx, addr); startErr != nil {
		return nil, fmt.Errorf("adb dial %s failed (%v) and auto start-server failed: %w", addr, err, startErr)
	}

	redialCtx, redialCancel := context.WithTimeout(parentCtx, c.commandTimeout())
	conn, redialErr := dialer.DialContext(redialCtx, "tcp", addr)
	redialCancel()
	if redialErr != nil {
		return nil, fmt.Errorf("adb redial %s after start-server: %w", addr, redialErr)
	}
	return conn, nil
}

func (c *Client) startLocalADBServer(parentCtx context.Context, addr string) error {
	if err := parentCtx.Err(); err != nil {
		return err
	}

	c.startMu.Lock()
	defer c.startMu.Unlock()

	if err := parentCtx.Err(); err != nil {
		return err
	}

	// Fast-path check in case another goroutine already started the server while we waited on startMu.
	probeDialer := net.Dialer{Timeout: 150 * time.Millisecond}
	if probeConn, err := probeDialer.DialContext(parentCtx, "tcp", addr); err == nil {
		_ = probeConn.Close()
		return nil
	}

	// Build a cancel-only context that propagates parentCtx cancellation/deadline without imposing
	// a 5s deadline on ResolveADB (so on-demand platform-tools download retains its 2m timeout).
	cancelOnlyCtx, cancel := context.WithCancelCause(context.WithoutCancel(parentCtx))
	defer cancel(nil)
	stopParentWatch := context.AfterFunc(parentCtx, func() {
		cancel(parentCtx.Err())
	})
	defer stopParentWatch()

	adbPath, err := c.deps.ResolveADB(cancelOnlyCtx)
	if err != nil {
		if cause := context.Cause(cancelOnlyCtx); cause != nil && parentCtx.Err() != nil {
			return fmt.Errorf("resolve adb binary: %v: %w", err, cause)
		}
		return fmt.Errorf("resolve adb binary: %w", err)
	}

	execCtx, execCancel := context.WithTimeout(cancelOnlyCtx, c.startServerTimeout())
	defer execCancel()

	cmd := exec.CommandContext(execCtx, adbPath, "start-server")
	if _, port, splitErr := net.SplitHostPort(addr); splitErr == nil && port != "" && port != "5037" {
		cmd.Env = append(os.Environ(), "ANDROID_ADB_SERVER_PORT="+port)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		if cause := context.Cause(cancelOnlyCtx); cause != nil && parentCtx.Err() != nil {
			return fmt.Errorf("exec %s start-server: %v (output: %s): %w", adbPath, err, strings.TrimSpace(string(out)), cause)
		}
		return fmt.Errorf("exec %s start-server: %w (output: %s)", adbPath, err, strings.TrimSpace(string(out)))
	}
	return nil
}

type trackedConn struct {
	net.Conn
	stopOnce sync.Once
	stopFn   func() bool
}

func newTrackedConn(ctx context.Context, raw net.Conn) *trackedConn {
	tc := &trackedConn{Conn: raw}
	if ctx.Done() != nil {
		tc.stopFn = context.AfterFunc(ctx, func() {
			_ = raw.Close()
		})
	}
	return tc
}

func (tc *trackedConn) Close() error {
	tc.stopOnce.Do(func() {
		if tc.stopFn != nil {
			tc.stopFn()
		}
	})
	return tc.Conn.Close()
}

func sendRequestExpectOkay(conn net.Conn, cmd string) error {
	if len(cmd) > 0xFFFF {
		return fmt.Errorf("adb command exceeds 65535 bytes (%d)", len(cmd))
	}
	packet := fmt.Sprintf("%04x%s", len(cmd), cmd)
	if err := writeAll(conn, []byte(packet)); err != nil {
		return fmt.Errorf("adb write %q: %w", cmd, err)
	}

	var status [4]byte
	if _, err := io.ReadFull(conn, status[:]); err != nil {
		return fmt.Errorf("adb read status for %q: %w", cmd, err)
	}
	switch string(status[:]) {
	case "OKAY":
		return nil
	case "FAIL":
		reason, err := readLengthPrefixedString(conn)
		if err != nil || reason == "" {
			return fmt.Errorf("adb %q failed", cmd)
		}
		return fmt.Errorf("adb %q failed: %s", cmd, reason)
	default:
		return fmt.Errorf("adb %q: unexpected status %q", cmd, string(status[:]))
	}
}

func readLengthPrefixedString(r io.Reader) (string, error) {
	var lenHex [4]byte
	if _, err := io.ReadFull(r, lenHex[:]); err != nil {
		return "", err
	}
	n, err := strconv.ParseUint(string(lenHex[:]), 16, 32)
	if err != nil {
		return "", fmt.Errorf("adb invalid hex length %q: %w", string(lenHex[:]), err)
	}
	if n == 0 {
		return "", nil
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return "", err
	}
	return string(buf), nil
}

func writeSyncHeader(w io.Writer, tag string, arg uint32) error {
	var hdr [8]byte
	copy(hdr[:4], tag)
	binary.LittleEndian.PutUint32(hdr[4:8], arg)
	return writeAll(w, hdr[:])
}

func writeAll(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}

func parseDeviceLines(payload string) map[string]string {
	devices := make(map[string]string)
	for _, rawLine := range strings.Split(payload, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			devices[fields[0]] = fields[1]
		}
	}
	return devices
}

func parseWMSize(out string) (int, int, error) {
	var physW, physH int
	var overW, overH int

	for _, rawLine := range strings.Split(out, "\n") {
		line := strings.TrimSpace(rawLine)
		lower := strings.ToLower(line)
		switch {
		case strings.HasPrefix(lower, "override size:"):
			if w, h, ok := matchDimensions(line); ok {
				overW, overH = w, h
			}
		case strings.HasPrefix(lower, "physical size:"):
			if w, h, ok := matchDimensions(line); ok {
				physW, physH = w, h
			}
		}
	}

	if overW > 0 && overH > 0 {
		return overW, overH, nil
	}
	if physW > 0 && physH > 0 {
		return physW, physH, nil
	}
	if w, h, ok := matchDimensions(out); ok {
		return w, h, nil
	}
	return 0, 0, fmt.Errorf("unable to parse wm size output %q", strings.TrimSpace(out))
}

func matchDimensions(s string) (int, int, bool) {
	m := wmSizePattern.FindStringSubmatch(s)
	if len(m) != 3 {
		return 0, 0, false
	}
	w, err1 := strconv.Atoi(m[1])
	h, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil || w <= 0 || h <= 0 {
		return 0, 0, false
	}
	return w, h, true
}

func parseBatteryLevel(out string) (int, error) {
	level, _, err := parseBatteryInfo(out)
	return level, err
}

func parseBatteryInfo(out string) (int, float64, error) {
	var (
		hasLevel bool
		hasTemp  bool
		level    int
		tempC    float64
	)
	for _, rawLine := range strings.Split(out, "\n") {
		line := strings.TrimSpace(rawLine)
		idx := strings.IndexByte(line, ':')
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		valStr := strings.TrimSpace(line[idx+1:])
		switch {
		case strings.EqualFold(key, "level") && !hasLevel:
			v, err := strconv.Atoi(valStr)
			if err != nil {
				continue
			}
			if v < 0 {
				v = 0
			} else if v > 100 {
				v = 100
			}
			level = v
			hasLevel = true

		case strings.EqualFold(key, "temperature") && !hasTemp:
			rawTemp, err := strconv.ParseFloat(valStr, 64)
			if err != nil || rawTemp <= 0 {
				continue
			}
			// Android dumpsys battery reports temperature in tenths of °C (e.g. 385 -> 38.5 °C).
			tempC = math.Round(rawTemp) / 10.0
			hasTemp = true
		}
	}
	if !hasLevel {
		return 0, 0, fmt.Errorf("unable to parse battery level from %q", strings.TrimSpace(out))
	}
	return level, tempC, nil
}

func isLocalServerAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	host = strings.TrimSpace(host)
	return host == "127.0.0.1" || strings.EqualFold(host, "localhost") || host == "::1"
}

func isConnectionRefused(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return true
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "connection refused") || strings.Contains(lower, "actively refused")
}

func isTimeoutError(err error) bool {
	if errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

func wrapCtxErr(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		if errors.Is(err, ctxErr) {
			return err
		}
		return fmt.Errorf("%v: %w", err, ctxErr)
	}
	if isTimeoutError(err) {
		return fmt.Errorf("%v: %w", err, context.DeadlineExceeded)
	}
	return err
}
