# Enviar desde Chat API

Elige la línea oficial que recibió el mensaje. Aunque el mismo número esté conectado por QR, cada conversación conserva su canal y su historial. Para enviar necesitas acceso vigente a Chats y una línea de WhatsApp Cloud API activa, suscrita a Meta y con credencial válida. Si la línea está pausada o falló la suscripción, sincronizar el catálogo no la reactiva.

## Qué se puede enviar

| Situación | Acción disponible en Clarín |
| --- | --- |
| La persona escribió en las últimas 24 horas y la ventana sigue abierta | Responder con texto, enviar un archivo o reaccionar a un mensaje permitido. Una reacción propia o un mensaje enviado desde la app del negocio no prolongan el plazo. |
| La ventana se cerró y hay un número visible | Usar una plantilla aprobada y sincronizada para esa línea, con consentimiento vigente. |
| El chat viene del historial importado y falta registrar el permiso | Si el número está visible, elige una plantilla de utilidad y registra la autorización de servicio desde el mismo chat. |
| El operador inicia una conversación por número | Revisar el número internacional, elegir la plantilla y declarar la autorización y su origen. Los números peruanos de nueve cifras que empiezan por 9 reciben el prefijo +51. |
| Se quiere enviar publicidad a un número visible | Hace falta una autorización expresa. Si solo existe una consulta entrante o falta la constancia, Clarín pide confirmarla e indicar su origen desde el mismo chat. |
| La persona mantiene el número en privado | Se requiere un chat existente con identidad validada por Meta para esa cuenta y línea. Para enviar una plantilla, Clarín solo permite las de utilidad, dentro de la ventana abierta, con un mensaje entrante real en las últimas 24 horas y confirmación expresa en cada envío. |

La condición para plantillas privadas es una restricción de Clarín. El historial importado no sustituye un mensaje entrante reciente. El servidor resuelve el identificador privado de Meta (BSUID) únicamente en la línea que recibió el mensaje. Si la persona compartió su número con otra línea del mismo negocio, ese dato sigue siendo privado en esta conversación. Cuando WhatsApp anuncia un cambio de dirección, se conserva el historial anterior y se cierra la ventana de ese chat. La autorización no se transfiere al nuevo destino.

## Enviar un archivo

1. Abre la conversación y pulsa el clip **Adjuntar archivo**. También puedes pegar el archivo en el mensaje o arrastrarlo a la conversación. Elige un solo archivo por envío.
2. Comprueba el destinatario, la línea, la vista previa y el nombre. Puedes añadir un texto de hasta 1024 caracteres, excepto en los audios. El texto que ya tenías en el chat se conserva como borrador aparte.
3. Pulsa **Enviar** o usa Ctrl+Enter o ⌘+Enter desde la leyenda. Enter por sí solo crea otra línea. **Quitar** descarta el archivo antes de enviarlo. Escape o **Volver al chat** cierran la vista previa y dejan el archivo en el clip de esa conversación. Cerrar la vista previa durante un envío no lo cancela.

| Archivo | Tamaño máximo | Requisitos |
| --- | --- | --- |
| Imagen JPG, JPEG o PNG | 5 MiB | Hasta 8192 píxeles por lado y 16 777 216 píxeles en total. |
| Documento PDF | 32 MiB | La vista previa local muestra la primera página cuando se puede leer. |
| Vídeo MP4 | 16 MiB | Vídeo H.264 sin audio o con una pista AAC. |
| Audio MP3 | 16 MiB | Sin leyenda. |

Usa nombres de hasta 150 caracteres y 255 bytes, incluida la extensión. Evita nombres formados solo por puntos o espacios, comillas dobles, barras y caracteres invisibles. La vista previa se genera en el navegador. Clarín recibe el archivo solo al confirmar el envío y vuelve a comprobar si puede enviarlo a esa persona por esa línea.

Si el envío queda sin confirmar, abre **Revisar adjunto** y pulsa **Comprobar**. Clarín reutiliza el archivo, el texto y el identificador del intento original. Revisa la conversación antes de descartar esa referencia o iniciar otro envío. El archivo pendiente se conserva en memoria mientras mantengas abierta la bandeja con la misma sesión. Recargar, salir de la sección o cambiar de cuenta elimina esa copia y su referencia de comprobación.

## Consentimiento y bloqueos

Confirma el consentimiento únicamente si la persona autorizó el tipo de comunicación previsto. Se puede registrar un formulario web, una autorización presencial o telefónica, un contrato o una evidencia importada. La nota opcional admite hasta 500 caracteres. Evita pegar documentos, credenciales o datos innecesarios.

Si importaste la conversación desde WhatsApp Business, pulsa **Usar plantilla** y elige una plantilla de utilidad. Si falta registrar el permiso, al pulsar **Enviar plantilla** se abrirá el formulario en el mismo chat. Ese primer intento no envía nada a Meta. Indica el origen del permiso, revisa el número y confirma el envío. El historial por sí solo no acredita autorización. Registrar el permiso de servicio mantiene cerrada la ventana de 24 horas y no autoriza promociones.

Las promociones requieren permiso comercial para esa cuenta, línea, contacto y número. Clarín registra el operador, la fecha, el origen y la referencia facilitada. Por ejemplo, aceptar una confirmación de matrícula permite enviar esa confirmación. Antes de anunciar un curso, comprueba que la persona también autorizó promociones en esa línea. Tampoco basta con que haya hecho una consulta o aceptado una plantilla privada de utilidad.

Si la persona desactiva las promociones en WhatsApp, solo ella puede reactivarlas. Clarín conserva la preferencia más reciente que recibe de Meta, incluso durante una pausa local o si todavía no existe una ficha. La baja comercial permite seguir enviando mensajes de servicio cuando cumplan sus requisitos. Reactivar las promociones en WhatsApp mantiene la exigencia de una autorización comercial registrada en Clarín.

Una baja general vigente impide enviar plantillas incluso si se intenta abrir de nuevo el chat. La marca **No contactar** impide también texto y reacciones. Si dos fichas reclaman el mismo número, comprueba la identidad antes de continuar.

Para recibir las preferencias, suscribe la aplicación al campo [`user_preferences`](https://developers.facebook.com/documentation/business-messaging/whatsapp/webhooks/reference/user_preferences) de la cuenta de WhatsApp Business. Clarín aplica los eventos `stop` y `resume` de `marketing_messages` al destinatario de esa línea. En caso de empate de fecha prevalece la baja. El identificador del negocio matriz (`parent_user_id`) queda excluido.

Cuando WhatsApp avisa de un cambio de número, Clarín guarda la dirección anterior como retirada en esa línea. La conversación previa se puede consultar. El aviso puede llegar incluso antes de que exista el chat. Los mensajes atrasados y un nuevo registro manual de consentimiento no reactivan ese número. Comprueba la nueva identidad sin copiar la autorización de la anterior.

Si un asistente de OpenAI ya está enviando una respuesta, Chat API detiene el envío manual y te pide revisar la conversación. Si no logra reservar la intervención, conserva el borrador y muestra el motivo. Revisa lo que recibió la persona antes de decidir si aún hace falta responder.

## Límites de Clarín

- El texto admite de 1 a 4096 caracteres. Los componentes de una plantilla admiten hasta 32 KiB de JSON.
- Los mensajes tienen límites de 10 por segundo por cuenta y 200 por minuto por línea.
- Las reacciones admiten un emoji por mensaje o quitar la reacción propia. El mensaje de destino debe pertenecer a la línea y tener como máximo 30 días. Los límites son 12 por segundo por cuenta y 240 por minuto por línea.
- Los recibos de lectura se envían a Meta únicamente para el mensaje entrante de esa línea que Clarín confirmó como leído. Los mensajes importados y revocados se excluyen.
- Meta puede aplicar otros límites según la cuenta, la calidad del número y el destinatario.

## Si no aparece la confirmación

| Resultado | Qué hacer |
| --- | --- |
| 422 `whatsapp_utility_opt_in_required` | En el chat importado, indica cómo autorizó la persona los mensajes de servicio a ese número. Si falta su permiso, cancela el envío. |
| 422 `whatsapp_marketing_opt_in_required` | Registra la autorización comercial y su origen únicamente si la persona dio permiso para recibir promociones en esta línea. |
| 422 `whatsapp_marketing_stopped` | La persona desactivó las promociones en WhatsApp. Respeta su preferencia y evita reenviar publicidad. |
| 422 `whatsapp_opt_in_required` | Comprueba la autorización vigente. Una baja general impide enviar plantillas de cualquier categoría. |
| 422 `meta_send_rejected` | Meta rechazó el envío. Revisa la línea, la plantilla y el destinatario antes de corregirlo. |
| 400 o 415 `cloud_attachment_invalid` y 413 `cloud_attachment_too_large` | Revisa el formato, el nombre, la leyenda y el tamaño. Quita el archivo para elegir otro. |
| 422 `cloud_attachment_upload_failed` | Meta no confirmó la carga. El envío aún no se intentó. Puedes volver a intentarlo. |
| 429 `cloud_media_busy` | Hay otros archivos en proceso. Espera unos segundos antes de intentarlo de nuevo. |
| 502 `meta_send_failed` o 409 `send_outcome_pending` | El resultado es incierto. Comprueba la conversación antes de crear otro envío. Consultar con el mismo identificador y cuerpo evita despachar otra copia. |
| 202 con advertencia de guardado | Meta aceptó el mensaje. Evita reenviarlo aunque tarde en aparecer en Clarín. |
| 202 `provider_outcome_unknown` en una reacción | Comprueba la reacción en el chat. Su identificador permite correlacionar la respuesta, sin deduplicar intentos posteriores. |
| 409 `session_scope_changed` o `chat_binding_changed` | Vuelve a abrir la conversación y comprueba la cuenta, la línea y el destinatario. |

Los clientes envían `client_operation_id` para identificar un mensaje. Un contenido corregido, incluida una nueva confirmación de consentimiento, requiere un identificador nuevo. La aceptación de Meta no garantiza la entrega al destinatario.

Para un archivo, usa `POST /api/chat-api/messages/attachment` con `multipart/form-data`. Incluye una parte `file`, los UUID `chat_id`, `device_id` y `client_operation_id`, y las cabeceras de sesión `X-Chat-Account-ID`, `X-Chat-User-ID` y `X-Chat-Session-Scope`. Las partes `body` y `attention_through_message_id` son opcionales. Al comprobar un intento conserva los mismos bytes, nombre, leyenda, identificadores y destinatario.

Consulta también la [configuración de coexistencia](whatsapp-cloud-tech-provider.md) y las guías de Meta sobre [consentimiento](https://developers.facebook.com/documentation/business-messaging/whatsapp/getting-opt-in), [identificadores privados](https://developers.facebook.com/documentation/business-messaging/whatsapp/business-scoped-user-ids) y [límites de mensajería](https://developers.facebook.com/documentation/business-messaging/whatsapp/messaging-limits).
