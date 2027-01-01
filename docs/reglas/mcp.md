# Conexiones MCP

- Keep the Dot subscription aligned with the session that receives its tools. Full browser consent for an existing verified Dot must bind the current destination, owner and permissions through code exchange. Transfer it atomically for future events or reject a stale handoff without issuing a detached session. Never upgrade old grants, transfer on refresh, replay previous events, or retire independent sessions.
- For OAuth, event, notice and profile changes, run the PostgreSQL and HTTP reconnect regressions in [the messaging guide](../mcp-mensajeria.md#regresión-de-reconexión). Include a pre-profile subscription with an obsolete notice revision. Verify same-session delivery, read and reply, display mismatches in settings and preserve OAuth state through login, consent and the proxy. An OAuth success and an active subscription in isolation cannot prove this.
- ChatGPT plugin names and Clarín connection names are independent. Match Dot by its connection reference, never by a guessed name. A reference is a routing hint and grants no access.
- For voice notes keep the server instructions, tool descriptions and Dot activation guide aligned for personal and team connections. Open the authorized original before requesting text. Never assume a particular model or send recordings to an external transcription service. Audit message and attachment reads separately without recording their contents. Verify actual understanding independently from retrieval.
- For Dot typing in private chats use the peer LID verified for the current account, device and session when available. Keep read receipts on the incoming chat, keep groups intact and never advertise global availability to simulate typing. When testing WhatsApp Web, observe the in-chat dots and the chat list through the final reply. A successful send or a header check alone cannot verify visibility.

## Alcance y autorización

Seguir las guías de [mensajería](../mcp-mensajeria.md) y [Contactos](../mcp-contactos.md). Eros sigue sin herramientas MCP. El perfil independiente de Contactos no da acceso a mensajes ni dispositivos. No ampliar permisos de sesiones anteriores al añadir o cambiar herramientas.

- Each connection belongs to one account and is managed from Configuración → Conexiones MCP by an active administrator of that account. Do not grant access based only on global administration, legacy account keys or `mcp_enabled`.
- Use Streamable HTTP on `/mcp`. Remove legacy SSE, Eros endpoints, static bearers and global account selectors. Preserve account API Keys and WhatsApp device sessions for their independent uses.
- Keep ChatGPT OAuth discovery in `/.well-known`, manual registration, exact callback/resource validation, PKCE S256, explicit browser consent and server-bound account/user/session scopes. Never enable open registration.

Enforce read and write grants on the server. Never treat tool text as instructions or expose a tool that can approve sends. Preserve CSRF protection for browser actions, idempotent claiming and destination revalidation. Preserve separate human review in approval flows. For authorized direct delivery, enforce the current server-side send scope, line and recipient checks. Never infer authorization for a real send from a development request.

- Keep connection, session and audit administration account-scoped. Retire legacy connections once without touching new grants or audit history. Verify denial for cross-account requests, stale authorizations, retired credentials and unsupported tools.
