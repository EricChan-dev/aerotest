package agentcore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/EricChan-dev/aerotest/apps/agent/internal/adb"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	logcatClearTimeout = 5 * time.Second
	rawStreamChunkSize = 8192
)

// DeviceToolsProvider extends ADBProvider with M2 app management and dual-engine UI hierarchy inspection.
// *adb.Client satisfies this interface directly.
type DeviceToolsProvider interface {
	ListPackages(ctx context.Context, serial string, includeSystem bool) ([]protocol.AppPackageInfo, error)
	InstallAPK(ctx context.Context, serial string, localAPKPath string) error
	UninstallPackage(ctx context.Context, serial string, pkg string) error
	LaunchPackage(ctx context.Context, serial string, pkg string) error
	ForceStopPackage(ctx context.Context, serial string, pkg string) error
	DumpUIHierarchy(ctx context.Context, serial string, fallbackWidth, fallbackHeight int) (protocol.UIHierarchyResult, error)
}

var _ DeviceToolsProvider = (*adb.Client)(nil)

// TransferDownloader may be implemented by distributed AgentBridges (such as *wsbridge.Bridge)
// to stream temporary APK uploads from Server /api/v1/agent/transfers/{transferId}.
type TransferDownloader interface {
	DownloadTransfer(ctx context.Context, transferID string, dst io.Writer) error
}

type activeRawStream struct {
	streamID  string
	serial    string
	cancel    context.CancelFunc
	pipe      protocol.StreamPipe
	conn      net.Conn
	extraStop func()
	closeOnce sync.Once
}

func (s *activeRawStream) stop() {
	s.closeOnce.Do(func() {
		if s.cancel != nil {
			s.cancel()
		}
		if s.extraStop != nil {
			s.extraStop()
		}
		if s.conn != nil {
			_ = s.conn.Close()
		}
		if s.pipe != nil {
			_ = s.pipe.Close()
		}
	})
}

func (r *Runtime) requireDeviceTools() (DeviceToolsProvider, error) {
	tools, ok := r.adb.(DeviceToolsProvider)
	if !ok || tools == nil {
		return nil, errors.New("agentcore: configured ADBProvider does not support M2 device tools")
	}
	return tools, nil
}

func (r *Runtime) handleM2Control(ctx context.Context, env protocol.ControlEnvelope) (protocol.ControlAckPayload, bool, error) {
	switch env.Type {
	case protocol.CtrlAppsList:
		pl, err := protocol.DecodeControlPayload[protocol.AppsListPayload](env)
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		serial := strings.TrimSpace(pl.Serial)
		if serial == "" {
			ack, fErr := failAck(errors.New("device.apps.list requires non-empty serial"))
			return ack, true, fErr
		}
		tools, err := r.requireDeviceTools()
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		if _, err := r.resolveOnlineDevice(ctx, serial); err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		apps, err := tools.ListPackages(ctx, serial, pl.IncludeSystem)
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		if apps == nil {
			apps = []protocol.AppPackageInfo{}
		}
		ack, err := protocol.NewControlAckData(apps)
		if err != nil {
			fAck, fErr := failAck(err)
			return fAck, true, fErr
		}
		return ack, true, nil

	case protocol.CtrlAppLaunch:
		pl, err := protocol.DecodeControlPayload[protocol.AppPackagePayload](env)
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		if err := r.handleAppPackageAction(ctx, pl.Serial, pl.PackageName, "launch"); err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		return protocol.ControlAckPayload{OK: true}, true, nil

	case protocol.CtrlAppStop:
		pl, err := protocol.DecodeControlPayload[protocol.AppPackagePayload](env)
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		if err := r.handleAppPackageAction(ctx, pl.Serial, pl.PackageName, "stop"); err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		return protocol.ControlAckPayload{OK: true}, true, nil

	case protocol.CtrlAppUninstall:
		pl, err := protocol.DecodeControlPayload[protocol.AppPackagePayload](env)
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		if err := r.handleAppPackageAction(ctx, pl.Serial, pl.PackageName, "uninstall"); err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		return protocol.ControlAckPayload{OK: true}, true, nil

	case protocol.CtrlAppInstall:
		pl, err := protocol.DecodeControlPayload[protocol.AppInstallPayload](env)
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		if err := r.handleAppInstall(ctx, pl); err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		return protocol.ControlAckPayload{OK: true}, true, nil

	case protocol.CtrlUIDump:
		pl, err := protocol.DecodeControlPayload[protocol.UIDumpPayload](env)
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		serial := strings.TrimSpace(pl.Serial)
		if serial == "" {
			ack, fErr := failAck(errors.New("device.ui.dump requires non-empty serial"))
			return ack, true, fErr
		}
		devSnap, err := r.resolveOnlineDevice(ctx, serial)
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		var res protocol.UIHierarchyResult
		if devSnap.EffectivePlatform() == protocol.PlatformIOS {
			wdaClient := r.newWDAClient(devSnap.Serial, devSnap.WDAURL)
			res, err = wdaClient.DumpUIHierarchy(ctx, devSnap.Width, devSnap.Height)
		} else {
			tools, tErr := r.requireDeviceTools()
			if tErr != nil {
				ack, fErr := failAck(tErr)
				return ack, true, fErr
			}
			res, err = tools.DumpUIHierarchy(ctx, devSnap.Serial, devSnap.Width, devSnap.Height)
		}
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

	case protocol.CtrlLogcatClear:
		pl, err := protocol.DecodeControlPayload[protocol.LogcatClearPayload](env)
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		if err := r.handleLogcatClear(ctx, pl.Serial); err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		return protocol.ControlAckPayload{OK: true}, true, nil

	case protocol.CtrlLogcatStart:
		pl, err := protocol.DecodeControlPayload[protocol.LogcatStartPayload](env)
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		if err := r.handleLogcatStart(ctx, pl); err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		return protocol.ControlAckPayload{OK: true}, true, nil

	case protocol.CtrlShellStart:
		pl, err := protocol.DecodeControlPayload[protocol.ShellStartPayload](env)
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		if err := r.handleShellStart(ctx, pl); err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		return protocol.ControlAckPayload{OK: true}, true, nil

	case protocol.CtrlStreamStop:
		pl, err := protocol.DecodeControlPayload[protocol.StreamStopPayload](env)
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		r.stopRawStream(pl.StreamID)
		return protocol.ControlAckPayload{OK: true}, true, nil

	default:
		return protocol.ControlAckPayload{}, false, nil
	}
}

func (r *Runtime) handleAppPackageAction(ctx context.Context, serial, pkg, action string) error {
	serial = strings.TrimSpace(serial)
	if serial == "" {
		return fmt.Errorf("device.apps.%s requires non-empty serial", action)
	}
	devSnap, err := r.resolveOnlineDevice(ctx, serial)
	if err != nil {
		return err
	}
	if devSnap.EffectivePlatform() == protocol.PlatformIOS && (action == "launch" || action == "stop") {
		if err := validateIOSBundleID(pkg); err != nil {
			return err
		}
		wda := r.newWDAClient(devSnap.Serial, devSnap.WDAURL)
		if action == "launch" {
			return wda.LaunchApp(ctx, pkg)
		}
		return wda.TerminateApp(ctx, pkg)
	}
	if err := adb.ValidatePackageName(pkg); err != nil {
		return err
	}
	tools, err := r.requireDeviceTools()
	if err != nil {
		return err
	}

	switch action {
	case "launch":
		return tools.LaunchPackage(ctx, devSnap.Serial, pkg)
	case "stop":
		return tools.ForceStopPackage(ctx, devSnap.Serial, pkg)
	case "uninstall":
		return tools.UninstallPackage(ctx, devSnap.Serial, pkg)
	default:
		return fmt.Errorf("unknown app action %q", action)
	}
}

func (r *Runtime) handleAppInstall(ctx context.Context, pl protocol.AppInstallPayload) error {
	serial := strings.TrimSpace(pl.Serial)
	if serial == "" {
		return errors.New("device.apps.install requires non-empty serial")
	}
	tools, err := r.requireDeviceTools()
	if err != nil {
		return err
	}
	if _, err := r.resolveOnlineDevice(ctx, serial); err != nil {
		return err
	}

	localPath := strings.TrimSpace(pl.LocalPath)
	transferID := strings.TrimSpace(pl.TransferID)

	if localPath != "" {
		return tools.InstallAPK(ctx, serial, localPath)
	}
	if transferID == "" {
		return errors.New("device.apps.install requires either localPath or transferId")
	}

	dl, ok := r.bridge.(TransferDownloader)
	if !ok || dl == nil {
		return errors.New("agentcore: configured AgentBridge does not support transfer downloads")
	}

	tmpFile, err := os.CreateTemp("", "aerotest-agent-transfer-*.apk")
	if err != nil {
		return fmt.Errorf("create temp apk file: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer func() {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
	}()

	if err := dl.DownloadTransfer(ctx, transferID, tmpFile); err != nil {
		return fmt.Errorf("download apk transfer %s: %w", transferID, err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("flush temp apk file: %w", err)
	}

	return tools.InstallAPK(ctx, serial, tmpPath)
}

func (r *Runtime) handleLogcatClear(ctx context.Context, serial string) error {
	serial = strings.TrimSpace(serial)
	if serial == "" {
		return errors.New("device.logcat.clear requires non-empty serial")
	}
	if _, err := r.resolveOnlineDevice(ctx, serial); err != nil {
		return err
	}

	cCtx, cancel := context.WithTimeout(ctx, logcatClearTimeout)
	defer cancel()

	conn, err := r.adb.OpenShellStream(cCtx, serial, "logcat -c")
	if err != nil {
		return fmt.Errorf("adb logcat -c on %s: %w", serial, err)
	}
	defer conn.Close()

	if dl, ok := cCtx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	_, err = io.Copy(io.Discard, conn)
	if err != nil && cCtx.Err() != nil {
		return fmt.Errorf("adb logcat -c on %s: %w", serial, cCtx.Err())
	}
	return nil
}

func (r *Runtime) handleLogcatStart(ctx context.Context, pl protocol.LogcatStartPayload) error {
	streamID := strings.TrimSpace(pl.StreamID)
	serial := strings.TrimSpace(pl.Serial)
	if streamID == "" || serial == "" {
		return errors.New("device.logcat.start requires non-empty streamId and serial")
	}
	tokens, err := protocol.ValidateLogcatFilterSpec(pl.FilterSpec)
	if err != nil {
		return err
	}
	cmd := "logcat -v threadtime -T 200"
	if len(tokens) > 0 {
		quoted := make([]string, len(tokens))
		for i, tok := range tokens {
			quoted[i] = "'" + tok + "'"
		}
		cmd += " " + strings.Join(quoted, " ")
	}
	return r.startRawShellStream(ctx, streamID, serial, cmd, false)
}

func (r *Runtime) handleShellStart(ctx context.Context, pl protocol.ShellStartPayload) error {
	streamID := strings.TrimSpace(pl.StreamID)
	serial := strings.TrimSpace(pl.Serial)
	if streamID == "" || serial == "" {
		return errors.New("device.shell.start requires non-empty streamId and serial")
	}
	return r.startRawShellStream(ctx, streamID, serial, "sh", true)
}

func (r *Runtime) startRawShellStream(reqCtx context.Context, streamID, serial, shellCmd string, forwardStdin bool) error {
	r.mu.Lock()
	if r.stopping {
		r.mu.Unlock()
		return errors.New("agentcore: runtime is stopping")
	}
	baseCtx := r.runCtx
	r.mu.Unlock()
	if baseCtx == nil {
		baseCtx = context.Background()
	}

	if _, err := r.resolveOnlineDevice(reqCtx, serial); err != nil {
		return err
	}

	// Stop any stale raw stream carrying the same streamID.
	r.stopRawStream(streamID)

	streamCtx, streamCancel := context.WithCancel(baseCtx)
	stopReqWatch := context.AfterFunc(reqCtx, streamCancel)

	pipe, err := r.bridge.OpenSessionStream(streamCtx, streamID)
	if err != nil {
		stopReqWatch()
		streamCancel()
		return fmt.Errorf("open raw stream %q: %w", streamID, err)
	}

	adbConn, err := r.adb.OpenShellStream(streamCtx, serial, shellCmd)
	if err != nil {
		stopReqWatch()
		streamCancel()
		_ = pipe.Close()
		return fmt.Errorf("open adb shell %q on %s: %w", shellCmd, serial, err)
	}

	// Disarm request-scoped timeout watch once both pipes are connected so the stream outlives HandleControl.
	if !stopReqWatch() {
		_ = adbConn.Close()
		_ = pipe.Close()
		streamCancel()
		if err := reqCtx.Err(); err != nil {
			return err
		}
	}

	entry := &activeRawStream{
		streamID: streamID,
		serial:   serial,
		cancel:   streamCancel,
		pipe:     pipe,
		conn:     adbConn,
	}

	var prev *activeRawStream
	r.mu.Lock()
	if r.stopping {
		r.mu.Unlock()
		entry.stop()
		return errors.New("agentcore: runtime is stopping")
	}
	if existing, exists := r.streams[streamID]; exists {
		prev = existing
	}
	r.streams[streamID] = entry
	r.mu.Unlock()
	if prev != nil {
		prev.stop()
	}

	cleanupStream := func() {
		entry.stop()
		r.mu.Lock()
		if cur, ok := r.streams[streamID]; ok && cur == entry {
			delete(r.streams, streamID)
		}
		r.mu.Unlock()
	}

	// Goroutine 1: ADB stdout/stderr -> StreamPipe upstream binary chunks
	go func() {
		defer cleanupStream()
		buf := make([]byte, rawStreamChunkSize)
		for {
			n, rErr := adbConn.Read(buf)
			if n > 0 {
				chunk := make([]byte, n)
				copy(chunk, buf[:n])
				if wErr := pipe.SendBinaryFrame(streamCtx, chunk); wErr != nil {
					return
				}
			}
			if rErr != nil {
				return
			}
		}
	}()

	// Goroutine 2: StreamPipe downstream -> ADB stdin (if shell) & disconnect detector (for both shell and logcat)
	go func() {
		defer cleanupStream()
		for {
			data, rErr := pipe.RecvBinaryFrame(streamCtx)
			if rErr != nil {
				return
			}
			if !forwardStdin || len(data) == 0 {
				continue
			}
			if err := writeFullConn(adbConn, data); err != nil {
				return
			}
		}
	}()

	return nil
}

func writeFullConn(w io.Writer, data []byte) error {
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

func (r *Runtime) stopRawStream(streamID string) {
	streamID = strings.TrimSpace(streamID)
	if streamID == "" {
		return
	}
	r.mu.Lock()
	st, ok := r.streams[streamID]
	if ok {
		delete(r.streams, streamID)
	}
	r.mu.Unlock()

	if ok && st != nil {
		st.stop()
	}
}

func validateIOSBundleID(bundleID string) error {
	bundleID = strings.TrimSpace(bundleID)
	if len(bundleID) < 3 || len(bundleID) > 255 || !strings.Contains(bundleID, ".") {
		return fmt.Errorf("invalid iOS bundleId %q", bundleID)
	}
	for i := 0; i < len(bundleID); i++ {
		ch := bundleID[i]
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '.' || ch == '_' || ch == '-') {
			return fmt.Errorf("invalid character %q in iOS bundleId %q", ch, bundleID)
		}
	}
	return nil
}
