---
name: clarin-quality-assurance
description: Use before finalizing Clarin changes, when selecting verification commands, reviewing risk, deploying requested changes, or checking backend/frontend/database/MCP/storage changes for completeness.
---

# Clarin Quality Assurance

## Default Checks

- For every Clarín task, including independent QA, [observe VPS CPU passively](../../../deploy/portainer/OPERATIONS.md#5-medición-del-vps-y-cierre) every second. CPU restrictions are off by default. Apply them only on explicit user request for that task. Remove temporary controls on success, failure or cancellation and verify restoration. Start the next task with restrictions off.
- Preserve shared host and service limits, the task's `MemoryHigh=4G`, BuildKit's 4 GiB memory limit and existing container limits. Keep `GODEBUG=disablethp=1` in the Go builder only.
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

- Before handing off a deployable PR, validate its change manifest using the [manual release procedure](../../../deploy/portainer/OPERATIONS.md). Tie QA evidence to the exact SHA and input hashes. Exercise migrations in isolated PostgreSQL, including verification, retry, and compatibility with the previous version. Record skipped checks. A human initiates publication and separately decides any rollback. Retain private receipts outside Git.

- For the current host, use `ssh vps_kvm2` and follow [the production procedure](../../../deploy/portainer/OPERATIONS.md). The source mirror is `/root/deploy/clarin/source` and Portainer manages the `clarin` stack.
- Reuse the user's existing authorization for the requested deployment. Capture the live stack, image identities, mounts and resource limits before selecting the candidate, and prepare a rollback to that exact state.
- Materialize QA sources in an independent physical directory. Verify the manifest, hashes, resolved paths and single-link editable files before patching. Keep recovery sources intact.
- Run the checks appropriate to the change and associate their results with the exact candidate sources. Repeat checks when sources, dependencies or relevant conditions change, or when a failure remains unresolved. Documentation-only changes need diff and reference checks.
- Review the evidence behind `--qa` for the exact candidate tree, dependencies and conditions. If the full Go suite passed for those inputs, the manual image build skips rerunning `go test ./...`. Complete missing or invalidated QA separately before preparation. Build or verify the matching production artifact and retain focused checks, startup logs and health probes. Distinguish reused results from tests run during the release.
- Resolve live containers using `com.docker.compose.project=clarin` and service labels. Verify the backend's `/health`, the relevant startup logs, `/api/version` and interface build compatibility. Inspect logs privately and report aggregate results.
- For database changes, inspect the real PostgreSQL service with focused SQL and configured in-container credentials. For MCP changes, verify OAuth discovery and that `/mcp` without authorization returns HTTP 401.
- Confirm the selected image and executable hashes, the expected changed services and the preserved mounts and limits. Record only checks that actually ran.
- Close the task by checking GitHub, the local checkout and the VPS source manifest against the published revision, removing verified task temporaries, restoring temporary task memory settings and stopping the monitors.
