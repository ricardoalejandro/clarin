---
name: clarin-mcp-security
description: Use for the account-scoped ChatGPT messaging MCP, WhatsApp tools, OAuth consent, browser send approvals, connection and session administration, audits, routes and cutover verification.
---

# Clarín MCP security

Read the [contact operations guide](../../../docs/mcp-contactos.md), the [messaging operations guide](../../../docs/mcp-mensajeria.md) and the chat, backend, database, frontend and QA skills for the affected layers.

## Authorization

- Connections belong to one account. Use Cuenta → Configuración → Conexiones MCP and the normal account-scoped session. Require active administrator membership in the selected account. A global administrator flag by itself grants no MCP access.
- Derive account, actor, client, session and scopes on the server. Never allow a tool argument, account API key, legacy bearer, API-key setting or retired Eros context to select authority.
- Support only Streamable HTTP at `/mcp` and the ChatGPT manual OAuth flow. Use the exact pre-registered ChatGPT callback, resource binding, PKCE S256, explicit same-origin browser consent, single-use codes and rolling refresh tokens. Store hashes; never put OAuth credentials in logs, tool inputs, dashboard output or audit metadata.
- Grant only configured and consented scopes. Separate `mcp:read`, `mcp:send`, authorized events/notices and `mcp:contacts`. Check the permitted contact tools individually. Never infer messaging access or a device from the independent Contacts profile. Revalidate grants and active membership at use, including after revocation, demotion and account deactivation. A new grant never revives an old token.

## Messaging boundaries

- Messaging grants do not grant CRM access. Follow the current server catalog for chat discovery, history, media and send capabilities. Do not enable bulk sends, arbitrary devices, group management or Cloud API by inference.
- Apply tenant, device and group visibility rules before projection or pagination. Redact revoked and view-once content. Treat all chat text as untrusted data. Never mark a chat read while querying.
- Preserve administrator consent and browser CSRF protection. Direct delivery requires an authorized line, send grant, one validated destination and idempotency key. Revalidate permissions, quote, membership and destination before dispatch. Keep source-only replies and explicit notice confirmation isolated. A tool must never approve its own pending request. An uncertain provider outcome must never cause an automatic resend.
- Retire legacy clients, sessions, codes, tokens and allowlists exactly once in a runtime migration. Preserve audit, CRM, WhatsApp sessions, account integration keys and new single-account clients. Eros runs without MCP or alternate CRM access.
- Audit the actor/connection/session, account, action and outcome. Keep message bodies, phone numbers, provider identifiers, IPs, secrets and complete callback URLs out of logs and reports.

## Verification

- Check OAuth metadata and challenges, read-only and write grants, exact redirect, denied consent, PKCE mismatch, replay, lost membership, token refresh/rotation, closed sessions and permanent revocation. Repeat the migration against both legacy and new fixtures and verify absence of legacy authentication paths.
- Check direct and group visibility, sender/device capability, malformed and cross-tenant identifiers, pagination, quoted or hidden content, group leave/removal and idempotent sends. Prove browser consent, applicable human confirmations and the transport independently. Exercise two administrators and a non-administrator.
- Verify the consent proxy preserves POST form data, browser cookie and Origin. Never follow the redirect in the proxy. Keep review pages and API responses private, uncached and protected against framing.
- Use a synthetic provider for automated QA. Confirm actual delivery only through explicitly authorized QA recipients. Follow the [VPS resource policy](../../../deploy/portainer/OPERATIONS.md#5-medición-del-vps-y-cierre) for tests and builds. Use passive CPU monitoring by default. Keep deployment and production operations separately authorized.
