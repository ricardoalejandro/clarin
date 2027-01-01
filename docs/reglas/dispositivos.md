# Dispositivos y sesiones QR

Un mismo número puede aparecer en varias cuentas. Identificar la conexión por la cuenta, el dispositivo y la sesión vigente antes de aplicar eventos o completar operaciones pendientes.

- **Vinculación.** La importación inicial de contactos de una vinculación QR se consume una sola vez. Una reconexión o dos avisos simultáneos de conexión no deben repetirla.
- **Revocación.** Exigir evidencia de cierre de sesión del proveedor. Una caída de red o un error de inicio de sesión no bastan. Descartar los avisos de una sesión anterior cuando ya exista una sustituta.
- **Retirada.** Mostrar solo el impacto que el operador esté autorizado a consultar, incluidas las conexiones [MCP](mcp.md). Distinguir un fallo de consulta de la ausencia de dependencias. Una operación pendiente sigue visible con las acciones bloqueadas. Informar si la retirada fue solo local, sin afirmar que WhatsApp confirmó la desvinculación.
- **Canal.** Las capacidades de [WhatsApp API](whatsapp-api.md) se resuelven por separado. Al cambiar de cuenta o dispositivo, descartar respuestas tardías y conservar los permisos de la línea correspondiente.

## Comprobación

Revisar `backend/internal/whatsapp/device_revocation.go` y `frontend/src/components/settings/useDeviceAdministration.ts`. Simular una revocación antigua tras volver a vincular y un fallo del proveedor durante la eliminación. Referencias en `backend/internal/whatsapp/device_deletion_test.go`, `backend/internal/whatsapp/device_revocation_test.go`, `backend/internal/whatsapp/device_startup_identity_policy_test.go` y `frontend/src/components/settings/SettingsDevices.test.tsx`.
