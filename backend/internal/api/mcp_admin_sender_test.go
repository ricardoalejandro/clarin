package api

import (
	"encoding/json"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
	"testing"
)

func TestMessagingSenderSelection(t *testing.T) {
	device := uuid.MustParse("10000000-0000-4000-8000-000000000001")
	epoch := uuid.MustParse("10000000-0000-4000-8000-000000000002")
	for _, tc := range []struct {
		name, input string
		ok          bool
		want        *repository.MCPSenderSelection
	}{
		{"omit keeps setting", `{}`, true, nil},
		{"disable", `{"allow_send":false}`, true, &repository.MCPSenderSelection{}},
		{"read line", `{"allow_send":false,"line_device_id":"10000000-0000-4000-8000-000000000001","line_epoch_id":"10000000-0000-4000-8000-000000000002"}`, true, &repository.MCPSenderSelection{DeviceID: device, EpochID: epoch, ReadOnly: true}},
		{"line without intent", `{"line_epoch_id":"10000000-0000-4000-8000-000000000002"}`, false, nil},
		{"partial read line", `{"allow_send":false,"line_device_id":"10000000-0000-4000-8000-000000000001"}`, false, nil},
		{"conflicting line and sender", `{"allow_send":true,"line_device_id":"10000000-0000-4000-8000-000000000001","sender_epoch_id":"10000000-0000-4000-8000-000000000002"}`, false, nil},
		{"enable", `{"allow_send":true,"sender_device_id":"10000000-0000-4000-8000-000000000001","sender_epoch_id":"10000000-0000-4000-8000-000000000002"}`, true, &repository.MCPSenderSelection{DeviceID: device, EpochID: epoch}},
		{"enabled without sender", `{"allow_send":true}`, false, nil},
		{"missing epoch", `{"allow_send":true,"sender_device_id":"10000000-0000-4000-8000-000000000001"}`, false, nil},
		{"orphan epoch", `{"sender_epoch_id":"10000000-0000-4000-8000-000000000002"}`, false, nil},
		{"empty device", `{"allow_send":true,"sender_device_id":"00000000-0000-0000-0000-000000000000","sender_epoch_id":"10000000-0000-4000-8000-000000000002"}`, false, nil},
		{"disabled with device", `{"allow_send":false,"sender_device_id":"10000000-0000-4000-8000-000000000001"}`, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var req struct{ messagingSenderConfig }
			if err := json.Unmarshal([]byte(tc.input), &req); err != nil {
				t.Fatal(err)
			}
			got, ok := req.selection()
			if ok != tc.ok || (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
				t.Fatalf("selection=%v valid=%v", got, ok)
			}
		})
	}
}

func TestMessagingFileSettingsPatch(t *testing.T) {
	for _, test := range []struct {
		body                        string
		present, inherited, invalid bool
	}{
		{`{}`, false, false, false}, {`{"file_origins":null}`, true, true, false},
		{`{"file_origins":[]}`, true, false, false}, {`{"file_origins":["https://upload.example.net"]}`, true, false, false},
		{`{"file_origins":"https://upload.example.net"}`, false, false, true}, {`{"file_download_mode":"open"}`, false, false, true},
		{`{"file_origins":["https://x.example.net/private?q=test"]}`, false, false, true},
	} {
		var cfg messagingSenderConfig
		if err := json.Unmarshal([]byte(test.body), &cfg); err != nil {
			t.Fatal(err)
		}
		s, err := cfg.settings()
		if (err != nil) != test.invalid || (s.Origins != nil) != test.present || (s.Origins != nil && *s.Origins == nil) != test.inherited {
			t.Fatalf("%s: %+v %v", test.body, s, err)
		}
	}
}

func TestMessagingEventsSettingsPatch(t *testing.T) {
	for _, tc := range []struct {
		input, phone string
		enabled, bad bool
	}{
		{`{"events_enabled":true,"events_authorized_phone":"+1 (202) 555-0100"}`, "+12025550100", true, false},
		{`{"events_enabled":false,"events_authorized_phone":""}`, "", false, false},
		{`{"events_enabled":true,"events_authorized_phone":""}`, "", true, true},
		{`{"events_enabled":true,"events_authorized_phone":"12345@lid"}`, "", true, true},
	} {
		var cfg messagingSenderConfig
		if err := json.Unmarshal([]byte(tc.input), &cfg); err != nil {
			t.Fatal(err)
		}
		s, err := cfg.settings()
		if (err != nil) != tc.bad {
			t.Fatalf("settings error=%v", err)
		}
		if !tc.bad && (s.EventsEnabled == nil || *s.EventsEnabled != tc.enabled || s.EventsAuthorizedPhone == nil || *s.EventsAuthorizedPhone != tc.phone) {
			t.Fatal("incorrect event settings")
		}
	}
}
