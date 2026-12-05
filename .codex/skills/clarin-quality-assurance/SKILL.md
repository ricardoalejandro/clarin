---
name: clarin-quality-assurance
description: Use before finalizing Clarin changes, when selecting verification commands, reviewing risk, deploying requested changes, or checking backend/frontend/database/MCP/storage changes for completeness.
---

# Clarin Quality Assurance

## Default Checks

- Read the diff and ensure the change is focused on the user's request.
- Check for stale names, legacy product claims, wrong account vocabulary, and leaked secrets.
- Do not claim a command passed unless it actually ran in this session.
- If a verification command cannot run, report the exact reason and the residual risk.

## Commands

Backend:

```bash
cd backend
GOCACHE=/tmp/go-build go test ./...
```

Frontend:

```bash
cd frontend
npm run test:unit -- --run
npx tsc --noEmit
npm run build
```

## Unit-Test Contract

- For visual, layout, control, window, overlay, drag, motion, or responsive changes, read `../clarin-interface-design-system/references/verification-matrix.md` and cover both functional state and rendered geometry.
- Every functional behavior change must add or update a deterministic unit test at the nearest stable layer: repository/service for backend invariants, and pure helper/reducer/hook/component boundary for frontend state.
- Extract pure helpers instead of testing timing, geometry, selection, ordering, reconciliation, or payload rules only through a browser.
- A build, TypeScript pass, manual click-through, or Playwright scenario never substitutes for the nearest-layer unit test.
- Verify success, empty, conflict/error and rollback behavior when the change can mutate persisted state. Multi-item operations must also prove atomicity, deduplication and one-write semantics.
- For paginated collection changes, verify repository/API serialization and client reconciliation for an empty first page, an empty final page with a positive total, removal of the last item, and switching from populated to empty scope. Malformed/error responses remain retryable errors; delayed previous-scope responses cannot restore stale rows or counters.
- Keep focused browser tests for integration, animation, accessibility, drag sensors and real layout; do not duplicate every pure permutation there.
- Geometry- or layer-driven UI must expose deterministic helpers/constants for unit coverage, then add a focused browser assertion for real pointer coordinates, clipping, focus restoration and overlay order.
- Grouped and bulk task interactions must unit-test every grouping key, stable relative order, confirmation staging, cursor ownership, optimistic rollback and the exact one-write payload. Preview work must test format classification, anchor normalization, job retries, account isolation and derivative reference safety.

General:

```bash
git diff --check
```

## When To Broaden Verification

- MCP/security changes: review authentication, authorization, account scoping, audit logging, credential rotation, and session revocation.
- Database changes: verify migration idempotency and repository scans.
- Storage cleanup: dry-run first, then count objects/bytes after cleanup.
- WhatsApp changes: verify device state and WebSocket behavior when runtime checks are available.
- UI state changes: manually reason through fast switching/race cases, especially lead/contact/chat panels.

## Chat And WhatsApp Regression Matrix

- Exercise chat list updates with rapid outgoing messages, incoming messages, duplicate events, active filters, selection mode, and preserved scroll. No populated list may flash skeletons.
- Exercise Details with no Contact, zero/one/many opportunities, many tags, long commercial fields, integrated/drawer/mobile modes, and ensure the final action remains reachable with one parent scroll.
- Exercise Contact editing with thousands of available tags: only assigned chips render initially, search is bounded/debounced, stale responses cannot win, and global creation follows `PermTags`.
- Exercise collapsed/expanded Contact history, lazy loading, count accuracy, adding while collapsed, composer persistence after save, retry, and rapid Contact switching.
- Exercise Program participant dates with automatic defaults, explicit past/future corrections, account isolation, inclusive enrollment, exclusive withdrawal/completion, no eligible sessions, pending sessions, and real attendance before/after the participation window. Historical records must remain visible and must not alter P/F/T rates.
- Exercise active/history Program rosters, withdrawal with retained records, blocked annulment when activity exists, session-date eligibility and proof that one Contact has independent rates in two Programs.
- Exercise survey template versioning, instance creation from Programas, frozen audiences, legacy public slugs, responses in two Programs for one Contact, and proof that template edits do not change prior applications or answers.
- Exercise widths 320, 375, 768, 1024, 1280, and 1440 px plus browser zoom 80–150%, sidebar/Eros open and closed. Decide integrated versus drawer from actual available width.
- Exercise portaled menus near every viewport edge using mouse, touch, keyboard, Escape, resize, and outside scroll.
- Exercise replies after immediate send, WebSocket echo, reload, pagination, and search hydration; the quote must remain visible and point to the correct message.
- Exercise avatar preview/confirm, same-photo refresh, private/missing photo, upload/edit, quota failure, database failure, cross-account denial, cache revision, and orphan cleanup.
- Exercise statuses on real compatible devices: own publish, remote deletion/revocation, expiration, retry, viewer receipts, unsupported Cloud behavior, and proof that contact statuses are not stored.
- Exercise stickers with backend favorites as the source of truth, last-use ordering, invalid MIME/size/dimensions, failed sends, and animated capability gates.
- Inspect PostgreSQL and application logs for SQL type inference, constraint, storage, and provider errors after focused media mutations. A green HTTP preview does not prove confirmation/persistence works.

## Deployment Claims

- Docker build, `docker compose up`, logs, and health checks are deployment/runtime verification. Do not imply they ran unless they did.

## Deployment When Requested

- The current production host is `vps_kvm2`, with sources under `/root/deploy/clarin/source` and a Portainer-managed stack. Follow [the current deployment procedure](../../../deploy/portainer/README.md) and resolve containers from their Compose service labels. The `make deploy` example and `clarin-backend`/`clarin-postgres` names below belong to the historical host. The current names are `clarin-validation-backend` and `clarin-validation-postgres`.
- If the user asks to deploy, says "despliega", "aplícalo", "producción", "main", or clearly expects the running system to be updated, run the deploy flow. Tests/builds alone are not enough.
- `make deploy` copies root `CHANGELOG.md` over `backend/CHANGELOG.md`. If the latter already contains unrelated dirty work, preserve its exact bytes before checkout/build and restore them after the build, including a failed deployment; verify the preserved hash. Do not commit that unrelated content as part of the release.
- Deploy from the repository root with:

```bash
make deploy
```

- After deploy, verify the live containers and report only checks that actually ran:

```bash
docker ps --filter name=clarin
docker exec clarin-backend wget -qO- http://127.0.0.1:8080/health
docker logs --tail=80 clarin-backend
docker logs --tail=60 clarin-frontend
```

- For database/MCP schema changes, verify the real database container after deploy:

```bash
docker exec clarin-postgres psql -U clarin -d clarin -c "<focused schema check>"
```

- For MCP changes, also verify unauthenticated `/mcp` returns `401 Unauthorized`.
- Do not call work deployed, migrated, healthy, or protected until these runtime checks have passed or the exact blocker has been reported.
