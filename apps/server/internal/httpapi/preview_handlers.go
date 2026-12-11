package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/ee"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	previewCacheTTL             = 12 * time.Second
	previewCaptureTimeout       = 8 * time.Second
	maxPreviewUploadBytes       = 2 << 20 // 2 MiB
	maxPreviewCacheEntries      = 512
	maxPreviewDecodeImageDim    = 8192
	maxPreviewDecodeImagePixels = 33_554_432 // 32 MiP decompression-bomb ceiling
	previewThumbnailMaxHeight   = 480
	previewThumbnailMaxWidth    = 854
	previewThumbnailJPEGQuality = 72
)

type previewCacheKey struct {
	workspaceID string
	serial      string
}

type previewCacheEntry struct {
	data        []byte
	contentType string
	capturedAt  int64
}

type previewInflight struct {
	done  chan struct{}
	entry previewCacheEntry
	err   error
}

type devicePreviewCache struct {
	mu       sync.Mutex
	entries  map[previewCacheKey]previewCacheEntry
	inflight map[previewCacheKey]*previewInflight
}

func newDevicePreviewCache() *devicePreviewCache {
	return &devicePreviewCache{
		entries:  make(map[previewCacheKey]previewCacheEntry),
		inflight: make(map[previewCacheKey]*previewInflight),
	}
}

func normalizePreviewKey(workspaceID, serial string) previewCacheKey {
	ws := strings.TrimSpace(workspaceID)
	if ws == "" {
		ws = protocol.DefaultWorkspaceID
	}
	return previewCacheKey{
		workspaceID: ws,
		serial:      strings.TrimSpace(serial),
	}
}

func (c *devicePreviewCache) get(workspaceID, serial string, nowMs int64, ttl time.Duration) (previewCacheEntry, bool, bool) {
	if c == nil {
		return previewCacheEntry{}, false, false
	}
	key := normalizePreviewKey(workspaceID, serial)
	c.mu.Lock()
	entry, exists := c.entries[key]
	c.mu.Unlock()
	if !exists || len(entry.data) == 0 {
		return previewCacheEntry{}, false, false
	}
	fresh := (nowMs - entry.capturedAt) < ttl.Milliseconds()
	return previewCacheEntry{
		data:        bytes.Clone(entry.data),
		contentType: entry.contentType,
		capturedAt:  entry.capturedAt,
	}, fresh, true
}

func (c *devicePreviewCache) put(workspaceID, serial string, data []byte, contentType string, capturedAt int64) previewCacheEntry {
	if contentType == "" {
		contentType = "image/jpeg"
	}
	stored := previewCacheEntry{
		data:        bytes.Clone(data),
		contentType: contentType,
		capturedAt:  capturedAt,
	}
	if c != nil {
		key := normalizePreviewKey(workspaceID, serial)
		c.mu.Lock()
		if _, exists := c.entries[key]; !exists && len(c.entries) >= maxPreviewCacheEntries {
			c.evictExpiredOrOldestLocked(capturedAt)
		}
		c.entries[key] = stored
		c.mu.Unlock()
	}
	return previewCacheEntry{
		data:        bytes.Clone(stored.data),
		contentType: stored.contentType,
		capturedAt:  stored.capturedAt,
	}
}

func (c *devicePreviewCache) evictExpiredOrOldestLocked(nowMs int64) {
	ttlMs := previewCacheTTL.Milliseconds()
	for k, v := range c.entries {
		if (nowMs - v.capturedAt) >= ttlMs {
			delete(c.entries, k)
		}
	}
	for len(c.entries) >= maxPreviewCacheEntries {
		var (
			oldestKey previewCacheKey
			oldestAt  int64
			hasOldest bool
		)
		for k, v := range c.entries {
			if !hasOldest || v.capturedAt < oldestAt {
				oldestKey = k
				oldestAt = v.capturedAt
				hasOldest = true
			}
		}
		if !hasOldest {
			break
		}
		delete(c.entries, oldestKey)
	}
}

// StoreDevicePreview updates the in-memory Device Hub screen preview cache (used by POST /preview and MCP screenshot).
func (s *Server) StoreDevicePreview(workspaceID, serial string, rawImageBytes []byte) (previewCacheEntry, error) {
	jpegBytes, contentType, err := compactPreviewImageBytes(rawImageBytes)
	if err != nil {
		return previewCacheEntry{}, err
	}
	nowMs := time.Now().UnixMilli()
	return s.previews.put(workspaceID, serial, jpegBytes, contentType, nowMs), nil
}

func (s *Server) handleGetDevicePreview(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	serial := strings.TrimSpace(r.PathValue("serial"))
	if serial == "" {
		writeError(w, http.StatusBadRequest, "device serial is required")
		return
	}

	dev, exists := s.hub.GetDevice(principal.WorkspaceID, serial)
	if !exists {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}

	rawRefresh := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("refresh")))
	refresh := rawRefresh == "1" || rawRefresh == "true" || rawRefresh == "yes"
	nowMs := time.Now().UnixMilli()

	cached, fresh, hasCached := s.previews.get(dev.WorkspaceID, dev.Serial, nowMs, previewCacheTTL)

	// Offline device: return last-known cached frame marked X-Preview-Stale: true when !refresh, else 404.
	if dev.State == protocol.DeviceStateOffline {
		if !refresh && hasCached {
			writePreviewBinaryResponse(w, cached, true)
			return
		}
		writeError(w, http.StatusNotFound, "device is offline and no cached preview is available")
		return
	}

	// 1. Fresh in-memory preview cache hit (< 12s TTL)
	if !refresh && hasCached && fresh {
		writePreviewBinaryResponse(w, cached, false)
		return
	}

	// 2. Zero-overhead active RelaySession MJPEG/JPEG frame reuse
	if entry, ok := s.tryCapturePreviewFromRelay(dev, nowMs); ok {
		writePreviewBinaryResponse(w, entry, false)
		return
	}

	// 3. Online (IDLE or BUSY) device: singleflight non-blocking screenshot capture (does not disturb any active lease)
	entry, err := s.captureOnlineDevicePreviewSingleflight(r.Context(), dev, refresh)
	if err != nil {
		if !refresh && hasCached {
			writePreviewBinaryResponse(w, cached, true)
			return
		}
		if errors.Is(err, context.Canceled) {
			return
		}
		writeError(w, http.StatusBadGateway, "failed to capture device preview: "+err.Error())
		return
	}
	writePreviewBinaryResponse(w, entry, false)
}

func (s *Server) tryCapturePreviewFromRelay(dev protocol.DeviceSnapshot, nowMs int64) (previewCacheEntry, bool) {
	if dev.State == protocol.DeviceStateOffline || dev.Lease == nil || strings.TrimSpace(dev.Lease.SessionID) == "" {
		return previewCacheEntry{}, false
	}
	relaySess, ok := s.relay.GetSession(dev.Lease.SessionID)
	if !ok || relaySess == nil {
		return previewCacheEntry{}, false
	}
	rawJPEG := relaySess.LatestJPEGFrame()
	if len(rawJPEG) == 0 {
		return previewCacheEntry{}, false
	}
	compacted, contentType, err := compactPreviewImageBytes(rawJPEG)
	if err != nil {
		return previewCacheEntry{}, false
	}
	entry := s.previews.put(dev.WorkspaceID, dev.Serial, compacted, contentType, nowMs)
	return entry, true
}

func (s *Server) captureOnlineDevicePreviewSingleflight(
	reqCtx context.Context,
	dev protocol.DeviceSnapshot,
	refresh bool,
) (previewCacheEntry, error) {
	key := normalizePreviewKey(dev.WorkspaceID, dev.Serial)

	s.previews.mu.Lock()
	if call, active := s.previews.inflight[key]; active {
		s.previews.mu.Unlock()
		select {
		case <-call.done:
			return call.entry, call.err
		case <-reqCtx.Done():
			return previewCacheEntry{}, reqCtx.Err()
		}
	}
	if !refresh {
		nowMs := time.Now().UnixMilli()
		if cur, ok := s.previews.entries[key]; ok && len(cur.data) > 0 && (nowMs-cur.capturedAt) < previewCacheTTL.Milliseconds() {
			cp := previewCacheEntry{
				data:        bytes.Clone(cur.data),
				contentType: cur.contentType,
				capturedAt:  cur.capturedAt,
			}
			s.previews.mu.Unlock()
			return cp, nil
		}
	}
	call := &previewInflight{done: make(chan struct{})}
	s.previews.inflight[key] = call
	s.previews.mu.Unlock()

	finishCall := func(entry previewCacheEntry, err error) {
		call.entry = entry
		call.err = err
		s.previews.mu.Lock()
		delete(s.previews.inflight, key)
		close(call.done)
		s.previews.mu.Unlock()
	}

	s.wsMu.Lock()
	if s.closing {
		s.wsMu.Unlock()
		finishCall(previewCacheEntry{}, errors.New("server is shutting down"))
		return previewCacheEntry{}, errors.New("server is shutting down")
	}
	s.wsWG.Add(1)
	s.wsMu.Unlock()

	go func() {
		defer s.wsWG.Done()
		entry, err := s.executeDevicePreviewCapture(dev)
		finishCall(entry, err)
	}()

	select {
	case <-call.done:
		return call.entry, call.err
	case <-reqCtx.Done():
		return previewCacheEntry{}, reqCtx.Err()
	}
}

func (s *Server) executeDevicePreviewCapture(dev protocol.DeviceSnapshot) (previewCacheEntry, error) {
	nowMs := time.Now().UnixMilli()
	if entry, ok := s.tryCapturePreviewFromRelay(dev, nowMs); ok {
		return entry, nil
	}

	ctrlSender, ok := s.hub.AgentControlSender(dev.AgentID)
	if !ok || ctrlSender == nil {
		return previewCacheEntry{}, errors.New("device agent is offline")
	}

	ack, err := s.sendDeviceControlCommand(
		s.shutdownCtx,
		ctrlSender,
		previewCaptureTimeout,
		protocol.CtrlAutomationAction,
		protocol.AutomationActionPayload{
			Serial: dev.Serial,
			Action: protocol.AutomationActionScreenshot,
		},
	)
	if err != nil {
		return previewCacheEntry{}, err
	}
	if !ack.OK {
		msg := strings.TrimSpace(ack.Error)
		if msg == "" {
			msg = "agent screenshot capture failed"
		}
		return previewCacheEntry{}, errors.New(msg)
	}

	res, decErr := protocol.DecodeControlAckData[protocol.AutomationActionResult](ack)
	if decErr != nil {
		return previewCacheEntry{}, fmt.Errorf("decode screenshot payload: %w", decErr)
	}
	rawBytes, b64Err := decodeCleanBase64(res.ScreenshotBase64)
	if b64Err != nil || len(rawBytes) == 0 {
		return previewCacheEntry{}, errors.New("empty or invalid base64 screenshot from agent")
	}

	compacted, contentType, imgErr := compactPreviewImageBytes(rawBytes)
	if imgErr != nil {
		return previewCacheEntry{}, imgErr
	}
	capturedAt := time.Now().UnixMilli()
	return s.previews.put(dev.WorkspaceID, dev.Serial, compacted, contentType, capturedAt), nil
}

func (s *Server) handlePostDevicePreview(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	serial := strings.TrimSpace(r.PathValue("serial"))
	if serial == "" {
		writeError(w, http.StatusBadRequest, "device serial is required")
		return
	}

	dev, exists := s.hub.GetDevice(principal.WorkspaceID, serial)
	if !exists {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if !s.checkDeviceBorrowAllowedHTTP(w, r.Context(), principal, dev.Serial) {
		return
	}
	if dev.State == protocol.DeviceStateOffline {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "device is offline",
			"code":  "DEVICE_OFFLINE",
		})
		return
	}

	// Only lease owner or workspace/system admin may upload canvas preview snapshots while device is BUSY.
	if dev.State == protocol.DeviceStateBusy {
		isOwner := dev.Lease != nil && principal.UserID != "" && dev.Lease.OwnerUserID == principal.UserID
		isAdmin := ee.IsWorkspaceAdminRole(principal.Role)
		if !isOwner && !isAdmin {
			writeError(w, http.StatusForbidden, "forbidden: device is currently leased by another user")
			return
		}
	}

	if r.Body == nil {
		writeError(w, http.StatusBadRequest, "image body is required")
		return
	}
	limited := http.MaxBytesReader(w, r.Body, maxPreviewUploadBytes)
	rawBytes, err := io.ReadAll(limited)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "preview image exceeds maximum 2 MiB limit")
			return
		}
		writeError(w, http.StatusBadRequest, "failed to read preview image payload")
		return
	}
	if len(rawBytes) == 0 {
		writeError(w, http.StatusBadRequest, "preview image body must not be empty")
		return
	}

	if !isJPEGBytes(rawBytes) && !isPNGBytes(rawBytes) {
		writeError(w, http.StatusBadRequest, "unsupported preview format: expected image/jpeg or image/png")
		return
	}

	compacted, contentType, imgErr := compactPreviewImageBytes(rawBytes)
	if imgErr != nil {
		writeError(w, http.StatusBadRequest, "invalid image payload: "+imgErr.Error())
		return
	}

	nowMs := time.Now().UnixMilli()
	entry := s.previews.put(dev.WorkspaceID, dev.Serial, compacted, contentType, nowMs)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"serial":      dev.Serial,
		"contentType": entry.contentType,
		"capturedAt":  entry.capturedAt,
		"sizeBytes":   len(entry.data),
	})
}

func writePreviewBinaryResponse(w http.ResponseWriter, entry previewCacheEntry, stale bool) {
	ct := entry.contentType
	if ct == "" {
		ct = "image/jpeg"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Preview-Captured-At", strconv.FormatInt(entry.capturedAt, 10))
	if stale {
		w.Header().Set("X-Preview-Stale", "true")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(entry.data)
}

func decodeCleanBase64(b64 string) ([]byte, error) {
	cleaned := strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, strings.TrimSpace(b64))
	if cleaned == "" {
		return nil, errors.New("empty base64 string")
	}
	return base64.StdEncoding.DecodeString(cleaned)
}

func isJPEGBytes(b []byte) bool {
	return len(b) >= 3 && b[0] == 0xff && b[1] == 0xd8 && b[2] == 0xff
}

func isPNGBytes(b []byte) bool {
	return bytes.HasPrefix(b, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) ||
		bytes.HasPrefix(b, []byte{0x89, 'P', 'N', 'G', '\r', '\r', '\n'})
}

// compactPreviewImageBytes decodes raw PNG/JPEG bytes and downscales/re-encodes into a compact JPEG
// (max height 480px, max width 854px, quality 72) using 100% pure-Go stdlib image packages.
func compactPreviewImageBytes(raw []byte) ([]byte, string, error) {
	if bytes.HasPrefix(raw, []byte{0x89, 'P', 'N', 'G', '\r', '\r', '\n'}) {
		raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	}

	cfg, _, cfgErr := image.DecodeConfig(bytes.NewReader(raw))
	if cfgErr != nil {
		return nil, "", fmt.Errorf("decode image header: %w", cfgErr)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > maxPreviewDecodeImageDim || cfg.Height > maxPreviewDecodeImageDim ||
		int64(cfg.Width)*int64(cfg.Height) > maxPreviewDecodeImagePixels {
		return nil, "", fmt.Errorf("image dimensions %dx%d exceed safety limits", cfg.Width, cfg.Height)
	}

	// Fast path: if already a compact JPEG within thumbnail dimensions and <= 64 KiB, keep as-is without re-encoding loss.
	if isJPEGBytes(raw) && len(raw) <= 64*1024 &&
		cfg.Height <= previewThumbnailMaxHeight && cfg.Width <= previewThumbnailMaxWidth {
		return bytes.Clone(raw), "image/jpeg", nil
	}

	srcImg, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, "", fmt.Errorf("decode image: %w", err)
	}

	resized := resizeImageToFit(srcImg, previewThumbnailMaxWidth, previewThumbnailMaxHeight)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, resized, &jpeg.Options{Quality: previewThumbnailJPEGQuality}); err != nil {
		return nil, "", fmt.Errorf("encode preview jpeg: %w", err)
	}
	return out.Bytes(), "image/jpeg", nil
}

// resizeImageToFit downscales src proportionally so width <= maxWidth and height <= maxHeight using bilinear sampling.
func resizeImageToFit(src image.Image, maxWidth, maxHeight int) image.Image {
	b := src.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW <= 0 || srcH <= 0 {
		return src
	}

	scale := 1.0
	if maxHeight > 0 && float64(srcH)*scale > float64(maxHeight) {
		scale = float64(maxHeight) / float64(srcH)
	}
	if maxWidth > 0 && float64(srcW)*scale > float64(maxWidth) {
		scale = float64(maxWidth) / float64(srcW)
	}
	if scale >= 0.999 {
		return src
	}

	dstW := int(math.Round(float64(srcW) * scale))
	dstH := int(math.Round(float64(srcH) * scale))
	if dstW < 1 {
		dstW = 1
	}
	if dstH < 1 {
		dstH = 1
	}

	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	xRatio := float64(srcW) / float64(dstW)
	yRatio := float64(srcH) / float64(dstH)
	minX, minY := b.Min.X, b.Min.Y

	for dy := 0; dy < dstH; dy++ {
		sy := (float64(dy)+0.5)*yRatio - 0.5
		y0 := int(math.Floor(sy))
		fy := sy - float64(y0)
		y1 := y0 + 1
		if y0 < 0 {
			y0, fy = 0, 0
		}
		if y1 >= srcH {
			y1 = srcH - 1
		}

		for dx := 0; dx < dstW; dx++ {
			sx := (float64(dx)+0.5)*xRatio - 0.5
			x0 := int(math.Floor(sx))
			fx := sx - float64(x0)
			x1 := x0 + 1
			if x0 < 0 {
				x0, fx = 0, 0
			}
			if x1 >= srcW {
				x1 = srcW - 1
			}

			r00, g00, b00, a00 := src.At(minX+x0, minY+y0).RGBA()
			r10, g10, b10, a10 := src.At(minX+x1, minY+y0).RGBA()
			r01, g01, b01, a01 := src.At(minX+x0, minY+y1).RGBA()
			r11, g11, b11, a11 := src.At(minX+x1, minY+y1).RGBA()

			w00 := (1 - fx) * (1 - fy)
			w10 := fx * (1 - fy)
			w01 := (1 - fx) * fy
			w11 := fx * fy

			r8 := uint8((float64(r00)*w00 + float64(r10)*w10 + float64(r01)*w01 + float64(r11)*w11 + 128) / 257)
			g8 := uint8((float64(g00)*w00 + float64(g10)*w10 + float64(g01)*w01 + float64(g11)*w11 + 128) / 257)
			b8 := uint8((float64(b00)*w00 + float64(b10)*w10 + float64(b01)*w01 + float64(b11)*w11 + 128) / 257)
			a8 := uint8((float64(a00)*w00 + float64(a10)*w10 + float64(a01)*w01 + float64(a11)*w11 + 128) / 257)

			dst.SetRGBA(dx, dy, color.RGBA{R: r8, G: g8, B: b8, A: a8})
		}
	}
	return dst
}
