package harmony

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/EricChan-dev/aerotest/apps/agent/internal/adb"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	DefaultRemoteDownloadDir = "/data/local/tmp/Download"
	installHAPTimeout        = 90 * time.Second
	filePushTimeout          = 60 * time.Second
	uiDumpTimeout            = 10 * time.Second
)

var (
	abilityNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]{0,127}$`)
	mainAbilityJSONRe  = regexp.MustCompile(`"mainAbility"\s*:\s*"([A-Za-z_][A-Za-z0-9_.]*)"`)
	mainAbilityKVRe    = regexp.MustCompile(`(?i)mainAbility\s*[:=]\s*([A-Za-z_][A-Za-z0-9_.]*)`)
	safeRemoteDirRe    = regexp.MustCompile(`^/[A-Za-z0-9._/-]{1,240}$`)
	harmonyBoundsRe    = regexp.MustCompile(`\[(-?\d+),(-?\d+)\]\[(-?\d+),(-?\d+)\]`)
	layoutDumpSeq      atomic.Uint64
)

// ListApps enumerates installed HarmonyOS bundles via `bm dump -a`, marking `com.ohos.*` and `ohos.*` as system bundles.
func (c *Client) ListApps(ctx context.Context, udid string, includeSystem bool) ([]protocol.AppPackageInfo, error) {
	if err := ValidateUDID(udid); err != nil {
		return nil, err
	}
	out, err := c.runTimeout(ctx, c.commandTimeout, "-t", udid, "shell", "bm dump -a")
	if err != nil {
		return nil, fmt.Errorf("harmony list apps on %s: %w", udid, err)
	}
	return ParseBundleDumpList(string(out), includeSystem), nil
}

// ParseBundleDumpList parses `bm dump -a` output lines into sorted protocol.AppPackageInfo records.
func ParseBundleDumpList(raw string, includeSystem bool) []protocol.AppPackageInfo {
	seen := make(map[string]bool)
	var apps []protocol.AppPackageInfo

	for _, rawLine := range strings.Split(raw, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasSuffix(line, ":") {
			continue
		}
		// Strip optional numeric prefix or tab indentation (e.g. `   com.example.demo` or `1: com.example.demo`)
		fields := strings.Fields(line)
		cand := fields[len(fields)-1]
		cand = strings.Trim(cand, `",[]`)
		if protocol.ValidatePackageName(cand) != nil {
			continue
		}
		if seen[cand] {
			continue
		}
		seen[cand] = true

		isSys := isHarmonySystemBundle(cand)
		if !includeSystem && isSys {
			continue
		}
		apps = append(apps, protocol.AppPackageInfo{
			PackageName: cand,
			IsSystem:    isSys,
		})
	}

	sort.Slice(apps, func(i, j int) bool {
		return apps[i].PackageName < apps[j].PackageName
	})
	if apps == nil {
		apps = []protocol.AppPackageInfo{}
	}
	return apps
}

func isHarmonySystemBundle(bundle string) bool {
	lower := strings.ToLower(bundle)
	return strings.HasPrefix(lower, "com.ohos.") || strings.HasPrefix(lower, "ohos.")
}

// InstallHAP installs a local `.hap` package onto `udid` via `hdc -t <udid> install`
// (with automatic fallback to `file send` + `bm install -p` + temp cleanup).
func (c *Client) InstallHAP(ctx context.Context, udid, localPath string) error {
	if err := ValidateUDID(udid); err != nil {
		return err
	}
	localPath = strings.TrimSpace(localPath)
	if localPath == "" {
		return errors.New("harmony install: localPath must not be empty")
	}
	absPath, err := filepath.Abs(localPath)
	if err != nil {
		return fmt.Errorf("harmony install: resolve localPath %q: %w", localPath, err)
	}
	info, err := os.Lstat(absPath)
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("harmony install: invalid local hap file %q: %w", localPath, err)
	}

	out, instErr := c.runTimeout(ctx, installHAPTimeout, "-t", udid, "install", absPath)
	if instErr == nil && !looksLikeBMInstallFailure(out) {
		return nil
	}

	// Fallback: file send -> bm install -p -> rm -f
	pkgExt := ".hap"
	if strings.EqualFold(filepath.Ext(absPath), ".hsp") {
		pkgExt = ".hsp"
	}
	remoteTmp := fmt.Sprintf("/data/local/tmp/aerotest_install_%d%s", time.Now().UnixNano(), pkgExt)
	if _, sendErr := c.runTimeout(ctx, installHAPTimeout, "-t", udid, "file", "send", absPath, remoteTmp); sendErr != nil {
		if instErr != nil {
			return fmt.Errorf("harmony install %s failed (hdc install: %v; file send fallback: %w)", filepath.Base(absPath), instErr, sendErr)
		}
		return fmt.Errorf("harmony file send hap failed: %w", sendErr)
	}
	defer func() {
		cleanCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_, _ = c.runTimeout(cleanCtx, 3*time.Second, "-t", udid, "shell", "rm -f "+remoteTmp)
		cancel()
	}()

	bmOut, bmErr := c.runTimeout(ctx, installHAPTimeout, "-t", udid, "shell", "bm install -p "+remoteTmp)
	if bmErr != nil {
		return fmt.Errorf("harmony bm install failed on %s: %w (%s)", udid, bmErr, summarizeOutput(bmOut))
	}
	if looksLikeBMInstallFailure(bmOut) {
		return fmt.Errorf("harmony bm install rejected package on %s: %s", udid, summarizeOutput(bmOut))
	}
	return nil
}

func looksLikeBMInstallFailure(out []byte) bool {
	lower := strings.ToLower(string(out))
	if strings.Contains(lower, "successfully") {
		return false
	}
	return strings.Contains(lower, "error:") || strings.Contains(lower, "failed to install") || strings.Contains(lower, "fail:")
}

// LaunchApp discovers the bundle's main ability via `bm dump -n <bundleName>` (defaulting to `EntryAbility`)
// and starts it via `aa start -b <bundleName> -a <ability>`.
func (c *Client) LaunchApp(ctx context.Context, udid, bundleName string) error {
	if err := ValidateUDID(udid); err != nil {
		return err
	}
	bundleName = strings.TrimSpace(bundleName)
	if err := protocol.ValidatePackageName(bundleName); err != nil {
		return err
	}

	ability := "EntryAbility"
	if dumpOut, err := c.runTimeout(ctx, c.commandTimeout, "-t", udid, "shell", "bm dump -n "+bundleName); err == nil {
		if discovered := extractMainAbility(string(dumpOut)); discovered != "" {
			ability = discovered
		}
	}

	cmd := fmt.Sprintf("aa start -b %s -a %s", bundleName, ability)
	out, err := c.runTimeout(ctx, c.commandTimeout, "-t", udid, "shell", cmd)
	if err != nil {
		return fmt.Errorf("harmony launch %s (%s) on %s: %w (%s)", bundleName, ability, udid, err, summarizeOutput(out))
	}
	return nil
}

func extractMainAbility(dump string) string {
	if m := mainAbilityJSONRe.FindStringSubmatch(dump); len(m) == 2 && abilityNamePattern.MatchString(m[1]) {
		return m[1]
	}
	if m := mainAbilityKVRe.FindStringSubmatch(dump); len(m) == 2 && abilityNamePattern.MatchString(m[1]) {
		return m[1]
	}
	if strings.Contains(dump, `"EntryAbility"`) {
		return "EntryAbility"
	}
	return ""
}

// StopApp force-stops a running HarmonyOS bundle via `aa force-stop <bundleName>`.
func (c *Client) StopApp(ctx context.Context, udid, bundleName string) error {
	if err := ValidateUDID(udid); err != nil {
		return err
	}
	bundleName = strings.TrimSpace(bundleName)
	if err := protocol.ValidatePackageName(bundleName); err != nil {
		return err
	}
	out, err := c.runTimeout(ctx, c.commandTimeout, "-t", udid, "shell", "aa force-stop "+bundleName)
	if err != nil {
		return fmt.Errorf("harmony stop %s on %s: %w (%s)", bundleName, udid, err, summarizeOutput(out))
	}
	return nil
}

// UninstallApp uninstalls a HarmonyOS bundle via `bm uninstall -n <bundleName>`.
func (c *Client) UninstallApp(ctx context.Context, udid, bundleName string) error {
	if err := ValidateUDID(udid); err != nil {
		return err
	}
	bundleName = strings.TrimSpace(bundleName)
	if err := protocol.ValidatePackageName(bundleName); err != nil {
		return err
	}
	out, err := c.runTimeout(ctx, c.commandTimeout, "-t", udid, "shell", "bm uninstall -n "+bundleName)
	if err != nil {
		return fmt.Errorf("harmony uninstall %s on %s: %w (%s)", bundleName, udid, err, summarizeOutput(out))
	}
	return nil
}

// SanitizeRemoteFileName strips any directory traversal components and unsafe characters from a target filename.
func SanitizeRemoteFileName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	// Strip both POSIX and Windows directory prefixes
	if idx := strings.LastIndexAny(trimmed, `/\`); idx >= 0 {
		trimmed = trimmed[idx+1:]
	}
	if trimmed == "" || trimmed == "." || trimmed == ".." {
		return "", fmt.Errorf("invalid file name %q", name)
	}

	var b strings.Builder
	for _, r := range trimmed {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '.' || r == '_' || r == '-' || r >= 0x80:
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), " ")
	if out == "" || out == "." || out == ".." {
		return "", fmt.Errorf("invalid file name %q", name)
	}
	return out, nil
}

// ValidateRemoteTargetDir validates a POSIX device directory path, rejecting `..` traversal,
// shell metacharacters, and directories outside `/sdcard`, `/storage/emulated/0`, or `/data/local/tmp`.
func ValidateRemoteTargetDir(dir, defaultDir string) (string, error) {
	d := strings.TrimSpace(dir)
	if d == "" {
		d = defaultDir
	}
	cleaned := path.Clean(d)
	if !strings.HasPrefix(cleaned, "/") || strings.Contains(d, "..") || !safeRemoteDirRe.MatchString(cleaned) {
		return "", fmt.Errorf("invalid remote target directory %q", dir)
	}
	if !isAllowedRemotePushRoot(cleaned) {
		return "", fmt.Errorf("invalid remote target directory %q: must be under /sdcard or /data/local/tmp", dir)
	}
	return cleaned, nil
}

func isAllowedRemotePushRoot(cleaned string) bool {
	for _, root := range []string{"/sdcard", "/storage/emulated/0", "/data/local/tmp"} {
		if cleaned == root || strings.HasPrefix(cleaned, root+"/") {
			return true
		}
	}
	return false
}

// PushFile creates `remoteDir` and pushes `localPath` to `<remoteDir>/<safeFileName>` via `hdc file send`.
func (c *Client) PushFile(ctx context.Context, udid, localPath, remoteDir, fileName string) (protocol.FilePushResult, error) {
	if err := ValidateUDID(udid); err != nil {
		return protocol.FilePushResult{}, err
	}
	localPath = strings.TrimSpace(localPath)
	if localPath == "" {
		return protocol.FilePushResult{}, errors.New("harmony push file: localPath must not be empty")
	}
	absPath, err := filepath.Abs(localPath)
	if err != nil {
		return protocol.FilePushResult{}, fmt.Errorf("harmony push file: resolve localPath %q: %w", localPath, err)
	}
	info, err := os.Lstat(absPath)
	if err != nil || !info.Mode().IsRegular() {
		return protocol.FilePushResult{}, fmt.Errorf("harmony push file: invalid local file %q: %w", localPath, err)
	}
	if strings.TrimSpace(fileName) == "" {
		fileName = filepath.Base(absPath)
	}
	safeName, err := SanitizeRemoteFileName(fileName)
	if err != nil {
		return protocol.FilePushResult{}, err
	}
	safeDir, err := ValidateRemoteTargetDir(remoteDir, DefaultRemoteDownloadDir)
	if err != nil {
		return protocol.FilePushResult{}, err
	}

	remotePath := path.Join(safeDir, safeName)
	if _, mkErr := c.runTimeout(ctx, c.commandTimeout, "-t", udid, "shell", "mkdir -p "+shellSingleQuote(safeDir)); mkErr != nil {
		return protocol.FilePushResult{}, fmt.Errorf("harmony mkdir %s on %s: %w", safeDir, udid, mkErr)
	}
	if out, sendErr := c.runTimeout(ctx, filePushTimeout, "-t", udid, "file", "send", absPath, remotePath); sendErr != nil {
		return protocol.FilePushResult{}, fmt.Errorf("harmony file send %s -> %s on %s: %w (%s)", filepath.Base(absPath), remotePath, udid, sendErr, summarizeOutput(out))
	}
	return protocol.FilePushResult{
		RemotePath: remotePath,
		SizeBytes:  info.Size(),
	}, nil
}

// DumpUIHierarchy runs `uitest dumpLayout -p /data/local/tmp/aerotest_layout_<id>.json`, pulls the layout JSON,
// and converts it into a locator-enriched protocol.UIHierarchyResult (`harmony_uitest`).
func (c *Client) DumpUIHierarchy(ctx context.Context, udid string, fallbackWidth, fallbackHeight int) (protocol.UIHierarchyResult, error) {
	if err := ValidateUDID(udid); err != nil {
		return protocol.UIHierarchyResult{}, err
	}
	remoteLayoutPath := fmt.Sprintf("/data/local/tmp/aerotest_layout_%d_%d.json", time.Now().UnixNano(), layoutDumpSeq.Add(1))

	dumpOut, err := c.runTimeout(ctx, uiDumpTimeout, "-t", udid, "shell", "uitest dumpLayout -p "+remoteLayoutPath)
	if err != nil {
		return protocol.UIHierarchyResult{}, fmt.Errorf("harmony uitest dumpLayout on %s: %w (%s)", udid, err, summarizeOutput(dumpOut))
	}
	defer func() {
		cleanCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = c.runTimeout(cleanCtx, 2*time.Second, "-t", udid, "shell", "rm -f "+remoteLayoutPath)
		cancel()
	}()

	rawJSON, readErr := c.pullRemoteBinaryFile(ctx, udid, remoteLayoutPath)
	if readErr != nil {
		return protocol.UIHierarchyResult{}, fmt.Errorf("harmony read layout JSON on %s: %w", udid, readErr)
	}

	return ParseHarmonyUITestJSON(udid, rawJSON, fallbackWidth, fallbackHeight)
}

type harmonyLayoutNode struct {
	Attributes map[string]any      `json:"attributes"`
	Children   []harmonyLayoutNode `json:"children"`
}

// ParseHarmonyUITestJSON parses `uitest dumpLayout` JSON output and populates unified locators & semanticFingerprints.
func ParseHarmonyUITestJSON(serial string, rawJSON []byte, fallbackWidth, fallbackHeight int) (protocol.UIHierarchyResult, error) {
	startIdx := bytes.IndexByte(rawJSON, '{')
	endIdx := bytes.LastIndexByte(rawJSON, '}')
	if startIdx < 0 || endIdx <= startIdx {
		return protocol.UIHierarchyResult{}, errors.New("harmony uitest dumpLayout output contains no JSON object")
	}

	var parsed harmonyLayoutNode
	if err := json.Unmarshal(rawJSON[startIdx:endIdx+1], &parsed); err != nil {
		return protocol.UIHierarchyResult{}, fmt.Errorf("parse harmony uitest JSON: %w", err)
	}
	if len(parsed.Attributes) == 0 && len(parsed.Children) == 0 {
		return protocol.UIHierarchyResult{}, errors.New("harmony uitest JSON contains empty root node")
	}

	rootBundle := attrString(parsed.Attributes, "bundleName")
	if rootBundle == "" {
		rootBundle = findFirstChildBundle(parsed.Children)
	}
	winTitle := rootBundle
	if ab := attrString(parsed.Attributes, "abilityName"); ab != "" && rootBundle != "" {
		winTitle = rootBundle + "/" + ab
	} else if page := attrString(parsed.Attributes, "pagePath"); page != "" && rootBundle != "" {
		winTitle = rootBundle + "/" + page
	}

	root := convertHarmonyLayoutNode(parsed, rootBundle, "0", 0)
	adb.PopulateNodeLocators(&root)

	width := fallbackWidth
	height := fallbackHeight
	maxR, maxB := maxNodeBounds(root)
	if maxR > width {
		width = maxR
	}
	if maxB > height {
		height = maxB
	}
	if width <= 0 {
		width = DefaultScreenWidth
	}
	if height <= 0 {
		height = DefaultScreenHeight
	}

	return protocol.UIHierarchyResult{
		Serial:      serial,
		WindowTitle: winTitle,
		Width:       width,
		Height:      height,
		DumpSource:  protocol.UIDumpSourceHarmonyUITest,
		CapturedAt:  time.Now().UnixMilli(),
		Root:        root,
	}, nil
}

func convertHarmonyLayoutNode(hn harmonyLayoutNode, inheritedBundle string, id string, idx int) protocol.UINode {
	bundle := attrString(hn.Attributes, "bundleName")
	if bundle == "" {
		bundle = inheritedBundle
	}
	cls := attrString(hn.Attributes, "type")
	if cls == "" {
		if id == "0" {
			cls = "root"
		} else {
			cls = "Component"
		}
	}

	resID := attrString(hn.Attributes, "id")
	if resID == "" {
		resID = attrString(hn.Attributes, "key")
	}
	text := attrString(hn.Attributes, "text")
	desc := attrString(hn.Attributes, "description")

	enabled := attrBool(hn.Attributes, "enabled", true)
	clickable := attrBool(hn.Attributes, "clickable", false)
	focused := attrBool(hn.Attributes, "focused", false)
	focusable := attrBool(hn.Attributes, "focusable", focused || isFocusableArkUIType(cls))
	scrollable := attrBool(hn.Attributes, "scrollable", isScrollableArkUIType(cls))
	selected := attrBool(hn.Attributes, "selected", false) || focused
	checked := attrBool(hn.Attributes, "checked", false)
	checkable := attrBool(hn.Attributes, "checkable", checked || isCheckableArkUIType(cls))
	bounds := parseHarmonyBounds(attrString(hn.Attributes, "bounds"))

	node := protocol.UINode{
		ID:          id,
		Index:       idx,
		ClassName:   cls,
		PackageName: bundle,
		ResourceID:  resID,
		Text:        text,
		ContentDesc: desc,
		Checkable:   checkable,
		Checked:     checked,
		Clickable:   clickable,
		Enabled:     enabled,
		Focusable:   focusable,
		Scrollable:  scrollable,
		Selected:    selected,
		Bounds:      bounds,
	}

	if len(hn.Children) > 0 {
		node.Children = make([]protocol.UINode, len(hn.Children))
		for i, child := range hn.Children {
			node.Children[i] = convertHarmonyLayoutNode(child, bundle, fmt.Sprintf("%s.%d", id, i), i)
		}
	}
	return node
}

func findFirstChildBundle(children []harmonyLayoutNode) string {
	for _, c := range children {
		if b := attrString(c.Attributes, "bundleName"); b != "" {
			return b
		}
		if b := findFirstChildBundle(c.Children); b != "" {
			return b
		}
	}
	return ""
}

func attrString(attrs map[string]any, key string) string {
	if len(attrs) == 0 {
		return ""
	}
	v, ok := attrs[key]
	if !ok || v == nil {
		return ""
	}
	switch val := v.(type) {
	case string:
		return strings.TrimSpace(val)
	case bool:
		if val {
			return "true"
		}
		return "false"
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64)
	default:
		return strings.TrimSpace(fmt.Sprint(val))
	}
}

func attrBool(attrs map[string]any, key string, defaultVal bool) bool {
	if len(attrs) == 0 {
		return defaultVal
	}
	v, ok := attrs[key]
	if !ok || v == nil {
		return defaultVal
	}
	switch val := v.(type) {
	case bool:
		return val
	case string:
		s := strings.TrimSpace(val)
		if s == "1" || strings.EqualFold(s, "true") {
			return true
		}
		if s == "0" || strings.EqualFold(s, "false") {
			return false
		}
		return defaultVal
	case float64:
		return val != 0
	default:
		return defaultVal
	}
}

func parseHarmonyBounds(raw string) protocol.UIBounds {
	m := harmonyBoundsRe.FindStringSubmatch(raw)
	if len(m) != 5 {
		return protocol.UIBounds{}
	}
	l, _ := strconv.Atoi(m[1])
	t, _ := strconv.Atoi(m[2])
	r, _ := strconv.Atoi(m[3])
	b, _ := strconv.Atoi(m[4])
	return protocol.UIBounds{Left: l, Top: t, Right: r, Bottom: b}
}

func maxNodeBounds(n protocol.UINode) (int, int) {
	maxR := n.Bounds.Right
	maxB := n.Bounds.Bottom
	for _, c := range n.Children {
		cr, cb := maxNodeBounds(c)
		if cr > maxR {
			maxR = cr
		}
		if cb > maxB {
			maxB = cb
		}
	}
	return maxR, maxB
}

func isFocusableArkUIType(cls string) bool {
	switch cls {
	case "TextInput", "TextArea", "Search", "RichEditor":
		return true
	default:
		return false
	}
}

func isScrollableArkUIType(cls string) bool {
	switch cls {
	case "List", "Scroll", "Grid", "Swiper", "WaterFlow", "Web":
		return true
	default:
		return false
	}
}

func isCheckableArkUIType(cls string) bool {
	switch cls {
	case "Toggle", "Checkbox", "Radio":
		return true
	default:
		return false
	}
}
