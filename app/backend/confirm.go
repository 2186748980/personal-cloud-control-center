package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type ConfirmClaims struct {
	Version          int    `json:"version"`
	Kid              string `json:"kid"`
	JTI              string `json:"jti"`
	ActorID          string `json:"actor_id"`
	SessionIDHash    string `json:"session_id_hash"`
	OperationID      string `json:"operation_id"`
	Action           string `json:"action"`
	TargetID         string `json:"target_id"`
	ParamsSHA256     string `json:"params_sha256"`
	TargetGeneration int64  `json:"target_generation"`
	ConfigGeneration int64  `json:"config_generation"`
	Audience         string `json:"audience"`
	IssuedAt         int64  `json:"issued_at"`
	ExpiresAt        int64  `json:"expires_at"`
}

func (s *Store) IssueConfirmToken(c ConfirmClaims) (string, error) {
	now := time.Now().Unix()
	if c.JTI == "" {
		b := make([]byte, 16)
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		c.JTI = base64.RawURLEncoding.EncodeToString(b)
	}
	if c.IssuedAt == 0 {
		c.IssuedAt = now
	}
	if c.ExpiresAt == 0 {
		c.ExpiresAt = now + 45
	}
	if c.ExpiresAt <= now || c.ExpiresAt-c.IssuedAt > 60 || c.ExpiresAt <= c.IssuedAt {
		return "", errors.New("invalid confirmation token lifetime")
	}
	if c.Version == 0 {
		c.Version = 1
	}
	payload, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, s.sessionSecret)
	_, _ = mac.Write([]byte(encoded))
	token := encoded + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))

	_, err = s.db.Exec(
		`INSERT INTO confirmation_requests(jti,operation_id,actor_id,action,target_id,params_digest,expires_at,state)
		 VALUES(?,?,?,?,?,?,?,'issued')`,
		c.JTI, c.OperationID, c.ActorID, c.Action, c.TargetID, c.ParamsSHA256, c.ExpiresAt,
	)
	if err != nil {
		return "", fmt.Errorf("store confirmation request: %w", err)
	}
	return token, nil
}

func (s *Store) ConsumeConfirmToken(token, expectAction, expectTarget string) (ConfirmClaims, error) {
	var claims ConfirmClaims
	parts := strings.Split(token, ".")
	if len(parts) != 2 || parts[0] == "" {
		return claims, errors.New("invalid confirmation token")
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return claims, errors.New("invalid confirmation signature")
	}
	mac := hmac.New(sha256.New, s.sessionSecret)
	_, _ = mac.Write([]byte(parts[0]))
	if !hmac.Equal(signature, mac.Sum(nil)) {
		return claims, errors.New("invalid confirmation signature")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return claims, errors.New("invalid confirmation payload")
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return claims, errors.New("invalid confirmation claims")
	}
	now := time.Now().Unix()
	if claims.JTI == "" || claims.ExpiresAt <= now || claims.IssuedAt > now+5 ||
		claims.ExpiresAt <= claims.IssuedAt || claims.ExpiresAt-claims.IssuedAt > 60 {
		return claims, errors.New("expired or invalid confirmation token")
	}
	if claims.Action != expectAction || claims.TargetID != expectTarget {
		return claims, errors.New("confirmation binding mismatch")
	}

	result, err := s.db.Exec(
		`UPDATE confirmation_requests SET state='consumed',consumed_at=?
		 WHERE jti=? AND operation_id=? AND actor_id=? AND action=? AND target_id=?
		   AND params_digest=? AND expires_at=? AND state='issued' AND expires_at>?`,
		now, claims.JTI, claims.OperationID, claims.ActorID, claims.Action, claims.TargetID,
		claims.ParamsSHA256, claims.ExpiresAt, now,
	)
	if err != nil {
		return claims, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return claims, err
	}
	if affected != 1 {
		return claims, errors.New("confirmation token already consumed or unknown")
	}
	return claims, nil
}
