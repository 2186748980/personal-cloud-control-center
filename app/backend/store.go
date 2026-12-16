package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct {
	db            *sql.DB
	cfg           Config
	sessionSecret []byte
	auditMu       chan struct{}
}

func OpenStore(cfg Config) (*Store, error) {
	if strings.TrimSpace(cfg.DataDir) == "" {
		return nil, errors.New("data directory is required")
	}
	if err := os.MkdirAll(cfg.DataDir, 0700); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	_ = os.Chmod(cfg.DataDir, 0700)

	db, err := sql.Open("sqlite", filepath.Join(cfg.DataDir, "controlcenter.db"))
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	s := &Store{
		db:      db,
		cfg:     cfg,
		auditMu: make(chan struct{}, 1),
	}
	s.auditMu <- struct{}{}

	_ = os.Chmod(filepath.Join(cfg.DataDir, "controlcenter.db"), 0600)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}
	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA foreign_keys=ON",
		"PRAGMA busy_timeout=5000",
	} {
		if _, err := db.Exec(pragma); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("%s: %w", pragma, err)
		}
	}

	schema := []string{
		`CREATE TABLE IF NOT EXISTS users (
			id TEXT PRIMARY KEY,
			username TEXT NOT NULL UNIQUE,
			password_hash TEXT NOT NULL,
			role TEXT NOT NULL,
			created_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS sessions (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			token_hash TEXT NOT NULL UNIQUE,
			created_at INTEGER NOT NULL,
			last_seen_at INTEGER NOT NULL,
			absolute_expires_at INTEGER NOT NULL,
			revoked_at INTEGER
		)`,
		`CREATE TABLE IF NOT EXISTS audit_log (
			seq INTEGER PRIMARY KEY AUTOINCREMENT,
			event_id TEXT NOT NULL UNIQUE,
			actor TEXT NOT NULL,
			action TEXT NOT NULL,
			target TEXT NOT NULL,
			outcome TEXT NOT NULL,
			operation_id TEXT NOT NULL,
			safe_params_digest TEXT NOT NULL,
			prev_hash TEXT NOT NULL,
			event_hash TEXT NOT NULL,
			created_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS dashboard_layouts (
			user_id TEXT NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
			schema_version INTEGER NOT NULL,
			revision INTEGER NOT NULL,
			modules_json TEXT NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS confirmation_requests (
			jti TEXT NOT NULL UNIQUE,
			operation_id TEXT NOT NULL,
			actor_id TEXT NOT NULL,
			action TEXT NOT NULL,
			target_id TEXT NOT NULL,
			params_digest TEXT NOT NULL,
			expires_at INTEGER NOT NULL,
			state TEXT NOT NULL,
			consumed_at INTEGER
		)`,
		`CREATE TABLE IF NOT EXISTS kv (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`,
	}
	for _, stmt := range schema {
		if _, err := db.Exec(stmt); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("create schema: %w", err)
		}
	}

	if err := s.initializeSessionSecret(); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := s.initializeAdmin(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) initializeSessionSecret() error {
	if s.cfg.SessionSecret != "" {
		s.sessionSecret = []byte(s.cfg.SessionSecret)
		return nil
	}

	var stored string
	err := s.db.QueryRow(`SELECT value FROM kv WHERE key='session_secret'`).Scan(&stored)
	if err == nil {
		decoded, decodeErr := base64.RawURLEncoding.DecodeString(stored)
		if decodeErr != nil || len(decoded) < 32 {
			return errors.New("invalid stored session secret")
		}
		s.sessionSecret = decoded
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("read session secret: %w", err)
	}

	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return fmt.Errorf("generate session secret: %w", err)
	}
	encoded := base64.RawURLEncoding.EncodeToString(secret)
	if _, err := s.db.Exec(`INSERT INTO kv(key,value) VALUES('session_secret',?)`, encoded); err != nil {
		return fmt.Errorf("store session secret: %w", err)
	}
	s.sessionSecret = secret
	return nil
}

func (s *Store) initializeAdmin() error {
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return fmt.Errorf("count users: %w", err)
	}
	if count != 0 || s.cfg.AdminPassword == "" {
		return nil
	}
	passwordHash, err := HashPassword(s.cfg.AdminPassword)
	if err != nil {
		return fmt.Errorf("hash admin password: %w", err)
	}
	username := s.cfg.AdminUsername
	if username == "" {
		username = "admin"
	}
	id, err := randomID(16)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(
		`INSERT INTO users(id,username,password_hash,role,created_at) VALUES(?,?,?,?,?)`,
		id, username, passwordHash, "admin", time.Now().Unix(),
	)
	if err != nil {
		return fmt.Errorf("create initial admin: %w", err)
	}
	return nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) DB() *sql.DB {
	if s == nil {
		return nil
	}
	return s.db
}

func randomID(size int) (string, error) {
	b := make([]byte, size)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate random identifier: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
