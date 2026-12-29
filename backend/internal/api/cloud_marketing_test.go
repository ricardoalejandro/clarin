package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/pkg/config"
)

func preferenceEvent(waID, user, value string, timestamp int64) fiber.Map {
	event := fiber.Map{
		"category": "marketing_messages", "value": value, "timestamp": timestamp,
		"parent_user_id": "US.ENT.000000001",
	}
	if waID != "" {
		event["wa_id"] = waID
	}
	if user != "" {
		event["user_id"] = user
	}
	return event
}

func marketingWebhook(t *testing.T, s *Server, line *domain.Device, events ...fiber.Map) {
	t.Helper()
	raw, err := json.Marshal(fiber.Map{"object": "whatsapp_business_account", "entry": []fiber.Map{{
		"id": line.WABAID, "changes": []fiber.Map{{"field": "user_preferences", "value": fiber.Map{
			"messaging_product": "whatsapp", "metadata": fiber.Map{"phone_number_id": line.PhoneNumberID},
			"user_preferences": events,
		}}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	app := fiber.New()
	app.Post("/webhook", s.handleWhatsAppCloudWebhook)
	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewReader(raw))
	mac := hmac.New(sha256.New, []byte(s.cfg.WhatsAppCloudAppSecret))
	mac.Write(raw)
	req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	req.Header.Set("Content-Type", "application/json")
	response, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("user_preferences status %d", response.StatusCode)
	}
}

func TestCloudMarketingPreferences(t *testing.T) {
	db := providerTestDB(t, "CLARIN_COEXISTENCE_TEST_DATABASE_URL")
	ctx := context.Background()
	account, other, contact := uuid.New(), uuid.New(), uuid.New()
	repos := repository.NewRepositories(db)
	s := &Server{cfg: &config.Config{WhatsAppCloudAppSecret: "fixture"}, repos: repos}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	check := func(query string, args ...any) {
		t.Helper()
		var ok bool
		if err := db.QueryRow(ctx, query, args...).Scan(&ok); err != nil || !ok {
			t.Fatalf("assertion failed: %s (%v)", query, err)
		}
	}
	exec(`INSERT INTO accounts(id,name) VALUES($1,'Cloud'),($2,'Other')`, account, other)
	line := func(accountID uuid.UUID, phoneID string) *domain.Device {
		t.Helper()
		d, err := repos.WhatsAppAPI.UpsertCloudDevice(ctx, &domain.Device{AccountID: accountID,
			WABAID: strPtr("1234500"), PhoneNumberID: &phoneID, Name: strPtr("QA")})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	a, b, foreign := line(account, "1234501"), line(account, "1234502"), line(other, "1234503")
	exec(`UPDATE devices SET receive_messages=false,status='disconnected' WHERE id=$1`, a.ID)
	const waID, user = "16505550112", "US.000000112"
	now := time.Now().Unix()
	mismatched := *a
	mismatched.WABAID = strPtr("7777777")
	marketingWebhook(t, s, &mismatched, preferenceEvent(waID, user, "stop", now))
	unknown := preferenceEvent(waID, user, "stop", now)
	unknown["category"] = "other"
	marketingWebhook(t, s, a, unknown, preferenceEvent(waID, user, "like", now),
		preferenceEvent("", "", "stop", now), preferenceEvent("", "US.ENT.000000001", "stop", now),
		preferenceEvent(waID, user, "stop", 0), preferenceEvent(waID, user, "stop", now+600))
	check(`SELECT NOT EXISTS(SELECT FROM cloud_marketing_preferences)`)

	// Masked and paired events can arrive out of order or repeatedly.
	marketingWebhook(t, s, a, preferenceEvent("", user, "resume", now-1), preferenceEvent("", user, "stop", now-1))
	marketingWebhook(t, s, a, preferenceEvent("", user, "resume", now-1), preferenceEvent(waID, user, "resume", now-2))
	marketingWebhook(t, s, b, preferenceEvent(waID, user, "resume", now))
	marketingWebhook(t, s, foreign, preferenceEvent(waID, user, "stop", now))
	check(`SELECT count(*)=1 FROM cloud_marketing_preferences WHERE account_id=$1 AND device_id=$2
  AND recipient=$3 AND wa_id=$4 AND stopped AND changed_at=to_timestamp($5)`, account, a.ID, user, waID, now-1)
	check(`SELECT count(*)=1 FROM cloud_marketing_preferences WHERE account_id=$1 AND device_id=$2 AND NOT stopped`, account, b.ID)
	check(`SELECT count(*)=3 FROM cloud_marketing_preferences`)
	check(`SELECT NOT EXISTS(SELECT FROM contacts WHERE account_id=$1)
  AND NOT EXISTS(SELECT FROM chats WHERE account_id=$1)
  AND NOT EXISTS(SELECT FROM whatsapp_opt_ins WHERE account_id=$1)`, account)

	exec(`INSERT INTO contacts(id,account_id,jid,phone) VALUES($1,$2,$3::text||'@s.whatsapp.net',$3)`, contact, account, waID)
	exec(`INSERT INTO whatsapp_opt_ins(account_id,phone,contact_id,source,consented_at)
  VALUES($1,$2,$3,'contract',now())`, account, waID, contact)
	exec(`INSERT INTO cloud_marketing_consents(account_id,device_id,phone,contact_id,source)
  VALUES($1,$2,$3,$4,'contract')`, account, a.ID, waID, contact)
	if _, err := db.Exec(ctx, `UPDATE cloud_marketing_consents SET device_id=$1 WHERE account_id=$2`, foreign.ID, account); err == nil {
		t.Fatal("foreign device accepted for a commercial grant")
	}
	exec(`DELETE FROM accounts WHERE id=$1`, account)
	check(`SELECT NOT EXISTS(SELECT FROM cloud_marketing_consents)
  AND NOT EXISTS(SELECT FROM cloud_marketing_preferences WHERE account_id=$1)
  AND EXISTS(SELECT FROM cloud_marketing_preferences WHERE account_id=$2 AND device_id=$3 AND stopped)`, account, other, foreign.ID)
}
