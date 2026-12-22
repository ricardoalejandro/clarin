package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/pkg/database"
)

// Run only inside the trusted backend container. Never start workers or run
// migrations on this path. A missing or empty confirmation cannot apply.
func eventMembershipCommand(args []string) error {
	usage := errors.New("usage: event-membership preview ACCOUNT | apply ACCOUNT PREVIEW_FINGERPRINT")
	if len(args) < 2 {
		return usage
	}
	account, err := uuid.Parse(args[1])
	if err != nil || account == uuid.Nil {
		return usage
	}
	var confirmation string
	switch {
	case args[0] == "preview" && len(args) == 2:
	case args[0] == "apply" && len(args) == 3 && len(args[2]) == 64:
		confirmation = args[2]
	default:
		return usage
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL required")
	}
	db, err := database.ConnectMigration(dsn)
	if err != nil {
		return errors.New("cannot connect to database")
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	review, err := repository.NewRepositories(db).Event.EnableAutomaticMembership(ctx, account, confirmation)
	switch {
	case errors.Is(err, repository.ErrEventRulePreviewStale), errors.Is(err, repository.ErrUnsafeMembershipRollout):
		return err
	case err != nil:
		return errors.New("cannot verify or enable event membership, check account policy and audit before retrying")
	}
	return json.NewEncoder(os.Stdout).Encode(review)
}
