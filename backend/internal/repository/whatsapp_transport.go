package repository

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TransportScope is never supplied by an HTTP caller. A client pins its first
// successfully bound generation, even if a fingerprint later reappears.
type TransportScope struct {
	Account, Device uuid.UUID
	Fingerprint     string
	Generation      int64
}

type TransportPair struct {
	PN  string `json:"pn"`
	LID string `json:"lid"`
}

const currentTransportScope = `SELECT s.account_id,s.device_id,s.session_generation
 FROM whatsapp_identity_scopes s JOIN devices d ON d.account_id=s.account_id AND d.id=s.device_id
 JOIN whatsapp_device_owner_epochs e ON e.account_id=s.account_id AND e.device_id=s.device_id
   AND e.ended_at IS NULL AND e.session_fingerprint=s.session_fingerprint
 WHERE s.account_id=$1 AND s.device_id=$2 AND s.session_fingerprint=$3 AND s.session_fingerprint<>''
 AND s.session_generation>0 AND ($4::bigint=0 OR s.session_generation=$4)
 AND d.delete_operation_id IS NULL AND COALESCE(NULLIF(d.provider,''),'whatsapp_web')='whatsapp_web'`

// A single snapshot for batch and both inverse lookups. Never promote a
// history-only alias to a transport address, or fall back across a reassignment.
func (r *ChatRepository) TransportPairs(ctx context.Context, s TransportScope, keys []string) ([]TransportPair, int64, error) {
	rows, err := r.db.Query(ctx, `WITH scope AS (`+currentTransportScope+`)
 SELECT s.session_generation,coalesce(t.pn_jid,''),coalesce(t.lid_jid,'') FROM scope s
 LEFT JOIN LATERAL (
    SELECT p.pn_jid,p.lid_jid FROM whatsapp_transport_pairs p
    WHERE p.account_id=s.account_id AND p.device_id=s.device_id AND p.session_generation=s.session_generation
    AND (p.pn_jid=ANY($5::text[]) OR p.lid_jid=ANY($5::text[]))
 ) t ON true`, s.Account, s.Device, s.Fingerprint, s.Generation, keys)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var result []TransportPair
	var generation int64
	for rows.Next() {
		var v TransportPair
		if err = rows.Scan(&generation, &v.PN, &v.LID); err != nil {
			return nil, 0, err
		}
		if v.PN != "" {
			result = append(result, v)
		}
	}
	if err = rows.Err(); err != nil {
		return nil, 0, err
	}
	if generation == 0 {
		return nil, 0, ErrWhatsAppIdentitySessionChanged
	}
	return result, generation, nil
}

// Serialize with companion replacement and peer observations. Bulk SDK writes
// also include undated migration/group hints. They may only fill unused slots.
// The two unique directions move together or the entire transaction rolls back.
func (r *ChatRepository) StoreTransportPairs(ctx context.Context, s TransportScope, pairs []TransportPair, direct bool) (int64, error) {
	if len(pairs) == 0 || (direct && len(pairs) != 1) {
		return 0, errors.New("invalid transport batch")
	}
	payload, err := json.Marshal(pairs)
	if err != nil {
		return 0, err
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if err = lockWhatsAppIdentityScope(ctx, tx, s.Account, s.Device); err != nil {
		return 0, err
	}
	var generation int64
	err = tx.QueryRow(ctx, `SELECT session_generation FROM (`+currentTransportScope+` FOR SHARE OF s,d,e) a`, s.Account, s.Device, s.Fingerprint, s.Generation).Scan(&generation)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrWhatsAppIdentitySessionChanged
	}
	if err != nil {
		return 0, err
	}
	if direct {
		_, err = tx.Exec(ctx, `DELETE FROM whatsapp_transport_pairs WHERE account_id=$1 AND device_id=$2 AND session_generation=$3
            AND (pn_jid=$4 OR lid_jid=$5) AND (pn_jid<>$4 OR lid_jid<>$5)`, s.Account, s.Device, generation, pairs[0].PN, pairs[0].LID)
		if err != nil {
			return 0, err
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO whatsapp_transport_pairs(account_id,device_id,session_generation,pn_jid,lid_jid)
        SELECT $1,$2,$3,x.pn,x.lid FROM jsonb_to_recordset($4::jsonb) x(pn text,lid text)
        WHERE $5 OR NOT EXISTS(SELECT FROM whatsapp_peer_identity_aliases a
          WHERE a.account_id=$1 AND a.device_id=$2 AND a.session_generation=$3
          AND (a.pn_jid=x.pn OR a.lid_jid=x.lid))
        ON CONFLICT DO NOTHING`, s.Account, s.Device, generation, payload, direct)
	if err != nil {
		return 0, err
	}
	return generation, tx.Commit(ctx)
}

// On first use after upgrade only, seed a generation from its own dated,
// corroborated aliases. Never fill individual holes on a restart: they may
// be the result of a reassignment. The pair table is cleared only on rotation.
func (r *ChatRepository) InitializeTransport(ctx context.Context, s TransportScope) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = requireWhatsAppIdentitySessionTx(ctx, tx, s.Account, s.Device, s.Fingerprint); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `WITH scope AS (`+currentTransportScope+`)
      INSERT INTO whatsapp_transport_pairs(account_id,device_id,session_generation,pn_jid,lid_jid)
      SELECT a.account_id,a.device_id,a.session_generation,a.pn_jid,a.lid_jid
      FROM scope s JOIN whatsapp_peer_identity_aliases a USING(account_id,device_id,session_generation)
      WHERE a.source_priority>=80 AND a.observed_at IS NOT NULL AND NOT EXISTS(
        SELECT FROM whatsapp_transport_pairs t WHERE t.account_id=s.account_id AND t.device_id=s.device_id AND t.session_generation=s.session_generation
      ) ON CONFLICT DO NOTHING`, s.Account, s.Device, s.Fingerprint, s.Generation)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *ChatRepository) StoreOwnTransport(ctx context.Context, s TransportScope, pn, lid string) error {
	_, err := r.StoreTransportPairs(ctx, s, []TransportPair{{PN: pn, LID: lid}}, true)
	return err
}

func confirmTransportPairs(ctx context.Context, tx pgx.Tx, account, device uuid.UUID, generation int64, pairs []TransportPair) error {
	if len(pairs) == 0 {
		return nil
	}
	payload, err := json.Marshal(pairs)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `DELETE FROM whatsapp_transport_pairs t USING jsonb_to_recordset($4::jsonb) x(pn text,lid text)
        WHERE t.account_id=$1 AND t.device_id=$2 AND t.session_generation=$3
        AND ((t.pn_jid=x.pn AND t.lid_jid<>x.lid) OR (t.lid_jid=x.lid AND t.pn_jid<>x.pn))`, account, device, generation, payload)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO whatsapp_transport_pairs(account_id,device_id,session_generation,pn_jid,lid_jid)
        SELECT $1,$2,$3,x.pn,x.lid FROM jsonb_to_recordset($4::jsonb) x(pn text,lid text)
        ON CONFLICT DO NOTHING`, account, device, generation, payload)
	return err
}
