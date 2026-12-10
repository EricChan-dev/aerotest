package ios

import (
	"context"
	"os/exec"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	DefaultXctraceTimeout = 5 * time.Second
)

var (
	osVersionPattern = regexp.MustCompile(`^\d+(\.\d+)*$`)
	iosUDIDPattern   = regexp.MustCompile(`^([0-9a-fA-F]{40}|[0-9a-fA-F]{8}-[0-9a-fA-F]{16})$`)
)

// XctraceDevice represents an active iOS/iPadOS physical device parsed from `xcrun xctrace list devices`.
type XctraceDevice struct {
	Name      string
	OSVersion string
	UDID      string
}

// DiscoverConfig configures dual-stack iOS discovery (usbmuxd + macOS xctrace).
type DiscoverConfig struct {
	USBMux        *USBMuxClient
	XctraceRunner func(ctx context.Context) (string, error)
	DisableXctrace bool
}

// Discoverer merges pure-Go usbmuxd + lockdownd inspection with macOS `xcrun xctrace list devices`.
type Discoverer struct {
	usbmux         *USBMuxClient
	xctraceRunner  func(ctx context.Context) (string, error)
	disableXctrace bool
}

// NewDiscoverer creates a dual-stack iOS device discoverer.
func NewDiscoverer(cfg DiscoverConfig) *Discoverer {
	mux := cfg.USBMux
	if mux == nil {
		mux = NewUSBMuxClient("")
	}
	runner := cfg.XctraceRunner
	if runner == nil && !cfg.DisableXctrace && runtime.GOOS == "darwin" {
		runner = defaultXctraceRunner
	}
	return &Discoverer{
		usbmux:         mux,
		xctraceRunner:  runner,
		disableXctrace: cfg.DisableXctrace,
	}
}

// USBMux returns the underlying pure-Go usbmuxd client.
func (d *Discoverer) USBMux() *USBMuxClient {
	return d.usbmux
}

func defaultXctraceRunner(ctx context.Context) (string, error) {
	tCtx, cancel := context.WithTimeout(ctx, DefaultXctraceTimeout)
	defer cancel()

	cmd := exec.CommandContext(tCtx, "xcrun", "xctrace", "list", "devices")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// ParseXctraceDevices extracts active physical iOS/iPadOS devices exclusively from the `== Devices ==` section
// of `xcrun xctrace list devices`, ignoring the Mac host, `== Devices Offline ==`, and `== Simulators ==`.
func ParseXctraceDevices(output string) []XctraceDevice {
	var results []XctraceDevice
	seen := make(map[string]bool)
	inActiveDevicesSection := false

	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "==") && strings.HasSuffix(line, "==") {
			section := strings.TrimSpace(strings.Trim(line, "="))
			inActiveDevicesSection = strings.EqualFold(section, "Devices")
			continue
		}
		if !inActiveDevicesSection {
			continue
		}

		dev, ok := parseSingleXctraceDeviceLine(line)
		if !ok {
			continue
		}
		key := strings.ToLower(dev.UDID)
		if !seen[key] {
			seen[key] = true
			results = append(results, dev)
		}
	}
	return results
}

func parseSingleXctraceDeviceLine(line string) (XctraceDevice, bool) {
	// Expected active iOS device line format: "<Name> (<OSVersion>) (<UDID>)"
	// Parse from the right so device names containing parentheses are preserved accurately.
	if !strings.HasSuffix(line, ")") {
		return XctraceDevice{}, false
	}
	lastOpen := strings.LastIndexByte(line, '(')
	if lastOpen <= 0 {
		return XctraceDevice{}, false
	}
	udid := strings.TrimSpace(line[lastOpen+1 : len(line)-1])
	prefix := strings.TrimSpace(line[:lastOpen])

	if !strings.HasSuffix(prefix, ")") {
		// Mac host line has only one trailing "(UUID)" without an "(OSVersion)" group.
		return XctraceDevice{}, false
	}
	verOpen := strings.LastIndexByte(prefix, '(')
	if verOpen <= 0 {
		return XctraceDevice{}, false
	}
	osVer := strings.TrimSpace(prefix[verOpen+1 : len(prefix)-1])
	name := strings.TrimSpace(prefix[:verOpen])

	if name == "" || !osVersionPattern.MatchString(osVer) {
		return XctraceDevice{}, false
	}
	if isMacHostModelName(name) {
		return XctraceDevice{}, false
	}
	if !iosUDIDPattern.MatchString(udid) {
		return XctraceDevice{}, false
	}
	return XctraceDevice{
		Name:      name,
		OSVersion: osVer,
		UDID:      udid,
	}, true
}

func isMacHostModelName(name string) bool {
	lower := strings.ToLower(name)
	for _, macKeyword := range []string{"macbook", "imac", "mac mini", "mac studio", "mac pro"} {
		if strings.Contains(lower, macKeyword) {
			return true
		}
	}
	return false
}

type muxInspectedDevice struct {
	mux      USBMuxDevice
	lockdown LockdownValues
	battery  int
	hasBat   bool
}

// DiscoverDevices runs usbmuxd + lockdownd inspection and (on macOS) bounded `xcrun xctrace list devices`
// concurrently, returning merged online iOS DeviceSnapshots.
func (d *Discoverer) DiscoverDevices(ctx context.Context) ([]protocol.DeviceSnapshot, error) {
	var (
		wg         sync.WaitGroup
		muxDevs    []muxInspectedDevice
		muxErr     error
		xcDevs     []XctraceDevice
		xcErr      error
	)

	if d.usbmux != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			list, err := d.usbmux.ListDevices(ctx)
			if err != nil {
				muxErr = err
				return
			}
			inspected := make([]muxInspectedDevice, len(list))
			var iwg sync.WaitGroup
			for i, item := range list {
				iwg.Add(1)
				go func(idx int, dev USBMuxDevice) {
					defer iwg.Done()
					entry := muxInspectedDevice{mux: dev}
					if ld, ldErr := d.usbmux.QueryLockdowndValues(ctx, dev.DeviceID); ldErr == nil {
						entry.lockdown = ld
					}
					if bat, bErr := d.usbmux.ReadBattery(ctx, dev.DeviceID); bErr == nil {
						entry.battery = bat
						entry.hasBat = true
					}
					inspected[idx] = entry
				}(i, item)
			}
			iwg.Wait()
			muxDevs = inspected
		}()
	}

	if d.xctraceRunner != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out, err := d.xctraceRunner(ctx)
			if err != nil {
				xcErr = err
				return
			}
			xcDevs = ParseXctraceDevices(out)
		}()
	}

	wg.Wait()

	if len(muxDevs) == 0 && len(xcDevs) == 0 {
		if muxErr != nil && xcErr != nil {
			return nil, muxErr
		}
		return nil, nil
	}

	xcByKey := make(map[string]XctraceDevice, len(xcDevs))
	for _, xd := range xcDevs {
		xcByKey[strings.ToLower(xd.UDID)] = xd
	}

	merged := make(map[string]protocol.DeviceSnapshot)

	for _, md := range muxDevs {
		key := strings.ToLower(md.mux.SerialNumber)
		xd, hasXC := xcByKey[key]

		osVer := md.lockdown.ProductVersion
		if osVer == "" && hasXC {
			osVer = xd.OSVersion
		}
		nameHint := ""
		if hasXC {
			nameHint = xd.Name
		}
		if nameHint == "" {
			nameHint = md.lockdown.DeviceName
		}

		spec := LookupIOSModel(md.lockdown.ProductType, nameHint)
		modelName := spec.Name
		if md.lockdown.ProductType == "" && md.lockdown.DeviceName != "" && modelName == "iPhone" {
			modelName = md.lockdown.DeviceName
		}

		abi := md.lockdown.CPUArchitecture
		if abi == "" {
			abi = "arm64"
		}

		connType := protocol.ConnectionUSB
		if strings.EqualFold(md.mux.ConnectionType, "Network") || strings.EqualFold(md.mux.ConnectionType, "wifi") {
			connType = protocol.ConnectionWiFi
		}

		battery := 100
		if md.hasBat {
			battery = md.battery
		}

		merged[key] = protocol.DeviceSnapshot{
			Serial:         md.mux.SerialNumber,
			WorkspaceID:    protocol.DefaultWorkspaceID,
			Platform:       protocol.PlatformIOS,
			ConnectionType: connType,
			Brand:          "Apple",
			Model:          modelName,
			AndroidVersion: osVer,
			SDKInt:         parseMajorVersion(osVer),
			ABI:            abi,
			Width:          spec.Width,
			Height:         spec.Height,
			Battery:        battery,
			State:          protocol.DeviceStateIdle,
			LastOnlineAt:   time.Now().UnixMilli(),
		}
	}

	for _, xd := range xcDevs {
		key := strings.ToLower(xd.UDID)
		if _, exists := merged[key]; exists {
			continue
		}
		spec := LookupIOSModel("", xd.Name)
		merged[key] = protocol.DeviceSnapshot{
			Serial:         xd.UDID,
			WorkspaceID:    protocol.DefaultWorkspaceID,
			Platform:       protocol.PlatformIOS,
			ConnectionType: protocol.ConnectionUSB,
			Brand:          "Apple",
			Model:          spec.Name,
			AndroidVersion: xd.OSVersion,
			SDKInt:         parseMajorVersion(xd.OSVersion),
			ABI:            "arm64",
			Width:          spec.Width,
			Height:         spec.Height,
			Battery:        100,
			State:          protocol.DeviceStateIdle,
			LastOnlineAt:   time.Now().UnixMilli(),
		}
	}

	out := make([]protocol.DeviceSnapshot, 0, len(merged))
	for _, snap := range merged {
		out = append(out, snap)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Serial < out[j].Serial
	})
	return out, nil
}

func parseMajorVersion(ver string) int {
	ver = strings.TrimSpace(ver)
	if ver == "" {
		return 0
	}
	head := ver
	if dot := strings.IndexByte(ver, '.'); dot > 0 {
		head = ver[:dot]
	}
	n, _ := strconv.Atoi(head)
	return n
}
