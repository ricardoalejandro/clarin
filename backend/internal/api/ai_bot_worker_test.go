package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/whatsappcloud"
)

func TestAIBotSendFailure(t *testing.T) {
	const cloud = domain.DeviceProviderWhatsAppCloudAPI
	rejected := &whatsappcloud.GraphError{HTTPStatus: http.StatusBadRequest, Code: 131047}
	for _, tc := range []struct {
		name, provider string
		err            error
		want           string
	}{
		{"explicit Graph refusal", cloud, fmt.Errorf("send: %w", rejected), "provider_error"},
		{"transient", cloud, &whatsappcloud.GraphError{HTTPStatus: 400, Code: 131047, IsTransient: true}, "uncertain"},
		{"server error", cloud, &whatsappcloud.GraphError{HTTPStatus: 503, Code: 131047}, "uncertain"},
		{"ambiguous", cloud, errors.Join(whatsappcloud.ErrSendOutcomeUnknown, rejected), "uncertain"},
		{"timeout", cloud, context.DeadlineExceeded, "uncertain"},
		{"missing receipt", cloud, nil, "uncertain"},
		{"QR is not Graph", domain.DeviceProviderWhatsAppWeb, rejected, "uncertain"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := aiSendFailure(tc.provider, tc.err); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
