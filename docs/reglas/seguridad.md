# Seguridad y aislamiento entre cuentas

Un usuario puede tener permisos distintos en dos cuentas. El servidor decide qué puede leer, cambiar o recibir en la cuenta activa, incluso cuando la interfaz o una sesión anterior todavía muestran otra información.

- **Autoridad.** Validar la sesión y consultar el rol y los permisos vigentes. Evitar que el antiguo indicador de administrador de la cuenta predeterminada o un valor desactualizado del token habiliten acciones en otra cuenta. Respetar las condiciones específicas de cada módulo, incluidas [las conexiones MCP](mcp.md).
- **Datos y operaciones pendientes.** Acotar consultas, recuentos, búsquedas, exportaciones, ficheros y mensajes en tiempo real a la cuenta y al actor autorizados. Verificar la pertenencia de los identificadores relacionados antes de unir registros. Al cambiar de cuenta, invalidar resultados tardíos y suscripciones del contexto anterior.
- **Sesiones.** Respetar la revocación, la inactividad y el vencimiento absoluto. Un registro de actividad no puede resucitar una sesión cerrada. Distinguir un fallo transitorio del almacén de sesiones de una denegación definitiva, sin conceder acceso ante la incertidumbre.
- **Diagnósticos.** Usar datos ficticios en pruebas. Excluir de registros, documentación y mensajes de error las credenciales, cookies, enlaces firmados, material de sesión y contenido privado de la persona.

## Comprobación

Revisar `backend/internal/api/account_access.go` y `frontend/src/lib/authScope.ts`. Probar un mismo usuario con roles distintos, una consulta pendiente al cambiar de cuenta y una revocación durante la conexión. Referencias en `backend/internal/api/account_authority_isolation_test.go`, `backend/internal/service/auth_session_validation_test.go`, `backend/internal/api/general_ws_authority_test.go` y `frontend/src/lib/authScope.test.ts`.
