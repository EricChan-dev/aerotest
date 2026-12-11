package store

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

const (
	DriverSQLite   = "sqlite"
	DriverPostgres = "postgres"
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
			return nil, DriverPostgres, err
		}
		return st, DriverPostgres, nil
	}

	if rawURL != "" {
		lower := strings.ToLower(rawURL)
		if strings.HasPrefix(lower, "sqlite://") {
			target := strings.TrimSpace(rawURL[len("sqlite://"):])
			st, err := OpenSQLite(target)
			if err != nil {
				return nil, DriverSQLite, err
			}
			return st, DriverSQLite, nil
		}
		if strings.Contains(rawURL, "://") && !strings.HasPrefix(lower, "file:") {
			return nil, "", fmt.Errorf("store: unsupported database URL scheme %q", redactDSN(rawURL))
		}
		st, err := OpenSQLite(rawURL)
		if err != nil {
			return nil, DriverSQLite, err
		}
		return st, DriverSQLite, nil
	}

	sqlitePath := strings.TrimSpace(cfg.SQLitePath)
	if sqlitePath == "" {
		return nil, DriverSQLite, errors.New("store: either DatabaseURL or SQLitePath must not be empty")
	}
	st, err := OpenSQLite(sqlitePath)
	if err != nil {
		return nil, DriverSQLite, err
	}
	return st, DriverSQLite, nil
}

func redactDSN(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" {
		return "[redacted-dsn]"
	}
	if parsed.User != nil {
		username := parsed.User.Username()
		if _, hasPwd := parsed.User.Password(); hasPwd {
			parsed.User = url.UserPassword(username, "REDACTED")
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
	return parsed.String()
}
