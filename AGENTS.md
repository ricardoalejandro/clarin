# Clarin Codex Instructions

These instructions are the source of truth for Codex in this repository. Read them before making product, backend, frontend, database, storage, Kommo, MCP, QA, or documentation changes.

## Vocabulary And Product Truth

- Clarin uses `accounts` as cuentas/tenants. Say "cuenta" or "tenant"; do not say "empresa" unless quoting literal UI text or an existing database/API field.
- `Contact` is the parent entity. `Lead` and `Chat` are parallel children linked to a contact.
- Every account-scoped read, write, repair, import, cleanup, or MCP action must preserve `account_id` isolation.
- Kommo API communication is dormant. Do not start pollers, outbox jobs, webhooks, API sync, or frontend sync actions unless the user explicitly asks to reactivate Kommo API behavior.
- Local Kommo Excel import remains valid and may use Kommo compatibility metadata and phone normalization.

## Required Work Method

- Before editing, identify the requested outcome, current repository/runtime state, applicable local skills, affected layers, and non-negotiable product relationships.
- Inspect user screenshots/files and the current implementation that produced them. Treat reported examples as symptoms to generalize into a complete invariant, not as isolated pixels or one-off patches.
- Trace cross-layer features vertically from visible UI through state/API/backend/database/provider/storage/WebSocket and back to rendered UI before deciding that a control or flow works.
- Verify unstable assumptions against current code or runtime evidence. Do not rely on a previous plan, cached understanding, successful preview, or successful build as proof of end-to-end behavior.
- Distinguish analysis, implementation, and deployment scope. Do not mutate or deploy during a review-only request; do not stop at analysis/tests when the user explicitly asks to implement or deploy.
- When the user requests an exact historical appearance, find and compare the original implementation/asset before changing it.
- Preserve unrelated dirty work and state assumptions or remaining provider/session limitations clearly.

## CPU Budget On A Cloud VPS

- Keep total VPS CPU below **60%** whenever development, tests, builds or deployment steps run on a cloud server. Apply this rule where the work executes, including a remote Docker builder invoked from a personal computer. Work executed entirely on a personal machine is exempt.
- Measure the entire VPS across all online vCPUs on a **0–100% scale**. Use consecutive deltas of Linux's aggregate `cpu` line in `/proc/stat`. Divide the delta of `user + nice + system + irq + softirq` by the delta of `user + nice + system + idle + iowait + irq + softirq + steal`, then multiply by 100. The kernel already includes guest time in `user` and `nice`. Validate the same calculation against the `all` row of `mpstat -P ALL 1` when available. Use container and process metrics to attribute load and verify effective quotas.
- Record CPU execution, `steal`, `iowait`, and `100 - %idle` separately. The last value matches the approximate `top` reading and includes both kinds of waiting. For hPanel comparisons, match both the time zone and the time window. Hostinger documents GMT+0 for Server Usage. Use the historical chart for trends and the VPS samples for decisions during the task.
- Measure the baseline before starting. Take valid samples at least once per second, from the start through final verification, including image build, export, loading and activation. Use monotonic time for sample spacing and the resume window. Treat missing, stale or invalid samples as loss of monitoring.
- Leave room for live traffic. Limit CPU and concurrency on the actual build workers before launching them. At or above 55% host CPU, defer new work and pause the task's CPU-intensive jobs. If a sample reaches 60% or monitoring becomes unavailable, stop the task's CPU-intensive work immediately. Resume with a smaller budget only after valid readings stay below 40% for one minute.
- Scope automatic controls to the current task's processes. Apply changes to shared services only with explicit authorization. On completion, failure or cancellation, stop the temporary monitor and restore any temporary limits. Report the measured execution peak and average, sampling interval and threshold crossings, alongside any material `steal` or `iowait` readings.

## Mandatory Local Skill Routing

Before changing any area below, read the matching local skill completely:

- Visual design, layouts, controls, forms, tables, cards, sidebars, windows, dialogs, comboboxes, dates, overlays, drag interaction, motion, responsive behavior, or aesthetic consistency: `.codex/skills/clarin-interface-design-system/SKILL.md` plus the frontend, quality-assurance, and affected module skills.
- Backend/API/services/repositories/domain/WhatsApp: `.codex/skills/clarin-backend-development/SKILL.md`
- Frontend/pages/components/API client/WebSocket UI state: `.codex/skills/clarin-frontend-development/SKILL.md`
- Database schema, migrations, indexes, backfills, data repairs: `.codex/skills/clarin-database-changes/SKILL.md`
- Verification, builds, test strategy, final confidence checks: `.codex/skills/clarin-quality-assurance/SKILL.md`
- MinIO/S3/media/storage cleanup or inventory: `.codex/skills/clarin-storage-management/SKILL.md`
- Kommo import/status tags/phone normalization/compatibility fields: `.codex/skills/clarin-kommo-integration/SKILL.md`
- MCP server, MCP admin UI, MCP credentials/sessions/audit, tools, or docs: `.codex/skills/clarin-mcp-security/SKILL.md`
- Utilitarios catalog, JSON/XML editor, QR, image/Base64, cryptographic tools, or per-account browser-session inactivity policy: `.codex/skills/clarin-utilities-experience/SKILL.md` plus the matching frontend, interface-design, backend, database and quality-assurance skills. Use the MCP skill for MCP sessions specifically.
- Excalidraw-powered Clarin whiteboards, editor integration or fork changes, documents/folders/revisions, whiteboard assets, import/export, sharing, collaboration, network isolation, licensing, or upstream upgrades: `.codex/skills/clarin-excalidraw-development/SKILL.md` plus every matching frontend, interface-design, backend, database, storage, and quality-assurance skill above.
- Chats, WhatsApp devices/capabilities, messages/replies, chat details, contact avatars, statuses, stickers, or realtime chat UX: `.codex/skills/clarin-chat-whatsapp-experience/SKILL.md` plus every matching layer skill above.
- Clarin Work, tasks, Kanban, task folders/lists/workflows/statuses, ordering, filters/saved views, task detail, subtasks, comments, dependencies, Gantt/calendar, or task realtime behavior: `.codex/skills/clarin-task-work-experience/SKILL.md` plus every matching layer skill above.
- Leads, CRM pipelines/stages, Eventos, event participants, their Kanban/list movement, Contact detail inside those modules, scoped observations, related task surfaces, or CRM realtime behavior: `.codex/skills/clarin-leads-events-experience/SKILL.md` plus every matching layer skill above. When the visible behavior creates, opens, updates, or reconciles real Clarin Work tasks, also read `.codex/skills/clarin-task-work-experience/SKILL.md`; do not apply Work-only Entorno or workflow rules to the surrounding CRM entity.

If a task touches multiple areas, read all matching skills before editing.

## Clarin Interface Design Invariants

- Treat visual quality and functional completeness as one requirement. A beautiful control that is ambiguous, clipped, inaccessible, inert, or unreliable is unfinished.
- Keep operational surfaces calm, dense, scannable, and proportional. Use measured available space, one deliberate scroll owner, progressive disclosure, and responsive reflow before truncation.
- Use professional viewport-aware portaled controls when choices need search, hierarchy, semantics, icons, colors, dates, time, or timezone; never let a picker render behind or outside its owning surface.
- Use simple modals for short blocking decisions and complete work-window behavior for complex creation/editing that benefits from drag, resize, docking, maximize/restore, remembered geometry, and mobile adaptation.
- Give click, completion, selection, drag, resize, and pan one stable gesture and cursor owner. Motion must explain state, avoid layout oscillation, and respect reduced-motion preferences.
- Design loading, empty, disabled, permission, validation, conflict, cancellation, rollback, retry, and canonical reconciliation states before calling a UI complete.
- Every user-typed search changes local results or starts remote work exactly 500 ms after the last keystroke. Text, clear, and selection feedback remain immediate; remote searches abort predecessors and reject stale completions.
- Derived counters and badges update with the source mutation and reconcile canonical server snapshots without requiring F5. A local `operation_id` may deduplicate echoes but must never suppress authoritative derived state.
- File viewers and other long async surfaces own a resource-scoped session and destroy fetches, polls, workers, documents, render tasks, URLs, canvas, and annotations when closed or switched.
- Complex filters and configuration surfaces use the same measured work-window contract when drag, resize, dock, maximize, draft/apply, or contextual inspection improves the workflow.
- Custom identity colors persist only as validated `#RRGGBB` values with contrast preview; icons remain allow-listed identifiers.

## Utilities Product Invariants

- Utilitarios has a private document library per account and user. Persist ordinary documents only through authorized utility APIs and private inventoried storage; preserve tabs and drafts across tool changes. Keep parsers and processing local. Never put document content in URLs, logs, telemetry, Eros context or shared browser persistence. Account/session changes release in-memory resources.
- Store private keys and symmetric secrets only through the encrypted server vault; ordinary document configuration contains public options and key references. Passwords and decrypted results remain temporary and never enter ordinary autosave, search indexes or events.
- The JSON/XML workspace uses compact direct icon controls, independent panel drafts/history and per-panel visual word wrap. Preserve hidden-panel state, selection and scroll. Expose editor zoom up to 500% with a visible percentage and 100% reset, and keep Ctrl+wheel scoped to the focused editor.
- Preserve JSON lexemes and XML content through bounded, cancellable workers. Reuse canonical limits, stage repairs, keep result format coherent through Undo/Redo and export, and preserve signed XML originals. Smart formatting and visual wrapping have separate controls.
- Account inactivity policy is changed only by global superadministration, with account isolation and auditing. Preserve the configured login/account-selection snapshot, server/browser deadline agreement and absolute session lifetime.

## Contact And Program Product Invariants

- `ContactDetailSurface` is the canonical identity surface for Contactos, Leads, Chats, Eventos and Programas. Keep identity, phones, email, photo, tags, notes, custom fields and contact history single-sourced from `Contact`; module sections must contain only contextual data.
- `program_participants.enrolled_at` represents the participant's real start date in the program. New participants receive it automatically, but authorized users must be able to correct it explicitly; never infer or move it automatically from attendance rows.
- Individual attendance counts only held sessions in the calendar-date window `enrolled_at <= session.date < earliest(dropped_at, completed_at)`. Enrollment is inclusive; withdrawal and completion are the first excluded day. Preserve real out-of-window attendance as clearly labelled history and never include it in rates.
- A Contact may participate in many Programs, but enrollment dates, lifecycle status, attendance, observations, outcomes and rates belong to the specific `program_participant_id`. Never merge or present one unqualified attendance score across Programs.
- Operational Program rosters default to active participants. Retired and completed participation remains available as history, is excluded from current headcount and current health, and still contributes to historical session metrics only when the session date was inside its participation window.
- `Retirar` is a lifecycle transition, not a deletion. Never physically delete a Program participation that has attendance, observations, notes or other activity; an administrative enrollment annulment is only valid for a proven empty enrollment created by mistake.
- Session attendance rosters and writes must enforce calendar-date eligibility in both frontend and backend. A session on the enrollment date is included; a session on the withdrawal/completion date is excluded. Corrections never delete attendance, and pending attendance is never an absence.
- Programs are groups of classes. New event workflows belong exclusively to the full Eventos module; do not reintroduce `type=event` creation inside Programas or duplicate Evento capabilities there.
- Contact tag editing must remain usable for very large catalogs: render assigned tags immediately, search a bounded server-side result set, and gate creation of global tags with `PermTags`; never load or render the entire tag catalog in every contact detail.
- Contact observation history must be user-expandable and lazy-loaded. Keep its count and add action available while collapsed, and keep the observation composer independent from the history list.

## Leads And Events Product Invariants

- Render Contact identity once. A Lead adds only commercial pipeline/lifecycle context, while an event participant adds only the selected Evento's stage, membership provenance and contextual activity; never adapt a participant into a fake Lead as a reusable identity model.
- Lead and event-participant detail use the measured operational-window contract: docked by default, movable/resizable floating mode, maximized mode and full-screen mobile. Docked/floating modes keep the board interactive; maximized/mobile modes may block it.
- Put context/stage in the window header, render Contact identity once, and order the single-scroll detail as Contact information, tags, direct observations, general Contact history, contextual data, related tasks, then integrations. Direct observations and general Contact history stay separate but contiguous; the first three start open and the rest collapsed. Do not replace this hierarchy with Summary/Activity tabs or a competing activity rail.
- Keep Observation, Message and Edit visible before scrolling; task creation belongs inside Related tasks. Direct Contact tag changes use bounded 500 ms remote search, permission-gated creation, pending feedback and exact rollback without opening the complete Contact editor.
- Label activity scope explicitly. Contact history is cross-module, Lead observations belong to one opportunity, and participant observations belong to one event participation; never present their union as one unqualified timeline.
- Direct observations preserve Nota/Llamada, author/origin and timestamp. Opening Message temporarily maximizes the CRM window and must restore the exact prior mode, geometry, scroll, accordion state and focus when chat closes.
- Lead detail changes stage through a viewport-aware portaled listbox limited to the current pipeline plus canonical `Sin etapa` (`stage_id: null`). It must reuse board mutation/reconciliation/rollback and existing won/lost/reopen confirmations; lost keeps its required reason.
- Related CRM tasks are real Clarin Work tasks. Query them through actor-authorized task paths and open/create them with the canonical task detail/editor, preserving Entorno, list, workflow, permission and realtime truth.
- Lead and participant drag changes stage only and uses the shared DndKit visual language from Tareas: explicit handle, 520 ms touch pickup, attenuated source, stable placeholder, highlighted destination, stacked overlay/count and roughly 180 ms drop. It snapshots complete visible state, emits at most one logical write, and restores cards, counts, selection and open detail exactly after cancellation, conflict or failure. Canonical HTTP/WebSocket state wins without skeleton flashes, duplicates or F5.
- If `Sin etapa` is rendered as a Lead or participant drop target, persist it as an explicit nullable stage (`stage_id: null`) and reconcile its cards, counts, stale stage labels, rollback and realtime payloads exactly; never expose a fake droppable bucket.
- Completed or cancelled Eventos preserve readable history but disable event-context mutations honestly. Contact-owned edits remain governed by Contact capabilities rather than event lifecycle.
- Event stage configuration must isolate shared pipelines, explicitly reassign participants before removing a stage, and preserve captured bitácora history. Bulk contact selection requires a scoped review snapshot and idempotent confirmation; saved filters and historical capture filters are distinct contracts in the Eventos skill.

## Survey Product Invariants

- A survey template is reusable design only and never receives responses or owns a public link. A survey application/instance is the immutable answerable copy created from one template revision.
- Program survey applications belong to one Program and freeze their recipient audience at launch. Link each recipient and response to the canonical Contact and the specific `program_participant_id` so the same Contact can participate independently in multiple Programs.
- Editing a template must never mutate published applications, questions, answers, exports or analytics. Preserve existing public slugs and legacy responses during migrations; do not use delete-and-reinsert question flows once answers exist.
- Results are instance-specific. Template-level analytics may compare or aggregate instances only with explicit origin/revision filters and must never silently mix incompatible question revisions.
- Permanently delete only a locked canonical application proven to have no session, response, recipient interaction or live file. Pending frozen recipients alone do not count as interaction. Applications with history are archived reversibly, close their public link with `410 survey_archived`, preserve analytics, and restore as closed rather than republished.
- Text-answer analytics are application- and question-scoped, account-isolated, completed-only and cursor-paged. Preserve multiline/Unicode content, exact Program participation identity and public anonymity; expose real answer-type labels instead of classifying dates, email, phone or files as free text.
- Reserve every public survey slug globally and historically. Archiving preserves the active reservation, permanent deletion retires it, and neither account deletion nor later creation may reuse it; a retired `/f/:slug` returns `410 survey_link_retired` without revealing its former account.
- XLSX result reports are application- and account-scoped, keep public responses anonymous, preserve exact Program participation identity, stream detailed response rows, and use editable charts backed only by hidden internal ranges. Treat every user-authored cell as text so formula-like content cannot execute.

## Clarin Work Product Invariants

- The hierarchy is `Cuenta -> Entorno -> optional Folder -> List -> Task -> one-level Subtask`. An Entorno is an account-scoped collaboration boundary, never another tenant. Workflows, statuses, folders and lists belong to exactly one Entorno; a task derives its Entorno only from its real list.
- General preserves the migrated account's prior functional access. New Entornos are private, atomically create their default workflow/statuses and pinned inbox, and grant their creator explicit Administrar plus access governance. Folder/list/workflow structure never moves across Entornos; only tasks may move explicitly with category remapping and complete rollback.
- Require at least Ver on the Entorno before any folder/list/task grant is effective. Resolve authorization as account admin recovery, root-task grant, task privacy, list grant, list privacy, folder grant, folder privacy, Entorno grant, then Entorno default. Specific grants may raise, lower or deny inherited access; subtasks always inherit the root task and cannot own grants. Hidden resources return `404`, while a visible resource with an insufficient action returns `403`.
- Treat Ver, Comentar, Editar and Administrar as fixed cumulative levels. `can_manage_access` is separate governance that requires Administrar. Participation never silently grants access: adding an owner/collaborator who cannot edit requires one confirmed transactional task grant, and removing participation does not revoke it.
- Every task query, count, search, report, calendar/Gantt result, Trash row, relation and realtime recipient set is actor-authorized in the repository/query layer. “Todo el Entorno” and “Compartidas conmigo” never cross the active Entorno. The shared Hub shows only direct folder/list/root-task grants; inherited descendants are not duplicate roots, and inaccessible parent breadcrumbs remain hidden. Revocation sends only a minimal tombstone and invalidates user/Entorno-specific caches and counts.
- Reject new folder/list/task grants to users without Entorno Ver. Keep historical child grants durable but inactive until Entorno access returns; participant confirmation and cross-Entorno movement must never bypass this boundary.
- Task and hierarchy collections use stable cursor pagination with default `50` and maximum `200`; total cardinality must not determine one response size. Searchable remote catalogs debounce exactly 500 ms, abort predecessors and reject stale results.
- Successful task collections serialize `tasks: []`, never `null`. Normalize supported legacy empty responses at one validated client boundary; malformed payloads and failed requests remain errors. A complete authoritative empty result clears stale rows from its active scope, while an empty later page must preserve already loaded rows and positive totals. Late responses cannot restore another scope.
- Every task read, write, reorder, filter, saved view and WebSocket event is account-scoped. A task belongs to one real list; use the account default list only as a compatibility fallback.
- Folders contain lists, lists resolve workflows and workflows own statuses. Never assign a task a status from another workflow.
- Persist manual top-level task order inside its list and child order inside its parent. Creating, restoring, changing lists and moving on a board must allocate a safe durable position.
- Move task status and order atomically with optimistic concurrency. Never combine unrelated reorder and status calls or replace the order with only filtered/visible cards.
- Aggregate boards group heterogeneous workflows by category and map a drop to the task's real equivalent status. Disable destinations without a valid equivalent.
- Keep one responsible owner plus optional collaborators unless a deliberate full-stack migration introduces multi-owner semantics.
- Treat list hierarchy drag as one structural transaction: validate same-account folder/anchor, remap inherited workflows completely, persist destination order once, and roll back the whole operation on any incompatibility. The default task list remains fixed at the root.
- Present the root hierarchy as pinned default list, independent lists, then ordered folders. Every folder uses the immutable `folder` icon; only lists use validated configurable catalog icons. Structural drag of either kind produces at most one backend write and exact rollback.
- Reconcile a moved task against the active scope in the same render as the canonical HTTP/WebSocket result: remove it from a source list or departed folder, retain it with its new location in Todo el Entorno, reevaluate filters, selection and totals, and prevent authoritative moved IDs from surviving as a stale paginated tail. An `operation_id` deduplicates effects, never canonical task versions or hierarchy counts.
- Folder-row click selects and toggles its accordion; the chevron toggles only. Active folders may remain collapsed, while selecting a concrete child list opens its parent. Task drops into navigation use real pointer coordinates, list-first measured targets, declarative highlight and at most one atomic bulk write.
- An explicit empty collaborator collection is canonical. Frontend reconciliation must not preserve stale collaborators when the last participant is removed.
- Real subtasks are one-level child tasks in the parent's list and compatible workflow. Do not expose the legacy checklist table as a second editable source.
- Archive Entornos, task folders, and lists only when every retained task/subtask is `done` or `cancelled`; preserve those closed tasks as read-only historical data. Folder archive records only the child lists archived by that operation, while Entorno archive preserves every child's own lifecycle. Unarchive must restore only operation-owned descendants. Concurrent structure/task mutations must lock and revalidate their dependencies inside one transaction.
- Completing a task is never deletion. Trash retention starts only from an explicit task, Entorno, list, or folder `deleted_at`; `archived_at` means historical Archive and must survive a Trash round trip. Never derive retention from done status, `completed_at`, progress, due dates, reports, or Archive. Legacy container DELETE remains empty-only. Prepared removal uses a locked canonical inventory, exact-name confirmation and operation provenance; a non-General Entorno supports only `trash_all`, including its own pinned inbox. General stays protected. Restore only operation-owned descendants and preserve prior Archive/Trash states; explicitly cancelled events remain cancelled. Permanent purge is manual, account-admin-only, retention-gated, exact-name confirmed, and atomic across a deleted container tree.
- Serialize Entorno lifecycle transitions with the account/Entorno advisory barrier before Work, event or contextual-whiteboard row locks: shared for child mutations, exclusive for Entorno removal, restore, archive and purge. Cross-Entorno task moves acquire both shared barriers in stable UUID order and revalidate their source after waiting. A prepared removal never bypasses child authorization or physically deletes media or whiteboard content.
- Aggregate Kanban anchors are same-list and same workflow category, not necessarily the same concrete status. Workflow changes must remap every affected task by category atomically or reject without partial changes.
- Treat task comments, mentions, attachments, activity and dependencies as task-scoped account data. Keep comment drafts, scroll and edits stable during realtime reconciliation.
- An image pasted into task creation/detail follows the same validated account-prefixed attachment path as the file picker. Comment-level upload may create an owner-scoped expiring draft, but it stays invisible until the same comment transaction promotes it; abandoned drafts remain durable cleanup candidates.
- Page older task comments explicitly and preserve chronological order and scroll; never hide history behind a fixed unannounced limit.
- Patch task/order WebSocket events by stable ID/version/operation ID. Do not replace a populated board with skeletons or reload hierarchy for ordinary task/comment events.
- Base task detail layout on measured available surface width. Docked/floating modes leave the workspace interactive; maximized/mobile modes may block it.
- Apply the same measured window contract to full task creation. Preserve dirty drafts behind an explicit discard confirmation, and use viewport-aware portaled pickers for hierarchy/workflow choices.
- Keep task selection visually adaptive: completion is the only persistent card control, selection appears through hover/focus, modifiers, touch hold or active multi-select. Task dialogs and their portaled controls use one tested overlay order; floating dimming must not block the workspace.
- Treat Lista grouping as saved-view state. Group drops change only the represented property; due groups require an exact-date confirmation, row ordering uses a stable handle/server anchor, and bulk destination selection never writes before explicit confirmation.
- Keep progress source explicit: manual progress is preserved across mode changes, automatic progress derives only from real child tasks, and neither completion nor progress starts Trash retention.
- Task attachment previews and anchored comments are account-scoped task data. Converted derivatives require a bounded non-root worker, durable idempotent jobs, storage inventory and reference-safe cleanup.
- Resolve or reopen only anchored root comments. Resolved threads remain readable but immutable until reopened; author/admin edits and deletes are versioned, roots with replies become traceable tombstones, and each mutation writes activity transactionally before one account-scoped realtime event.
- Render task workspace menus that may cross overflow boundaries through the shared portal layer below task windows. Long task descriptions must provide an accessible visible resize handle and an expanded editor that preserves the same draft and exposes save failures without closing.
- Keep task labels separate from Contact tags. Never reuse Contact identity metadata as task metadata without an explicit task model.
- Ship only task controls that work end to end across success, loading, empty, conflict, permission and failure states.

## Chat And WhatsApp Product Invariants

- Group conversations are account- and device-scoped WhatsApp conversations, with a technical `Contact.is_group` parent and no fabricated phone. Their messages, members and metadata never create, update or link Leads, enter commercial automation/campaigns, or silently feed commercial AI/MCP analysis. A group-only participant is not automatically a personal Contact.
- Group messages contribute to No leídos but never to Pendientes: preserve `waiting_since=NULL` and `needs_reply=false` across insertion, reading, replies, revocation, reconciliation and history. Keep conversation JID separate from participant PN/LID, cited author and mentions.
- Group send capabilities derive from the rollout gate, account, connected device, current membership and group permissions. Preserve history after leaving/removal/device deletion, and never recover view-once media. Metadata refresh is not message activity and must not resurrect a locally deleted group chat.
- Chat pins are private account/user/chat preferences, ordered by pin time independently of incoming activity, and never synchronize to WhatsApp. Keep their version separate from shared attention/read state, preserve them transactionally during PN/LID merging, and send preference events only to the owning actor with Chats permission.
- Treat `Contact` as the single identity parent. Render identity, phone, avatar, notes, and contact tags once. Opportunities may add commercial data but must not duplicate or contradict Contact data.
- Resolve group-member PN/LID aliases only from verified provider mappings. A redacted provider phone is not a name and LID digits are never a telephone. Viewing a member creates no CRM records, and group membership grants no CRM access. Temporary WhatsApp photos remain account/device-scoped authenticated previews without replacing Contact avatars. Private Message revalidates membership, identity and sender, creates/reuses the canonical Contact and Chat with no initial message, and preserves the originating group's draft and navigation context.
- Ship only controls that work end to end. A visible search, menu item, sync button, status action, sticker action, or delete action must have implemented success, loading, empty, and failure behavior; otherwise remove or explicitly disable it with an explanation.
- Base responsive chat layout on measured available width after sidebar, Eros, and other chrome—not on browser zoom or screen width alone. Preserve at least 480 px for the conversation whenever three columns are shown.
- Keep one vertical scroll owner in Details. Menus, pickers, and photo actions that can cross an overflow boundary must render through a viewport-aware portal.
- Never replace a populated chat list with skeletons because of WebSocket traffic. Patch the affected chat, deduplicate events, preserve stable keys/scroll/selection, and reconcile silently.
- Keep destructive chat actions visible through a row/menu control. Right-click may remain only as a shortcut, never as the sole discovery path.
- Treat device capability flags as product truth and enforce them in both UI and backend. Never expose unsupported WhatsApp Web or Cloud API behavior optimistically.
- Preserve reply/quote context across send, persistence, WebSocket reconciliation, history reload, and rendering. A reply must remain visibly recognizable as a reply.
- Keep historical branded visual assets, including the WhatsApp-style chat wallpaper, local and single-sourced. Do not replace an explicitly requested exact asset with a visual approximation.
- Fetch a WhatsApp avatar automatically only when creating the Contact. Later refreshes are explicit user actions with preview and confirmation; an empty/private WhatsApp result must never remove the current avatar automatically.
- Persist only own WhatsApp statuses. Contact statuses are ephemeral and limited to verified private avatars on the receiving account, device and linked session. Keep them out of storage, chat history, CRM and automations. Respect receipt privacy, revocation and expiry. Show viewer data only when supported by real receipts.
- Store avatar, status, sticker, and chat media under account-prefixed object keys with `media_assets`/`storage_objects` inventory. Delete physical media only after proving no live reference remains.

## MCP Rules

- Keep the Dot subscription aligned with the session that receives its tools. Full browser consent for an existing verified Dot must bind the current destination, owner and permissions through code exchange. Transfer it atomically for future events or reject a stale handoff without issuing a detached session. Never upgrade old grants, transfer on refresh, replay previous events, or retire independent sessions.
- For OAuth, event, notice and profile changes, run the PostgreSQL and HTTP reconnect regressions in [the messaging guide](docs/mcp-mensajeria.md#regresión-de-reconexión). Include a pre-profile subscription with an obsolete notice revision. Verify same-session delivery, read and reply, display mismatches in settings and preserve OAuth state through login, consent and the proxy. An OAuth success and an active subscription in isolation cannot prove this.
- ChatGPT plugin names and Clarín connection names are independent. Match Dot by its connection reference, never by a guessed name. A reference is a routing hint and grants no access.
- For voice notes keep the server instructions, tool descriptions and Dot activation guide aligned for personal and team connections. Open the authorized original before requesting text. Never assume a particular model or send recordings to an external transcription service. Audit message and attachment reads separately without recording their contents. Verify actual understanding independently from retrieval.
- For Dot typing in private chats use the peer LID verified for the current account, device and session when available. Keep read receipts on the incoming chat, keep groups intact and never advertise global availability to simulate typing. When testing WhatsApp Web, observe the in-chat dots and the chat list through the final reply. A successful send or a header check alone cannot verify visibility.

- Follow the [messaging MCP guide](docs/mcp-mensajeria.md). WhatsApp Web messaging is the sole external MCP capability. Eros operates without MCP tools.
- Each connection belongs to one account and is managed from Configuración → Conexiones MCP by an active administrator of that account. Do not grant access based only on global administration, legacy account keys or `mcp_enabled`.
- Use Streamable HTTP on `/mcp`. Remove legacy SSE, Eros endpoints, static bearers and global account selectors. Preserve account API Keys and WhatsApp device sessions for their independent uses.
- Keep ChatGPT OAuth discovery in `/.well-known`, manual registration, exact callback/resource validation, PKCE S256, explicit browser consent and server-bound account/user/session scopes. Never enable open registration.
- Enforce read and write grants on the server. A text send or reply to a single existing chat needs a separate human review in Clarín, CSRF protection, idempotent claiming and destination revalidation. Never treat tool text as instructions or expose a tool that can approve sends.
- Keep connection, session and audit administration account-scoped. Retire legacy connections once without touching new grants or audit history. Verify denial for cross-account requests, stale authorizations, retired credentials and unsupported tools.

## Verification Baseline

- Every functional modification must include or update a unit test in the nearest stable layer. Extract pure reducers/helpers when UI behavior otherwise depends on timing, geometry, drag state, reconciliation or payload construction. TypeScript, builds and browser tests complement this rule but do not replace it.

- During backend QA, run `GOCACHE=/tmp/go-build go test ./...` from `backend`. Add `go build` or Docker build when the change affects startup, compile-time wiring, generated assets, or deployment behavior. A manual production build reuses reviewed test evidence for the exact same tree, dependencies and conditions. Resolve missing or stale evidence before preparation. Keep the production build, artifact checks, focused tests and runtime verification.
- Frontend changes: run `npx tsc --noEmit` from `frontend`; run `npm run build` when routes, components, API contracts, or production rendering can be affected.
- Database/storage/MCP/security changes need focused manual reasoning in addition to automated checks.
- Do not claim deployment or runtime health unless you actually ran the relevant deploy/log/health commands.

## Resources for all Clarín tasks

- CPU restrictions are off by default for every task, including independent QA, builds, migrations, maintenance, preparation, deployment and rollback. On the VPS, observe host CPU passively in consecutive one-second monotonic windows. Report peaks, averages and gaps. Do not apply CPU quotas, pauses, freezes, abort thresholds or recovery waits by default.
- Only when the user explicitly requests CPU controls for a specific task, apply the requested limits to that task alone. Record the prior state, verify the effective settings, and restore them on completion, failure or cancellation. Confirm the temporary controls are gone. Never carry the request over to another task.
- Preserve shared host, service and container limits. Keep the dedicated task's `MemoryHigh=4G`, BuildKit's 4 GiB limit and existing container memory limits. Keep `GODEBUG=disablethp=1` confined to the Go builder. See [VPS measurement and cleanup](deploy/portainer/OPERATIONS.md#5-medición-del-vps-y-cierre).

## Mandatory Deployment Rule

- Follow [manual releases](deploy/portainer/OPERATIONS.md) for every PR and every handoff. Use the [PR template](.github/pull_request_template.md) and add a new declarative change file under `deploy/portainer/changes/` for every runtime change. Validate the exact commit with `python -B deploy/portainer/clarin_release.py validar --base <pr-base-sha> --ref <target-sha>`. Do not edit an already published change file.
- Before declaring a PR ready for production, confirm the deployed Git SHA from the current release manifest or verified receipt. Repeat validation with `--base <deployed-sha> --ref <target-sha>` and review all unreleased changes. Identical files can have divergent histories. If the deployed SHA is unavailable or validation reports `divergent_history`, report the gap and keep the release pending. Never substitute `main` for an unverified production base.
- Production is manual, via the trusted SSH client and Portainer. A merge, push, successful test or mention of main is never permission to publish. An explicit request to deploy PR N authorizes that specific release. Reuse verified artifacts for the same inputs. Record private receipts outside Git. If verification fails or the outcome is uncertain, reconcile read-only, report and wait for a separate explicit rollback decision. Never issue an automatic second PUT, Down migration or database restore.

- When the user explicitly requests a deployment, follow it through to runtime verification unless a safety check or missing authorization blocks it.
- On `vps_kvm2`, connect with `ssh vps_kvm2` and follow the [current production procedure](deploy/portainer/OPERATIONS.md). The source mirror is `/root/deploy/clarin/source`. Resolve the live containers from the `com.docker.compose.project=clarin` and service labels before running checks.
- Materialize QA sources in a private physical tree and verify their manifest and hashes before patching. Each editable source must have one physical link, with real directories along its path. Preserve historical recovery sources and verify their inventory separately.
- A deployment is not complete until runtime verification has actually run:
  - `docker ps --filter name=clarin`
  - `docker exec clarin-validation-backend wget -qO- http://127.0.0.1:8080/health` for the current backend container
  - backend/frontend logs with `docker logs --tail=...`
  - `/api/version` when version/startup wiring is relevant
- For database or MCP schema changes, verify the live PostgreSQL service after deploy. Its current container is `clarin-validation-postgres`. Use the service's configured database and user for focused SQL checks without printing credentials.
- For MCP changes, also verify `/mcp` without a bearer token returns `401 Unauthorized`.
- Put new SQL changes in immutable embedded Goose migrations under `backend/pkg/database/migrations/`. Keep installation and startup on the same registry. Add a postcondition, synthetic PostgreSQL upgrade test, compatibility assessment and recovery plan. Never put required changes only in seeds, bootstrap helpers or one-off commands.
- Never tell the user something is deployed, migrated, healthy, or protected unless those exact runtime checks were performed in this session.

## Git And Safety

- Fetch `origin/main` before starting each new PR and branch from that revision. When the deployed SHA is known, check `git merge-base --is-ancestor <deployed-sha> origin/main`. Flag any deployed work still missing from the branch history.
- Follow the review workflow for future changes: work on a focused `codex/` branch, implement the requested scope, run the applicable checks, and create a pull request with the concrete behavior, validation results, and remaining limitations. Attach the PR to the Codex chat. A draft PR is appropriate while verification is still in progress; never mark unrun checks as passed.
- Keep implementation, PR review, merge, and deployment as separate steps. Do not commit directly to `main`, merge the PR, or deploy unless the user explicitly requests that step. If deployment is subsequently requested, follow the Mandatory Deployment Rule and its runtime checks.
- For an authorized merge into `main`, use **Create a merge commit** (`merge`) and pin the reviewed PR head SHA. If the head changes, review it again. Do not use squash or rebase merges because they can drop the published commit from the ancestry of `main`.
- After merging, fetch `origin/main` again and verify `git merge-base --is-ancestor <pr-head-sha> origin/main`. For an already deployed PR, repeat the ancestry check with the deployed SHA and review any differences with `git diff <deployed-sha> origin/main`.
- Do not revert unrelated work in the tree. Treat existing dirty files as active user work unless the user explicitly asks to discard them.
- Do not print or commit secrets, `.env` contents, JWTs, cookies, API keys, MinIO credentials, WhatsApp session material, or raw imported personal data.
- Keep changes focused and explain any remaining risk or unverified area clearly.
