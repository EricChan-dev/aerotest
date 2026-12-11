package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/ee"
	"github.com/EricChan-dev/aerotest/apps/server/internal/hub"
	"github.com/EricChan-dev/aerotest/apps/server/internal/relay"
	"github.com/EricChan-dev/aerotest/packages/protocol"
	"github.com/coder/websocket"
)

const (
	maxAPKUploadBytes    = 512 << 20 // 512 MiB
	maxAPKEnvelopeSlack  = 1 << 20   // 1 MiB multipart framing slack
	apkTransferTTL       = 5 * time.Minute
	m2AppsListTimeout    = 15 * time.Second
	m2AppActionTimeout   = 20 * time.Second
	m2AppInstallTimeout  = 95 * time.Second
	m2FilePushTimeout    = 95 * time.Second
	m2UIDumpTimeout      = 18 * time.Second
	m2LogcatClearTimeout = 10 * time.Second
	m2StreamStartTimeout = 10 * time.Second
)

type apkTransferEntry struct {
	filePath  string
	fileName  string
	expiresAt time.Time
}

func (s *Server) registerM2Routes() {
	// Android & HarmonyOS App Manager (.apk / .hap)
	s.apiMux.HandleFunc("GET /api/v1/devices/{serial}/apps", s.handleListDeviceApps)
	s.apiMux.HandleFunc("POST /api/v1/devices/{serial}/apps", s.handleInstallDeviceApp)
	s.apiMux.HandleFunc("POST /api/v1/devices/{serial}/apps/install", s.handleInstallDeviceApp)
	s.apiMux.HandleFunc("POST /api/v1/devices/{serial}/apps/{pkg}/launch", s.handleLaunchDeviceApp)
	s.apiMux.HandleFunc("POST /api/v1/devices/{serial}/apps/{pkg}/stop", s.handleStopDeviceApp)
	s.apiMux.HandleFunc("DELETE /api/v1/devices/{serial}/apps/{pkg}", s.handleUninstallDeviceApp)

	// Agent-only single-use package & file streaming download
	s.apiMux.HandleFunc("GET /api/v1/agent/transfers/{transferId}", s.handleAgentDownloadTransfer)

	// Dual-engine UI Hierarchy Inspector
	s.apiMux.HandleFunc("GET /api/v1/devices/{serial}/ui-hierarchy", s.handleGetDeviceUIHierarchy)

	// Live Logcat & Interactive ADB Shell
	s.apiMux.HandleFunc("POST /api/v1/devices/{serial}/logcat/clear", s.handleClearDeviceLogcat)
	s.apiMux.HandleFunc("GET /api/v1/devices/{serial}/logcat", s.handleDeviceLogcatWS)
	s.apiMux.HandleFunc("GET /api/v1/devices/{serial}/shell", s.handleDeviceShellWS)
}

func (s *Server) checkDeviceBorrowAllowedHTTP(
	w http.ResponseWriter,
	ctx context.Context,
	principal auth.Principal,
	serial string,
) bool {
	if s.ee == nil {
		return true
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := s.ee.CheckDeviceBorrowAllowed(ctx, principal, serial); err != nil {
		if errors.Is(err, ee.ErrApprovalRequired) {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error":  "device borrowing approval required before controlling this device",
				"code":   "APPROVAL_REQUIRED",
				"serial": strings.TrimSpace(serial),
			})
			return false
		}
		writeError(w, http.StatusInternalServerError, "failed to check device borrowing approval")
		return false
	}
	return true
}

// authorizeDeviceControl verifies that serial exists in principal's workspace, passes borrow-approval policy,
// is online, and is either IDLE or BUSY under a lease owned by principal (or principal holds workspace/system admin role).
func (s *Server) authorizeDeviceControl(
	w http.ResponseWriter,
	r *http.Request,
	principal auth.Principal,
	serial string,
) (protocol.DeviceSnapshot, hub.ControlSender, bool) {
	serial = strings.TrimSpace(serial)
	if serial == "" {
		writeError(w, http.StatusBadRequest, "device serial is required")
		return protocol.DeviceSnapshot{}, nil, false
	}

	dev, exists := s.hub.GetDevice(principal.WorkspaceID, serial)
	if !exists {
		writeError(w, http.StatusNotFound, "device not found")
		return protocol.DeviceSnapshot{}, nil, false
	}

	reqCtx := context.Background()
	if r != nil {
		reqCtx = r.Context()
	}
	if !s.checkDeviceBorrowAllowedHTTP(w, reqCtx, principal, dev.Serial) {
		return protocol.DeviceSnapshot{}, nil, false
	}

	if dev.State == protocol.DeviceStateOffline {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "device is offline",
			"code":  "DEVICE_OFFLINE",
		})
		return protocol.DeviceSnapshot{}, nil, false
	}

	if dev.State == protocol.DeviceStateBusy {
		isAdmin := ee.IsWorkspaceAdminRole(principal.Role)
		isOwner := dev.Lease != nil && principal.UserID != "" && dev.Lease.OwnerUserID == principal.UserID
		if !isOwner && !isAdmin {
			var ownerUserID, ownerName, ownerLabel string
			if dev.Lease != nil {
				ownerUserID = dev.Lease.OwnerUserID
				ownerName = dev.Lease.OwnerName
				ownerLabel = strings.TrimSpace(ownerName)
				if ownerLabel == "" {
					ownerLabel = ownerUserID
				}
			}
			errMsg := fmt.Sprintf("device %s is currently busy", dev.Serial)
			if ownerLabel != "" {
				errMsg = fmt.Sprintf("device %s is currently in use by %s", dev.Serial, ownerLabel)
			}
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":       errMsg,
				"code":        "DEVICE_BUSY",
				"serial":      dev.Serial,
				"ownerUserId": ownerUserID,
				"ownerName":   ownerName,
			})
			return protocol.DeviceSnapshot{}, nil, false
		}
		if dev.Lease != nil && dev.Lease.SessionID != "" {
			s.hub.TouchLease(dev.Lease.SessionID)
		}
	}

	ctrlSender, ok := s.hub.AgentControlSender(dev.AgentID)
	if !ok {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "device agent is disconnected",
			"code":  "DEVICE_OFFLINE",
		})
		return protocol.DeviceSnapshot{}, nil, false
	}

	return dev, ctrlSender, true
}

func (s *Server) sendDeviceControlCommand(
	ctx context.Context,
	ctrlSender hub.ControlSender,
	timeout time.Duration,
	ctrlType protocol.ControlType,
	payload any,
) (protocol.ControlAckPayload, error) {
	reqID, err := randomHexID("req_", 8)
	if err != nil {
		return protocol.ControlAckPayload{}, err
	}
	env, err := protocol.NewControlEnvelope(ctrlType, reqID, time.Now().UnixMilli(), payload)
	if err != nil {
		return protocol.ControlAckPayload{}, err
	}
	cCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return ctrlSender(cCtx, env)
}

func writeAgentCommandError(w http.ResponseWriter, ack protocol.ControlAckPayload, sendErr error, fallback string) {
	detail := strings.TrimSpace(ack.Error)
	if detail == "" && sendErr != nil {
		detail = sendErr.Error()
	}
	if detail == "" {
		detail = fallback
	}
	writeJSON(w, http.StatusBadGateway, map[string]any{
		"error": detail,
		"code":  "AGENT_COMMAND_FAILED",
	})
}

func (s *Server) handleListDeviceApps(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	dev, ctrlSender, ok := s.authorizeDeviceControl(w, r, principal, r.PathValue("serial"))
	if !ok {
		return
	}

	rawInc := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("includeSystem")))
	includeSystem := rawInc == "true" || rawInc == "1" || rawInc == "yes"

	ack, err := s.sendDeviceControlCommand(r.Context(), ctrlSender, m2AppsListTimeout, protocol.CtrlAppsList, protocol.AppsListPayload{
		Serial:        dev.Serial,
		IncludeSystem: includeSystem,
	})
	if err != nil || !ack.OK {
		writeAgentCommandError(w, ack, err, "failed to list device packages")
		return
	}

	apps, decErr := protocol.DecodeControlAckData[[]protocol.AppPackageInfo](ack)
	if decErr != nil {
		writeError(w, http.StatusBadGateway, "invalid apps payload returned by agent")
		return
	}
	if apps == nil {
		apps = []protocol.AppPackageInfo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"apps": apps,
	})
}

func (s *Server) handleInstallDeviceApp(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	dev, ctrlSender, ok := s.authorizeDeviceControl(w, r, principal, r.PathValue("serial"))
	if !ok {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxAPKUploadBytes+maxAPKEnvelopeSlack)
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "expected multipart/form-data upload with field 'file'")
		return
	}

	tmpPath, fileName, writtenBytes, streamErr := streamMultipartAppPackageToTemp(mr, dev.EffectivePlatform())
	var transferID string
	defer func() {
		if transferID != "" {
			s.deleteTransfer(transferID)
		}
		if tmpPath != "" {
			_ = os.Remove(tmpPath)
		}
	}()

	if streamErr != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(streamErr, &maxBytesErr) || errors.Is(streamErr, errUploadTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "app package exceeds maximum 512 MiB limit")
			return
		}
		if errors.Is(streamErr, errTempAllocFailed) {
			writeError(w, http.StatusInternalServerError, "failed to allocate temporary upload file")
			return
		}
		writeError(w, http.StatusBadRequest, streamErr.Error())
		return
	}
	if writtenBytes == 0 {
		writeError(w, http.StatusBadRequest, "uploaded app package file must not be empty")
		return
	}

	transferID, err = s.registerTransfer(tmpPath, fileName, apkTransferTTL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to register package transfer token")
		return
	}

	installPayload := protocol.AppInstallPayload{
		Serial:     dev.Serial,
		FileName:   fileName,
		TransferID: transferID,
	}
	if agInfo, hasInfo := s.hub.AgentInfo(dev.AgentID); hasInfo && agInfo.Embedded {
		installPayload.LocalPath = tmpPath
	}

	ack, sendErr := s.sendDeviceControlCommand(r.Context(), ctrlSender, m2AppInstallTimeout, protocol.CtrlAppInstall, installPayload)
	if sendErr != nil || !ack.OK {
		writeAgentCommandError(w, ack, sendErr, "failed to install app package on device")
		return
	}

	if dev.Lease != nil && dev.Lease.SessionID != "" {
		s.hub.TouchLease(dev.Lease.SessionID)
	}
	s.recordAudit(r, principal, "app.install", "device", dev.Serial, fmt.Sprintf("fileName=%s", fileName))

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"fileName": fileName,
	})
}

func (s *Server) handlePushDeviceFile(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	dev, ctrlSender, ok := s.authorizeDeviceControl(w, r, principal, r.PathValue("serial"))
	if !ok {
		return
	}

	platform := dev.EffectivePlatform()
	switch platform {
	case protocol.PlatformAndroid, protocol.PlatformHarmonyOS:
	default:
		writeError(w, http.StatusBadRequest, fmt.Sprintf("direct file push is not supported on platform %q", platform))
		return
	}

	var targetDir string
	if r.URL != nil {
		if rawQueryDir := strings.TrimSpace(r.URL.Query().Get("targetDir")); rawQueryDir != "" {
			cleanedDir, dirErr := validateHTTPPushTargetDir(rawQueryDir)
			if dirErr != nil {
				writeError(w, http.StatusBadRequest, dirErr.Error())
				return
			}
			targetDir = cleanedDir
		}
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxAPKUploadBytes+maxAPKEnvelopeSlack)
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "expected multipart/form-data upload with field 'file'")
		return
	}

	var (
		tmpFile     *os.File
		tmpPath     string
		transferID  string
		safeName    string
		gotFilePart bool
	)
	defer func() {
		if tmpFile != nil {
			_ = tmpFile.Close()
		}
		if transferID != "" {
			s.deleteTransfer(transferID)
		}
		if tmpPath != "" {
			_ = os.Remove(tmpPath)
		}
	}()

	for {
		part, partErr := mr.NextPart()
		if errors.Is(partErr, io.EOF) {
			break
		}
		if partErr != nil {
			var maxBytesErr *http.MaxBytesError
			if errors.As(partErr, &maxBytesErr) {
				writeError(w, http.StatusRequestEntityTooLarge, "uploaded file exceeds maximum 512 MiB limit")
				return
			}
			writeError(w, http.StatusBadRequest, fmt.Sprintf("read multipart upload: %v", partErr))
			return
		}

		switch part.FormName() {
		case "targetDir":
			dirBytes, rErr := io.ReadAll(io.LimitReader(part, 1024))
			_ = part.Close()
			if rErr != nil {
				var maxBytesErr *http.MaxBytesError
				if errors.As(rErr, &maxBytesErr) {
					writeError(w, http.StatusRequestEntityTooLarge, "uploaded file exceeds maximum 512 MiB limit")
					return
				}
				writeError(w, http.StatusBadRequest, "failed to read targetDir field")
				return
			}
			if v := strings.TrimSpace(string(dirBytes)); v != "" {
				cleanedDir, dirErr := validateHTTPPushTargetDir(v)
				if dirErr != nil {
					writeError(w, http.StatusBadRequest, dirErr.Error())
					return
				}
				targetDir = cleanedDir
			}

		case "file":
			if gotFilePart {
				_ = part.Close()
				writeError(w, http.StatusBadRequest, "only one 'file' upload field is supported per request")
				return
			}
			gotFilePart = true
			// Validate & sanitize filename BEFORE allocating temp file or writing any payload bytes to disk.
			cleanedName, nameErr := sanitizeUploadedFileName(part.FileName())
			if nameErr != nil {
				_ = part.Close()
				writeError(w, http.StatusBadRequest, nameErr.Error())
				return
			}
			safeName = cleanedName

			allocated, tErr := os.CreateTemp("", "aerotest-server-filepush-*")
			if tErr != nil {
				_ = part.Close()
				writeError(w, http.StatusInternalServerError, "failed to allocate temporary upload file")
				return
			}
			tmpFile = allocated
			tmpPath = allocated.Name()

			n, copyErr := io.Copy(tmpFile, io.LimitReader(part, maxAPKUploadBytes+1))
			_ = part.Close()
			if copyErr != nil {
				var maxBytesErr *http.MaxBytesError
				if errors.As(copyErr, &maxBytesErr) {
					writeError(w, http.StatusRequestEntityTooLarge, "uploaded file exceeds maximum 512 MiB limit")
					return
				}
				writeError(w, http.StatusBadRequest, fmt.Sprintf("stream uploaded file: %v", copyErr))
				return
			}
			if n > maxAPKUploadBytes {
				writeError(w, http.StatusRequestEntityTooLarge, "uploaded file exceeds maximum 512 MiB limit")
				return
			}

		default:
			_, _ = io.Copy(io.Discard, io.LimitReader(part, 4096))
			_ = part.Close()
		}
	}

	if !gotFilePart || tmpFile == nil {
		writeError(w, http.StatusBadRequest, "multipart field 'file' is required")
		return
	}

	if err := tmpFile.Close(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to finalize uploaded file")
		return
	}

	transferID, err = s.registerTransfer(tmpPath, safeName, apkTransferTTL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to register file transfer token")
		return
	}

	pushPayload := protocol.FilePushPayload{
		Serial:     dev.Serial,
		FileName:   safeName,
		TargetDir:  targetDir,
		TransferID: transferID,
	}
	if agInfo, hasInfo := s.hub.AgentInfo(dev.AgentID); hasInfo && agInfo.Embedded {
		pushPayload.LocalPath = tmpPath
	}

	ack, sendErr := s.sendDeviceControlCommand(r.Context(), ctrlSender, m2FilePushTimeout, protocol.CtrlFilePush, pushPayload)
	if sendErr != nil || !ack.OK {
		writeAgentCommandError(w, ack, sendErr, "failed to push file to device")
		return
	}

	res, decErr := protocol.DecodeControlAckData[protocol.FilePushResult](ack)
	if decErr != nil {
		writeError(w, http.StatusBadGateway, "invalid file push result returned by agent")
		return
	}

	if dev.Lease != nil && dev.Lease.SessionID != "" {
		s.hub.TouchLease(dev.Lease.SessionID)
	}
	s.recordAudit(r, principal, "file.push", "device", dev.Serial, fmt.Sprintf("fileName=%s remotePath=%s size=%d", safeName, res.RemotePath, res.SizeBytes))

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"fileName":   safeName,
		"remotePath": res.RemotePath,
		"sizeBytes":  res.SizeBytes,
	})
}

var (
	errUploadTooLarge  = errors.New("uploaded file exceeds 512 MiB")
	errTempAllocFailed = errors.New("temporary file allocation failed")
	httpPushDirRe      = regexp.MustCompile(`^/[A-Za-z0-9._/-]{1,240}$`)
)

func sanitizeUploadedFileName(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if idx := strings.LastIndexAny(trimmed, `/\`); idx >= 0 {
		trimmed = trimmed[idx+1:]
	}
	trimmed = filepath.Base(trimmed)
	if trimmed == "" || trimmed == "." || trimmed == ".." || trimmed == "/" || trimmed == `\` {
		return "", fmt.Errorf("invalid file name %q", raw)
	}

	var b strings.Builder
	for _, r := range trimmed {
		if r < 0x20 || r == 0x7f || r == '/' || r == '\\' {
			continue
		}
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '.' || r == '_' || r == '-' || r >= 0x80:
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('_')
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" || out == "." || out == ".." {
		return "", fmt.Errorf("invalid file name %q", raw)
	}
	return out, nil
}

func validateHTTPPushTargetDir(raw string) (string, error) {
	d := strings.TrimSpace(raw)
	cleaned := path.Clean(d)
	if !strings.HasPrefix(cleaned, "/") || strings.Contains(d, "..") || !httpPushDirRe.MatchString(cleaned) {
		return "", fmt.Errorf("invalid targetDir %q", raw)
	}
	for _, root := range []string{"/sdcard", "/storage/emulated/0", "/data/local/tmp"} {
		if cleaned == root || strings.HasPrefix(cleaned, root+"/") {
			return cleaned, nil
		}
	}
	return "", fmt.Errorf("invalid targetDir %q: must be under /sdcard or /data/local/tmp", raw)
}

func validateAppPackageExtForPlatform(platform, ext string) error {
	switch platform {
	case protocol.PlatformHarmonyOS:
		if ext == ".hap" || ext == ".hsp" {
			return nil
		}
		return fmt.Errorf("unsupported package extension %q for HarmonyOS device (expected .hap or .hsp)", ext)
	case protocol.PlatformIOS:
		if ext == ".ipa" {
			return nil
		}
		return fmt.Errorf("unsupported package extension %q for iOS device (expected .ipa)", ext)
	default:
		if ext == ".apk" {
			return nil
		}
		return fmt.Errorf("unsupported package extension %q for Android device (expected .apk)", ext)
	}
}

func streamMultipartAppPackageToTemp(mr *multipart.Reader, platform string) (string, string, int64, error) {
	defaultExt := ".apk"
	switch platform {
	case protocol.PlatformHarmonyOS:
		defaultExt = ".hap"
	case protocol.PlatformIOS:
		defaultExt = ".ipa"
	}

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return "", "", 0, errors.New("multipart field 'file' is required")
		}
		if err != nil {
			return "", "", 0, fmt.Errorf("read multipart upload: %w", err)
		}

		if part.FormName() != "file" {
			_, _ = io.Copy(io.Discard, io.LimitReader(part, 4096))
			_ = part.Close()
			continue
		}

		rawName := strings.TrimSpace(part.FileName())
		var fileName string
		if rawName == "" || rawName == "." || rawName == "/" {
			fileName = "upload" + defaultExt
		} else {
			sanitized, sErr := sanitizeUploadedFileName(rawName)
			if sErr != nil {
				_ = part.Close()
				return "", "", 0, sErr
			}
			fileName = sanitized
		}

		ext := strings.ToLower(filepath.Ext(fileName))
		if ext == "" {
			ext = defaultExt
			fileName += ext
		}
		if extErr := validateAppPackageExtForPlatform(platform, ext); extErr != nil {
			_ = part.Close()
			return "", "", 0, extErr
		}

		tmpFile, tErr := os.CreateTemp("", "aerotest-server-upload-*"+ext)
		if tErr != nil {
			_ = part.Close()
			return "", "", 0, fmt.Errorf("%w: %v", errTempAllocFailed, tErr)
		}
		tmpPath := tmpFile.Name()

		limited := io.LimitReader(part, maxAPKUploadBytes+1)
		n, copyErr := io.Copy(tmpFile, limited)
		_ = part.Close()
		closeErr := tmpFile.Close()
		if copyErr != nil {
			_ = os.Remove(tmpPath)
			return "", "", n, fmt.Errorf("stream uploaded app package: %w", copyErr)
		}
		if n > maxAPKUploadBytes {
			_ = os.Remove(tmpPath)
			return "", "", n, errUploadTooLarge
		}
		if closeErr != nil {
			_ = os.Remove(tmpPath)
			return "", "", n, fmt.Errorf("finalize uploaded app package: %w", closeErr)
		}
		return tmpPath, fileName, n, nil
	}
}

func (s *Server) registerTransfer(filePath, fileName string, ttl time.Duration) (string, error) {
	id, err := randomHexID("tr_", 16)
	if err != nil {
		return "", err
	}
	now := time.Now()
	s.transfersMu.Lock()
	for k, v := range s.transfers {
		if now.After(v.expiresAt) {
			delete(s.transfers, k)
		}
	}
	s.transfers[id] = apkTransferEntry{
		filePath:  filePath,
		fileName:  fileName,
		expiresAt: now.Add(ttl),
	}
	s.transfersMu.Unlock()
	return id, nil
}

func (s *Server) consumeTransfer(transferID string) (apkTransferEntry, bool) {
	transferID = strings.TrimSpace(transferID)
	if transferID == "" {
		return apkTransferEntry{}, false
	}
	now := time.Now()
	s.transfersMu.Lock()
	defer s.transfersMu.Unlock()

	entry, ok := s.transfers[transferID]
	if !ok {
		return apkTransferEntry{}, false
	}
	// Strictly single-use: delete immediately on first lookup.
	delete(s.transfers, transferID)
	if now.After(entry.expiresAt) {
		return apkTransferEntry{}, false
	}
	return entry, true
}

func (s *Server) deleteTransfer(transferID string) {
	s.transfersMu.Lock()
	delete(s.transfers, strings.TrimSpace(transferID))
	s.transfersMu.Unlock()
}

func (s *Server) handleAgentDownloadTransfer(w http.ResponseWriter, r *http.Request) {
	if !s.requireAgentToken(w, r) {
		return
	}
	transferID := strings.TrimSpace(r.PathValue("transferId"))
	entry, ok := s.consumeTransfer(transferID)
	if !ok {
		writeError(w, http.StatusNotFound, "transfer not found or expired")
		return
	}

	f, err := os.Open(entry.filePath)
	if err != nil {
		writeError(w, http.StatusNotFound, "transfer artifact unavailable")
		return
	}
	defer f.Close()

	contentType := "application/octet-stream"
	if strings.EqualFold(filepath.Ext(entry.fileName), ".apk") {
		contentType = "application/vnd.android.package-archive"
	}
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, f)
}

func (s *Server) handleLaunchDeviceApp(w http.ResponseWriter, r *http.Request) {
	s.handleDevicePackageAction(w, r, protocol.CtrlAppLaunch)
}

func (s *Server) handleStopDeviceApp(w http.ResponseWriter, r *http.Request) {
	s.handleDevicePackageAction(w, r, protocol.CtrlAppStop)
}

func (s *Server) handleUninstallDeviceApp(w http.ResponseWriter, r *http.Request) {
	s.handleDevicePackageAction(w, r, protocol.CtrlAppUninstall)
}

func (s *Server) handleDevicePackageAction(w http.ResponseWriter, r *http.Request, ctrlType protocol.ControlType) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	pkg := strings.TrimSpace(r.PathValue("pkg"))
	if err := protocol.ValidatePackageName(pkg); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	dev, ctrlSender, ok := s.authorizeDeviceControl(w, r, principal, r.PathValue("serial"))
	if !ok {
		return
	}

	ack, err := s.sendDeviceControlCommand(r.Context(), ctrlSender, m2AppActionTimeout, ctrlType, protocol.AppPackagePayload{
		Serial:      dev.Serial,
		PackageName: pkg,
	})
	if err != nil || !ack.OK {
		writeAgentCommandError(w, ack, err, "device package command failed")
		return
	}
	if ctrlType == protocol.CtrlAppUninstall {
		s.recordAudit(r, principal, "app.uninstall", "device", dev.Serial, fmt.Sprintf("packageName=%s", pkg))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"packageName": pkg,
	})
}

func (s *Server) handleGetDeviceUIHierarchy(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	dev, ctrlSender, ok := s.authorizeDeviceControl(w, r, principal, r.PathValue("serial"))
	if !ok {
		return
	}

	ack, err := s.sendDeviceControlCommand(r.Context(), ctrlSender, m2UIDumpTimeout, protocol.CtrlUIDump, protocol.UIDumpPayload{
		Serial: dev.Serial,
	})
	if err != nil || !ack.OK {
		writeAgentCommandError(w, ack, err, "failed to dump device UI hierarchy")
		return
	}

	result, decErr := protocol.DecodeControlAckData[protocol.UIHierarchyResult](ack)
	if decErr != nil {
		writeError(w, http.StatusBadGateway, "invalid UI hierarchy payload returned by agent")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleClearDeviceLogcat(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	dev, ctrlSender, ok := s.authorizeDeviceControl(w, r, principal, r.PathValue("serial"))
	if !ok {
		return
	}

	ack, err := s.sendDeviceControlCommand(r.Context(), ctrlSender, m2LogcatClearTimeout, protocol.CtrlLogcatClear, protocol.LogcatClearPayload{
		Serial: dev.Serial,
	})
	if err != nil || !ack.OK {
		writeAgentCommandError(w, ack, err, "failed to clear device logcat")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeviceLogcatWS(w http.ResponseWriter, r *http.Request) {
	rawFilterSpec := r.URL.Query().Get("filterSpec")
	tokens, err := protocol.ValidateLogcatFilterSpec(rawFilterSpec)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	normalizedSpec := strings.Join(tokens, " ")
	s.serveDeviceRawStreamWS(w, r, "raw_logcat_", func(streamID, serial string) (protocol.ControlType, any) {
		return protocol.CtrlLogcatStart, protocol.LogcatStartPayload{
			StreamID:   streamID,
			Serial:     serial,
			FilterSpec: normalizedSpec,
		}
	})
}

func (s *Server) handleDeviceShellWS(w http.ResponseWriter, r *http.Request) {
	s.serveDeviceRawStreamWS(w, r, "raw_shell_", func(streamID, serial string) (protocol.ControlType, any) {
		return protocol.CtrlShellStart, protocol.ShellStartPayload{
			StreamID: streamID,
			Serial:   serial,
		}
	})
}

func (s *Server) serveDeviceRawStreamWS(
	w http.ResponseWriter,
	r *http.Request,
	streamPrefix string,
	buildStart func(streamID, serial string) (protocol.ControlType, any),
) {
	principal, ok := s.authenticateViewerWS(w, r)
	if !ok {
		return
	}
	dev, ctrlSender, ok := s.authorizeDeviceControl(w, r, principal, r.PathValue("serial"))
	if !ok {
		return
	}

	streamID, err := randomHexID(streamPrefix, 10)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to allocate stream identifier")
		return
	}

	var touchFn func()
	if dev.Lease != nil && dev.Lease.SessionID != "" {
		sessID := dev.Lease.SessionID
		touchFn = func() {
			s.hub.TouchLease(sessID)
		}
	}

	rawSess := s.relay.GetOrCreateRawStreamWithOptions(streamID, relay.RawStreamOptions{
		Serial:      dev.Serial,
		OwnerUserID: principal.UserID,
		OnActivity:  touchFn,
	})

	ctrlType, startPayload := buildStart(streamID, dev.Serial)
	ack, sendErr := s.sendDeviceControlCommand(r.Context(), ctrlSender, m2StreamStartTimeout, ctrlType, startPayload)
	if sendErr != nil || !ack.OK {
		s.relay.CloseRawStream(streamID)
		writeAgentCommandError(w, ack, sendErr, "failed to start device stream")
		return
	}
	if streamPrefix == "raw_shell_" {
		s.recordAudit(r, principal, "shell.open", "device", dev.Serial, fmt.Sprintf("streamId=%s", streamID))
	}

	wsCtx, leaveWS, wsOK := s.enterWS(r.Context())
	if !wsOK {
		s.relay.CloseRawStream(streamID)
		s.stopAgentRawStream(ctrlSender, streamID)
		writeError(w, http.StatusServiceUnavailable, "server is shutting down")
		return
	}
	defer leaveWS()

	defer func() {
		s.relay.CloseRawStream(streamID)
		s.stopAgentRawStream(ctrlSender, streamID)
	}()

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}

	viewerPipe := relay.NewRawWSStreamPipe(streamID, conn, s.wsPingInterval)
	defer viewerPipe.Close()

	_ = rawSess.ServeViewer(wsCtx, viewerPipe)
}

func (s *Server) stopAgentRawStream(ctrlSender hub.ControlSender, streamID string) {
	if ctrlSender == nil || strings.TrimSpace(streamID) == "" {
		return
	}
	reqID, _ := randomHexID("req_", 8)
	stopEnv, err := protocol.NewControlEnvelope(
		protocol.CtrlStreamStop,
		reqID,
		time.Now().UnixMilli(),
		protocol.StreamStopPayload{StreamID: streamID},
	)
	if err != nil {
		return
	}
	stopCtx, cancel := context.WithTimeout(s.shutdownCtx, DefaultAgentStopTimeout)
	defer cancel()
	_, _ = ctrlSender(stopCtx, stopEnv)
}
