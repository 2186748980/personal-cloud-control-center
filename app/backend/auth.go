package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"crypto/pbkdf2"
)

const passwordIterations = 210000

func HashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	hash, err := pbkdf2.Key(sha256.New, password, salt, passwordIterations, 32)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s",
		passwordIterations,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash)), nil
}

func VerifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}
	var iterations int
	if _, err := fmt.Sscanf(parts[1], "%d", &iterations); err != nil || iterations < 1 || iterations > 10_000_000 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil || len(salt) < 8 || len(salt) > 1024 {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(expected) < 16 || len(expected) > 64 {
		return false
	}
	actual, err := pbkdf2.Key(sha256.New, password, salt, iterations, len(expected))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

func VerifyTOTP(secretBase32, code string, now time.Time) bool {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return false
	}
	for _, r := range code {
		if r < '0' || r > '9' {
			return false
		}
	}
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(
		strings.ToUpper(strings.TrimSpace(secretBase32)),
	)
	if err != nil || len(secret) == 0 {
		return false
	}
	counter := uint64(now.Unix() / 30)
	for offset := int64(-1); offset <= 1; offset++ {
		if offset < 0 && counter == 0 {
			continue
		}
		candidate := counter
		if offset < 0 {
			candidate--
		} else if offset > 0 {
			candidate++
		}
		if subtle.ConstantTimeCompare([]byte(totpCode(secret, candidate)), []byte(code)) == 1 {
			return true
		}
	}
	return false
}

func totpCode(secret []byte, counter uint64) string {
	var message [8]byte
	binary.BigEndian.PutUint64(message[:], counter)
	mac := hmac.New(sha1.New, secret)
	_, _ = mac.Write(message[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := (binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff) % 1_000_000
	return fmt.Sprintf("%06d", value)
}

func (s *Store) CreateSession(userID string) (string, error) {
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return "", fmt.Errorf("generate session token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(tokenBytes)
	sum := sha256.Sum256([]byte(token))
	now := time.Now().Unix()
	id, err := randomID(16)
	if err != nil {
		return "", err
	}
	_, err = s.db.Exec(
		`INSERT INTO sessions(id,user_id,token_hash,created_at,last_seen_at,absolute_expires_at)
		 VALUES(?,?,?,?,?,?)`,
		id, userID, hex.EncodeToString(sum[:]), now, now, now+int64((12*time.Hour)/time.Second),
	)
	if err != nil {
		return "", fmt.Errorf("create session: %w", err)
	}
	return token, nil
}

func (s *Store) LookupSession(token string) (userID, username string, ok bool) {
	if token == "" {
		return "", "", false
	}
	sum := sha256.Sum256([]byte(token))
	now := time.Now().Unix()
	err := s.db.QueryRow(
		`SELECT u.id,u.username
		 FROM sessions s JOIN users u ON u.id=s.user_id
		 WHERE s.token_hash=? AND s.revoked_at IS NULL AND s.absolute_expires_at>?`,
		hex.EncodeToString(sum[:]), now,
	).Scan(&userID, &username)
	if err != nil {
		return "", "", false
	}
	_, _ = s.db.Exec(
		`UPDATE sessions SET last_seen_at=? WHERE token_hash=? AND revoked_at IS NULL`,
		now, hex.EncodeToString(sum[:]),
	)
	return userID, username, true
}

func (s *Store) RevokeSession(token string) {
	if token == "" {
		return
	}
	sum := sha256.Sum256([]byte(token))
	_, _ = s.db.Exec(
		`UPDATE sessions SET revoked_at=? WHERE token_hash=? AND revoked_at IS NULL`,
		time.Now().Unix(), hex.EncodeToString(sum[:]),
	)
}

// --- pending TOTP challenge (password step -> TOTP step) -------------------
// Stateless HMAC-signed token (5 min) carried in an HttpOnly cookie scoped
// to /api/v1/auth. A consumed-jti set makes it single-use; a restart
// invalidates outstanding challenges, which is acceptable for a 5-min flow.

var pendingConsumed = struct {
	sync.Mutex
	jti map[string]int64
}{jti: map[string]int64{}}

type pendingClaims struct {
	UserID    string `json:"uid"`
	Username  string `json:"usr"`
	JTI       string `json:"jti"`
	ExpiresAt int64  `json:"exp"`
}

func (s *Store) IssuePendingTOTP(userID, username string) (string, error) {
	jti, err := randomID(16)
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(pendingClaims{
		UserID: userID, Username: username, JTI: jti,
		ExpiresAt: time.Now().Add(5 * time.Minute).Unix(),
	})
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, s.sessionSecret)
	_, _ = mac.Write([]byte("pending-totp." + encoded))
	return encoded + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

func (s *Store) parsePendingTOTP(token string) (pendingClaims, bool) {
	var claims pendingClaims
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return claims, false
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return claims, false
	}
	mac := hmac.New(sha256.New, s.sessionSecret)
	_, _ = mac.Write([]byte("pending-totp." + parts[0]))
	if !hmac.Equal(sig, mac.Sum(nil)) {
		return claims, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || json.Unmarshal(payload, &claims) != nil {
		return claims, false
	}
	if claims.UserID == "" || claims.ExpiresAt <= time.Now().Unix() {
		return claims, false
	}
	pendingConsumed.Lock()
	_, used := pendingConsumed.jti[claims.JTI]
	pendingConsumed.Unlock()
	return claims, !used
}

func (s *Store) LookupPendingTOTP(token string) (userID, username string, ok bool) {
	claims, ok := s.parsePendingTOTP(token)
	return claims.UserID, claims.Username, ok
}

func (s *Store) ConsumePendingTOTP(token string) {
	claims, ok := s.parsePendingTOTP(token)
	if !ok {
		return
	}
	pendingConsumed.Lock()
	now := time.Now().Unix()
	for jti, exp := range pendingConsumed.jti {
		if exp <= now {
			delete(pendingConsumed.jti, jti)
		}
	}
	pendingConsumed.jti[claims.JTI] = claims.ExpiresAt
	pendingConsumed.Unlock()
}
