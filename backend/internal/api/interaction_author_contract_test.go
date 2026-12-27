package api

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCRMInteractionQueriesPreserveAuthorSourceAndAccountIsolation(t *testing.T) {
	t.Parallel()
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test source path")
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(currentFile), "server.go"))
	if err != nil {
		t.Fatalf("read server.go: %v", err)
	}
	source := string(raw)
	// Batch requests now share one repository projection, rather than
	// rebuilding separate, source-specific timelines in these handlers.
	for _, invariant := range []string{
		"s.repos.Interaction.BatchLeadObservations(",
		"s.repos.Interaction.BatchParticipantObservations(",
		"s.services.Interaction.GetByContactID(",
		"directParticipantInteractionWhere()",
		"i.transfer_author_name) AS created_by_name",
	} {
		if !strings.Contains(source, invariant) {
			t.Fatalf("CRM interaction endpoint contract lost %q", invariant)
		}
	}
}
