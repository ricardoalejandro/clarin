package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

var ErrCloudMarketingStopped = errors.New("recipient stopped WhatsApp marketing messages")

type CloudMarketingPreference struct {
	WAID, BSUID string
	Stop        bool
	At          time.Time
}

// A stop may precede both a CRM contact and the first message on this line.
// Keep the most recent choice. If Meta delivers contrary events in the same
// second, stop wins. An older paired ID can resolve an earlier masked event
// without altering its preference or granting permission to contact anyone.
func (r CloudSync) RecordMarketingPreferences(ctx context.Context, d *domain.Device, items []CloudMarketingPreference) error {
	var batch pgx.Batch
	for _, item := range items {
		batch.Queue(`INSERT INTO cloud_marketing_preferences AS p
 (account_id,device_id,recipient,wa_id,stopped,changed_at)
 SELECT d.account_id,d.id,coalesce(nullif($5::text,''),$6::text),nullif($6::text,''),$7,$8
 FROM devices d WHERE d.account_id=$1 AND d.id=$2 AND d.waba_id=$3 AND d.phone_number_id=$4
 AND d.provider='whatsapp_cloud_api'
 ON CONFLICT (account_id,device_id,recipient) DO UPDATE SET
   wa_id=coalesce(p.wa_id,excluded.wa_id),
   stopped=CASE WHEN (excluded.changed_at,excluded.stopped)>(p.changed_at,p.stopped)
                THEN excluded.stopped ELSE p.stopped END,
   changed_at=greatest(p.changed_at,excluded.changed_at)
 WHERE (excluded.changed_at,excluded.stopped)>(p.changed_at,p.stopped)
    OR (p.wa_id IS NULL AND excluded.wa_id IS NOT NULL)`,
			d.AccountID, d.ID, d.WABAID, d.PhoneNumberID, item.BSUID, item.WAID, item.Stop, item.At)
	}
	return r.DB.SendBatch(ctx, &batch).Close()
}

// Only an authenticated, explicit MARKETING confirmation creates evidence.
// A Meta resume lifts the provider stop. It cannot grant local consent or
// undo a local opt-out. During initial preparation the contact is not yet
// known, but a provider stop must still reject creation of the whole chat.
func cloudMarketingPermission(ctx context.Context, db contactIdentityQuerier, d *domain.Device, phone string, contact *uuid.UUID) error {
	var stopped, granted bool
	err := db.QueryRow(ctx, `SELECT coalesce((
   SELECT m.stopped FROM cloud_marketing_preferences m
   WHERE m.account_id=$1 AND m.device_id=$2 AND (m.wa_id=$3 OR m.recipient IN (
     SELECT p.bsuid FROM cloud_peer_addresses p WHERE p.account_id=$1 AND p.device_id=$2 AND p.waba_id=$4
       AND p.retired_at IS NULL AND p.peer_jid=$3::text||'@s.whatsapp.net'))
   ORDER BY m.changed_at DESC,m.stopped DESC LIMIT 1
 ),false), EXISTS (
   SELECT FROM cloud_marketing_consents i WHERE i.account_id=$1 AND i.device_id=$2
     AND i.phone=$3 AND i.contact_id=$5 AND i.confirmed_at<=now()
 )`, d.AccountID, d.ID, phone, d.WABAID, contact).Scan(&stopped, &granted)
	if err != nil {
		return err
	}
	if stopped {
		return ErrCloudMarketingStopped
	}
	if contact != nil && !granted {
		return ErrCloudMarketingOptInRequired
	}
	return nil
}

func recordCloudMarketingConsent(ctx context.Context, tx pgx.Tx, d *domain.Device, phone string, contact uuid.UUID, evidence CloudOptInEvidence) error {
	if err := cloudMarketingPermission(ctx, tx, d, phone, nil); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO cloud_marketing_consents
  (account_id,device_id,phone,contact_id,created_by,source,proof_note)
  VALUES ($1,$2,$3,$4,$5,$6,$7)
  ON CONFLICT (account_id,device_id,phone) DO UPDATE SET
   contact_id=excluded.contact_id,created_by=excluded.created_by,source=excluded.source,
   proof_note=excluded.proof_note,confirmed_at=now()`,
		d.AccountID, d.ID, phone, contact, evidence.Actor, evidence.Source, evidence.Note)
	return err
}
