package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/whatsappcloud"
)

func TestAgentWebSignals(t *testing.T) {
	const phone, lid = "51900000001@s.whatsapp.net", "90000000000001@lid"
	for _, end := range []string{"reply", "human", "timeout", "stale alias"} {
		t.Run(end, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				j := &repository.AIDelivery{Run: repository.AIRun{Account: uuid.New()}, JID: phone,
					Line: domain.AIBotLine{DeviceID: uuid.New(), Session: "fixture", Provider: domain.DeviceProviderWhatsAppWeb}}
				var calls []string
				target := repository.AIAgentSignals{PresenceJID: lid, MessageIDs: []string{"a", "b", "c"}}
				var denied bool
				a := aiAgentActivity{
					check: func(context.Context, *repository.AIDelivery) error { return nil },
					target: func(context.Context, *repository.AIDelivery) (repository.AIAgentSignals, error) {
						if denied {
							return repository.AIAgentSignals{}, repository.ErrAIBotDenied
						}
						return target, nil
					},
					web: func(_ context.Context, account, device uuid.UUID, session, to, id string, typing bool) error {
						if j.Run.Account != account || j.Line.DeviceID != device || session != j.Line.Session {
							t.Error("wrong signal authority")
						}
						switch {
						case id != "":
							if to != phone || typing {
								t.Error("read outside original chat")
							}
							calls = append(calls, id)
							if id == "b" {
								return errors.New("read unavailable")
							}
						case typing:
							calls = append(calls, "start "+to)
						default:
							calls = append(calls, "pause "+to)
						}
						return nil
					},
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				stop := a.start(ctx, j)
				synctest.Wait()
				time.Sleep(3100 * time.Millisecond)
				synctest.Wait()
				want := []string{"start " + lid, "a", "b", "c", "start " + lid}
				if !slices.Equal(calls, want) {
					t.Fatalf("missing typing renewal or repeated receipts: %v", calls)
				}
				switch end {
				case "reply":
					stop()
				case "human":
					denied = true
				case "timeout":
					cancel()
				case "stale alias":
					target.PresenceJID = phone
				}
				time.Sleep(7 * time.Second)
				synctest.Wait()
				if !slices.Equal(calls, append(want, "pause "+lid)) {
					t.Fatalf("presence survived the turn: %v", calls)
				}
				stop()
			})
		})
	}
}

func TestAgentActivityDeniedOrUnavailable(t *testing.T) {
	job := &repository.AIDelivery{Line: domain.AIBotLine{Provider: domain.DeviceProviderWhatsAppWeb, Session: "test"}}
	a := aiAgentActivity{
		target: func(context.Context, *repository.AIDelivery) (repository.AIAgentSignals, error) {
			return repository.AIAgentSignals{}, repository.ErrAIBotConflict
		},
		web: func(context.Context, uuid.UUID, uuid.UUID, string, string, string, bool) error {
			t.Error("unverified signal")
			return nil
		},
	}
	a.start(t.Context(), job)()
	a.target = func(context.Context, *repository.AIDelivery) (repository.AIAgentSignals, error) {
		t.Error("activity attempted without a live provider")
		return repository.AIAgentSignals{}, nil
	}
	job.Line.Session = ""
	a.start(t.Context(), job)()
	job.Line.Provider = domain.DeviceProviderWhatsAppCloudAPI
	a.start(t.Context(), job)()
	job.Line.Provider = "unknown"
	a.start(t.Context(), job)()
	a.start(t.Context(), nil)()
}

type agentSignalTransport func(*http.Request) (*http.Response, error)

func (transport agentSignalTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return transport(r)
}

func TestAgentCloudSignals(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var got []string
		transport := agentSignalTransport(func(req *http.Request) (*http.Response, error) {
			var payload map[string]any
			if json.NewDecoder(req.Body).Decode(&payload) != nil || payload["status"] != "read" || req.URL.Path != "/v27.0/12345/messages" {
				t.Error("invalid Cloud receipt")
			}
			if (payload["typing_indicator"] != nil) != (len(got) == 0) {
				t.Error("must type on only the newest incoming ID")
			}
			got = append(got, payload["message_id"].(string))
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":true}`))}, nil
		})
		client := whatsappcloud.NewClient("https://graph.example", "v27.0", "", "", &http.Client{Transport: transport})
		j := &repository.AIDelivery{JID: "51900000001@s.whatsapp.net",
			Line: domain.AIBotLine{Provider: domain.DeviceProviderWhatsAppCloudAPI, Binding: "12345"}}
		a := aiAgentActivity{
			target: func(context.Context, *repository.AIDelivery) (repository.AIAgentSignals, error) {
				return repository.AIAgentSignals{PresenceJID: j.JID, MessageIDs: []string{"a", "b", "c"}}, nil
			},
			cloud: func(ctx context.Context, job *repository.AIDelivery, ids []string) error {
				return sendAIAgentCloudSignals(ctx, client, "test", job.Line.Binding, ids, func() error { return nil })
			},
			web: func(context.Context, uuid.UUID, uuid.UUID, string, string, string, bool) error {
				t.Error("Cloud used the linked QR client")
				return nil
			},
		}
		stop := a.start(t.Context(), j)
		time.Sleep(10 * time.Second)
		stop()
		if !slices.Equal(got, []string{"c", "b", "a"}) {
			t.Fatalf("unexpected Cloud signals: %v", got)
		}
	})
}

func TestAgentExclusionStopsSignalBurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var sent []string
		check := func() error {
			if slices.Contains(sent, "read") {
				return repository.ErrAIBotConflict
			}
			return nil
		}
		job := &repository.AIDelivery{Line: domain.AIBotLine{Provider: domain.DeviceProviderWhatsAppWeb, Session: "test"}}
		signals := repository.AIAgentSignals{PresenceJID: "51900000001@s.whatsapp.net", MessageIDs: []string{"a", "b", "c"}}
		activity := aiAgentActivity{
			check:  func(context.Context, *repository.AIDelivery) error { return check() },
			target: func(context.Context, *repository.AIDelivery) (repository.AIAgentSignals, error) { return signals, nil },
			web: func(_ context.Context, _, _ uuid.UUID, _, _, id string, composing bool) error {
				switch {
				case composing:
					sent = append(sent, "start")
				case id != "":
					sent = append(sent, "read")
				default:
					sent = append(sent, "pause")
				}
				return nil
			},
		}
		stop := activity.start(t.Context(), job)
		synctest.Wait()
		stop()
		if !slices.Equal(sent, []string{"start", "read", "pause"}) {
			t.Fatalf("QR signaled after exclusion: %v", sent)
		}
		sent = nil
		transport := agentSignalTransport(func(*http.Request) (*http.Response, error) {
			sent = append(sent, "read")
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":true}`))}, nil
		})
		client := whatsappcloud.NewClient("https://graph.example", "v27.0", "", "", &http.Client{Transport: transport})
		err := sendAIAgentCloudSignals(t.Context(), client, "test", "12345", signals.MessageIDs, check)
		if !errors.Is(err, repository.ErrAIBotConflict) || len(sent) != 1 {
			t.Fatalf("Cloud signaled after exclusion: %v (%v)", sent, err)
		}
	})
}
