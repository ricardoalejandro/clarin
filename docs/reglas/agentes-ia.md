# Agentes de IA

Un borrador, una prueba privada y la atención real tienen efectos distintos. Conservar esa separación en el diseñador, en Chats y en el proceso que entrega mensajes.

- **Configuración.** La clave de OpenAI pertenece a la cuenta y se comparte entre sus agentes. El modelo del diseñador se elige por separado del modelo de respuesta. Aplicar una propuesta modifica el borrador. Mantener la publicación anterior hasta que se pruebe y confirme la nueva versión. Una prueba privada nunca envía por WhatsApp.
- **Atención.** Comprobar publicación, cuenta, línea, destinatario, piloto, exclusiones, pausas y cupos. «Sugerencia» exige revisión para responder al mensaje entrante. «Mi respuesta» detiene los envíos automáticos. Reanudar solo habilita respuestas futuras.
- **Seguimiento.** Tiene autorización y calendario propios. Si está habilitado puede enviar automáticamente también en «Sugerencia». Revalidar el contexto y la ventana del canal justo antes de enviar. Cancelar el envío pendiente ante una intervención humana o un mensaje nuevo. Un resultado incierto no autoriza repetirlo.
- **Pase al equipo.** El modelo interpreta la intención. Clarín comprueba que exista una pregunta de pase vigente, con el texto configurado, y una aceptación válida para ese turno. Una duda o una consulta ajena al tema no equivale a consentimiento.
- **Memoria.** Aislarla por cuenta, agente, línea y conversación. Evaluar la compactación por volumen y respetar el periodo configurado. Olvidar el contexto impide reconstruirlo mediante una consulta pendiente y conserva el historial de Chats.

## Diseñador y lectura de respuestas

- **A1.** Configurar con IA abre cada edición en Astra bajo. La selección manual dura esa edición, incluso al limpiar el chat o pasar a Prueba privada. Si se omite el motor, el servidor utiliza el mismo valor inicial. Rechazar pares incompletos o no admitidos. La revisión profunda es explícita y requiere tres consultas disponibles. Comprobar cada reserva y mantener el motor elegido en las tres fases.
- **D1.** Conservar la pregunta, los adjuntos locales y la selección válida solo dentro de la sesión autorizada. Correlacionar operación, cuenta, motor y revisión. Recuperar con una lectura del mismo intento, sin repetir la generación. Distinguir error, cancelación confirmada, resultado terminado y descartado, y estado desconocido. Nunca exponer texto rechazado, datos de capturas ni credenciales en el diagnóstico.
- **D2.** Contar caracteres Unicode por fila y en conjunto, incluidas las pausadas. Una lista llena permite editar filas activas. Validar los vínculos y la selección completa antes de aplicar. Conservar identidad, orden y contenido de las filas pausadas. Una explicación sin cambios también es válida.
- **F1.** Chats, Prueba privada y Sugerencia comparten lectura y copia del formato de WhatsApp. La edición conserva la cadena original. Leer, copiar o cancelar la edición no autoriza un envío ni un efecto sobre la solicitud.
- **F2.** Mantener el trato del perfil autorizado en la presentación, las preguntas y el recibo. Ante límites, reducir el adorno antes de sacrificar información. Preservar datos, consentimientos y textos protegidos. La presentación no elimina emojis útiles de otros párrafos. Una solicitud pendiente no constituye una reserva.
- **R1.** La IA redacta en una llamada la invitación, la recogida individual y el cierre. Solo el resultado validado y guardado autoriza el mensaje correspondiente. Conservar el texto propuesto al aprobar Sugerencias. Nunca inferir autorización de las instrucciones del cliente.
- **R2.** La reserva local se habilita expresamente por actividad del agente. Separarla de la revisión interna, el consentimiento del canal y la inscripción en Eventos. El compromiso manual de recordatorio requiere habilitación independiente. Sin efectos externos en Prueba privada.
- **R3.** Para un archivo sin origen verificable ofrecer únicamente una copia externa revisada y sin publicar. Proteger siempre el ámbito, los límites, la voz y los permisos. No convertirla en una actualización ni activar compromisos automáticos.

Consultar los [casos de reserva e importación](../../specs/reservas-agente.md) y los [escenarios de regresión](../../specs/observaciones-disenador.md) al cambiar estas decisiones.

## Comprobación

Revisar `backend/internal/api/ai_bot_worker.go` y [la guía de agentes](../bots-ia.md). Probar una aceptación con pregunta caducada, una toma de control durante una respuesta y un cambio de modelo del diseñador. Consultar `backend/internal/aibot/ai_handoff_test.go`, `backend/internal/repository/ai_bot_conversations_test.go`, `backend/internal/aibot/memory_volume_test.go` y `frontend/src/components/bots/DesignChat.test.tsx`.
