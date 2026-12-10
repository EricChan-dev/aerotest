package adb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	DefaultInstallTimeout   = 90 * time.Second
	defaultAppActionTimeout = 15 * time.Second
	cleanupRemoteTimeout    = 5 * time.Second
)

var (
	activityCompPattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.]*/[a-zA-Z0-9_.$]+$`)
)

// ValidatePackageName enforces a strict Android Java/Kotlin package identifier format and rejects any shell metacharacters.
func ValidatePackageName(pkg string) error {
	if err := protocol.ValidatePackageName(pkg); err != nil {
		return fmt.Errorf("adb: %w", err)
	}
	return nil
}

// ListPackages queries installed packages (`pm list packages -3`, plus `-s` when includeSystem is true)
// and active processes (`ps -A -o NAME` with fallback to `ps`) concurrently in < 3s.
// Results are sorted: third-party apps first, then running apps, then alphabetically.
func (c *Client) ListPackages(ctx context.Context, serial string, includeSystem bool) ([]protocol.AppPackageInfo, error) {
	serial = strings.TrimSpace(serial)
	if serial == "" {
		return nil, errors.New("adb list packages: device serial must not be empty")
	}

	var (
		wg          sync.WaitGroup
		thirdOut    string
		thirdErr    error
		sysOut      string
		sysErr      error
		runningPkgs map[string]struct{}
	)

	wg.Add(2)
	go func() {
		defer wg.Done()
		thirdOut, thirdErr = c.ShellCommand(ctx, serial, "pm list packages -3")
	}()
	go func() {
		defer wg.Done()
		runningPkgs = c.queryRunningPackages(ctx, serial)
	}()

	if includeSystem {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sysOut, sysErr = c.ShellCommand(ctx, serial, "pm list packages -s")
		}()
	}

	wg.Wait()

	if thirdErr != nil {
		return nil, fmt.Errorf("adb list third-party packages on %s: %w", serial, thirdErr)
	}
	if includeSystem && sysErr != nil {
		return nil, fmt.Errorf("adb list system packages on %s: %w", serial, sysErr)
	}

	thirdList := parsePackageLines(thirdOut)
	seen := make(map[string]bool, len(thirdList))
	apps := make([]protocol.AppPackageInfo, 0, len(thirdList))

	for _, pkg := range thirdList {
		if seen[pkg] {
			continue
		}
		seen[pkg] = true
		_, running := runningPkgs[pkg]
		apps = append(apps, protocol.AppPackageInfo{
			PackageName: pkg,
			IsSystem:    false,
			IsRunning:   running,
		})
	}

	if includeSystem {
		for _, pkg := range parsePackageLines(sysOut) {
			if seen[pkg] {
				continue
			}
			seen[pkg] = true
			_, running := runningPkgs[pkg]
			apps = append(apps, protocol.AppPackageInfo{
				PackageName: pkg,
				IsSystem:    true,
				IsRunning:   running,
			})
		}
	}

	sort.Slice(apps, func(i, j int) bool {
		if apps[i].IsSystem != apps[j].IsSystem {
			return !apps[i].IsSystem
		}
		if apps[i].IsRunning != apps[j].IsRunning {
			return apps[i].IsRunning
		}
		return apps[i].PackageName < apps[j].PackageName
	})

	return apps, nil
}

func (c *Client) queryRunningPackages(ctx context.Context, serial string) map[string]struct{} {
	out, err := c.ShellCommand(ctx, serial, "ps -A -o NAME")
	if err == nil {
		if parsed, ok := parsePSNamesOutput(out); ok {
			return parsed
		}
	}

	fallbackOut, fbErr := c.ShellCommand(ctx, serial, "ps")
	if fbErr != nil {
		return map[string]struct{}{}
	}
	return parseLegacyPSOutput(fallbackOut)
}

func parsePackageLines(out string) []string {
	var pkgs []string
	for _, rawLine := range strings.Split(out, "\n") {
		line := strings.TrimSpace(rawLine)
		if !strings.HasPrefix(line, "package:") {
			continue
		}
		pkg := strings.TrimSpace(strings.TrimPrefix(line, "package:"))
		if pkg != "" {
			pkgs = append(pkgs, pkg)
		}
	}
	return pkgs
}

func parsePSNamesOutput(out string) (map[string]struct{}, bool) {
	trimmed := strings.TrimSpace(out)
	if trimmed == "" {
		return nil, false
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "ps:") || strings.Contains(lower, "bad -") || strings.Contains(lower, "unknown option") || strings.Contains(lower, "invalid option") {
		return nil, false
	}

	running := make(map[string]struct{})
	validLines := 0
	for _, rawLine := range strings.Split(trimmed, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.EqualFold(line, "NAME") {
			continue
		}
		// If columns exist (unexpected full ps format), pick the last whitespace token.
		fields := strings.Fields(line)
		name := fields[len(fields)-1]
		validLines++
		recordRunningProcess(running, name)
	}
	if validLines == 0 {
		return nil, false
	}
	return running, true
}

func parseLegacyPSOutput(out string) map[string]struct{} {
	running := make(map[string]struct{})
	for _, rawLine := range strings.Split(out, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		last := fields[len(fields)-1]
		if strings.EqualFold(last, "NAME") {
			continue
		}
		recordRunningProcess(running, last)
	}
	return running
}

func recordRunningProcess(set map[string]struct{}, procName string) {
	procName = strings.TrimSpace(procName)
	if procName == "" || strings.HasPrefix(procName, "[") {
		return
	}
	set[procName] = struct{}{}
	if base, _, hasColon := strings.Cut(procName, ":"); hasColon && base != "" {
		set[base] = struct{}{}
	}
}

// InstallAPK pushes localAPKPath to `/data/local/tmp/aerotest-install-<rand>.apk`, executes
// `pm install -r -t`, checks for `"Success"`, and unconditionally deletes the temporary APK in defer.
func (c *Client) InstallAPK(ctx context.Context, serial string, localAPKPath string) error {
	serial = strings.TrimSpace(serial)
	if serial == "" {
		return errors.New("adb install apk: device serial must not be empty")
	}
	localAPKPath = strings.TrimSpace(localAPKPath)
	if localAPKPath == "" {
		return errors.New("adb install apk: localAPKPath must not be empty")
	}

	installCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		installCtx, cancel = context.WithTimeout(ctx, DefaultInstallTimeout)
		defer cancel()
	}

	randSuffix, err := randomTempHex(8)
	if err != nil {
		return fmt.Errorf("adb install apk: generate temp id: %w", err)
	}
	remotePath := "/data/local/tmp/aerotest-install-" + randSuffix + ".apk"

	defer func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), cleanupRemoteTimeout)
		defer cleanCancel()
		_, _ = c.ShellCommandWithTimeout(cleanCtx, serial, "rm -f "+remotePath, cleanupRemoteTimeout)
	}()

	if err := c.PushFile(installCtx, serial, localAPKPath, remotePath, 0o644); err != nil {
		return fmt.Errorf("adb install apk push on %s: %w", serial, err)
	}

	pmTimeout := DefaultInstallTimeout
	if dl, ok := installCtx.Deadline(); ok {
		rem := time.Until(dl)
		if rem <= 0 {
			return fmt.Errorf("adb install apk on %s: %w", serial, context.DeadlineExceeded)
		}
		pmTimeout = rem
	}

	out, err := c.ShellCommandWithTimeout(installCtx, serial, "pm install -r -t "+remotePath, pmTimeout)
	if err != nil {
		return fmt.Errorf("adb install apk on %s: %w", serial, err)
	}
	if !strings.Contains(out, "Success") {
		detail := strings.TrimSpace(out)
		if detail == "" {
			detail = "INSTALL_FAILED_UNKNOWN (no Success marker)"
		}
		return fmt.Errorf("adb install apk on %s failed: %s", serial, detail)
	}
	return nil
}

// UninstallPackage validates pkg and runs `pm uninstall <pkg>`.
func (c *Client) UninstallPackage(ctx context.Context, serial string, pkg string) error {
	serial = strings.TrimSpace(serial)
	if serial == "" {
		return errors.New("adb uninstall: device serial must not be empty")
	}
	if err := ValidatePackageName(pkg); err != nil {
		return err
	}

	out, err := c.ShellCommandWithTimeout(ctx, serial, "pm uninstall "+pkg, defaultAppActionTimeout)
	if err != nil {
		return fmt.Errorf("adb uninstall %s on %s: %w", pkg, serial, err)
	}
	if !strings.Contains(out, "Success") {
		detail := strings.TrimSpace(out)
		if detail == "" {
			detail = "DELETE_FAILED_UNKNOWN"
		}
		return fmt.Errorf("adb uninstall %s on %s failed: %s", pkg, serial, detail)
	}
	return nil
}

// LaunchPackage validates pkg, resolves its main launcher component via `cmd package resolve-activity`,
// starts it via `am start -W -n '<component>'`, and falls back to `monkey` if resolution or `am start` fails.
func (c *Client) LaunchPackage(ctx context.Context, serial string, pkg string) error {
	serial = strings.TrimSpace(serial)
	if serial == "" {
		return errors.New("adb launch: device serial must not be empty")
	}
	if err := ValidatePackageName(pkg); err != nil {
		return err
	}

	resolveCmd := "cmd package resolve-activity --brief -c android.intent.category.LAUNCHER " + pkg
	if resolveOut, err := c.ShellCommandWithTimeout(ctx, serial, resolveCmd, defaultAppActionTimeout); err == nil {
		if comp := extractResolvedActivityComponent(resolveOut); comp != "" {
			startOut, startErr := c.ShellCommandWithTimeout(ctx, serial, "am start -W -n '"+comp+"'", defaultAppActionTimeout)
			if startErr == nil && !hasAMStartFailure(startOut) {
				return nil
			}
		}
	}

	monkeyCmd := fmt.Sprintf("monkey -p %s -c android.intent.category.LAUNCHER 1", pkg)
	monkeyOut, err := c.ShellCommandWithTimeout(ctx, serial, monkeyCmd, defaultAppActionTimeout)
	if err != nil {
		return fmt.Errorf("adb launch %s on %s: %w", pkg, serial, err)
	}
	lower := strings.ToLower(monkeyOut)
	if strings.Contains(lower, "no activities found") || strings.Contains(lower, "monkey aborted") {
		return fmt.Errorf("adb launch %s on %s failed: %s", pkg, serial, strings.TrimSpace(monkeyOut))
	}
	return nil
}

// ForceStopPackage validates pkg and executes `am force-stop <pkg>`.
func (c *Client) ForceStopPackage(ctx context.Context, serial string, pkg string) error {
	serial = strings.TrimSpace(serial)
	if serial == "" {
		return errors.New("adb force-stop: device serial must not be empty")
	}
	if err := ValidatePackageName(pkg); err != nil {
		return err
	}
	_, err := c.ShellCommandWithTimeout(ctx, serial, "am force-stop "+pkg, defaultAppActionTimeout)
	if err != nil {
		return fmt.Errorf("adb force-stop %s on %s: %w", pkg, serial, err)
	}
	return nil
}

func extractResolvedActivityComponent(out string) string {
	lines := strings.Split(out, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.Contains(line, "=") || strings.Contains(line, " ") {
			continue
		}
		if activityCompPattern.MatchString(line) {
			return line
		}
	}
	return ""
}

func hasAMStartFailure(out string) bool {
	lower := strings.ToLower(out)
	return strings.Contains(lower, "error:") ||
		strings.Contains(lower, "error type") ||
		strings.Contains(lower, "exception") ||
		strings.Contains(lower, "unable to resolve")
}

func randomTempHex(numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
