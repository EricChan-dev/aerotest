package store

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

const (
	DriverSQLite   = "sqlite"
	DriverPostgres = "postgres"
)

var (
	dsnURLAuthorityPattern = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^/\s"'<>?#)` + "`" + `]+)`)
	dsnQuotedKVPattern     = regexp.MustCompile(`(?i)(\b[a-z0-9_.-]*(?:password|passwd|pwd|secret|token|api[_-]?key|access[_-]?key)[a-z0-9_.-]*\s*=\s*)(?:"[^"]*"|'[^']*')`)
	dsnInlineKVPattern     = regexp.MustCompile(`(?i)((?:[?&;\s]|^)[a-z0-9_.-]*(?:password|passwd|pwd|secret|token|api[_-]?key|access[_-]?key)[a-z0-9_.-]*\s*=\s*)([^\s&"';` + "`" + `]+)`)
)

// OpenConfig configures store.Open routing between pure-Go SQLite and PostgreSQL backends.
type OpenConfig struct {
	DatabaseURL  string
	SQLitePath   string
	MaxOpenConns int
	MaxIdleConns int
}

// IsPostgresURL reports whether raw starts with postgres:// or postgresql:// (case-insensitive).
func IsPostgresURL(raw string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(trimmed, "postgres://") || strings.HasPrefix(trimmed, "postgresql://")
}

// Open initializes a Store backed by PostgreSQL (when DatabaseURL starts with postgres:// or postgresql://)
// or SQLite (defaulting to SQLitePath), returning (store, driverName, err).
func Open(ctx context.Context, cfg OpenConfig) (Store, string, error) {
	rawURL := strings.TrimSpace(cfg.DatabaseURL)
	if IsPostgresURL(rawURL) {
		st, err := OpenPostgresWithPool(ctx, rawURL, cfg.MaxOpenConns, cfg.MaxIdleConns)
		if err != nil {
			return nil, DriverPostgres, sanitizeDSNError(err)
		}
		return st, DriverPostgres, nil
	}

	if rawURL != "" {
		lower := strings.ToLower(rawURL)
		if strings.HasPrefix(lower, "sqlite://") {
			target := strings.TrimSpace(rawURL[len("sqlite://"):])
			st, err := OpenSQLite(target)
			if err != nil {
				return nil, DriverSQLite, sanitizeDSNError(err)
			}
			return st, DriverSQLite, nil
		}
		if strings.Contains(rawURL, "://") && !strings.HasPrefix(lower, "file:") {
			return nil, "", fmt.Errorf("store: unsupported database URL scheme %q", redactDSN(rawURL))
		}
		st, err := OpenSQLite(rawURL)
		if err != nil {
			return nil, DriverSQLite, sanitizeDSNError(err)
		}
		return st, DriverSQLite, nil
	}

	sqlitePath := strings.TrimSpace(cfg.SQLitePath)
	if sqlitePath == "" {
		return nil, DriverSQLite, errors.New("store: either DatabaseURL or SQLitePath must not be empty")
	}
	st, err := OpenSQLite(sqlitePath)
	if err != nil {
		return nil, DriverSQLite, sanitizeDSNError(err)
	}
	return st, DriverSQLite, nil
}

func redactDSN(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err == nil && parsed.Scheme != "" {
		if parsed.User != nil {
			username := parsed.User.Username()
			if _, hasPwd := parsed.User.Password(); hasPwd {
				parsed.User = url.UserPassword(username, "REDACTED")
			} else if username != "" {
				parsed.User = url.User("REDACTED")
			}
		}
		q := parsed.Query()
		for k := range q {
			lk := strings.ToLower(k)
			if strings.Contains(lk, "pass") || strings.Contains(lk, "secret") || strings.Contains(lk, "token") || strings.Contains(lk, "key") {
				q.Set(k, "REDACTED")
			}
		}
		parsed.RawQuery = q.Encode()
		return redactDSNText(parsed.String())
	}
	return redactDSNText(trimmed)
}

func redactDSNText(s string) string {
	if s == "" {
		return ""
	}
	out := dsnURLAuthorityPattern.ReplaceAllStringFunc(s, func(match string) string {
		sepIdx := strings.Index(match, "://")
		if sepIdx < 0 {
			return match
		}
		schemePrefix := match[:sepIdx+3]
		authority := match[sepIdx+3:]
		atIdx := strings.LastIndexByte(authority, '@')
		if atIdx < 0 {
			return match
		}
		userinfo := authority[:atIdx]
		hostPort := authority[atIdx+1:]
		if colonIdx := strings.IndexByte(userinfo, ':'); colonIdx >= 0 {
			return schemePrefix + userinfo[:colonIdx] + ":REDACTED@" + hostPort
		}
		return schemePrefix + "REDACTED@" + hostPort
	})
	out = dsnQuotedKVPattern.ReplaceAllString(out, `${1}"REDACTED"`)
	out = dsnInlineKVPattern.ReplaceAllString(out, `${1}REDACTED`)
	return out
}

func sanitizeDSNError(err error) error {
	if err == nil {
		return nil
	}
	rawMsg := err.Error()
	cleanMsg := redactDSNText(rawMsg)
	var urlErr *url.Error
	if cleanMsg == rawMsg && !errors.As(err, &urlErr) {
		return err
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%s: %w", cleanMsg, context.DeadlineExceeded)
	case errors.Is(err, context.Canceled):
		return fmt.Errorf("%s: %w", cleanMsg, context.Canceled)
	default:
		return errors.New(cleanMsg)
	}
}
