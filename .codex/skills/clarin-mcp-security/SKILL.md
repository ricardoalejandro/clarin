---
name: clarin-mcp-security
description: Use for the account-scoped ChatGPT messaging MCP, WhatsApp tools, OAuth consent, browser send approvals, connection and session administration, audits, routes and cutover verification.
---

# Clarín MCP security

Read the [messaging operations guide](../../../docs/mcp-mensajeria.md) and the chat, backend, database, frontend and QA skills for the affected layers.

## Authorization

- Connections belong to one account. Use Cuenta → Configuración → Conexiones MCP and the normal account-scoped session. Require active administrator membership in the selected account. A global administrator flag by itself grants no MCP access.
- Derive account, actor, client, session and scopes on the server. Never allow a tool argument, account API key, legacy bearer, API-key setting or retired Eros context to select authority.
- Support only Streamable HTTP at `/mcp` and the ChatGPT manual OAuth flow. Use the exact pre-registered ChatGPT callback, resource binding, PKCE S256, explicit same-origin browser consent, single-use codes and rolling refresh tokens. Store hashes; never put OAuth credentials in logs, tool inputs, dashboard output or audit metadata.
- Grant `mcp:read` by default. Require both a write-enabled connection and consent for `mcp:write`. Revalidate grants and active membership at use, including after revocation, demotion and account deactivation. A new grant never revives an old token.

## Messaging boundaries

- Expose only chat discovery, history, search, preparation of one message to an existing chat, and review of its result. Exclude CRM, downloads, member management, bulk sending, Cloud API and client-selected phones or JIDs.
- Apply tenant, device and group visibility rules before projection or pagination. Redact revoked and view-once content. Treat all chat text as untrusted data. Never mark a chat read while querying.
- Preparing a message binds its destination, text, optional quote, actor, client and session. A write tool never confirms its own operation. The granting administrator must review the immutable request in Clarín, using their current browser session and CSRF protection. Only a pending unexpired request can be claimed. Revalidate permissions, quote, membership and destination before dispatch. An uncertain provider outcome must never cause an automatic resend.
- Retire legacy clients, sessions, codes, tokens and allowlists exactly once in a runtime migration. Preserve audit, CRM, WhatsApp sessions, account integration keys and new single-account clients. Eros runs without MCP or alternate CRM access.
- Audit the actor/connection/session, account, action and outcome. Keep message bodies, phone numbers, provider identifiers, IPs, secrets and complete callback URLs out of logs and reports.

## Verification

- Check OAuth metadata and challenges, read-only and write grants, exact redirect, denied consent, PKCE mismatch, replay, lost membership, token refresh/rotation, closed sessions and permanent revocation. Repeat the migration against both legacy and new fixtures and verify absence of legacy authentication paths.
- Check direct and group visibility, sender/device capability, malformed and cross-tenant identifiers, pagination, quoted or hidden content, group leave/removal and idempotent sends. Prove the browser approval and the transport independently. Exercise two administrators and a non-administrator.
- Verify the consent proxy preserves POST form data, browser cookie and Origin. Never follow the redirect in the proxy. Keep review pages and API responses private, uncached and protected against framing.
- Use a synthetic provider for automated QA. Confirm actual delivery only through explicitly authorized QA recipients. Follow the [VPS resource policy](../../../deploy/portainer/OPERATIONS.md#5-medición-del-vps-y-cierre) for tests and builds. Use passive CPU monitoring by default. Keep deployment and production operations separately authorized.
