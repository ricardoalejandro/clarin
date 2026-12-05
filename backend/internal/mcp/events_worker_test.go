package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/naperu/clarin/internal/repository"
)

func TestMCPEventDeliveryRecoversAfterMasterRotation(t *testing.T) {
	now := time.Now()
	currentMaster := eventTestMaster + "-rotated"
	currentSecret := "whsec_" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	current, err := sealMCPEventSecret(currentMaster, "sub_rotation", currentSecret)
	if err != nil {
		t.Fatal(err)
	}
	previous, err := sealMCPEventSecret(eventTestMaster, "sub_rotation", eventTestSecret)
	if err != nil {
		t.Fatal(err)
	}
	subscription := repository.MCPEventSubscription{ID: "sub_rotation", SecretCiphertext: current, PreviousSecretCiphertext: previous, SecretRotatedAt: &now}
	secret, oldSecret, err := mcpEventDeliverySecrets(currentMaster, subscription, now)
	if err != nil || secret != currentSecret || oldSecret != "" {
		t.Fatal("old optional ciphertext prevented recovery with the newly verified signing secret")
	}
	request, err := mcpWebhookRequest(context.Background(), "https://receiver.example/callback", subscription.ID, "evt_rotation", secret, oldSecret, []byte("{}"), now)
	if err != nil || len(strings.Fields(request.Header.Get("webhook-signature"))) != 1 {
		t.Fatal("delivery should use the available current signature after master rotation")
	}
	if current, previous, err := mcpEventDeliverySecrets(eventTestMaster, subscription, now); err == nil || current != "" || previous != "" {
		t.Fatal("an undecryptable primary signing secret must still deny delivery")
	}
}

func TestMCPEventDeliveryRetainsOptionalSigningGraceWhenAvailable(t *testing.T) {
	now := time.Now()
	currentSecret := "whsec_" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	current, err := sealMCPEventSecret(eventTestMaster, "sub_rotation", currentSecret)
	if err != nil {
		t.Fatal(err)
	}
	previous, err := sealMCPEventSecret(eventTestMaster, "sub_rotation", eventTestSecret)
	if err != nil {
		t.Fatal(err)
	}
	subscription := repository.MCPEventSubscription{ID: "sub_rotation", SecretCiphertext: current, PreviousSecretCiphertext: previous, SecretRotatedAt: &now}
	secret, oldSecret, err := mcpEventDeliverySecrets(eventTestMaster, subscription, now)
	if err != nil || secret != currentSecret || oldSecret != eventTestSecret {
		t.Fatal("available grace-period signature was lost")
	}
	_, oldSecret, err = mcpEventDeliverySecrets(eventTestMaster, subscription, now.Add(11*time.Minute))
	if err != nil || oldSecret != "" {
		t.Fatal("previous signing secret survived its grace period")
	}
}
