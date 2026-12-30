package repository

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

// Called from TestAIBotDeliveryPostgres with its isolated QR and Cloud runs.
func verifyAgentSignalScope(t *testing.T, repos *Repositories, job *AIDelivery, newest string) {
	t.Helper()
	ctx := context.Background()
	before, err := repos.Chat.State(ctx, job.Run.Account, job.Chat)
	if err != nil {
		t.Fatal(err)
	}
	target, err := repos.Bot.AgentSignals(ctx, job)
	if err != nil || target.PresenceJID != job.JID || len(target.MessageIDs) == 0 || target.MessageIDs[len(target.MessageIDs)-1] != newest {
		t.Fatalf("expected only the reserved incoming provider IDs for %s: %v", job.Line.Provider, err)
	}
	for _, mutate := range []func(*AIDelivery){
		func(j *AIDelivery) { j.Run.Account = uuid.New() },
		func(j *AIDelivery) { j.Line.DeviceID = uuid.New() },
		func(j *AIDelivery) { j.Chat = uuid.New() },
		func(j *AIDelivery) { j.Line.Session += "-stale" },
		func(j *AIDelivery) { j.Line.Generation += "-stale" },
		func(j *AIDelivery) { j.JID = "51900000007@s.whatsapp.net" },
		func(j *AIDelivery) { j.BindingRevision++ },
		func(j *AIDelivery) { j.IncomingIDs = []uuid.UUID{uuid.New(), j.Incoming} },
		func(j *AIDelivery) { j.IncomingIDs = []uuid.UUID{j.Incoming, j.Incoming} },
	} {
		stale := *job
		mutate(&stale)
		if signals, err := repos.Bot.AgentSignals(ctx, &stale); err == nil || signals.PresenceJID != "" || len(signals.MessageIDs) != 0 {
			t.Fatal("unverified signal target")
		}
	}
	if job.Line.Provider == domain.DeviceProviderWhatsAppWeb {
		scope := TransportScope{Account: job.Run.Account, Device: job.Line.DeviceID, Fingerprint: job.Line.Session}
		if _, err := repos.Chat.EnsureWhatsAppIdentitySession(ctx, scope.Account, scope.Device, scope.Fingerprint); err != nil {
			t.Fatal(err)
		}
		const lid = "9000000000034@lid"
		if _, err := repos.Chat.StoreTransportPairs(ctx, scope, []TransportPair{{PN: job.JID, LID: lid}}, true); err != nil {
			t.Fatal(err)
		}
		verified, err := repos.Bot.AgentSignals(ctx, job)
		if err != nil || verified.PresenceJID != lid || !slices.Equal(verified.MessageIDs, target.MessageIDs) {
			t.Fatalf("current session LID should affect only typing: %v", err)
		}
	}
	after, err := repos.Chat.State(ctx, job.Run.Account, job.Chat)
	if err != nil || before.UnreadCount != after.UnreadCount || !after.NeedsReply {
		t.Fatalf("agent consumed the operator's pending conversation: %v", err)
	}
}
