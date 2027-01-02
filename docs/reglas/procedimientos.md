# Selección de procedimientos locales

Las rutas de esta tabla parten de la raíz del repositorio. Aplicar también las guías que correspondan al propósito del trabajo, aunque una ruta sea nueva o se comparta.

Antes de analizar o modificar un área, leer íntegramente las guías correspondientes según [el procedimiento general](../../AGENTS.md). Aplicarlo también a propuestas y documentos de solo lectura.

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
