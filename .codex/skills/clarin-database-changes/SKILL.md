---
name: clarin-database-changes
description: Use when changing Clarin PostgreSQL schema, migrations, indexes, constraints, backfills, account-scoped repairs, or repository persistence contracts.
---

# Clarin Database Changes

## Migration model for each PR

- Declare the database impact, including an explicit “none” when appropriate. List new migration IDs, required defaults, existing data changes, account provisioning, affected services, expected checks and compatibility with the previous images.
- Add each new change to `backend/pkg/database/migrations/YYYYMMDDHHMM_description.sql`. Use a unique increasing 12-digit prefix and a lowercase name starting with a letter. Follow [the first migration](../../../backend/pkg/database/migrations/202612130001_api_keys.sql). Start with `-- +goose Up`, bound lock waits and use transactional SQL. Keep transaction control in Goose. Avoid environment interpolation, nontransactional statements and manual history edits.
- The backend embeds these files. Each Goose migration runs in its own transaction under a PostgreSQL session lock. The transaction records the version in `goose_db_version` and the full ID, SHA-256 of LF-normalized SQL, first revision and timestamp in `schema_migrations`. Never rename or edit published files. Append a correction under a new ID.
- Register one read-only boolean query per ID in `migrationChecks` for required schema, defaults and data. The catalog rejects missing checks. `verifyInstalled` runs the query before commit and on status. Test existing objects with the wrong definition. `IF NOT EXISTS` alone can hide a mismatch. Propagate errors and keep required work independent of `SeedAdmin` and optional setup.
- Startup and full `migrate` retain the historical Go migrations before Goose. Historical operations are outside the new ledger. For an initialized installation, `migrate pending` applies only the versioned SQL. [Development guidance](../../../DEVELOPMENT.md#3-base-de-datos) describes command behavior.
- Expand the schema compatibly, backfill existing rows without overwriting user edits, and remove old structures only in a later authorized release after the rollback window. Schedule long or incompatible work separately. For per-account defaults, test both existing accounts and all future account creation paths.

## Account Isolation

- Every table with tenant data needs an `account_id` boundary unless there is a documented global reason.
- Backfills, repairs, deletes, deduplication, and contact relinking must never connect data across accounts.
- Prefer explicit transactions for multi-table repairs and destructive operations.

## Contact / Lead / Chat Integrity

- `contacts` is the parent table. `leads` and `chats` should link to contacts in the same account.
- Do not create new flows that allow leads or chats without a valid contact.
- Before tightening constraints, repair existing same-account orphan rows by normalized phone or safely quarantine/delete only with clear criteria.

## Program Participation Integrity

- `program_participants.enrolled_at` is the real participation start, not an immutable row-created timestamp. Keep automatic defaults, but support explicit account-scoped updates without rewriting attendance.
- Attendance eligibility uses calendar dates in `enrolled_at <= session.date < earliest(dropped_at, completed_at)`. Enrollment is inclusive; withdrawal/completion are exclusive first-out dates. Keep recorded attendance outside that range as historical data.
- Never backfill or infer `enrolled_at` from the earliest attendance automatically. Ambiguous historical corrections require an explicit user action.
- Preserve withdrawn/completed Program participation rows and dependent attendance/notes. Physical annulment is allowed only after a same-account transaction proves that no historical activity exists.
- Survey schema migrations must preserve legacy slugs, questions, responses and answers. Template revisions and answerable instances are separate account-scoped records; editing a template cannot cascade into historical answers.
- Index account/program/participant/date paths used by attendance summaries and verify period-boundary queries against PostgreSQL.

## Required Code Updates

- Update `backend/internal/domain/entities.go` when persisted fields change.
- Update repository SELECT/INSERT/UPDATE/scan code together with schema changes.
- Add indexes for new filters, joins, orderings, uniqueness constraints, or frequent lookups.
- Keep API DTOs and frontend types aligned when schema changes affect public responses.
- Cast reused PostgreSQL parameters explicitly when one placeholder appears in different inference contexts such as VARCHAR assignment plus TEXT comparison, CASE branches, arrays, JSON, or nullable expressions.
- For media ownership, prefer composite account-scoped foreign keys or equivalent checks so a valid ID from another account can never attach to the current account.

## Verification

- Run backend tests after database changes:

```bash
GOCACHE=/tmp/go-build go test ./...
```

- On isolated PostgreSQL 16, test a clean installation and an upgrade from the previous release with an existing administrator and two synthetic accounts. Cover repeat execution, concurrency, rollback on failure, drift, tenant isolation and compatibility with the previous application. Add a test for each new contract. A skipped integration test provides no evidence.
- For the focused suite, inject `CLARIN_MIGRATION_TEST_DATABASE_URL` privately for a disposable `clarin_migration_test` database. From `backend`, run `go test -mod=readonly -p 1 ./pkg/database ./cmd/server -run '^TestVersioned' -count=1 -v`. The fixture exercises the versioned path on a minimal existing schema. Test full startup separately.
- Prepare or execute fragile repository SQL against PostgreSQL when parameter typing, constraints, triggers, or transaction behavior are part of the change; Go compilation and mocks do not cover PostgreSQL inference.
- If the user asks to deploy a database change, follow [the current production procedure](../../../deploy/portainer/OPERATIONS.md) on `vps_kvm2`. Resolve PostgreSQL by its Compose service label and verify the focused SQL using its configured in-container credentials.
- Compare the reviewed files, candidate binary's `migrate catalog` and read-only `migrate status` before activation. Record IDs, checksums and outcomes in the release receipt. On error stop activation, inspect status again and account for earlier committed migrations. Recover manually with compatible previous images or a reviewed forward correction. Database restoration needs a separate plan to preserve intervening writes. `migrate down` is disabled.
- Do not claim a table, column, index, or constraint exists in production unless it was verified in the live database after deployment.
