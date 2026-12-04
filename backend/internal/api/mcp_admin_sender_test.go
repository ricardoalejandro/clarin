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
