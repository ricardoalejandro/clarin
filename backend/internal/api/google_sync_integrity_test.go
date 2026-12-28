package api

import (
	"context"
	"errors"
	"testing"

	"github.com/naperu/clarin/internal/domain"
	googleclient "github.com/naperu/clarin/internal/google"
)

type googleSyncFake struct {
	updateErr error
	created   int
	updated   string
}

func (f *googleSyncFake) CreateContact(context.Context, string, *googleclient.Person) (*googleclient.Person, error) {
	f.created++
	return &googleclient.Person{ResourceName: "people/new"}, nil
}
func (f *googleSyncFake) UpdateContact(_ context.Context, _ string, resource string, _ *googleclient.Person, _ string) (*googleclient.Person, error) {
	f.updated = resource
	return &googleclient.Person{ResourceName: resource}, f.updateErr
}

func TestGoogleContactSyncNeverRecreatesLinkedResource(t *testing.T) {
	key := "people/selected"
	for _, msg := range []string{"", "status 401", "status 404", "status 409", "status 429", "network timeout"} {
		fake := new(googleSyncFake)
		if msg != "" {
			fake.updateErr = errors.New(msg)
		}
		_, err := doGoogleSync(context.Background(), fake, "", &domain.Contact{GoogleResourceName: &key}, &googleclient.Person{})
		if (err != nil) != (msg != "") || fake.created != 0 || fake.updated != key {
			t.Fatalf("linked sync %q, fake=%+v error=%v", msg, fake, err)
		}
		if msg == "status 401" && !errors.Is(err, fake.updateErr) {
			t.Fatal("auth retry lost")
		}
	}
	fake := new(googleSyncFake)
	if _, err := doGoogleSync(context.Background(), fake, "", &domain.Contact{GoogleSync: true}, &googleclient.Person{}); err != nil || fake.created != 1 || fake.updated != "" {
		t.Fatal("initial synchronization failed")
	}
}
