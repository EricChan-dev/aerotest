package agentcore

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"time"

	"github.com/EricChan-dev/aerotest/apps/agent/internal/adb"
	"github.com/EricChan-dev/aerotest/apps/agent/internal/harmony"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

// PopulateNodeLocators populates multi-strategy locators (ByID, ByAccessibilityID, ByText, XPath, SemanticFingerprint) on root.
func PopulateNodeLocators(root *protocol.UINode) {
	adb.PopulateNodeLocators(root)
}

const (
	automationShellTimeout      = 12 * time.Second
	automationScreenshotTimeout = 15 * time.Second
	maxAutomationScreenshotByte = 32 << 20 // 32 MiB safety cap
)

func (r *Runtime) handleAutomationControl(ctx context.Context, env protocol.ControlEnvelope) (protocol.ControlAckPayload, bool, error) {
	if env.Type != protocol.CtrlAutomationAction {
		return protocol.ControlAckPayload{}, false, nil
	}

	pl, err := protocol.DecodeControlPayload[protocol.AutomationActionPayload](env)
	if err != nil {
		ack, fErr := failAck(err)
		return ack, true, fErr
	}

	res, err := r.executeAutomationAction(ctx, pl)
	if err != nil {
		ack, fErr := failAck(err)
		return ack, true, fErr
	}

	ack, err := protocol.NewControlAckData(res)
	if err != nil {
		fAck, fErr := failAck(err)
		return fAck, true, fErr
	}
	return ack, true, nil
}

func (r *Runtime) executeAutomationAction(ctx context.Context, pl protocol.AutomationActionPayload) (protocol.AutomationActionResult, error) {
	serial := strings.TrimSpace(pl.Serial)
	action := strings.TrimSpace(pl.Action)
	if serial == "" || action == "" {
		return protocol.AutomationActionResult{}, errors.New("device.automation.action requires non-empty serial and action")
	}

	devSnap, err := r.resolveOnlineDevice(ctx, serial)
	if err != nil {
		return protocol.AutomationActionResult{}, err
	}

	switch devSnap.EffectivePlatform() {
	case protocol.PlatformIOS:
		return r.executeIOSAutomationAction(ctx, devSnap, pl)
	case protocol.PlatformHarmonyOS:
		return r.executeHarmonyAutomationAction(ctx, devSnap, pl)
	default:
		return r.executeAndroidAutomationAction(ctx, devSnap, pl)
	}
}

func (r *Runtime) executeHarmonyAutomationAction(
	ctx context.Context,
	dev protocol.DeviceSnapshot,
	pl protocol.AutomationActionPayload,
) (protocol.AutomationActionResult, error) {
	switch strings.TrimSpace(pl.Action) {
	case protocol.AutomationActionTap:
		cmd := fmt.Sprintf("uitest uiInput click %d %d", pl.X, pl.Y)
		return protocol.AutomationActionResult{}, r.harmony.ExecShellAction(ctx, dev.Serial, cmd)

	case protocol.AutomationActionDoubleTap:
		cmd := fmt.Sprintf("uitest uiInput doubleClick %d %d", pl.X, pl.Y)
		return protocol.AutomationActionResult{}, r.harmony.ExecShellAction(ctx, dev.Serial, cmd)

	case protocol.AutomationActionLongPress:
		cmd := fmt.Sprintf("uitest uiInput longClick %d %d", pl.X, pl.Y)
		return protocol.AutomationActionResult{}, r.harmony.ExecShellAction(ctx, dev.Serial, cmd)

	case protocol.AutomationActionSwipe:
		dur := pl.DurationMs
		if dur <= 0 {
			dur = 300
		}
		dist := math.Hypot(float64(pl.EndX-pl.X), float64(pl.EndY-pl.Y))
		speed := int(math.Round(dist * 1000.0 / float64(dur)))
		if speed < 200 {
			speed = 1200
		} else if speed > 15000 {
			speed = 15000
		}
		cmd := fmt.Sprintf("uitest uiInput swipe %d %d %d %d %d", pl.X, pl.Y, pl.EndX, pl.EndY, speed)
		return protocol.AutomationActionResult{}, r.harmony.ExecShellAction(ctx, dev.Serial, cmd)

	case protocol.AutomationActionInputText:
		if pl.Text == "" {
			return protocol.AutomationActionResult{}, nil
		}
		cmd := harmony.BuildSafeInputTextCmd(pl.X, pl.Y, pl.Text)
		if cmd == "" {
			return protocol.AutomationActionResult{}, nil
		}
		return protocol.AutomationActionResult{}, r.harmony.ExecShellAction(ctx, dev.Serial, cmd)

	case protocol.AutomationActionClearText:
		// HarmonyOS KEYCODE_MOVE_END (2073) + KEYCODE_DEL (2055)
		return protocol.AutomationActionResult{}, r.harmony.ExecShellAction(ctx, dev.Serial, "uitest uiInput keyEvent 2073 && uitest uiInput keyEvent 2055")

	case protocol.AutomationActionKeyEvent:
		mapped := harmony.MapAndroidKeyToHarmony(pl.KeyCode)
		return protocol.AutomationActionResult{}, r.harmony.ExecShellAction(ctx, dev.Serial, "uitest uiInput keyEvent "+mapped)

	case protocol.AutomationActionScreenshot:
		jpegBytes, err := r.harmony.CaptureScreenJPEG(ctx, dev.Serial, "")
		if err != nil {
			return protocol.AutomationActionResult{}, err
		}
		return protocol.AutomationActionResult{
			ScreenshotBase64: base64.StdEncoding.EncodeToString(jpegBytes),
		}, nil

	default:
		return protocol.AutomationActionResult{}, fmt.Errorf("unsupported automation action %q", pl.Action)
	}
}

func (r *Runtime) executeAndroidAutomationAction(
	ctx context.Context,
	dev protocol.DeviceSnapshot,
	pl protocol.AutomationActionPayload,
) (protocol.AutomationActionResult, error) {
	switch strings.TrimSpace(pl.Action) {
	case protocol.AutomationActionTap:
		cmd := fmt.Sprintf("input tap %d %d", pl.X, pl.Y)
		return protocol.AutomationActionResult{}, r.runAndroidShell(ctx, dev.Serial, cmd, automationShellTimeout)

	case protocol.AutomationActionDoubleTap:
		cmd := fmt.Sprintf("input tap %d %d && sleep 0.08 && input tap %d %d", pl.X, pl.Y, pl.X, pl.Y)
		return protocol.AutomationActionResult{}, r.runAndroidShell(ctx, dev.Serial, cmd, automationShellTimeout)

	case protocol.AutomationActionLongPress:
		dur := pl.DurationMs
		if dur <= 0 {
			dur = 800
		}
		cmd := fmt.Sprintf("input swipe %d %d %d %d %d", pl.X, pl.Y, pl.X, pl.Y, dur)
		return protocol.AutomationActionResult{}, r.runAndroidShell(ctx, dev.Serial, cmd, automationShellTimeout+time.Duration(dur)*time.Millisecond)

	case protocol.AutomationActionSwipe:
		dur := pl.DurationMs
		if dur <= 0 {
			dur = 300
		}
		cmd := fmt.Sprintf("input swipe %d %d %d %d %d", pl.X, pl.Y, pl.EndX, pl.EndY, dur)
		return protocol.AutomationActionResult{}, r.runAndroidShell(ctx, dev.Serial, cmd, automationShellTimeout+time.Duration(dur)*time.Millisecond)

	case protocol.AutomationActionKeyEvent:
		cmd := fmt.Sprintf("input keyevent %d", pl.KeyCode)
		return protocol.AutomationActionResult{}, r.runAndroidShell(ctx, dev.Serial, cmd, automationShellTimeout)

	case protocol.AutomationActionClearText:
		// KEYCODE_MOVE_END (123) followed by 40x KEYCODE_DEL (67) inside a single input invocation.
		cmd := "input keyevent 123" + strings.Repeat(" 67", 40)
		return protocol.AutomationActionResult{}, r.runAndroidShell(ctx, dev.Serial, cmd, automationShellTimeout)

	case protocol.AutomationActionInputText:
		clean := sanitizeAndroidInputText(pl.Text)
		if clean == "" {
			return protocol.AutomationActionResult{}, nil
		}
		if isPrintableASCII(clean) {
			cmd := buildAndroidInputTextShellCmd(clean)
			return protocol.AutomationActionResult{}, r.runAndroidShell(ctx, dev.Serial, cmd, automationShellTimeout)
		}
		return protocol.AutomationActionResult{}, r.inputAndroidNonASCIIText(ctx, dev.Serial, clean)

	case protocol.AutomationActionScreenshot:
		rawPNG, err := r.readAndroidScreencap(ctx, dev.Serial)
		if err != nil {
			return protocol.AutomationActionResult{}, err
		}
		return protocol.AutomationActionResult{
			ScreenshotBase64: base64.StdEncoding.EncodeToString(rawPNG),
		}, nil

	default:
		return protocol.AutomationActionResult{}, fmt.Errorf("unsupported automation action %q", pl.Action)
	}
}

func (r *Runtime) executeIOSAutomationAction(
	ctx context.Context,
	dev protocol.DeviceSnapshot,
	pl protocol.AutomationActionPayload,
) (protocol.AutomationActionResult, error) {
	wda := r.newWDAClient(dev.Serial, dev.WDAURL)

	switch strings.TrimSpace(pl.Action) {
	case protocol.AutomationActionTap:
		ptX, ptY := wda.ScalePixelsToPoints(ctx, pl.X, pl.Y, dev.Width, dev.Height)
		return protocol.AutomationActionResult{}, wda.Tap(ctx, ptX, ptY)

	case protocol.AutomationActionDoubleTap:
		ptX, ptY := wda.ScalePixelsToPoints(ctx, pl.X, pl.Y, dev.Width, dev.Height)
		return protocol.AutomationActionResult{}, wda.DoubleTap(ctx, ptX, ptY)

	case protocol.AutomationActionLongPress:
		durSec := float64(pl.DurationMs) / 1000.0
		if durSec <= 0 {
			durSec = 0.8
		}
		ptX, ptY := wda.ScalePixelsToPoints(ctx, pl.X, pl.Y, dev.Width, dev.Height)
		return protocol.AutomationActionResult{}, wda.TouchAndHold(ctx, ptX, ptY, durSec)

	case protocol.AutomationActionSwipe:
		durSec := float64(pl.DurationMs) / 1000.0
		if durSec <= 0 {
			durSec = 0.3
		}
		fromX, fromY := wda.ScalePixelsToPoints(ctx, pl.X, pl.Y, dev.Width, dev.Height)
		toX, toY := wda.ScalePixelsToPoints(ctx, pl.EndX, pl.EndY, dev.Width, dev.Height)
		return protocol.AutomationActionResult{}, wda.Drag(ctx, fromX, fromY, toX, toY, durSec)

	case protocol.AutomationActionInputText:
		return protocol.AutomationActionResult{}, wda.SendKeys(ctx, pl.Text)

	case protocol.AutomationActionClearText:
		return protocol.AutomationActionResult{}, wda.ClearText(ctx)

	case protocol.AutomationActionKeyEvent:
		return protocol.AutomationActionResult{}, wda.PressKey(ctx, pl.KeyCode)

	case protocol.AutomationActionScreenshot:
		b64, err := wda.Screenshot(ctx)
		if err != nil {
			return protocol.AutomationActionResult{}, err
		}
		return protocol.AutomationActionResult{ScreenshotBase64: b64}, nil

	default:
		return protocol.AutomationActionResult{}, fmt.Errorf("unsupported automation action %q", pl.Action)
	}
}

func (r *Runtime) runAndroidShell(ctx context.Context, serial, cmd string, timeout time.Duration) error {
	cCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	conn, err := r.adb.OpenShellStream(cCtx, serial, cmd)
	if err != nil {
		return fmt.Errorf("adb shell %q on %s: %w", cmd, serial, err)
	}
	defer conn.Close()

	stopWatch := context.AfterFunc(cCtx, func() {
		_ = conn.Close()
	})
	defer stopWatch()

	if dl, ok := cCtx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	_, err = io.Copy(io.Discard, conn)
	if err != nil && cCtx.Err() != nil {
		return fmt.Errorf("adb shell %q on %s: %w", cmd, serial, cCtx.Err())
	}
	return nil
}

func (r *Runtime) readAndroidScreencap(ctx context.Context, serial string) ([]byte, error) {
	cCtx, cancel := context.WithTimeout(ctx, automationScreenshotTimeout)
	defer cancel()

	conn, err := r.adb.OpenShellStream(cCtx, serial, "screencap -p")
	if err != nil {
		return nil, fmt.Errorf("adb screencap -p on %s: %w", serial, err)
	}
	defer conn.Close()

	stopWatch := context.AfterFunc(cCtx, func() {
		_ = conn.Close()
	})
	defer stopWatch()

	if dl, ok := cCtx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}

	raw, err := io.ReadAll(io.LimitReader(conn, maxAutomationScreenshotByte+1))
	if err != nil {
		if cCtx.Err() != nil {
			return nil, fmt.Errorf("adb screencap -p on %s: %w", serial, cCtx.Err())
		}
		return nil, fmt.Errorf("adb screencap -p read on %s: %w", serial, err)
	}
	if len(raw) > maxAutomationScreenshotByte {
		return nil, fmt.Errorf("adb screencap -p on %s exceeded %d bytes", serial, maxAutomationScreenshotByte)
	}
	// Normalize legacy PTY ONLCR translation if detected in PNG magic header (\x89PNG\r\r\n... -> \x89PNG\r\n\x1a\n).
	if bytes.HasPrefix(raw, []byte{0x89, 'P', 'N', 'G', '\r', '\r', '\n'}) {
		raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("adb screencap -p on %s returned empty output", serial)
	}
	return raw, nil
}

// ClipboardSetter may be implemented by an ActiveSession (such as *scrcpy.Session) to write UTF-8 text
// directly to the device clipboard over Binder without requiring INJECT_EVENTS permission.
type ClipboardSetter interface {
	SetClipboard(ctx context.Context, text string) error
}

func (r *Runtime) findClipboardSetterForSerial(serial string) ClipboardSetter {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, sess := range r.sessions {
		if sess.Serial() == serial {
			if cs, ok := sess.(ClipboardSetter); ok {
				return cs
			}
		}
	}
	return nil
}

func (r *Runtime) inputAndroidNonASCIIText(ctx context.Context, serial, clean string) error {
	if cs := r.findClipboardSetterForSerial(serial); cs != nil {
		if err := cs.SetClipboard(ctx, clean); err == nil {
			return r.runAndroidShell(ctx, serial, "input keyevent 279", automationShellTimeout)
		}
	}

	if imeOut, err := r.readAndroidShellOutput(ctx, serial, "settings get secure default_input_method", 4*time.Second); err == nil {
		if strings.Contains(strings.ToLower(imeOut), "adbkeyboard") {
			b64 := base64.StdEncoding.EncodeToString([]byte(clean))
			return r.runAndroidShell(ctx, serial, "am broadcast -a ADB_INPUT_B64 --es msg "+shellSingleQuote(b64), automationShellTimeout)
		}
	}

	return r.runAndroidShell(ctx, serial, buildAndroidInputTextShellCmd(clean), automationShellTimeout)
}

func (r *Runtime) readAndroidShellOutput(ctx context.Context, serial, cmd string, timeout time.Duration) (string, error) {
	cCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	conn, err := r.adb.OpenShellStream(cCtx, serial, cmd)
	if err != nil {
		return "", err
	}
	defer conn.Close()

	stopWatch := context.AfterFunc(cCtx, func() {
		_ = conn.Close()
	})
	defer stopWatch()

	if dl, ok := cCtx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	out, err := io.ReadAll(io.LimitReader(conn, 8192))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func sanitizeAndroidInputText(text string) string {
	return strings.Map(func(r rune) rune {
		if r == 0 || r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, strings.ToValidUTF8(text, ""))
}

func isPrintableASCII(s string) bool {
	for _, ch := range s {
		if ch < 0x20 || ch > 0x7e {
			return false
		}
	}
	return true
}

// buildAndroidInputTextShellCmd builds a shell-injection-safe command for typing text on Android.
// Printable ASCII uses `input text '<escaped>'` (spaces -> %s, single quotes -> '\”);
// Unicode / non-ASCII uses `cmd clipboard set-text` followed sequentially by `input keyevent 279` (KEYCODE_PASTE).
func buildAndroidInputTextShellCmd(text string) string {
	clean := sanitizeAndroidInputText(text)
	if clean == "" {
		return ""
	}
	if isPrintableASCII(clean) {
		formatted := strings.ReplaceAll(clean, " ", "%s")
		return "input text " + shellSingleQuote(formatted)
	}
	q := shellSingleQuote(clean)
	return fmt.Sprintf("cmd clipboard set-text %s >/dev/null 2>&1; input keyevent 279", q)
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
