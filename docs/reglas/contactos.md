# Contactos y ficha compartida

- `ContactDetailSurface` is the canonical identity surface for Contactos, Leads, Chats, Eventos and Programas. Keep identity, phones, email, photo, tags, notes, custom fields and contact history single-sourced from `Contact`; module sections must contain only contextual data.

- Contact tag editing must remain usable for very large catalogs: render assigned tags immediately, search a bounded server-side result set, and gate creation of global tags with `PermTags`; never load or render the entire tag catalog in every contact detail.
- Keep the Contact history expandable. Load a bounded recent preview, keep its count and free-text composer visible, and fetch older pages on demand.

- Treat `Contact` as the single identity parent. Render identity, phone, avatar, notes, and contact tags once. Opportunities may add commercial data but must not duplicate or contradict Contact data.

## Reglas compartidas de la ficha y los tableros CRM

- Render Contact identity once. A Lead adds only commercial pipeline/lifecycle context, while an event participant adds only the selected Evento's stage, membership provenance and contextual activity; never adapt a participant into a fake Lead as a reusable identity model.
- Lead and event-participant detail use the measured operational-window contract: docked by default, movable/resizable floating mode, maximized mode and full-screen mobile. Docked/floating modes keep the board interactive; maximized/mobile modes may block it.
- Use one shared Contact surface. Keep basic identity, quick edits, tags, Google Contacts and a single observation stream visible before secondary details. Show the authorized line in Chats. Preserve drafts, focus and scroll across expansion and restoration.
- Keep Observation, Message and Edit visible before scrolling; task creation belongs inside Related tasks. Direct Contact tag changes use bounded 500 ms remote search, permission-gated creation, pending feedback and exact rollback without opening the complete Contact editor.

- Related CRM tasks are real Clarin Work tasks. Query them through actor-authorized task paths and open/create them with the canonical task detail/editor, preserving Entorno, list, workflow, permission and realtime truth.
- Lead and participant drag changes stage only and uses the shared DndKit visual language from Tareas: explicit handle, 520 ms touch pickup, attenuated source, stable placeholder, highlighted destination, stacked overlay/count and roughly 180 ms drop. It snapshots complete visible state, emits at most one logical write, and restores cards, counts, selection and open detail exactly after cancellation, conflict or failure. Canonical HTTP/WebSocket state wins without skeleton flashes, duplicates or F5.
- If `Sin etapa` is rendered as a Lead or participant drop target, persist it as an explicit nullable stage (`stage_id: null`) and reconcile its cards, counts, stale stage labels, rollback and realtime payloads exactly; never expose a fake droppable bucket.

Comprobar los accesos desde Chats, Eventos, Leads y Programas. El historial que se amplía dentro de ContactDetailSurface es independiente de la ventana de [Observaciones](observaciones.md). No convertir la apertura de una nota en navegación a la ficha ni duplicar observaciones por cada oportunidad.
