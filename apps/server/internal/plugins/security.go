package plugins

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	PluginToolPrefix      = "plugin_"
	defaultHTTPTimeout    = 15 * time.Second
	maxSafeRedirectHops   = 3
	maxPluginOutputBytes  = 1 << 20 // 1 MiB response/stdout cap
)

var (
	aliyunMetadataAddr = netip.MustParseAddr("100.100.100.200")
	cgnatIPv4Prefix    = netip.MustParsePrefix("100.64.0.0/10")
)

// ParseCIDRList parses a comma-separated list of IPv4/IPv6 CIDR prefixes
// (e.g. from AEROTEST_WEBHOOK_ALLOW_PRIVATE_CIDRS).
func ParseCIDRList(raw string) ([]netip.Prefix, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	parts := strings.Split(trimmed, ",")
	out := make([]netip.Prefix, 0, len(parts))
	for _, part := range parts {
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}
		pfx, err := netip.ParsePrefix(item)
		if err != nil || !pfx.IsValid() {
			return nil, fmt.Errorf("plugins: invalid CIDR prefix %q", item)
		}
		out = append(out, pfx.Masked())
	}
	return out, nil
}

// IsAllowedTargetIP enforces outbound SSRF network policy:
//   - Link-local / cloud metadata (169.254.0.0/16, fe80::/10, 100.100.100.200), unspecified (0.0.0.0, ::),
//     and multicast addresses are blocked UNCONDITIONALLY.
//   - Loopback, RFC1918/ULA private, and CGNAT (100.64.0.0/10) addresses are blocked UNLESS contained
//     within allowPrivateCIDRs.
func IsAllowedTargetIP(addr netip.Addr, allowPrivateCIDRs []netip.Prefix) error {
	if !addr.IsValid() {
		return errors.New("plugins: invalid target IP address")
	}
	clean := addr.WithZone("").Unmap()

	// 1. Unconditional SSRF blocks (never overridden by allowPrivateCIDRs)
	if protocol.IsBlockedSSRFAddr(addr) || protocol.IsBlockedSSRFAddr(clean) {
		return fmt.Errorf("plugins: target IP %s blocked unconditionally by SSRF metadata/link-local policy", clean.String())
	}
	if clean == aliyunMetadataAddr {
		return fmt.Errorf("plugins: target IP %s blocked unconditionally by SSRF cloud metadata policy", clean.String())
	}
	if clean.IsMulticast() || clean.IsInterfaceLocalMulticast() {
		return fmt.Errorf("plugins: target multicast IP %s blocked by SSRF policy", clean.String())
	}

	// 2. Private / loopback / CGNAT check with explicit CIDR allowlist
	isInternal := clean.IsLoopback() || clean.IsPrivate() || (clean.Is4() && cgnatIPv4Prefix.Contains(clean))
	if isInternal {
		for _, pfx := range allowPrivateCIDRs {
			if pfx.Contains(clean) || pfx.Contains(addr.WithZone("")) {
				return nil
			}
		}
		return fmt.Errorf("plugins: internal/private IP %s blocked by SSRF policy (not in allowPrivateCIDRs)", clean.String())
	}

	return nil
}

// ValidateOutboundHTTPURL checks URL scheme (http/https), host presence, absence of userinfo credentials,
// and blocks known cloud metadata hostnames and unconditional SSRF literal IPs (link-local, metadata, unspecified, multicast).
func ValidateOutboundHTTPURL(rawURL string) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, errors.New("plugins: endpoint URL must not be empty")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, fmt.Errorf("plugins: endpoint URL %q must use http:// or https://", rawURL)
	}
	if parsed.User != nil {
		return nil, errors.New("plugins: endpoint URL must not contain userinfo credentials")
	}
	host := strings.TrimSpace(parsed.Hostname())
	if host == "" {
		return nil, errors.New("plugins: endpoint URL must specify a host")
	}
	lowerHost := strings.ToLower(strings.TrimSuffix(host, "."))
	switch lowerHost {
	case "metadata.google.internal", "metadata.goog", "metadata", "instance-data":
		return nil, fmt.Errorf("plugins: endpoint host %q blocked by SSRF metadata policy", host)
	}
	if parsedIP, parseErr := netip.ParseAddr(host); parseErr == nil {
		clean := parsedIP.WithZone("").Unmap()
		if protocol.IsBlockedSSRFAddr(parsedIP) || protocol.IsBlockedSSRFAddr(clean) ||
			clean == aliyunMetadataAddr || clean.IsMulticast() || clean.IsInterfaceLocalMulticast() {
			return nil, fmt.Errorf("plugins: endpoint IP %s blocked unconditionally by SSRF policy", clean.String())
		}
	}
	return parsed, nil
}

// NewSafeHTTPClient constructs an SSRF-hardened *http.Client that disables ambient HTTP_PROXY bypass,
// validates resolved IPs at dial time (preventing DNS rebinding), caps redirects at <= 3 hops,
// blocks https -> http scheme downgrades, and strips sensitive headers on cross-origin redirects.
func NewSafeHTTPClient(timeout time.Duration, allowPrivateCIDRs []netip.Prefix) *http.Client {
	if timeout <= 0 {
		timeout = defaultHTTPTimeout
	}
	cidrsCopy := append([]netip.Prefix(nil), allowPrivateCIDRs...)
	dialer := &net.Dialer{Timeout: min(timeout, 8*time.Second)}

	transport := &http.Transport{
		Proxy: nil, // Explicitly disable ambient HTTP_PROXY/HTTPS_PROXY so DialContext IP inspection cannot be bypassed.
		DialContext: newSafeDialContext(
			dialer,
			net.DefaultResolver.LookupNetIP,
			cidrsCopy,
		),
		TLSHandshakeTimeout:   min(timeout, 8*time.Second),
		ResponseHeaderTimeout: timeout,
		IdleConnTimeout:       30 * time.Second,
		MaxIdleConnsPerHost:   4,
	}

	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxSafeRedirectHops {
				return fmt.Errorf("plugins: exceeded maximum of %d HTTP redirects", maxSafeRedirectHops)
			}
			if len(via) > 0 && strings.EqualFold(via[0].URL.Scheme, "https") && !strings.EqualFold(req.URL.Scheme, "https") {
				return errors.New("plugins: unsafe HTTPS to HTTP redirect downgrade blocked")
			}
			parsed, err := ValidateOutboundHTTPURL(req.URL.String())
			if err != nil {
				return fmt.Errorf("plugins: unsafe redirect blocked: %w", err)
			}
			if parsedIP, parseErr := netip.ParseAddr(parsed.Hostname()); parseErr == nil {
				if err := IsAllowedTargetIP(parsedIP, cidrsCopy); err != nil {
					return fmt.Errorf("plugins: redirect target IP blocked: %w", err)
				}
			}
			if len(via) > 0 && isCrossOriginRedirect(via[0].URL, req.URL) {
				stripSensitiveCrossOriginHeaders(req.Header)
			}
			return nil
		},
	}
}

func isCrossOriginRedirect(origin, target *url.URL) bool {
	if origin == nil || target == nil {
		return true
	}
	return !strings.EqualFold(origin.Scheme, target.Scheme) || !strings.EqualFold(origin.Host, target.Host)
}

func stripSensitiveCrossOriginHeaders(hdr http.Header) {
	for k := range hdr {
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "accept", "user-agent", "content-type":
			// Safe representation metadata headers
		default:
			delete(hdr, k)
		}
	}
}

var safeBaseEnvKeys = map[string]bool{
	"PATH":          true,
	"HOME":          true,
	"USERPROFILE":   true,
	"TMPDIR":        true,
	"TMP":           true,
	"TEMP":          true,
	"LANG":          true,
	"LC_ALL":        true,
	"LC_CTYPE":      true,
	"USER":          true,
	"LOGNAME":       true,
	"SHELL":         true,
	"SYSTEMROOT":    true,
	"COMSPEC":       true,
	"PATHEXT":       true,
	"SSL_CERT_FILE": true,
	"SSL_CERT_DIR":  true,
	"PYTHONPATH":    true,
	"NODE_PATH":     true,
}

func isForbiddenSubprocessEnvKey(upperKey string) bool {
	if strings.HasPrefix(upperKey, "AEROTEST_") ||
		strings.HasPrefix(upperKey, "LD_") ||
		strings.HasPrefix(upperKey, "DYLD_") {
		return true
	}
	switch upperKey {
	case "BASH_ENV", "ENV", "SHELLOPTS", "BASHOPTS":
		return true
	default:
		return false
	}
}

// SanitizedSubprocessEnv builds a clean, deterministic subprocess environment slice containing ONLY
// safe OS base variables (never leaking AEROTEST_* secrets) merged with validated extra variables.
// Dangerous dynamic loader or shell startup injection keys (LD_*, DYLD_*, BASH_ENV, ENV, AEROTEST_*) in extra are rejected.
func SanitizedSubprocessEnv(extra map[string]string) ([]string, error) {
	merged := make(map[string]string, 24+len(extra))
	keyCase := make(map[string]string, 24+len(extra))

	for _, kv := range os.Environ() {
		eq := strings.IndexByte(kv, '=')
		if eq <= 0 {
			continue
		}
		k := kv[:eq]
		v := kv[eq+1:]
		upper := strings.ToUpper(k)
		if isForbiddenSubprocessEnvKey(upper) {
			continue
		}
		if safeBaseEnvKeys[upper] || strings.HasPrefix(upper, "XDG_") {
			merged[upper] = v
			keyCase[upper] = k
		}
	}

	for rawK, v := range extra {
		cleanK := strings.TrimSpace(rawK)
		if cleanK == "" {
			continue
		}
		if strings.ContainsAny(cleanK, "=\x00") || strings.ContainsRune(v, '\x00') {
			return nil, fmt.Errorf("plugins: invalid subprocess environment variable %q", rawK)
		}
		upper := strings.ToUpper(cleanK)
		if isForbiddenSubprocessEnvKey(upper) {
			return nil, fmt.Errorf("plugins: forbidden subprocess environment variable %q", cleanK)
		}
		merged[upper] = v
		keyCase[upper] = cleanK
	}

	keys := make([]string, 0, len(merged))
	for upper := range merged {
		keys = append(keys, upper)
	}
	sort.Strings(keys)

	// Always return a non-nil slice so exec.Cmd never falls back to raw os.Environ().
	envSlice := make([]string, 0, max(1, len(keys)))
	for _, upper := range keys {
		envSlice = append(envSlice, keyCase[upper]+"="+merged[upper])
	}
	return envSlice, nil
}

func newSafeDialContext(
	dialer *net.Dialer,
	lookupFn func(ctx context.Context, network, host string) ([]netip.Addr, error),
	allowPrivateCIDRs []netip.Prefix,
) func(ctx context.Context, network, addr string) (net.Conn, error) {
	if dialer == nil {
		dialer = &net.Dialer{Timeout: 5 * time.Second}
	}
	if lookupFn == nil {
		lookupFn = net.DefaultResolver.LookupNetIP
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		host = strings.Trim(host, "[]")
		lowerHost := strings.ToLower(strings.TrimSuffix(host, "."))
		switch lowerHost {
		case "metadata.google.internal", "metadata.goog", "metadata", "instance-data":
			return nil, fmt.Errorf("plugins: host %q blocked by SSRF metadata policy", host)
		}

		if parsedIP, parseErr := netip.ParseAddr(host); parseErr == nil {
			if err := IsAllowedTargetIP(parsedIP, allowPrivateCIDRs); err != nil {
				return nil, err
			}
			clean := parsedIP.WithZone("").Unmap()
			return dialer.DialContext(ctx, network, net.JoinHostPort(clean.String(), port))
		}

		ips, err := lookupFn(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("plugins: DNS lookup returned no IP addresses for %q", host)
		}

		var safeAddr netip.Addr
		for _, ip := range ips {
			if err := IsAllowedTargetIP(ip, allowPrivateCIDRs); err != nil {
				return nil, fmt.Errorf("plugins: resolved IP for %q rejected: %w", host, err)
			}
			if !safeAddr.IsValid() {
				safeAddr = ip.WithZone("").Unmap()
			}
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(safeAddr.String(), port))
	}
}

// SanitizeSlug converts an identifier (pluginID or connectorID) into a lowercase snake_case slug
// safe for tool namespace prefixes (replacing '-' and non-alphanumerics with '_').
func SanitizeSlug(id string) string {
	trimmed := strings.ToLower(strings.TrimSpace(id))
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	for _, r := range trimmed {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

// QualifiedToolName returns "plugin_<pluginSlug>__<toolName>" (e.g. "plugin_qa_smoke_pack__relaunch_and_wait").
func QualifiedToolName(pluginID, toolName string) string {
	return PluginToolPrefix + SanitizeSlug(pluginID) + "__" + strings.TrimSpace(toolName)
}

// ParseQualifiedToolName splits "plugin_<pluginSlug>__<toolName>" into (pluginSlug, toolName, true).
func ParseQualifiedToolName(qualified string) (pluginSlug string, toolName string, ok bool) {
	trimmed := strings.TrimSpace(qualified)
	if !strings.HasPrefix(trimmed, PluginToolPrefix) {
		return "", "", false
	}
	rest := strings.TrimPrefix(trimmed, PluginToolPrefix)
	idx := strings.Index(rest, "__")
	if idx <= 0 {
		return "", "", false
	}
	slug := strings.TrimSpace(rest[:idx])
	tool := strings.TrimSpace(rest[idx+2:])
	if slug == "" || tool == "" {
		return "", "", false
	}
	return slug, tool, true
}
