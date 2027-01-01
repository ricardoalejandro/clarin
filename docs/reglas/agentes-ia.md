# Agentes de IA

Un borrador, una prueba privada y la atención real tienen efectos distintos. Conservar esa separación en el diseñador, en Chats y en el proceso que entrega mensajes.

- **Configuración.** La clave de OpenAI pertenece a la cuenta y se comparte entre sus agentes. El modelo del diseñador se elige por separado del modelo de respuesta. Aplicar una propuesta modifica el borrador. Mantener la publicación anterior hasta que se pruebe y confirme la nueva versión. Una prueba privada nunca envía por WhatsApp.
- **Atención.** Comprobar publicación, cuenta, línea, destinatario, piloto, exclusiones, pausas y cupos. «Sugerencia» exige revisión para responder al mensaje entrante. «Mi respuesta» detiene los envíos automáticos. Reanudar solo habilita respuestas futuras.
- **Seguimiento.** Tiene autorización y calendario propios. Si está habilitado puede enviar automáticamente también en «Sugerencia». Revalidar el contexto y la ventana del canal justo antes de enviar. Cancelar el envío pendiente ante una intervención humana o un mensaje nuevo. Un resultado incierto no autoriza repetirlo.
- **Pase al equipo.** El modelo interpreta la intención. Clarín comprueba que exista una pregunta de pase vigente, con el texto configurado, y una aceptación válida para ese turno. Una duda o una consulta ajena al tema no equivale a consentimiento.
- **Memoria.** Aislarla por cuenta, agente, línea y conversación. Evaluar la compactación por volumen y respetar el periodo configurado. Olvidar el contexto impide reconstruirlo mediante una consulta pendiente y conserva el historial de Chats.

## Comprobación

Revisar `backend/internal/api/ai_bot_worker.go` y [la guía de agentes](../bots-ia.md). Probar una aceptación con pregunta caducada, una toma de control durante una respuesta y un cambio de modelo del diseñador. Consultar `backend/internal/aibot/ai_handoff_test.go`, `backend/internal/repository/ai_bot_conversations_test.go`, `backend/internal/aibot/memory_volume_test.go` y `frontend/src/components/bots/DesignChat.test.tsx`.
