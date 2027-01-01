# WhatsApp API y coexistencia

El mismo número puede estar presente por QR y en Chat API. Conservar el canal, la línea, la cuenta y el historial de cada conversación. El permiso para gestionar anuncios en Meta tampoco sustituye al de mensajería.

- **Conexión.** Validar el origen y la sesión del registro de Meta. Vincular las credenciales a la cuenta y al dispositivo. Verificar la firma del webhook sobre el cuerpo original antes de procesarlo. Una sincronización del catálogo no reactiva una línea pausada.
- **Historial.** Distinguir mensajes de cliente, ecos del negocio e importaciones históricas. Deduplicar entregas y conservar el estado de los lotes. Un porcentaje de avance del 100 % con lotes pendientes o fallidos no acredita una sincronización completa.
- **Envío.** Revalidar permisos, estado de suscripción, credenciales, consentimiento y bloqueos. Solo un mensaje elegible del cliente abre o renueva la ventana de servicio de 24 horas. Fuera de ella, usar una plantilla aprobada para esa línea con el permiso requerido.
- **Incertidumbre.** Al comprobar un envío sin confirmar, conservar el intento original para evitar duplicados. Un estado de salida local no acredita recepción en el teléfono.

## Comprobación

Seguir [la guía de envío](../whatsapp-cloud-envios.md) y [el registro de Meta](../whatsapp-cloud-tech-provider.md). Probar un webhook repetido, una credencial de otra cuenta y una ventana cerrada en `backend/internal/api/chat_security_test.go`, `backend/internal/api/whatsapp_cloud_connection_handler_test.go`, `backend/internal/api/cloud_send_safety_test.go` y `frontend/src/lib/cloudCoexistence.test.ts`. Diferenciar el resultado simulado de una entrega real autorizada.
