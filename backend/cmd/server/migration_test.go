package main

import (
	"strings"
	"testing"
)

func TestVersionedCommand(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	if err := migrationCommand([]string{"catalog"}); err != nil {
		t.Fatalf("catalog should run without a connection: %v", err)
	}
	for _, args := range [][]string{nil, {"status"}, {"pending"}} {
		if err := migrationCommand(args); err == nil || !strings.Contains(err.Error(), "DATABASE_URL") {
			t.Fatalf("must require explicit database configuration for %v", args)
		}
	}
	for _, args := range [][]string{{"down"}, {"pending", "down"}, {"unknown"}, {""}} {
		if err := migrationCommand(args); err == nil || !strings.Contains(err.Error(), "disabled") {
			t.Fatalf("unexpected migration command accepted: %v", args)
		}
	}
}
