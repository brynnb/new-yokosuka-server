package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
)

// Separate two-key advisory-lock namespace for script runtime ownership.
// A Store holds one session lock regardless of how many scenes it runs.
const scriptOwnerNamespace int32 = 0x4e595343

// The caller must already hold the character row lock, as do event start and
// settlement. A live owner's lock or a legacy NULL owner is never reclaimed.
func expireAbandonedScriptEvent(ctx context.Context, tx *sql.Tx, characterID int64) error {
	if _, err := tx.ExecContext(ctx, `UPDATE script_event_runs SET status='expired',finished_at=now(),updated_at=now() WHERE character_id=$1 AND status='active' AND lease_expires_at <= now()`, characterID); err != nil {
		return err
	}
	var owner sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT owner_lock_key FROM script_event_runs WHERE character_id=$1 AND status='active'`, characterID).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !owner.Valid {
		return nil
	}
	if err != nil {
		return err
	}
	var abandoned bool
	if err := tx.QueryRowContext(ctx, `SELECT pg_try_advisory_xact_lock($1::integer,$2::integer)`, scriptOwnerNamespace, owner.Int64).Scan(&abandoned); err != nil {
		return err
	}
	if !abandoned {
		return nil
	}
	_, err = tx.ExecContext(ctx, `UPDATE script_event_runs SET status='expired',finished_at=now(),updated_at=now() WHERE character_id=$1 AND status='active' AND owner_lock_key=$2`, characterID, owner.Int64)
	return err
}

func (s *Store) scriptEventOwner(ctx context.Context) (int32, error) {
	s.scriptOwnerMu.Lock()
	defer s.scriptOwnerMu.Unlock()
	if s.scriptOwnerConn != nil {
		// sql.Conn denotes one physical PostgreSQL session. If it is lost,
		// fail closed rather than silently replacing its ownership identity.
		var held bool
		if err := s.scriptOwnerConn.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM pg_locks
				WHERE locktype='advisory' AND pid=pg_backend_pid() AND granted
				AND classid=($1::integer)::oid AND objid=($2::integer)::oid AND objsubid=2)`,
			scriptOwnerNamespace, s.scriptOwnerKey).Scan(&held); err != nil {
			return 0, fmt.Errorf("script event owner session lost: %w", err)
		}
		if !held {
			return 0, fmt.Errorf("script event owner lock was lost")
		}
		return s.scriptOwnerKey, nil
	}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return 0, fmt.Errorf("open script event owner session: %w", err)
	}
	for i := 0; i < 16; i++ {
		var raw [4]byte
		if _, err := rand.Read(raw[:]); err != nil {
			_ = conn.Close()
			return 0, fmt.Errorf("create script event owner: %w", err)
		}
		key := int32(binary.BigEndian.Uint32(raw[:]))
		var acquired bool
		if err := conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock($1::integer,$2::integer)`, scriptOwnerNamespace, key).Scan(&acquired); err != nil {
			_ = conn.Close()
			return 0, fmt.Errorf("lock script event owner: %w", err)
		}
		if acquired {
			s.scriptOwnerConn, s.scriptOwnerKey = conn, key
			return key, nil
		}
	}
	_ = conn.Close()
	return 0, fmt.Errorf("could not allocate script event owner lock")
}
