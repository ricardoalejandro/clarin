# Backend de Clarín

Seguir primero [las instrucciones generales](../AGENTS.md). Desde backend, ejecutar
`python3 -B ../scripts/qa/reglas.py leer internal/…` con rutas reales. Leer los contratos y procedimientos seleccionados antes de analizar, proponer o editar, también en tareas de solo lectura.

- Derivar cuenta, usuario, sesión y permisos en el servidor. Mantener las consultas, el almacenamiento, las cachés y la distribución de eventos dentro de ese ámbito. No fiarse de identificadores del cliente para conceder acceso.
- Revisar el trayecto desde el controlador hasta el servicio, repositorio y datos. Conservar respuestas compatibles y comprobar accesos denegados, reintentos y concurrencia según corresponda.
- Put new SQL changes in immutable embedded Goose migrations under `backend/pkg/database/migrations/`. Keep installation and startup on the same registry. Add a postcondition, synthetic PostgreSQL upgrade test, compatibility assessment and recovery plan. Never put required changes only in seeds, bootstrap helpers or one-off commands.

Seguir la [guía de base de datos](../DEVELOPMENT.md#3-base-de-datos) y la [verificación general](../AGENTS.md#verification-baseline). Corroborar las versiones en `go.mod`. No iniciar integraciones reales para probar reglas.
