# Frontend framework baseline

The repository-root AGENTS.md remains authoritative. Before changing Next.js
behavior, read the version-matched documentation shipped in
`node_modules/next/dist/docs/` from this directory. The pinned production
baseline is Next.js 16.4.1 and React 19.3.0 on Node.js 24 LTS.

Clarin intentionally uses `next dev --webpack` and `next build --webpack` to
preserve the audited editor build/hardening boundary. Do not enable experimental
cache components, React Compiler, Turbopack, or alter service-worker caching as
an incidental upgrade step. Request/response API and account data must retain
the existing authentication and no-store policies.

`src/proxy.ts` preserves the previous middleware host/navigation guard; it is
not an authorization layer. Backend session and account checks remain decisive.

Verification commands are `npm run typecheck`, `npm run test:unit`, and
`npm run build`. Next.js 16 removed `next lint`; Clarin has no configured ESLint
baseline, and type checking must not be presented as a lint run.

Seguir [las instrucciones generales](../AGENTS.md) antes de analizar, proponer o editar, también en tareas de solo lectura. Desde la raíz, ejecutar `python3 -B scripts/qa/reglas.py leer frontend/src/…` con las rutas reales y aplicar las guías indicadas. Desde frontend usar `python3 -B ../scripts/qa/reglas.py leer src/…`.

## Clarin Interface Design Invariants

- Optimize every module for people who work continuously across records, as in Clarín Chats and WhatsApp Web. Make the next action obvious and give immediate feedback to typing, clicks, keyboard commands and navigation. Preserve drafts, scroll and focus across fast switches. Keep the main view usable during long work, defer secondary data and cancel obsolete requests. Never imply success before a consequential external action is confirmed.
- Treat speed, clarity and elegance as product requirements. Group the most-used controls in a compact, symmetrical layout, progressively reveal secondary fields and use short, purposeful motion. Verify actual interaction latency and responsiveness on narrow and wide screens with realistic data. Include regression tests for established workflows before replacing them.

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

<!-- BEGIN:nextjs-agent-rules -->

# This is NOT the Next.js you know

This version has breaking changes — APIs, conventions, and file structure may all differ from your training data. Read the relevant guide in `node_modules/next/dist/docs/` (resolved from this file's directory; in monorepos the `next` package may not be visible from the repo root) before writing any code. Heed deprecation notices.

This block is written and re-added by `next dev` — verify at `node_modules/next/dist/server/lib/generate-agent-files.js`. Removing it from a diff only re-creates the uncommitted change; committing it with your work keeps the tree clean.

<!-- END:nextjs-agent-rules -->
