package api

import (
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
)

// Only committed changes reach here. Reuse the contact editor's cache,
// notification and already-enabled automatic Google mirror.
func (s *Server) MCPContactChanged(account uuid.UUID, change repository.MCPContactChange) {
	if change.Tags {
		s.invalidateTagsCache(account)
		s.invalidateEventsCache(account)
	}
	if change.ObservationID != uuid.Nil {
		s.afterContactProfileObservationChange(account, change.ContactID, "created", change.ObservationID)
	}
	if change.Contact != nil {
		s.afterCanonicalContactProfileChange(account, change.Contact)
	}
}
