# Automatizaciones

Un flujo guardado hace tiempo puede ejecutarse después de que cambien los permisos o la política comercial. Mantener compatibles el editor y el motor de ejecución.

- **Ejecución.** Conservar la cuenta y la versión de política comercial de cada ejecución. Revalidarlas al retomar trabajos diferidos y antes del envío. Cancelar las ejecuciones comerciales de una cuenta debe respetar las de las demás.
- **Etiquetas.** Para asignar o retirar, respetar el valor de `data.tag_id` del editor, incluso cuando esté vacío. Consultar `data.config.tag_id` solo si falta el campo actual. Recuperar el valor antiguo tras un borrado explícito podría aplicar una etiqueta que el operador ya descartó.
- **Validación.** Comprobar los identificadores de etiqueta en la cuenta del flujo. Conservar los demás nodos al normalizar. Si la acción sobre un lead cambia su contacto, mantener la notificación de cambio de etiquetas para los consumidores de [Contactos](contactos.md).
- **Alcance.** El historial de grupos de WhatsApp queda fuera de las automatizaciones comerciales. Mantener separados estos flujos y las condiciones de respuesta de los [agentes de IA](agentes-ia.md).

## Comprobación

Seguir el recorrido desde `backend/internal/api/automation_tag_validation.go` hasta `backend/internal/service/automation_service.go`. Probar un flujo antiguo, una selección borrada y dos cuentas activas en paralelo. Referencias en `backend/internal/domain/automation_tags_test.go`, `backend/internal/service/automation_tags_test.go`, `backend/internal/service/lead_automation_policy_test.go` y `frontend/src/components/tags/AutomationTagPicker.test.tsx`.
