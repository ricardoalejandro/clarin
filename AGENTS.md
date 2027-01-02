# Clarín · instrucciones generales del repositorio

Este archivo es el punto de entrada para toda tarea. Las reglas específicas viven junto a cada área y en [el índice de reglas](docs/reglas/indice.json). Se aplican también al entrar desde otra carpeta, un asistente distinto o una conversación nueva.

## Antes de analizar, proponer o editar

La consulta de reglas es obligatoria también en análisis de solo lectura, diagnósticos, planes, revisiones y especificaciones funcionales o técnicas. Se aplica aunque la entrega sea una respuesta en el chat, un TXT fuera del repositorio o un informe para otro equipo. Hazla antes de formular conclusiones, sin esperar al primer parche ni a un aviso automático.

1. Comprobar la revisión de referencia. Si el pedido describe una pantalla o un síntoma, localizar primero sus entradas, componentes y consumidores. Desde la raíz, ejecutar `python3 -B scripts/qa/reglas.py leer <ruta> [otra-ruta ...]` con las rutas del producto de cada punto, incluidas las previstas. Leer las reglas devueltas, cada `SKILL.md` indicado y sus referencias aplicables. El nombre del entregable y `--resumen` por sí solos son insuficientes. Repetir al ampliar el alcance y tras recuperar una sesión. Si el selector no está disponible, consultar manualmente el índice, [los procedimientos](docs/reglas/procedimientos.md), las instrucciones de capa, las guías y los consumidores de esa revisión. Informar de la limitación.
2. Identificar el comportamiento solicitado, las decisiones que se conservan y cómo se comprobarán. Consultar [frontend](frontend/AGENTS.md) o [backend](backend/AGENTS.md) según corresponda. Inspeccionar los módulos compartidos y sus llamadas aunque el cambio se pida desde una sola pantalla. El selector complementa la inspección de dependencias.
3. Si hay ambigüedad que contradice una regla vigente, detener solo la parte en conflicto y consultar al usuario con el impacto concreto. Si ya se autorizó el reemplazo, registrar el motivo, actualizar la especificación y la regla canónica y cambiar sus pruebas en el mismo PR. Nunca convertir por defecto una propuesta, captura o comportamiento accidental en requisito.
4. Al añadir un módulo o consumidor compartido, actualizar su clasificación y los ejemplos de regresión. No duplicar una regla por clase. Para cambios con varias áreas, dejar alcance, exclusiones y criterios de aceptación en `specs/`. Mantener las decisiones de arquitectura en [el registro](docs/decisiones/001-reglas-por-ambito.md).
5. Al implementar en una copia de desarrollo de confianza, comprobar `python3 -I -B scripts/qa/control_reglas.py estado`. En una copia nueva, revisar el verificador de la base de confianza e [instalar los controles locales](docs/decisiones/003-verificacion.md) si faltan. Conservar los controles ajenos. En análisis de solo lectura, CI, despliegues y revisiones de ramas de terceros no instalar nada. El recordatorio opcional de Codex y la verificación de Git son independientes.

Al entregar un análisis, indicar de forma breve qué acuerdos se contrastaron con la implementación, qué se conserva, qué se propone cambiar y cómo comprobarlo. Distinguir hechos, propuestas y puntos sin verificar. Si se repartió el trabajo entre agentes, comprobar la cobertura conjunta y conciliar discrepancias. Un pedido de análisis o de un documento solo autoriza producir ese entregable.

## Vocabulary And Product Truth

- Clarin uses `accounts` as cuentas/tenants. Say "cuenta" or "tenant"; do not say "empresa" unless quoting literal UI text or an existing database/API field.
- `Contact` is the parent entity. `Lead` and `Chat` are parallel children linked to a contact.
- Every account-scoped read, write, repair, import, cleanup, or MCP action must preserve `account_id` isolation.
- Kommo API communication is dormant. Do not start pollers, outbox jobs, webhooks, API sync, or frontend sync actions unless the user explicitly asks to reactivate Kommo API behavior.
- Local Kommo Excel import remains valid and may use Kommo compatibility metadata and phone normalization.

## Required Work Method

- Before analysis, recommendations or edits, identify the requested outcome, current repository/runtime state, applicable local skills, affected layers, and non-negotiable product relationships.
- Inspect user screenshots/files and the current implementation that produced them. Treat reported examples as symptoms to generalize into a complete invariant, not as isolated pixels or one-off patches.
- Trace cross-layer features vertically from visible UI through state/API/backend/database/provider/storage/WebSocket and back to rendered UI before deciding that a control or flow works.
- Verify unstable assumptions against current code or runtime evidence. Do not rely on a previous plan, cached understanding, successful preview, or successful build as proof of end-to-end behavior.
- Distinguish analysis, implementation, and deployment scope. Do not mutate or deploy during a review-only request; do not stop at analysis/tests when the user explicitly asks to implement or deploy.
- When the user requests an exact historical appearance, find and compare the original implementation/asset before changing it.
- Preserve unrelated dirty work and state assumptions or remaining provider/session limitations clearly.

## Verification Baseline

- Every functional modification must include or update a unit test in the nearest stable layer. Extract pure reducers/helpers when UI behavior otherwise depends on timing, geometry, drag state, reconciliation or payload construction. TypeScript, builds and browser tests complement this rule but do not replace it.

- During backend QA, run `GOCACHE=/tmp/go-build go test ./...` from `backend`. Add `go build` or Docker build when the change affects startup, compile-time wiring, generated assets, or deployment behavior. A manual production build reuses reviewed test evidence for the exact same tree, dependencies and conditions. Resolve missing or stale evidence before preparation. Keep the production build, artifact checks, focused tests and runtime verification.
- Frontend changes: run `npx tsc --noEmit` from `frontend`; run `npm run build` when routes, components, API contracts, or production rendering can be affected.
- Database/storage/MCP/security changes need focused manual reasoning in addition to automated checks.
- Do not claim deployment or runtime health unless you actually ran the relevant deploy/log/health commands.

- Antes de entregar, ejecutar `python3 -B scripts/qa/reglas.py cambios --base origin/main`, `python3 -B scripts/qa/reglas.py verificar` y `git diff --check`. Revisar los archivos afectados, las reglas que cambiaron y las pruebas específicas además de los mínimos anteriores. Una auditoría de rutas no demuestra que la interfaz funcione.
- Leer [recursos, entrega y Git](docs/reglas/entrega.md) antes de comprobaciones de infraestructura, commits, PR o entregas. Seguir el procedimiento de publicación manual solo ante petición explícita. Las migraciones nuevas van en archivos SQL versionados con Goose. El arranque histórico se mantiene por compatibilidad.

## Límites de trabajo

- Usar una rama `codex/` a partir de `origin/main` actualizado. Separar implementación, revisión, fusión y despliegue. No fusionar, desplegar ni revertir sin autorización específica. Preservar cambios ajenos.
- Do not print or commit secrets, `.env` contents, JWTs, cookies, API keys, MinIO credentials, WhatsApp session material, or raw imported personal data.
- No contactar a terceros, activar automatizaciones reales ni usar datos de producción para estas pruebas. No afirmar resultados de pruebas o despliegues sin evidencia de la sesión.
