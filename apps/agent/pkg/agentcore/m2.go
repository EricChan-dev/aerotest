package agentcore

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/EricChan-dev/aerotest/apps/agent/internal/adb"
	"github.com/EricChan-dev/aerotest/apps/agent/internal/harmony"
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
	conn      io.ReadWriteCloser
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
		devSnap, err := r.resolveOnlineDevice(ctx, serial)
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		var apps []protocol.AppPackageInfo
		if devSnap.EffectivePlatform() == protocol.PlatformHarmonyOS {
			apps, err = r.harmony.ListApps(ctx, devSnap.Serial, pl.IncludeSystem)
		} else {
			tools, tErr := r.requireDeviceTools()
			if tErr != nil {
				ack, fErr := failAck(tErr)
				return ack, true, fErr
			}
			apps, err = tools.ListPackages(ctx, devSnap.Serial, pl.IncludeSystem)
		}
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

	case protocol.CtrlFilePush:
		pl, err := protocol.DecodeControlPayload[protocol.FilePushPayload](env)
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		res, err := r.handleFilePush(ctx, pl)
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
		switch devSnap.EffectivePlatform() {
		case protocol.PlatformIOS:
			wdaClient := r.newWDAClient(devSnap.Serial, devSnap.WDAURL)
			res, err = wdaClient.DumpUIHierarchy(ctx, devSnap.Width, devSnap.Height)
		case protocol.PlatformHarmonyOS:
			res, err = r.harmony.DumpUIHierarchy(ctx, devSnap.Serial, devSnap.Width, devSnap.Height)
		default:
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

	case protocol.CtrlLogcatDump:
		pl, err := protocol.DecodeControlPayload[protocol.LogcatDumpPayload](env)
		if err != nil {
			ack, fErr := failAck(err)
			return ack, true, fErr
		}
		res, err := r.handleLogcatDump(ctx, pl)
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
	if devSnap.EffectivePlatform() == protocol.PlatformHarmonyOS {
		if err := protocol.ValidatePackageName(pkg); err != nil {
			return err
		}
		switch action {
		case "launch":
			return r.harmony.LaunchApp(ctx, devSnap.Serial, pkg)
		case "stop":
			return r.harmony.StopApp(ctx, devSnap.Serial, pkg)
		case "uninstall":
			return r.harmony.UninstallApp(ctx, devSnap.Serial, pkg)
		default:
			return fmt.Errorf("unknown app action %q", action)
		}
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
	devSnap, err := r.resolveOnlineDevice(ctx, serial)
	if err != nil {
		return err
	}
	platform := devSnap.EffectivePlatform()

	var tools DeviceToolsProvider
	if platform != protocol.PlatformHarmonyOS && platform != protocol.PlatformIOS {
		tools, err = r.requireDeviceTools()
		if err != nil {
			return err
		}
	}

	dispatchInstall := func(pkgPath string) error {
		switch platform {
		case protocol.PlatformHarmonyOS:
			return r.harmony.InstallHAP(ctx, devSnap.Serial, pkgPath)
		case protocol.PlatformIOS:
			return r.installIOSApp(ctx, devSnap.Serial, pkgPath)
		default:
			return tools.InstallAPK(ctx, devSnap.Serial, pkgPath)
		}
	}

	localPath := strings.TrimSpace(pl.LocalPath)
	transferID := strings.TrimSpace(pl.TransferID)

	if localPath != "" {
		linfo, sErr := os.Lstat(localPath)
		if sErr != nil || !linfo.Mode().IsRegular() {
			return fmt.Errorf("device.apps.install invalid localPath %q: must be a regular file", localPath)
		}
		return dispatchInstall(localPath)
	}
	if transferID == "" {
		return errors.New("device.apps.install requires either localPath or transferId")
	}

	dl, ok := r.bridge.(TransferDownloader)
	if !ok || dl == nil {
		return errors.New("agentcore: configured AgentBridge does not support transfer downloads")
	}

	ext := ".apk"
	switch platform {
	case protocol.PlatformHarmonyOS:
		if strings.EqualFold(filepath.Ext(strings.TrimSpace(pl.FileName)), ".hsp") {
			ext = ".hsp"
		} else {
			ext = ".hap"
		}
	case protocol.PlatformIOS:
		ext = ".ipa"
	}
	tmpFile, err := os.CreateTemp("", "aerotest-agent-transfer-*"+ext)
	if err != nil {
		return fmt.Errorf("create temp package file: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer func() {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
	}()

	if err := dl.DownloadTransfer(ctx, transferID, tmpFile); err != nil {
		return fmt.Errorf("download package transfer %s: %w", transferID, err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("flush temp package file: %w", err)
	}

	return dispatchInstall(tmpPath)
}

func (r *Runtime) handleFilePush(ctx context.Context, pl protocol.FilePushPayload) (protocol.FilePushResult, error) {
	serial := strings.TrimSpace(pl.Serial)
	if serial == "" {
		return protocol.FilePushResult{}, errors.New("device.file.push requires non-empty serial")
	}
	devSnap, err := r.resolveOnlineDevice(ctx, serial)
	if err != nil {
		return protocol.FilePushResult{}, err
	}

	srcPath := strings.TrimSpace(pl.LocalPath)
	dataB64 := strings.TrimSpace(pl.DataBase64)
	transferID := strings.TrimSpace(pl.TransferID)

	var cleanup func()
	defer func() {
		if cleanup != nil {
			cleanup()
		}
	}()

	switch {
	case srcPath != "":
		info, sErr := os.Lstat(srcPath)
		if sErr != nil || !info.Mode().IsRegular() {
			return protocol.FilePushResult{}, fmt.Errorf("device.file.push invalid localPath %q: must be a regular file", srcPath)
		}

	case dataB64 != "":
		cleanB64 := strings.Map(func(r rune) rune {
			if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
				return -1
			}
			return r
		}, dataB64)
		decoded, decErr := base64.StdEncoding.DecodeString(cleanB64)
		if decErr != nil {
			return protocol.FilePushResult{}, fmt.Errorf("device.file.push decode base64: %w", decErr)
		}
		tmpFile, tErr := os.CreateTemp("", "aerotest-file-push-*")
		if tErr != nil {
			return protocol.FilePushResult{}, fmt.Errorf("create temp push file: %w", tErr)
		}
		tmpPath := tmpFile.Name()
		cleanup = func() { _ = os.Remove(tmpPath) }
		if _, wErr := tmpFile.Write(decoded); wErr != nil {
			_ = tmpFile.Close()
			return protocol.FilePushResult{}, fmt.Errorf("write temp push file: %w", wErr)
		}
		if cErr := tmpFile.Close(); cErr != nil {
			return protocol.FilePushResult{}, fmt.Errorf("flush temp push file: %w", cErr)
		}
		srcPath = tmpPath

	case transferID != "":
		dl, ok := r.bridge.(TransferDownloader)
		if !ok || dl == nil {
			return protocol.FilePushResult{}, errors.New("agentcore: configured AgentBridge does not support transfer downloads")
		}
		tmpFile, tErr := os.CreateTemp("", "aerotest-file-push-*")
		if tErr != nil {
			return protocol.FilePushResult{}, fmt.Errorf("create temp push file: %w", tErr)
		}
		tmpPath := tmpFile.Name()
		cleanup = func() { _ = os.Remove(tmpPath) }
		if dErr := dl.DownloadTransfer(ctx, transferID, tmpFile); dErr != nil {
			_ = tmpFile.Close()
			return protocol.FilePushResult{}, fmt.Errorf("download file transfer %s: %w", transferID, dErr)
		}
		if cErr := tmpFile.Close(); cErr != nil {
			return protocol.FilePushResult{}, fmt.Errorf("flush temp push file: %w", cErr)
		}
		srcPath = tmpPath

	default:
		return protocol.FilePushResult{}, errors.New("device.file.push requires localPath, dataBase64, or transferId")
	}

	rawName := strings.TrimSpace(pl.FileName)
	if rawName == "" && strings.TrimSpace(pl.LocalPath) != "" {
		rawName = filepath.Base(strings.TrimSpace(pl.LocalPath))
	}
	safeName, err := harmony.SanitizeRemoteFileName(rawName)
	if err != nil {
		return protocol.FilePushResult{}, err
	}

	switch devSnap.EffectivePlatform() {
	case protocol.PlatformHarmonyOS:
		return r.harmony.PushFile(ctx, devSnap.Serial, srcPath, pl.TargetDir, safeName)

	case protocol.PlatformAndroid:
		safeDir, dErr := harmony.ValidateRemoteTargetDir(pl.TargetDir, "/sdcard/Download")
		if dErr != nil {
			return protocol.FilePushResult{}, dErr
		}
		info, sErr := os.Lstat(srcPath)
		if sErr != nil || !info.Mode().IsRegular() {
			return protocol.FilePushResult{}, fmt.Errorf("device.file.push invalid source file %q: must be a regular file", srcPath)
		}
		_ = r.runAndroidShell(ctx, devSnap.Serial, "mkdir -p "+shellSingleQuote(safeDir), 5*time.Second)
		remotePath := path.Join(safeDir, safeName)
		if pErr := r.adb.PushFile(ctx, devSnap.Serial, srcPath, remotePath, 0o644); pErr != nil {
			return protocol.FilePushResult{}, pErr
		}
		return protocol.FilePushResult{
			RemotePath: remotePath,
			SizeBytes:  info.Size(),
		}, nil

	default:
		return protocol.FilePushResult{}, fmt.Errorf("device.file.push is not supported on platform %q", devSnap.EffectivePlatform())
	}
}

func (r *Runtime) handleLogcatClear(ctx context.Context, serial string) error {
	serial = strings.TrimSpace(serial)
	if serial == "" {
		return errors.New("device.logcat.clear requires non-empty serial")
	}
	devSnap, err := r.resolveOnlineDevice(ctx, serial)
	if err != nil {
		return err
	}
	if devSnap.EffectivePlatform() == protocol.PlatformHarmonyOS {
		return r.harmony.ClearHilog(ctx, devSnap.Serial)
	}

	cCtx, cancel := context.WithTimeout(ctx, logcatClearTimeout)
	defer cancel()

	conn, err := r.adb.OpenShellStream(cCtx, devSnap.Serial, "logcat -c")
	if err != nil {
		return fmt.Errorf("adb logcat -c on %s: %w", devSnap.Serial, err)
	}
	defer conn.Close()

	if dl, ok := cCtx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	_, err = io.Copy(io.Discard, conn)
	if err != nil && cCtx.Err() != nil {
		return fmt.Errorf("adb logcat -c on %s: %w", devSnap.Serial, cCtx.Err())
	}
	return nil
}

// HilogDumper may be optionally implemented by HarmonyProvider (*harmony.Client implements it)
// for bounded one-shot log snapshots (`hdc -t <udid> shell hilog -x`).
type HilogDumper interface {
	DumpHilog(ctx context.Context, udid string, maxLines int) ([]string, error)
}

func (r *Runtime) handleLogcatDump(ctx context.Context, pl protocol.LogcatDumpPayload) (protocol.LogcatDumpResult, error) {
	serial := strings.TrimSpace(pl.Serial)
	if serial == "" {
		return protocol.LogcatDumpResult{}, errors.New("device.logcat.dump requires non-empty serial")
	}
	tokens, err := protocol.ValidateLogcatFilterSpec(pl.FilterSpec)
	if err != nil {
		return protocol.LogcatDumpResult{}, err
	}
	devSnap, err := r.resolveOnlineDevice(ctx, serial)
	if err != nil {
		return protocol.LogcatDumpResult{}, err
	}

	maxLines := pl.Lines
	if maxLines <= 0 {
		maxLines = 200
	} else if maxLines > 2000 {
		maxLines = 2000
	}

	switch devSnap.EffectivePlatform() {
	case protocol.PlatformHarmonyOS:
		if dumper, ok := r.harmony.(HilogDumper); ok && dumper != nil {
			lines, dErr := dumper.DumpHilog(ctx, devSnap.Serial, maxLines)
			if dErr != nil {
				return protocol.LogcatDumpResult{}, dErr
			}
			if lines == nil {
				lines = []string{}
			}
			return protocol.LogcatDumpResult{Lines: lines}, nil
		}
		// Fallback for mock HarmonyProvider without HilogDumper: read briefly from OpenHilogStream.
		sCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		defer cancel()
		st, oErr := r.harmony.OpenHilogStream(sCtx, devSnap.Serial, pl.FilterSpec)
		if oErr != nil {
			return protocol.LogcatDumpResult{}, oErr
		}
		defer st.Close()
		stopWatch := context.AfterFunc(sCtx, func() { _ = st.Close() })
		defer stopWatch()
		raw, _ := io.ReadAll(io.LimitReader(st, 512*1024))
		return protocol.LogcatDumpResult{Lines: splitAndTailLogLines(string(raw), maxLines)}, nil

	case protocol.PlatformIOS:
		wda := r.newWDAClient(devSnap.Serial, devSnap.WDAURL)
		st, pErr := wda.ProbeStatus(ctx)
		if pErr != nil {
			return protocol.LogcatDumpResult{
				Lines: []string{fmt.Sprintf("iOS WDA status unreachable (%s): %v", wda.BaseURL(), pErr)},
			}, nil
		}
		return protocol.LogcatDumpResult{
			Lines: []string{
				fmt.Sprintf("iOS device %s (%s) WDA ready=%v session=%s os=%s msg=%s",
					devSnap.Serial, devSnap.Model, st.Reachable, st.SessionID, st.OSVersion, st.Message),
			},
		}, nil

	default:
		dCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()

		cmd := fmt.Sprintf("logcat -d -v threadtime -t %d", maxLines)
		if len(tokens) > 0 {
			quoted := make([]string, len(tokens))
			for i, tok := range tokens {
				quoted[i] = "'" + tok + "'"
			}
			cmd += " " + strings.Join(quoted, " ")
		}

		conn, oErr := r.adb.OpenShellStream(dCtx, devSnap.Serial, cmd)
		if oErr != nil {
			return protocol.LogcatDumpResult{}, fmt.Errorf("adb %q on %s: %w", cmd, devSnap.Serial, oErr)
		}
		defer conn.Close()

		stopWatch := context.AfterFunc(dCtx, func() { _ = conn.Close() })
		defer stopWatch()
		if dl, ok := dCtx.Deadline(); ok {
			_ = conn.SetDeadline(dl)
		}

		raw, rErr := io.ReadAll(io.LimitReader(conn, 512*1024))
		if rErr != nil && len(raw) == 0 {
			return protocol.LogcatDumpResult{}, fmt.Errorf("adb logcat dump on %s: %w", devSnap.Serial, rErr)
		}
		return protocol.LogcatDumpResult{
			Lines: splitAndTailLogLines(string(raw), maxLines),
		}, nil
	}
}

func splitAndTailLogLines(raw string, maxLines int) []string {
	lines := make([]string, 0, 64)
	for _, rawLine := range strings.Split(raw, "\n") {
		trimmed := strings.TrimRight(rawLine, "\r")
		if strings.TrimSpace(trimmed) == "" {
			continue
		}
		lines = append(lines, trimmed)
	}
	if maxLines > 0 && len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return lines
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
	devSnap, err := r.resolveOnlineDevice(ctx, serial)
	if err != nil {
		return err
	}
	if devSnap.EffectivePlatform() == protocol.PlatformHarmonyOS {
		return r.startRawDeviceStream(ctx, streamID, devSnap.Serial, false, func(sCtx context.Context) (io.ReadWriteCloser, error) {
			return r.harmony.OpenHilogStream(sCtx, devSnap.Serial, pl.FilterSpec)
		})
	}
	cmd := "logcat -v threadtime -T 200"
	if len(tokens) > 0 {
		quoted := make([]string, len(tokens))
		for i, tok := range tokens {
			quoted[i] = "'" + tok + "'"
		}
		cmd += " " + strings.Join(quoted, " ")
	}
	return r.startRawShellStream(ctx, streamID, devSnap.Serial, cmd, false)
}

func (r *Runtime) handleShellStart(ctx context.Context, pl protocol.ShellStartPayload) error {
	streamID := strings.TrimSpace(pl.StreamID)
	serial := strings.TrimSpace(pl.Serial)
	if streamID == "" || serial == "" {
		return errors.New("device.shell.start requires non-empty streamId and serial")
	}
	devSnap, err := r.resolveOnlineDevice(ctx, serial)
	if err != nil {
		return err
	}
	if devSnap.EffectivePlatform() == protocol.PlatformHarmonyOS {
		return r.startRawDeviceStream(ctx, streamID, devSnap.Serial, true, func(sCtx context.Context) (io.ReadWriteCloser, error) {
			return r.harmony.OpenShellStream(sCtx, devSnap.Serial)
		})
	}
	return r.startRawShellStream(ctx, streamID, devSnap.Serial, "sh", true)
}

func (r *Runtime) startRawShellStream(reqCtx context.Context, streamID, serial, shellCmd string, forwardStdin bool) error {
	return r.startRawDeviceStream(reqCtx, streamID, serial, forwardStdin, func(sCtx context.Context) (io.ReadWriteCloser, error) {
		conn, err := r.adb.OpenShellStream(sCtx, serial, shellCmd)
		if err != nil {
			return nil, fmt.Errorf("open adb shell %q on %s: %w", shellCmd, serial, err)
		}
		return conn, nil
	})
}

func (r *Runtime) startRawDeviceStream(
	reqCtx context.Context,
	streamID, serial string,
	forwardStdin bool,
	openFn func(streamCtx context.Context) (io.ReadWriteCloser, error),
) error {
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

	devStream, err := openFn(streamCtx)
	if err != nil {
		stopReqWatch()
		streamCancel()
		_ = pipe.Close()
		return err
	}

	// Disarm request-scoped timeout watch once both pipes are connected so the stream outlives HandleControl.
	if !stopReqWatch() {
		_ = devStream.Close()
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
		conn:     devStream,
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

	// Goroutine 1: Device stdout/stderr -> StreamPipe upstream binary chunks
	go func() {
		defer cleanupStream()
		buf := make([]byte, rawStreamChunkSize)
		for {
			n, rErr := devStream.Read(buf)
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

	// Goroutine 2: StreamPipe downstream -> Device stdin (if shell) & disconnect detector (for both shell and logcat/hilog)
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
			if err := writeFullConn(devStream, data); err != nil {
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

func validateIOSUDID(udid string) error {
	udid = strings.TrimSpace(udid)
	if len(udid) < 4 || len(udid) > 128 || strings.HasPrefix(udid, "-") {
		return fmt.Errorf("invalid iOS device UDID %q", udid)
	}
	for i := 0; i < len(udid); i++ {
		ch := udid[i]
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_' || ch == '.') {
			return fmt.Errorf("invalid character %q in iOS device UDID %q", ch, udid)
		}
	}
	return nil
}

func (r *Runtime) installIOSApp(ctx context.Context, udid, localIPAPath string) error {
	if r.iosAppInstaller != nil {
		return r.iosAppInstaller(ctx, udid, localIPAPath)
	}
	if inst, ok := r.ios.(IOSAppInstaller); ok && inst != nil {
		return inst.InstallIPA(ctx, udid, localIPAPath)
	}
	return InstallIOSIPAWithRunner(ctx, udid, localIPAPath, exec.LookPath, defaultIOSCommandRunner)
}

func defaultIOSCommandRunner(ctx context.Context, name string, args ...string) ([]byte, error) {
	cCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cCtx, name, args...)
	return cmd.CombinedOutput()
}

// InstallIOSIPAWithRunner installs a local `.ipa` package onto an iOS device UDID via
// `ideviceinstaller -u <udid> -i <ipaPath>` or macOS `xcrun devicectl device install app --device <udid> <ipaPath>`.
func InstallIOSIPAWithRunner(
	ctx context.Context,
	udid, localIPAPath string,
	lookPath func(string) (string, error),
	runCmd func(ctx context.Context, name string, args ...string) ([]byte, error),
) error {
	udid = strings.TrimSpace(udid)
	if err := validateIOSUDID(udid); err != nil {
		return err
	}
	localIPAPath = strings.TrimSpace(localIPAPath)
	if localIPAPath == "" {
		return errors.New("ios install: localPath must not be empty")
	}
	absPath, err := filepath.Abs(localIPAPath)
	if err != nil {
		return fmt.Errorf("ios install: resolve localPath %q: %w", localIPAPath, err)
	}
	linfo, err := os.Lstat(absPath)
	if err != nil || !linfo.Mode().IsRegular() {
		return fmt.Errorf("ios install: invalid local .ipa file %q: must be a regular file", localIPAPath)
	}
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	if runCmd == nil {
		runCmd = defaultIOSCommandRunner
	}

	var errs []string
	if ideviceBin, err := lookPath("ideviceinstaller"); err == nil && strings.TrimSpace(ideviceBin) != "" {
		out, runErr := runCmd(ctx, ideviceBin, "-u", udid, "-i", absPath)
		if runErr == nil {
			return nil
		}
		detail := strings.TrimSpace(string(out))
		if len(detail) > 240 {
			detail = detail[:240]
		}
		errs = append(errs, fmt.Sprintf("ideviceinstaller failed: %v (%s)", runErr, detail))
	}

	if xcrunBin, err := lookPath("xcrun"); err == nil && strings.TrimSpace(xcrunBin) != "" {
		out, runErr := runCmd(ctx, xcrunBin, "devicectl", "device", "install", "app", "--device", udid, absPath)
		if runErr == nil {
			return nil
		}
		detail := strings.TrimSpace(string(out))
		if len(detail) > 240 {
			detail = detail[:240]
		}
		errs = append(errs, fmt.Sprintf("xcrun devicectl failed: %v (%s)", runErr, detail))
	}

	if len(errs) == 0 {
		return errors.New("ios .ipa install failed: neither 'ideviceinstaller' (libimobiledevice) nor macOS 'xcrun devicectl' is installed on agent host")
	}
	return fmt.Errorf("ios .ipa install failed on %s: %s", udid, strings.Join(errs, "; "))
}
