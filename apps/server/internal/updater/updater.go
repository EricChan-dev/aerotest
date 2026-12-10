package updater

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	maxManifestBytes       = 4 << 20   // 4 MiB
	maxUpdateArtifactBytes = 256 << 20 // 256 MiB
	downloadChunkBytes     = 16 * 1024
)

var (
	sha256HexPattern  = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)
	safeVersionChars  = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)
	ErrNoFeedURL      = errors.New("updater: AEROTEST_UPDATE_FEED_URL is not configured")
	ErrItemNotFound   = errors.New("updater: requested component not found in update manifest")
	ErrSHA256Mismatch = errors.New("updater: downloaded artifact SHA-256 mismatch")
)

// Config configures the SHA-256 verified hot-update Manager.
type Config struct {
	HomeDir        string
	FeedURL        string
	HTTPClient     *http.Client
	OnStatusChange func(protocol.UpdateStatus)
}

// ApplyRequest specifies which component update to download, SHA-256 verify, and install/stage.
type ApplyRequest struct {
	Component   string `json:"component"`
	Version     string `json:"version,omitempty"`
	DownloadURL string `json:"downloadUrl,omitempty"`
	SHA256      string `json:"sha256,omitempty"`
}

// Manager coordinates checking AEROTEST_UPDATE_FEED_URL, streaming downloads with live ProgressPct,
// SHA-256 cryptographic verification, and atomic installation into plugins/ or updates/.
type Manager struct {
	cfg Config

	opMu sync.Mutex

	mu     sync.RWMutex
	status protocol.UpdateStatus
	items  []protocol.UpdateManifestItem
}

// NewManager initializes a hot-update Manager in the "idle" state.
func NewManager(cfg Config) *Manager {
	return &Manager{
		cfg: cfg,
		status: protocol.UpdateStatus{
			State:       protocol.UpdateStateIdle,
			ProgressPct: 0,
			UpdatedAt:   time.Now().UnixMilli(),
		},
	}
}

// Status returns a thread-safe snapshot of the current UpdateStatus.
func (m *Manager) Status() protocol.UpdateStatus {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.status
}

func (m *Manager) setStatus(state, component, version string, pct int, msg string) protocol.UpdateStatus {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	st := protocol.UpdateStatus{
		State:       state,
		Component:   component,
		Version:     version,
		ProgressPct: pct,
		Message:     msg,
		UpdatedAt:   time.Now().UnixMilli(),
	}
	m.mu.Lock()
	m.status = st
	m.mu.Unlock()

	if m.cfg.OnStatusChange != nil {
		m.cfg.OnStatusChange(st)
	}
	return st
}

func (m *Manager) httpClient() *http.Client {
	if m.cfg.HTTPClient != nil {
		return m.cfg.HTTPClient
	}
	return &http.Client{Timeout: 2 * time.Minute}
}

func (m *Manager) resolveFeedURL() string {
	if explicit := strings.TrimSpace(m.cfg.FeedURL); explicit != "" {
		return explicit
	}
	return strings.TrimSpace(os.Getenv("AEROTEST_UPDATE_FEED_URL"))
}

func (m *Manager) resolveHomeDir() (string, error) {
	if explicit := strings.TrimSpace(m.cfg.HomeDir); explicit != "" {
		return explicit, nil
	}
	if envHome := strings.TrimSpace(os.Getenv("AEROTEST_HOME")); envHome != "" {
		return envHome, nil
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("updater: resolve home directory: %w", err)
	}
	return filepath.Join(userHome, ".aerotest"), nil
}

// Check fetches and validates the JSON update manifest from AEROTEST_UPDATE_FEED_URL.
func (m *Manager) Check(ctx context.Context) ([]protocol.UpdateManifestItem, protocol.UpdateStatus, error) {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	return m.checkLocked(ctx)
}

func (m *Manager) checkLocked(ctx context.Context) ([]protocol.UpdateManifestItem, protocol.UpdateStatus, error) {
	feedURL := m.resolveFeedURL()
	if feedURL == "" {
		st := m.setStatus(protocol.UpdateStateIdle, "", "", 0, ErrNoFeedURL.Error())
		return []protocol.UpdateManifestItem{}, st, ErrNoFeedURL
	}

	m.setStatus(protocol.UpdateStateChecking, "", "", 0, "checking update manifest")

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL, nil)
	if err != nil {
		st := m.setStatus(protocol.UpdateStateFailed, "", "", 0, err.Error())
		return nil, st, err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := m.httpClient().Do(req)
	if err != nil {
		st := m.setStatus(protocol.UpdateStateFailed, "", "", 0, err.Error())
		return nil, st, fmt.Errorf("updater: fetch manifest: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("updater: manifest feed returned HTTP %d", resp.StatusCode)
		st := m.setStatus(protocol.UpdateStateFailed, "", "", 0, err.Error())
		return nil, st, err
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxManifestBytes+1))
	if err != nil {
		st := m.setStatus(protocol.UpdateStateFailed, "", "", 0, err.Error())
		return nil, st, fmt.Errorf("updater: read manifest: %w", err)
	}
	if len(raw) > maxManifestBytes {
		err := errors.New("updater: manifest exceeds 4 MiB limit")
		st := m.setStatus(protocol.UpdateStateFailed, "", "", 0, err.Error())
		return nil, st, err
	}

	items, err := parseManifestJSON(raw)
	if err != nil {
		st := m.setStatus(protocol.UpdateStateFailed, "", "", 0, err.Error())
		return nil, st, err
	}

	m.mu.Lock()
	m.items = items
	m.mu.Unlock()

	st := m.setStatus(protocol.UpdateStateIdle, "", "", 0, fmt.Sprintf("found %d update item(s)", len(items)))
	return items, st, nil
}

func parseManifestJSON(raw []byte) ([]protocol.UpdateManifestItem, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return []protocol.UpdateManifestItem{}, nil
	}

	var items []protocol.UpdateManifestItem
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &items); err != nil {
			return nil, fmt.Errorf("updater: decode manifest array: %w", err)
		}
	} else {
		var wrapper struct {
			Items   []protocol.UpdateManifestItem `json:"items"`
			Updates []protocol.UpdateManifestItem `json:"updates"`
		}
		if err := json.Unmarshal(trimmed, &wrapper); err != nil {
			return nil, fmt.Errorf("updater: decode manifest object: %w", err)
		}
		if len(wrapper.Items) > 0 {
			items = wrapper.Items
		} else {
			items = wrapper.Updates
		}
	}
	if items == nil {
		items = []protocol.UpdateManifestItem{}
	}
	return items, nil
}

// Apply downloads the requested component artifact with live ProgressPct (0..100), verifies its SHA-256 digest
// (deleting the temp file immediately on mismatch), and atomically installs or stages it.
func (m *Manager) Apply(ctx context.Context, req ApplyRequest) (protocol.UpdateStatus, error) {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	item, err := m.resolveTargetItemLocked(ctx, req)
	if err != nil {
		st := m.setStatus(protocol.UpdateStateFailed, strings.TrimSpace(req.Component), strings.TrimSpace(req.Version), 0, err.Error())
		return st, err
	}

	if err := validateManifestItem(item); err != nil {
		st := m.setStatus(protocol.UpdateStateFailed, item.Component, item.Version, 0, err.Error())
		return st, err
	}

	homeDir, err := m.resolveHomeDir()
	if err != nil {
		st := m.setStatus(protocol.UpdateStateFailed, item.Component, item.Version, 0, err.Error())
		return st, err
	}

	targetPath, err := resolveInstallTargetPath(homeDir, item)
	if err != nil {
		st := m.setStatus(protocol.UpdateStateFailed, item.Component, item.Version, 0, err.Error())
		return st, err
	}
	targetDir := filepath.Dir(targetPath)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		st := m.setStatus(protocol.UpdateStateFailed, item.Component, item.Version, 0, err.Error())
		return st, fmt.Errorf("updater: create target directory: %w", err)
	}

	m.setStatus(protocol.UpdateStateDownloading, item.Component, item.Version, 0, "downloading update artifact")

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, item.DownloadURL, nil)
	if err != nil {
		st := m.setStatus(protocol.UpdateStateFailed, item.Component, item.Version, 0, err.Error())
		return st, err
	}

	resp, err := m.httpClient().Do(httpReq)
	if err != nil {
		st := m.setStatus(protocol.UpdateStateFailed, item.Component, item.Version, 0, err.Error())
		return st, fmt.Errorf("updater: download %s: %w", item.Component, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("updater: artifact download returned HTTP %d", resp.StatusCode)
		st := m.setStatus(protocol.UpdateStateFailed, item.Component, item.Version, 0, err.Error())
		return st, err
	}

	tmpFile, err := os.CreateTemp(targetDir, ".aerotest-update-*.tmp")
	if err != nil {
		st := m.setStatus(protocol.UpdateStateFailed, item.Component, item.Version, 0, err.Error())
		return st, fmt.Errorf("updater: create staging temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	committed := false
	defer func() {
		_ = tmpFile.Close()
		if !committed {
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	totalLen := resp.ContentLength
	var written int64
	lastPct := -1
	buf := make([]byte, downloadChunkBytes)

	for {
		n, rErr := resp.Body.Read(buf)
		if n > 0 {
			written += int64(n)
			if written > maxUpdateArtifactBytes {
				_ = tmpFile.Close()
				_ = os.Remove(tmpPath)
				err := fmt.Errorf("updater: artifact exceeds maximum %d bytes", maxUpdateArtifactBytes)
				st := m.setStatus(protocol.UpdateStateFailed, item.Component, item.Version, 0, err.Error())
				return st, err
			}
			chunk := buf[:n]
			if _, wErr := tmpFile.Write(chunk); wErr != nil {
				_ = tmpFile.Close()
				_ = os.Remove(tmpPath)
				st := m.setStatus(protocol.UpdateStateFailed, item.Component, item.Version, 0, wErr.Error())
				return st, fmt.Errorf("updater: write staging file: %w", wErr)
			}
			_, _ = hasher.Write(chunk)

			pct := 50
			if totalLen > 0 {
				pct = int((written * 100) / totalLen)
				if pct > 99 && rErr == nil {
					pct = 99
				}
			}
			if pct != lastPct {
				lastPct = pct
				m.setStatus(protocol.UpdateStateDownloading, item.Component, item.Version, pct, "downloading update artifact")
			}
		}
		if errors.Is(rErr, io.EOF) {
			break
		}
		if rErr != nil {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
			st := m.setStatus(protocol.UpdateStateFailed, item.Component, item.Version, 0, rErr.Error())
			return st, fmt.Errorf("updater: stream artifact: %w", rErr)
		}
	}

	m.setStatus(protocol.UpdateStateVerifying, item.Component, item.Version, 100, "verifying SHA-256 digest")

	actualSHA := hex.EncodeToString(hasher.Sum(nil))
	expectedSHA := strings.ToLower(strings.TrimSpace(item.SHA256))
	if actualSHA != expectedSHA {
		// Reject immediately and delete the unverified temp file BEFORE reporting failure!
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		err := fmt.Errorf("%w: got %s, want %s", ErrSHA256Mismatch, actualSHA, expectedSHA)
		st := m.setStatus(protocol.UpdateStateFailed, item.Component, item.Version, 0, err.Error())
		return st, err
	}

	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		st := m.setStatus(protocol.UpdateStateFailed, item.Component, item.Version, 0, err.Error())
		return st, fmt.Errorf("updater: fsync staging file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		st := m.setStatus(protocol.UpdateStateFailed, item.Component, item.Version, 0, err.Error())
		return st, fmt.Errorf("updater: close staging file: %w", err)
	}
	if err := os.Chmod(tmpPath, 0o644); err != nil {
		_ = os.Remove(tmpPath)
		st := m.setStatus(protocol.UpdateStateFailed, item.Component, item.Version, 0, err.Error())
		return st, fmt.Errorf("updater: chmod staging file: %w", err)
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		_ = os.Remove(tmpPath)
		st := m.setStatus(protocol.UpdateStateFailed, item.Component, item.Version, 0, err.Error())
		return st, fmt.Errorf("updater: commit atomic update to %s: %w", targetPath, err)
	}
	committed = true

	st := m.setStatus(protocol.UpdateStateReady, item.Component, item.Version, 100, targetPath)
	return st, nil
}

func (m *Manager) resolveTargetItemLocked(ctx context.Context, req ApplyRequest) (protocol.UpdateManifestItem, error) {
	comp := strings.TrimSpace(req.Component)
	ver := strings.TrimSpace(req.Version)
	dlURL := strings.TrimSpace(req.DownloadURL)
	sha := strings.TrimSpace(req.SHA256)

	if comp != "" && dlURL != "" && sha != "" {
		if ver == "" {
			ver = "latest"
		}
		return protocol.UpdateManifestItem{
			Component:   comp,
			Version:     ver,
			DownloadURL: dlURL,
			SHA256:      sha,
		}, nil
	}

	if m.resolveFeedURL() == "" {
		return protocol.UpdateManifestItem{}, ErrNoFeedURL
	}

	m.mu.RLock()
	cached := make([]protocol.UpdateManifestItem, len(m.items))
	copy(cached, m.items)
	m.mu.RUnlock()

	if len(cached) == 0 {
		fetched, _, err := m.checkLocked(ctx)
		if err != nil {
			return protocol.UpdateManifestItem{}, err
		}
		cached = fetched
	}

	for _, it := range cached {
		if it.Component != comp {
			continue
		}
		if ver == "" || it.Version == ver {
			return it, nil
		}
	}
	return protocol.UpdateManifestItem{}, fmt.Errorf("%w: %q", ErrItemNotFound, comp)
}

func validateManifestItem(item protocol.UpdateManifestItem) error {
	switch strings.TrimSpace(item.Component) {
	case protocol.UpdateComponentScrcpyServer, protocol.UpdateComponentWeb, protocol.UpdateComponentAgent:
	default:
		return fmt.Errorf("updater: unsupported component %q", item.Component)
	}
	if strings.TrimSpace(item.Version) == "" {
		return errors.New("updater: version must not be empty")
	}
	u, err := url.Parse(strings.TrimSpace(item.DownloadURL))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("updater: invalid downloadUrl %q", item.DownloadURL)
	}
	if !sha256HexPattern.MatchString(strings.TrimSpace(item.SHA256)) {
		return errors.New("updater: sha256 must be a 64-character hex digest")
	}
	return nil
}

func resolveInstallTargetPath(homeDir string, item protocol.UpdateManifestItem) (string, error) {
	if item.Component == protocol.UpdateComponentScrcpyServer {
		return filepath.Join(homeDir, "plugins", "scrcpy-server.jar"), nil
	}

	cleanVer := strings.Trim(safeVersionChars.ReplaceAllString(strings.TrimSpace(item.Version), "_"), "._-")
	if cleanVer == "" {
		cleanVer = "latest"
	}

	ext := ".bundle"
	if u, err := url.Parse(item.DownloadURL); err == nil {
		base := path.Base(u.Path)
		switch {
		case strings.HasSuffix(strings.ToLower(base), ".tar.gz"):
			ext = ".tar.gz"
		case strings.HasSuffix(strings.ToLower(base), ".zip"):
			ext = ".zip"
		case strings.HasSuffix(strings.ToLower(base), ".jar"):
			ext = ".jar"
		case strings.HasSuffix(strings.ToLower(base), ".bin"):
			ext = ".bin"
		}
	}

	fileName := fmt.Sprintf("%s-%s%s", item.Component, cleanVer, ext)
	return filepath.Join(homeDir, "updates", fileName), nil
}
