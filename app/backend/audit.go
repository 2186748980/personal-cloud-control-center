package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

type auditCanonical struct {
	EventID          string `json:"event_id"`
	Actor            string `json:"actor"`
	Action           string `json:"action"`
	Target           string `json:"target"`
	Outcome          string `json:"outcome"`
	OperationID      string `json:"operation_id"`
	SafeParamsDigest string `json:"safe_params_digest"`
	CreatedAt        int64  `json:"created_at"`
}

func (s *Store) Audit(actor, action, target, outcome, operationID, digest string) error {
	<-s.auditMu
	defer func() { s.auditMu <- struct{}{} }()

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var seq int64
	var prev string
	err = tx.QueryRow(`SELECT seq,event_hash FROM audit_log ORDER BY seq DESC LIMIT 1`).Scan(&seq, &prev)
	if err == sql.ErrNoRows {
		seq, prev = 0, ""
	} else if err != nil {
		return err
	}
	seq++
	eventID, err := randomID(16)
	if err != nil {
		return err
	}
	createdAt := time.Now().Unix()
	canonical, err := json.Marshal(auditCanonical{
		EventID: eventID, Actor: actor, Action: action, Target: target,
		Outcome: outcome, OperationID: operationID, SafeParamsDigest: digest,
		CreatedAt: createdAt,
	})
	if err != nil {
		return err
	}
	hash := sha256.Sum256([]byte(fmt.Sprintf("pccc-audit-v1|%d|%s|%s", seq, prev, canonical)))
	_, err = tx.Exec(
		`INSERT INTO audit_log(seq,event_id,actor,action,target,outcome,operation_id,safe_params_digest,prev_hash,event_hash,created_at)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		seq, eventID, actor, action, target, outcome, operationID, digest, prev,
		hex.EncodeToString(hash[:]), createdAt,
	)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) VerifyAuditChain() (valid bool, count int, head string, err error) {
	rows, err := s.db.Query(
		`SELECT seq,event_id,actor,action,target,outcome,operation_id,safe_params_digest,prev_hash,event_hash,created_at
		 FROM audit_log ORDER BY seq`,
	)
	if err != nil {
		return false, 0, "", err
	}
	defer rows.Close()

	var expectedSeq int64 = 1
	prev := ""
	for rows.Next() {
		var seq, createdAt int64
		var eventID, actor, action, target, outcome, operationID, digest, storedPrev, storedHash string
		if err := rows.Scan(&seq, &eventID, &actor, &action, &target, &outcome, &operationID, &digest, &storedPrev, &storedHash, &createdAt); err != nil {
			return false, count, head, err
		}
		if seq != expectedSeq || storedPrev != prev {
			return false, count, head, nil
		}
		canonical, marshalErr := json.Marshal(auditCanonical{
			EventID: eventID, Actor: actor, Action: action, Target: target,
			Outcome: outcome, OperationID: operationID, SafeParamsDigest: digest,
			CreatedAt: createdAt,
		})
		if marshalErr != nil {
			return false, count, head, marshalErr
		}
		sum := sha256.Sum256([]byte(fmt.Sprintf("pccc-audit-v1|%d|%s|%s", seq, prev, canonical)))
		calculated := hex.EncodeToString(sum[:])
		if calculated != storedHash {
			return false, count, head, nil
		}
		count++
		expectedSeq++
		prev = storedHash
	}
	if err := rows.Err(); err != nil {
		return false, count, head, err
	}
	return true, count, prev, nil
}

func (s *Store) ListAudit(limit int) ([]map[string]any, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	rows, err := s.db.Query(
		`SELECT seq,event_id,actor,action,target,outcome,operation_id,safe_params_digest,prev_hash,event_hash,created_at
		 FROM audit_log ORDER BY seq DESC LIMIT ?`, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]map[string]any, 0)
	for rows.Next() {
		var seq, createdAt int64
		var eventID, actor, action, target, outcome, operationID, digest, prev, hash string
		if err := rows.Scan(&seq, &eventID, &actor, &action, &target, &outcome, &operationID, &digest, &prev, &hash, &createdAt); err != nil {
			return nil, err
		}
		result = append(result, map[string]any{
			"seq": seq, "event_id": eventID, "actor": actor, "action": action,
			"target": target, "outcome": outcome, "operation_id": operationID,
			"safe_params_digest": digest, "prev_hash": prev, "event_hash": hash,
			"created_at": createdAt,
		})
	}
	return result, rows.Err()
}
