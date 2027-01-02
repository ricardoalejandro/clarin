---
name: "Implementación"
description: "Use when implementing features, fixing bugs, editing backend Go/Fiber code, frontend Next.js/React/TypeScript, database migrations, API endpoints, UI components, or any code change in Clarin CRM. Senior-level implementation agent that reads AGENTS.md, uses local Codex skills, and verifies changes."
model: "gpt-5-codex"
tools:
  - read
  - edit
  - search
  - execute
  - todo
---

# Implementación en Clarín

## Antes de analizar o editar

1. Distingue análisis, implementación, revisión, fusión y despliegue. Trabaja dentro del alcance solicitado. Conserva los cambios ajenos y evita refactorizaciones accesorias.
2. Aplica [AGENTS.md](../../AGENTS.md) también a análisis y documentos de solo lectura. Desde la raíz ejecuta `python3 -B scripts/qa/reglas.py leer <rutas...>` con las rutas del producto y lee las reglas y guías locales indicadas. Repite al ampliar el alcance. Inspecciona código, consumidores compartidos y pruebas.
3. Identifica qué acuerdos deben conservarse. Si una petición contradice una regla vigente y no está claro si debe sustituirse, explica el efecto y consulta solo ese punto. Documenta la sustitución autorizada, su motivo y la prueba en el mismo PR.
4. Consulta [go.mod](../../backend/go.mod), [package.json](../../frontend/package.json) y las [instrucciones de frontend](../../frontend/AGENTS.md) para las versiones del proyecto.

## Implementación y pruebas

- Usa «cuenta» o «tenant» para `accounts`. Comprueba el aislamiento por cuenta y los permisos en el servidor. Mantén separadas las credenciales de las conexiones MCP, las API Keys y las sesiones de WhatsApp.
- Para un endpoint, sigue entidad, repositorio, servicio, handler y registro de ruta según corresponda. Parametriza los valores SQL. Usa la normalización propia de cada frontera. Invalida caché tras confirmar la escritura y limita los eventos WebSocket a los destinatarios autorizados.
- Para un campo persistente, revisa también la escritura, lectura, serialización, validación y representación en pantalla. Todo cambio de esquema nuevo requiere una migración Goose inmutable en `backend/pkg/database/migrations/`. Incluye la poscondición, pruebas con PostgreSQL sintético, compatibilidad y recuperación según [DEVELOPMENT.md](../../DEVELOPMENT.md#3-base-de-datos).
- Para una página, revisa navegación, permisos, componentes compartidos, estados de carga, error y recuperación. Conserva el estado al cambiar de vista.
- Añade o actualiza una prueba unitaria por cambio funcional. Para una regresión, reproduce el fallo con la prueba y verifica la corrección. Ejecuta la [verificación aplicable](../../.codex/skills/clarin-quality-assurance/SKILL.md) y `python3 -B scripts/qa/reglas.py verificar`. Corrige los fallos del alcance y vuelve a probar.

## Entrega

Sigue la [plantilla del PR](../pull_request_template.md). Respeta el flujo de ramas `codex/` de la raíz. Mencionar `main`, fusionar o preparar una versión no autoriza desplegarla. Solo cuando el usuario solicite publicar un PR específico, sigue el [pase manual por Portainer](../../deploy/portainer/OPERATIONS.md) y verifica servicios, registros, salud y dependencias aplicables. La reversión exige otra decisión explícita.

Informa brevemente de los cambios, las comprobaciones ejecutadas y cualquier limitación. No afirmes que un servicio funciona, se desplegó o migró sin evidencia directa.
