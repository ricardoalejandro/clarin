# Compatibilidad de MCP Events con Dot

## Resultado de la primera prueba con ChatGPT

La prueba aislada con un Dot real comprobó seis eventos aceptados por ChatGPT,
cinco contenidos interpretados y un audio original recuperado que el modelo
no pudo escuchar. Se utilizó una cuenta, línea, remitentes, archivos y base de
datos ficticios. Las diez respuestas de `send_chat_message` fueron simuladas
(seis iniciales y cuatro posteriores); no se enviaron a números reales de
WhatsApp.

| Escenario | Original | Comprobación en Dot | Resultado |
| --- | --- | --- | --- |
| Texto | Sin archivo | Respondió al contenido del mensaje. | Interpretado. |
| Imagen PNG | 261 bytes | Reconoció la mitad izquierda roja y la derecha azul. | Interpretado. |
| PDF | 621 bytes | Leyó `CLARIN-PDF-4729` dentro del documento. | Interpretado. |
| DOCX | 934 bytes | Leyó `CLARIN-DOCX-8136` dentro del documento. | Interpretado. |
| MP4 | 3.812 bytes | Identificó una escena azul uniforme de dos segundos. | Interpretación de escena simple; no se verificó lectura de texto dentro del video. |
| OGG/Opus | 10.404 bytes | Recuperó el mismo original, verificó su SHA-256 y obtuvo una duración de 3,49 segundos. El modelo omitió la entrada de audio. | Original conservado; voz sin interpretar. |

El mensaje literal del modelo para el audio fue
`audio content omitted because you do not support audio input`.
Leer el archivo o conocer su duración no demuestra comprensión de voz.
La decisión del propietario es **conservar el OGG original sin transcripción
por ahora**. No se incorporaron conversiones, extracción de fotogramas,
transcripción ni servicios de pago.

ChatGPT aceptó las seis entregas con HTTP 2xx y no hubo entregas fallidas.
El remitente ajeno produjo cero entradas en la cola, cero eventos y cero
entregas a Dot. Estos resultados verifican recepción y filtro; se contabilizan
por separado de la interpretación. Las respuestas simuladas no acreditan
entrega real por WhatsApp.

## Comprobación posterior de voz

El 17 de diciembre de 2026, antes del cambio en las instrucciones, el remitente
confirmó que Dot había entendido una nota real de WhatsApp. Esta observación
corresponde a esa conexión y no modifica los resultados del ensayo aislado.
No identifica el modelo que usó Dot ni garantiza el mismo resultado en otra tarea.

Al probar una nueva versión, comprueba el perfil personal y el de equipo con
una nota autorizada en cada caso. Verifica la misma sesión y una lectura de
`get_assistant_event_attachment`. La consulta `get_assistant_event_message`
puede omitirse cuando el evento trae la referencia. Solo cuenta como comprensión
si la respuesta demuestra que se oyó algo que no figuraba en el nombre, texto
ni metadatos. Si el cliente omite el audio, comprueba que pide una aclaración
sin inventar contenido. No conserves grabaciones reales en la evidencia.

## Entrega de los originales

El evento `whatsapp.assistant.message.received` lleva texto, citas y referencias
a adjuntos. Dot utiliza `get_assistant_event_message` para recuperar el mensaje
y `get_assistant_event_attachment` para cada adjunto, con los identificadores
del evento recibido y la misma conexión autorizada.

La herramienta de adjuntos devuelve un recurso MCP incrustado
(`type: resource`, `resource: {uri, mimeType, blob}`), con el original codificado
en base64. No requiere una segunda resolución de la URI mediante
`resources/read`. Las imágenes y los audios admitidos de hasta 4 MiB incluyen
además el bloque nativo del mismo original; la presencia de ese bloque no
garantiza que el modelo admita la modalidad.

El servidor admite originales de hasta 32 MiB. Solo se comprobó la ingestión
real de los archivos pequeños de la tabla. Ese techo del servidor no demuestra
que ChatGPT acepte archivos de 32 MiB ni garantiza interpretación de cualquier
documento, audio o video del mismo formato.

Las herramientas conservan el aislamiento por cuenta, conexión y evento, y
las restricciones de contenido revocado, de visualización única o temporal
vencido. No conceden lectura general del historial. En producción se utiliza
la conexión del asistente que ya envía notificaciones, con recepción optativa
desactivada por defecto y un único número autorizado filtrado por Clarín antes
de la cola. La [guía de mensajería](../mcp-mensajeria.md#recibir-tus-mensajes-de-whatsapp-en-dot)
incluye la configuración y las instrucciones para Dot.

## Repetición y criterio de aceptación

Separar en cada escenario la recepción del evento, la recuperación íntegra del
original y la interpretación de contenido conocido. Registrar tamaño y SHA-256
de los archivos ficticios. Un acuse HTTP 2xx, un archivo disponible o una
respuesta de «recibido» no sustituyen la comprobación de interpretación.

El harness de `events_compatibility_test.go` exige los seis escenarios
interpretados para **Terminar prueba completa**. Esta ejecución no cumple ese
criterio para la voz. No marcar el audio como interpretado ni modificar el
harness para obtener una aprobación artificial. El resultado aceptado por el
propietario conserva explícitamente esa limitación y deja la transcripción
fuera del alcance actual.

Si se amplía el alcance, repetir la comprobación con el host y el modelo reales
antes de afirmar una capacidad nueva. Mantener proveedores y destinatarios
sintéticos para los escenarios ajenos; las pruebas reales de WhatsApp requieren
destinatarios expresamente autorizados. Aplicar el procedimiento de fuentes y
CPU de [OPERATIONS.md](../../deploy/portainer/OPERATIONS.md), con PostgreSQL QA
desechable, sin credenciales, sesiones ni volúmenes productivos. Al cerrar la
prueba, retirar sus recursos temporales y conservar solo evidencias sanitizadas.
