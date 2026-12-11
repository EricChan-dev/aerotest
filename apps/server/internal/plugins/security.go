package plugins

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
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
// and blocks known cloud metadata hostnames.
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
	return parsed, nil
}

// NewSafeHTTPClient constructs an SSRF-hardened *http.Client that validates resolved IPs at dial time
// (preventing DNS rebinding), caps redirects at <= 3 hops, and re-validates redirect schemes/hosts.
func NewSafeHTTPClient(timeout time.Duration, allowPrivateCIDRs []netip.Prefix) *http.Client {
	if timeout <= 0 {
		timeout = defaultHTTPTimeout
	}
	cidrsCopy := append([]netip.Prefix(nil), allowPrivateCIDRs...)
	dialer := &net.Dialer{Timeout: min(timeout, 8*time.Second)}

	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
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
			if _, err := ValidateOutboundHTTPURL(req.URL.String()); err != nil {
				return fmt.Errorf("plugins: unsafe redirect blocked: %w", err)
			}
			return nil
		},
	}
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
