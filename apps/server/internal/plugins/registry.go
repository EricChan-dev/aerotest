package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
	"gopkg.in/yaml.v3"
)

var (
	ErrPluginNotFound            = errors.New("plugins: plugin not found")
	ErrPluginDisabled            = errors.New("plugins: plugin is disabled")
	ErrToolNotFound              = errors.New("plugins: plugin tool not found")
	ErrScriptPluginsDisabled     = errors.New("plugins: script-runner plugins are disabled")
	ErrScriptPluginDiskOnly      = errors.New("plugins: script-runner plugins must reside on disk in plugins directory")
	ErrCannotOverwriteDiskPlugin = errors.New("plugins: cannot overwrite built-in/disk plugin via manifest upload")
	ErrCannotUninstallDiskPlugin = errors.New("plugins: cannot uninstall built-in/disk plugin; disable it instead")
)

// ActivePluginTool describes an enabled plugin tool resolved for Agentic Harness or outbound MCP exposure.
type ActivePluginTool struct {
	QualifiedName string                  `json:"qualifiedName"`
	PluginID      string                  `json:"pluginId"`
	PluginName    string                  `json:"pluginName"`
	Kind          protocol.PluginKind     `json:"kind"`
	Spec          protocol.PluginToolSpec `json:"spec"`
}

// Config configures the zero-compile AeroTest Plugin Registry & Execution Engine.
type Config struct {
	Store              store.Store
	PluginsDir         string
	AllowScriptPlugins bool
	AllowPrivateCIDRs  []netip.Prefix
	HTTPClient         *http.Client
}

type diskPluginEntry struct {
	pluginID string
	dirPath  string
	manifest protocol.PluginManifest
	loadedAt int64
}

// Registry manages zero-compile disk & workspace-store plugins, presets, tools, and lifecycle hooks.
type Registry struct {
	store              store.Store
	pluginsDir         string
	allowScriptPlugins bool
	allowPrivateCIDRs  []netip.Prefix
	httpClient         *http.Client

	mu          sync.RWMutex
	diskOrder   []string
	diskPlugins map[string]diskPluginEntry
}

// NewRegistry creates a new Plugin Registry and scans PluginsDir (treating a missing PluginsDir as empty).
func NewRegistry(cfg Config) (*Registry, error) {
	hc := cfg.HTTPClient
	if hc == nil {
		hc = NewSafeHTTPClient(defaultHTTPTimeout, cfg.AllowPrivateCIDRs)
	}
	r := &Registry{
		store:              cfg.Store,
		pluginsDir:         strings.TrimSpace(cfg.PluginsDir),
		allowScriptPlugins: cfg.AllowScriptPlugins,
		allowPrivateCIDRs:  append([]netip.Prefix(nil), cfg.AllowPrivateCIDRs...),
		httpClient:         hc,
		diskPlugins:        make(map[string]diskPluginEntry),
	}
	if err := r.ReloadDiskPlugins(); err != nil {
		return nil, err
	}
	return r, nil
}

// AllowScriptPlugins reports whether local script-runner plugins are permitted in this runtime.
func (r *Registry) AllowScriptPlugins() bool {
	return r != nil && r.allowScriptPlugins
}

// ReloadDiskPlugins scans <PluginsDir>/*/plugin.{json,yaml,yml}, validates manifests, and atomically refreshes
// the in-memory disk plugin catalog. Non-directory entries (such as .DS_Store) and missing PluginsDir are ignored.
func (r *Registry) ReloadDiskPlugins() error {
	if r.pluginsDir == "" {
		r.mu.Lock()
		r.diskOrder = nil
		r.diskPlugins = make(map[string]diskPluginEntry)
		r.mu.Unlock()
		return nil
	}

	entries, err := os.ReadDir(r.pluginsDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			r.mu.Lock()
			r.diskOrder = nil
			r.diskPlugins = make(map[string]diskPluginEntry)
			r.mu.Unlock()
			return nil
		}
		return fmt.Errorf("plugins: read plugins directory %q: %w", r.pluginsDir, err)
	}

	loaded := make(map[string]diskPluginEntry)
	nowMs := time.Now().UnixMilli()

	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || !entry.IsDir() {
			continue
		}
		subDir := filepath.Join(r.pluginsDir, name)
		manifestFile, found := findManifestFile(subDir)
		if !found {
			continue
		}
		raw, readErr := os.ReadFile(manifestFile)
		if readErr != nil {
			return fmt.Errorf("plugins: read manifest %q: %w", manifestFile, readErr)
		}
		manifest, hasExplicitEnabled, parseErr := parseAndValidateManifest(raw)
		if parseErr != nil {
			return fmt.Errorf("plugins: invalid manifest %q: %w", manifestFile, parseErr)
		}
		if !hasExplicitEnabled {
			manifest.Enabled = true
		}
		if manifest.Kind == protocol.PluginKindScriptRunner && !r.allowScriptPlugins {
			manifest.Enabled = false
		}
		if prev, dup := loaded[manifest.ID]; dup {
			return fmt.Errorf("plugins: duplicate disk plugin id %q in %q and %q", manifest.ID, prev.dirPath, subDir)
		}

		absDir, absErr := filepath.Abs(subDir)
		if absErr != nil {
			absDir = filepath.Clean(subDir)
		}

		loaded[manifest.ID] = diskPluginEntry{
			pluginID: manifest.ID,
			dirPath:  absDir,
			manifest: manifest,
			loadedAt: nowMs,
		}
	}

	order := make([]string, 0, len(loaded))
	for id := range loaded {
		order = append(order, id)
	}
	sort.Strings(order)

	r.mu.Lock()
	r.diskOrder = order
	r.diskPlugins = loaded
	r.mu.Unlock()
	return nil
}

// ListPlugins merges built-in/disk plugins with workspace-scoped store records and enable/disable overrides.
func (r *Registry) ListPlugins(ctx context.Context, workspaceID string) ([]protocol.InstalledPluginRecord, error) {
	wsID := normalizePluginWorkspace(workspaceID)

	r.mu.RLock()
	diskOrder := append([]string(nil), r.diskOrder...)
	diskMap := make(map[string]diskPluginEntry, len(r.diskPlugins))
	for k, v := range r.diskPlugins {
		diskMap[k] = v
	}
	r.mu.RUnlock()

	var storeRecords []protocol.InstalledPluginRecord
	if r.store != nil {
		list, err := r.store.ListInstalledPlugins(ctx, wsID)
		if err != nil {
			return nil, err
		}
		storeRecords = list
	}

	storeByID := make(map[string]protocol.InstalledPluginRecord, len(storeRecords))
	for _, rec := range storeRecords {
		storeByID[rec.PluginID] = rec
	}

	out := make([]protocol.InstalledPluginRecord, 0, len(diskOrder)+len(storeRecords))

	// 1. Disk plugins (honoring per-workspace Enabled override from Store while keeping disk Manifest & DirPath)
	for _, id := range diskOrder {
		dp := diskMap[id]
		manifest := cloneManifest(dp.manifest)
		enabled := manifest.Enabled
		installedAt := dp.loadedAt
		updatedAt := dp.loadedAt

		if stRec, ok := storeByID[id]; ok {
			enabled = stRec.Enabled
			if stRec.InstalledAt > 0 {
				installedAt = stRec.InstalledAt
			}
			if stRec.UpdatedAt > 0 {
				updatedAt = stRec.UpdatedAt
			}
		}
		if manifest.Kind == protocol.PluginKindScriptRunner && !r.allowScriptPlugins {
			enabled = false
		}
		manifest.Enabled = enabled

		out = append(out, protocol.InstalledPluginRecord{
			WorkspaceID: wsID,
			PluginID:    dp.pluginID,
			Source:      "disk",
			DirPath:     dp.dirPath,
			Enabled:     enabled,
			Manifest:    manifest,
			InstalledAt: installedAt,
			UpdatedAt:   updatedAt,
		})
	}

	// 2. Store-installed plugins (excluding disk overrides or orphaned disk rows)
	for _, stRec := range storeRecords {
		if _, isDisk := diskMap[stRec.PluginID]; isDisk {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(stRec.Source), "disk") {
			continue
		}
		rec := stRec
		rec.WorkspaceID = wsID
		rec.Source = "store"
		rec.Manifest = cloneManifest(stRec.Manifest)
		if rec.Manifest.Kind == protocol.PluginKindScriptRunner && !r.allowScriptPlugins {
			rec.Enabled = false
		}
		rec.Manifest.Enabled = rec.Enabled
		out = append(out, rec)
	}

	return out, nil
}

// GetPlugin returns a single merged InstalledPluginRecord for (workspaceID, pluginID) or ErrPluginNotFound.
func (r *Registry) GetPlugin(ctx context.Context, workspaceID, pluginID string) (protocol.InstalledPluginRecord, error) {
	want := strings.TrimSpace(pluginID)
	if want == "" {
		return protocol.InstalledPluginRecord{}, ErrPluginNotFound
	}
	list, err := r.ListPlugins(ctx, workspaceID)
	if err != nil {
		return protocol.InstalledPluginRecord{}, err
	}
	for _, rec := range list {
		if rec.PluginID == want {
			return rec, nil
		}
	}
	return protocol.InstalledPluginRecord{}, ErrPluginNotFound
}

// InstallManifest parses and validates a JSON or YAML PluginManifest and persists it in Store for workspaceID.
// Remote installation of script-runner manifests and overwriting disk plugin IDs are rejected.
func (r *Registry) InstallManifest(ctx context.Context, workspaceID string, raw []byte) (protocol.InstalledPluginRecord, error) {
	if r.store == nil {
		return protocol.InstalledPluginRecord{}, errors.New("plugins: persistence store is not configured")
	}
	wsID := normalizePluginWorkspace(workspaceID)

	manifest, hasExplicitEnabled, err := parseAndValidateManifest(raw)
	if err != nil {
		return protocol.InstalledPluginRecord{}, err
	}
	if manifest.Kind == protocol.PluginKindScriptRunner {
		return protocol.InstalledPluginRecord{}, ErrScriptPluginDiskOnly
	}

	r.mu.RLock()
	_, existsOnDisk := r.diskPlugins[manifest.ID]
	r.mu.RUnlock()
	if existsOnDisk {
		return protocol.InstalledPluginRecord{}, ErrCannotOverwriteDiskPlugin
	}

	enabled := true
	if hasExplicitEnabled {
		enabled = manifest.Enabled
	}
	manifest.Enabled = enabled

	nowMs := time.Now().UnixMilli()
	installedAt := nowMs
	if prev, gErr := r.store.GetInstalledPlugin(ctx, wsID, manifest.ID); gErr == nil && prev.InstalledAt > 0 {
		installedAt = prev.InstalledAt
	}

	rec := protocol.InstalledPluginRecord{
		WorkspaceID: wsID,
		PluginID:    manifest.ID,
		Source:      "store",
		DirPath:     "",
		Enabled:     enabled,
		Manifest:    manifest,
		InstalledAt: installedAt,
		UpdatedAt:   nowMs,
	}
	if err := r.store.UpsertInstalledPlugin(ctx, rec); err != nil {
		return protocol.InstalledPluginRecord{}, err
	}
	return rec, nil
}

// SetPluginEnabled toggles a disk or store plugin's enabled flag for workspaceID.
func (r *Registry) SetPluginEnabled(ctx context.Context, workspaceID, pluginID string, enabled bool) (protocol.InstalledPluginRecord, error) {
	wsID := normalizePluginWorkspace(workspaceID)
	rec, err := r.GetPlugin(ctx, wsID, pluginID)
	if err != nil {
		return protocol.InstalledPluginRecord{}, err
	}
	if enabled && rec.Manifest.Kind == protocol.PluginKindScriptRunner && !r.allowScriptPlugins {
		return protocol.InstalledPluginRecord{}, ErrScriptPluginsDisabled
	}

	nowMs := time.Now().UnixMilli()
	rec.Enabled = enabled
	rec.Manifest.Enabled = enabled
	if rec.InstalledAt <= 0 {
		rec.InstalledAt = nowMs
	}
	rec.UpdatedAt = nowMs

	if r.store != nil {
		if err := r.store.UpsertInstalledPlugin(ctx, rec); err != nil {
			return protocol.InstalledPluginRecord{}, err
		}
	}
	return rec, nil
}

// UninstallPlugin deletes a store-installed plugin from workspaceID and refuses uninstalling disk plugins.
func (r *Registry) UninstallPlugin(ctx context.Context, workspaceID, pluginID string) error {
	wsID := normalizePluginWorkspace(workspaceID)
	id := strings.TrimSpace(pluginID)
	if id == "" {
		return ErrPluginNotFound
	}

	r.mu.RLock()
	_, isDisk := r.diskPlugins[id]
	r.mu.RUnlock()
	if isDisk {
		return ErrCannotUninstallDiskPlugin
	}

	if r.store == nil {
		return ErrPluginNotFound
	}
	existing, err := r.store.GetInstalledPlugin(ctx, wsID, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrPluginNotFound
		}
		return err
	}
	if strings.EqualFold(strings.TrimSpace(existing.Source), "disk") {
		_ = r.store.DeleteInstalledPlugin(ctx, wsID, id)
		return ErrPluginNotFound
	}
	if err := r.store.DeleteInstalledPlugin(ctx, wsID, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrPluginNotFound
		}
		return err
	}
	return nil
}

// ListActivePresets returns all HarnessPreset definitions contributed by currently enabled plugins in workspaceID.
func (r *Registry) ListActivePresets(ctx context.Context, workspaceID string) ([]protocol.HarnessPreset, error) {
	list, err := r.ListPlugins(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	presets := make([]protocol.HarnessPreset, 0)
	for _, rec := range list {
		if !rec.Enabled {
			continue
		}
		if rec.Manifest.Kind == protocol.PluginKindScriptRunner && !r.allowScriptPlugins {
			continue
		}
		for _, p := range rec.Manifest.Presets {
			presets = append(presets, protocol.HarnessPreset{
				ID:                p.ID,
				Title:             p.Title,
				Description:       p.Description,
				Prompt:            p.Prompt,
				Category:          p.Category,
				SuggestedMaxSteps: p.SuggestedMaxSteps,
				SourcePluginID:    rec.PluginID,
			})
		}
	}
	return presets, nil
}

// ListActiveTools returns all callable tools contributed by currently enabled plugins in workspaceID.
// When onlyMCPExposed is true, only plugins with Manifest.ExposeToMCP == true are included.
func (r *Registry) ListActiveTools(ctx context.Context, workspaceID string, onlyMCPExposed bool) ([]ActivePluginTool, error) {
	list, err := r.ListPlugins(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	tools := make([]ActivePluginTool, 0)
	for _, rec := range list {
		if !rec.Enabled {
			continue
		}
		if rec.Manifest.Kind == protocol.PluginKindScriptRunner && !r.allowScriptPlugins {
			continue
		}
		if onlyMCPExposed && !rec.Manifest.ExposeToMCP {
			continue
		}
		for _, spec := range rec.Manifest.Tools {
			tools = append(tools, ActivePluginTool{
				QualifiedName: QualifiedToolName(rec.PluginID, spec.Name),
				PluginID:      rec.PluginID,
				PluginName:    rec.Manifest.Name,
				Kind:          rec.Manifest.Kind,
				Spec:          cloneToolSpec(spec),
			})
		}
	}
	return tools, nil
}

// SystemPromptSnippets returns non-empty systemPromptSnippet strings across all enabled plugins in workspaceID.
func (r *Registry) SystemPromptSnippets(ctx context.Context, workspaceID string) ([]string, error) {
	list, err := r.ListPlugins(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	snippets := make([]string, 0)
	for _, rec := range list {
		if !rec.Enabled {
			continue
		}
		if rec.Manifest.Kind == protocol.PluginKindScriptRunner && !r.allowScriptPlugins {
			continue
		}
		if s := strings.TrimSpace(rec.Manifest.SystemPromptSnippet); s != "" {
			snippets = append(snippets, s)
		}
	}
	return snippets, nil
}

func normalizePluginWorkspace(workspaceID string) string {
	ws := strings.TrimSpace(workspaceID)
	if ws == "" {
		return protocol.DefaultWorkspaceID
	}
	return ws
}

func findManifestFile(dir string) (string, bool) {
	for _, candidate := range []string{"plugin.json", "plugin.yaml", "plugin.yml"} {
		full := filepath.Join(dir, candidate)
		info, err := os.Stat(full)
		if err == nil && !info.IsDir() {
			return full, true
		}
	}
	return "", false
}

func parseAndValidateManifest(raw []byte) (protocol.PluginManifest, bool, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return protocol.PluginManifest{}, false, errors.New("plugins: manifest payload must not be empty")
	}

	var manifest protocol.PluginManifest
	var rawMap map[string]any

	if trimmed[0] == '{' {
		if err := json.Unmarshal(trimmed, &manifest); err != nil {
			return protocol.PluginManifest{}, false, fmt.Errorf("plugins: decode JSON manifest: %w", err)
		}
		_ = json.Unmarshal(trimmed, &rawMap)
	} else {
		if err := yaml.Unmarshal(trimmed, &manifest); err != nil {
			return protocol.PluginManifest{}, false, fmt.Errorf("plugins: decode YAML manifest: %w", err)
		}
		_ = yaml.Unmarshal(trimmed, &rawMap)
	}

	for i := range manifest.Tools {
		if manifest.Tools[i].InputSchema != nil {
			if norm, ok := normalizeMapValue(manifest.Tools[i].InputSchema).(map[string]any); ok {
				manifest.Tools[i].InputSchema = norm
			}
		}
	}

	if err := manifest.Validate(); err != nil {
		return protocol.PluginManifest{}, false, err
	}

	// Validate HTTP syntax on declared webhook endpoints early
	for _, t := range manifest.Tools {
		if strings.TrimSpace(t.EndpointURL) != "" {
			if _, err := ValidateOutboundHTTPURL(t.EndpointURL); err != nil {
				return protocol.PluginManifest{}, false, fmt.Errorf("invalid tool %q endpointUrl: %w", t.Name, err)
			}
		}
	}
	for _, h := range manifest.Hooks {
		if strings.TrimSpace(h.EndpointURL) != "" {
			if _, err := ValidateOutboundHTTPURL(h.EndpointURL); err != nil {
				return protocol.PluginManifest{}, false, fmt.Errorf("invalid hook %q endpointUrl: %w", h.Event, err)
			}
		}
	}

	_, hasExplicitEnabled := rawMap["enabled"]
	return manifest, hasExplicitEnabled, nil
}

func normalizeMapValue(v any) any {
	switch typed := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for k, val := range typed {
			out[k] = normalizeMapValue(val)
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(typed))
		for k, val := range typed {
			out[fmt.Sprint(k)] = normalizeMapValue(val)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = normalizeMapValue(item)
		}
		return out
	default:
		return v
	}
}

func cloneManifest(m protocol.PluginManifest) protocol.PluginManifest {
	if len(m.Presets) > 0 {
		m.Presets = append([]protocol.PluginPresetSpec(nil), m.Presets...)
	}
	if len(m.Tools) > 0 {
		tools := make([]protocol.PluginToolSpec, len(m.Tools))
		for i, t := range m.Tools {
			tools[i] = cloneToolSpec(t)
		}
		m.Tools = tools
	}
	if len(m.Hooks) > 0 {
		m.Hooks = append([]protocol.PluginHookSpec(nil), m.Hooks...)
	}
	return m
}

func cloneToolSpec(t protocol.PluginToolSpec) protocol.PluginToolSpec {
	if len(t.Headers) > 0 {
		hdrs := make(map[string]string, len(t.Headers))
		for k, v := range t.Headers {
			hdrs[k] = v
		}
		t.Headers = hdrs
	}
	if len(t.CompositeSteps) > 0 {
		steps := make([]protocol.TestStep, len(t.CompositeSteps))
		for i, st := range t.CompositeSteps {
			if st.Target != nil {
				cpT := *st.Target
				st.Target = &cpT
			}
			steps[i] = st
		}
		t.CompositeSteps = steps
	}
	return t
}
