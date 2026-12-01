// Package authstore keeps the panel login account and the token signing key in
// their own table (panel_auth) of configflow.sqlite3. The table is not part of
// the configuration document: export, import and WebDAV backups never carry
// or overwrite it, while a copy of the database file keeps it.
//
// It stores only what it is given (a password hash, never a password) and does
// not decide whether login is enabled; package auth does.
package authstore

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver used by the store
)

const schema = "CREATE TABLE IF NOT EXISTS panel_auth (key TEXT PRIMARY KEY, value TEXT NOT NULL) WITHOUT ROWID"

const (
	keyUsername = "username"
	keyHash     = "password_hash"
	keySecret   = "signing_key"
	keyVersion  = "session_version"
)

// Account is the stored panel account. Username and PasswordHash are empty
// when no account is set. SessionVersion grows with every account change; a
// login token issued for an older version is no longer accepted.
type Account struct {
	Username       string
	PasswordHash   string
	SessionVersion int64
}

// Set reports whether an account is stored.
func (a Account) Set() bool { return a.Username != "" && a.PasswordHash != "" }

// Store is the panel_auth table of one database file.
type Store struct{ db *sql.DB }

// Open opens the existing database file at path (configflow.sqlite3); it never
// creates the file.
func Open(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	uri := (&url.URL{Scheme: "file", Path: filepath.ToSlash(absolute)}).String() +
		"?mode=rw&_pragma=busy_timeout(10000)&_pragma=synchronous(EXTRA)"
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return nil, fmt.Errorf("打开登录账号表: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetConnMaxIdleTime(time.Minute)
	return &Store{db: db}, nil
}

// Close releases the connection.
func (s *Store) Close() error { return s.db.Close() }

func missingTable(err error) bool {
	return err != nil && strings.Contains(err.Error(), "no such table")
}

func (s *Store) values(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT key, value FROM panel_auth")
	if missingTable(err) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取登录账号: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, fmt.Errorf("读取登录账号: %w", err)
		}
		out[key] = value
	}
	return out, rows.Err()
}

// Account reads the stored account; a file without the table has none.
func (s *Store) Account(ctx context.Context) (Account, error) {
	values, err := s.values(ctx)
	if err != nil {
		return Account{}, err
	}
	version, _ := strconv.ParseInt(values[keyVersion], 10, 64)
	return Account{Username: values[keyUsername], PasswordHash: values[keyHash], SessionVersion: version}, nil
}

// update runs edit on the current values inside one write transaction and
// stores the result.
func (s *Store) update(ctx context.Context, edit func(map[string]string)) (map[string]string, error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("写入登录账号: %w", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return nil, fmt.Errorf("写入登录账号: %w", err)
	}
	commit := false
	defer func() {
		if !commit {
			_, _ = conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK")
		}
	}()
	if _, err := conn.ExecContext(ctx, schema); err != nil {
		return nil, fmt.Errorf("创建登录账号表: %w", err)
	}
	rows, err := conn.QueryContext(ctx, "SELECT key, value FROM panel_auth")
	if err != nil {
		return nil, fmt.Errorf("读取登录账号: %w", err)
	}
	values := map[string]string{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			rows.Close()
			return nil, fmt.Errorf("读取登录账号: %w", err)
		}
		values[key] = value
	}
	rows.Close()
	before := map[string]string{}
	for k, v := range values {
		before[k] = v
	}
	edit(values)
	for key := range before {
		if _, kept := values[key]; !kept {
			if _, err := conn.ExecContext(ctx, "DELETE FROM panel_auth WHERE key = ?", key); err != nil {
				return nil, fmt.Errorf("写入登录账号: %w", err)
			}
		}
	}
	for key, value := range values {
		if before[key] == value {
			continue
		}
		if _, err := conn.ExecContext(ctx, "INSERT INTO panel_auth (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value", key, value); err != nil {
			return nil, fmt.Errorf("写入登录账号: %w", err)
		}
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return nil, fmt.Errorf("写入登录账号: %w", err)
	}
	commit = true
	return values, nil
}

func nextVersion(values map[string]string) {
	version, _ := strconv.ParseInt(values[keyVersion], 10, 64)
	values[keyVersion] = strconv.FormatInt(version+1, 10)
}

// SetAccount stores username and the password hash and ends every session
// issued before.
func (s *Store) SetAccount(ctx context.Context, username, passwordHash string) (Account, error) {
	if username == "" || passwordHash == "" {
		return Account{}, errors.New("用户名和密码哈希不能为空")
	}
	values, err := s.update(ctx, func(values map[string]string) {
		values[keyUsername], values[keyHash] = username, passwordHash
		nextVersion(values)
	})
	if err != nil {
		return Account{}, err
	}
	version, _ := strconv.ParseInt(values[keyVersion], 10, 64)
	return Account{Username: username, PasswordHash: passwordHash, SessionVersion: version}, nil
}

// ClearAccount removes the account (login off) and ends every session.
func (s *Store) ClearAccount(ctx context.Context) error {
	_, err := s.update(ctx, func(values map[string]string) {
		delete(values, keyUsername)
		delete(values, keyHash)
		nextVersion(values)
	})
	return err
}

// SigningKey returns the stored token signing key, creating a random one the
// first time.
func (s *Store) SigningKey(ctx context.Context) (string, error) {
	values, err := s.values(ctx)
	if err != nil {
		return "", err
	}
	if key := values[keySecret]; key != "" {
		return key, nil
	}
	values, err = s.update(ctx, func(values map[string]string) {
		if values[keySecret] == "" {
			b := make([]byte, 48)
			_, _ = rand.Read(b)
			values[keySecret] = base64.RawURLEncoding.EncodeToString(b)
		}
	})
	if err != nil {
		return "", err
	}
	return values[keySecret], nil
}
