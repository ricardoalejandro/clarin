# Diagnóstico de un mensaje de WhatsApp hacia Dot

La consulta adjunta permite saber si Clarín conserva el mensaje, si lo puso en cola para una suscripción y si el destino confirmó la recepción. Se ejecuta una sola vez en PostgreSQL. No despliega código, reinicia servicios, reenvía mensajes ni cambia permisos.

## Comprobar una cuenta después de actualizar Clarín

Desde la versión 1.0.72, el backend reconstruye las asociaciones de cada línea al iniciar su sesión. Usa las relaciones verificadas y fechadas de esa cuenta, dispositivo y sesión. Una referencia antigua de otro historial no autoriza envíos. Si una comprobación actual contradice el destinatario, Clarín detiene la respuesta. Conserva las fichas y evita modificar la tabla compartida de WhatsMeow.

Después de aplicar las migraciones y conectar las líneas, el operador puede ejecutar [esta comprobación opcional](../scripts/qa/check-whatsapp-dot.sh) desde la raíz del proyecto. Sustituye el UUID de ejemplo por el de la cuenta. La consulta es de solo lectura y devuelve únicamente cantidades. No concede permisos, envía mensajes ni requiere instalar nada.

```bash
ssh vps_kvm2 'bash -s -- 00000000-0000-4000-8000-000000000001' < scripts/qa/check-whatsapp-dot.sh
```

Con PostgreSQL 16 y un rol de lectura ya configurado también puedes usar `bash scripts/qa/check-whatsapp-dot.sh --psql UUID_CUENTA`. Si aparece `no rows returned`, comprueba la cuenta y la base seleccionada. Una instalación anterior a las migraciones de esta versión carece de la tabla de destinos por sesión.

1. Comprueba que `lineas_conectadas` coincide con las líneas de WhatsApp Web esperadas. Si faltan líneas o `lineas_sin_sesion_verificada` supera cero, revisa Dispositivos. Las líneas desconectadas quedan fuera del recuento de pares.
2. `pares_verificados` cuenta relaciones locales de teléfono e identificador interno con fecha y prioridad suficiente. `pares_sin_coincidencia` debe ser cero. Si persiste alguna diferencia, revisa la línea antes de intentar otro envío. El recuento excluye referencias históricas sin verificar. Cero pares tampoco acredita que un destinatario esté disponible.
3. Compara `conexiones_con_eventos` con `con_permiso_y_suscripcion`. La segunda cifra exige una suscripción vigente con permiso efectivo en esa misma sesión. Si esperas usar Dot y ambas cifras son cero, revisa la configuración. El panel **Configuración → Conexiones MCP → Comprobar suscripción** identifica la conexión concreta y avisa si la suscripción corresponde a una sesión anterior.
4. Si aparece **Línea revinculada** o **Línea retirada**, sigue la [guía de reconexión](mcp-mensajeria.md). Un administrador debe seleccionar la línea en la conexión existente, revisar los números autorizados y renovar el permiso y la suscripción. Si ya aparece **Activo**, conserva la configuración.
5. Para confirmar la entrega, usa un mensaje nuevo desde un número autorizado y comprueba que llegue una única respuesta por la línea prevista. Los recuentos no acreditan la entrega. Si falla, sigue el diagnóstico de un mensaje que se detalla abajo. Evita reenviar automáticamente los mensajes anteriores.

## Seguir un mensaje concreto

Usa [el script de diagnóstico](../scripts/qa/trace-mcp-event.sh) desde un equipo autorizado. Requiere PostgreSQL 16 y el esquema de números y menciones de Dot. Solo lee el mensaje que coincida con los tres parámetros y los registros relacionados. No lo instales en el servidor ni lo incorpores al arranque.

En Bash, desde la raíz de esta revisión, sustituye los valores de ejemplo por los **UUID internos** del mensaje y del chat y la **hora del mensaje en UTC**. Usa `messages.id` como primer dato. La columna `messages.message_id` contiene el identificador del proveedor.

```bash
ssh vps_kvm2 'bash -s -- 00000000-0000-4000-8000-000000000001 00000000-0000-4000-8000-000000000002 2026-01-01T00:00:00Z' < scripts/qa/trace-mcp-event.sh
```

El script selecciona un único contenedor de PostgreSQL por las etiquetas del proyecto y del servicio de Clarín y usa su configuración local sin mostrarla. Para verificar una base de pruebas con `psql` ya configurado, usa `bash scripts/qa/trace-mcp-event.sh --psql UUID_MENSAJE UUID_CHAT AAAA-MM-DDTHH:MM:SSZ` con un rol de lectura. Revisa el retraso si usas una réplica.

La consulta compara ambos UUID y el segundo UTC de `messages.timestamp`. El UUID del mensaje determina la cuenta. Si devuelve cero filas, revisa las tres entradas, la base elegida, la visibilidad del rol y la retención. Una ausencia de filas no permite concluir que el mensaje nunca llegó. Si faltan datos o el formato es inválido, el script muestra una advertencia y omite la búsqueda.

La transacción se abre con `BEGIN READ ONLY` y termina con `ROLLBACK`. El tiempo máximo por sentencia es 5 segundos y la espera de bloqueo se limita a 250 milisegundos. Si el servidor cancela la consulta, deja que termine la operación concurrente antes de volver a probar. No eleves permisos, cambies los límites ni compartas credenciales para resolverlo.

## Cómo leer el resultado

Los tiempos están en UTC. El símbolo `—` indica que el valor falta o no aplica. Se obtiene una fila por suscripción asociable y, cuando hay varias respuestas vinculadas, por operación. Para seguir el recorrido de un evento concreto, prioriza las filas con `evidencia = encolado`.

| Pregunta | Evidencia y alcance |
| --- | --- |
| ¿Cuándo ingresó? | `mensaje_utc` corresponde a la hora que trae el mensaje. `registro_clarin_utc` indica la creación del registro local. Una sincronización de historial puede separarlas mucho. |
| ¿Pudo quedar filtrado? | `marca_historial` y `propio` señalan importación o autoría propia. `whatsapp_web`, `oculto_hoy` y `alias_hoy` ayudan a revisar proveedor, privacidad y alias. Clarín no guarda el marcador transitorio de recepción en vivo, una traza por duplicado descartado ni cada decisión previa al encolado. Un alias no demuestra que haya ocurrido un reintento duplicado. |
| ¿Quién tenía permiso? | `suscripcion` es una huella reducida. `confirmada_al_encolar` significa que el sistema admitió el evento bajo las comprobaciones de ese momento. `alta_posterior` excluye esa suscripción al ingresar el registro. En los demás casos la vigencia histórica queda indeterminada. |
| ¿Cuándo se renovó? | `primera_alta_utc` es el alta inicial conservada. `alta_o_renovacion_sesion_hasta_ingreso_utc` procede de la última auditoría de suscripción de la misma cuenta, conexión y sesión hasta el registro local. La auditoría es de mejor esfuerzo y carece del identificador del destino. El vencimiento registrado corresponde al valor más reciente y puede haber cambiado por una renovación. |
| ¿Clarín rechazó una solicitud de suscripción? | `ultimo_rechazo_sesion_hasta_ingreso_utc` y `motivo_rechazo_sesion` muestran el último rechazo registrado de `events/subscribe` para esa cuenta, conexión y sesión entre la primera alta conservada y el ingreso local. Puede referirse a otro destino. Compara su hora con la última alta o renovación aceptada. |
| ¿Sigue autorizada? | Los campos terminados en `_hoy` se calculan con el estado actual. Incluyen la vigencia, el permiso de la sesión, la línea, la lista del autor, el chat y la mención real al asistente en grupos. Una identidad sin resolver queda sin valor. Estos campos no reconstruyen una configuración anterior ni las decisiones de políticas externas en tiempo de ejecución. |
| ¿Salió el evento? | `event_id` permite correlacionar el evento con el receptor. `encolado` acredita la creación de la entrega. `candidata_sin_evento_conservado` y `sin_suscripcion_asociable` reflejan únicamente lo disponible. Ninguna de las dos demuestra que nunca se publicó. |
| ¿Está detenido? | `pending` espera turno. `sending` tiene una reserva de trabajo. `retry` indica reintento. Revisa la próxima hora elegible, la reserva, la línea y si otro evento de esa suscripción está por delante. `failed` y `cancelled` cierran el trabajo por error o cancelación. |
| ¿Cuántos intentos HTTP hubo? | `contador_intentos` cuenta tomas de trabajo. Puede incluir fallos antes de abrir la conexión, y una suspensión por línea desconectada devuelve esa toma. Solo se conserva la última categoría, que puede borrarse al tener éxito. No hay un historial por intento de códigos, horas o respuestas HTTP. |
| ¿Respondió Dot? | `delivered` y `acuse_utc` acreditan un HTTP 2xx del destino. La ejecución interna de Dot requiere evidencia del receptor. `operacion_respuesta` identifica una reserva de envío de Clarín enlazada explícitamente al evento. `sending`, `sent` y `uncertain` describen el envío, sin acreditar lectura humana. Un envío sin vínculo explícito no aparece. |

### Cómo interpretar un rechazo

`sin_rechazo_conservado` indica que la consulta no encontró un rechazo en ese intervalo. Puede faltar la auditoría, especialmente si la solicitud ocurrió antes de instalar el registro de rechazos o si no se pudo identificar la sesión. Este valor no demuestra que ChatGPT haya intentado renovar ni que la renovación haya tenido éxito. Si no hay una suscripción asociable al ingresar el mensaje, ambos campos quedan vacíos.

La consulta muestra solo categorías conocidas. Con `offline_renewal_unavailable`, Clarín no pudo verificar una suscripción vigente apta para renovar durante la desconexión. Con `offline_renewal_mismatch`, no pudo validar la misma clave de firma. Con `callback_verification`, falló la comprobación del destino. Esta última comprobación ocurre antes del alta o renovación y es independiente de la entrega del mensaje. Los motivos desconocidos se muestran como `otra_categoria`.

## Medir el tiempo hasta el envío

Para una prueba nueva, usa un remitente autorizado y una línea conectada con suscripción vigente. Evita compartir el contenido del mensaje. Obtén `registro_entrega` con la consulta anterior y busca ese UUID en los registros privados de backend con la etiqueta `[MCP Events]` y el campo `outbox`.

- `received_at` registra la entrada en el manejador de WhatsApp de Clarín, según el reloj del servidor. `commit_ms` incluye el trabajo de recepción hasta que se guardaron el mensaje y la entrega.
- Resta `received_at` de `dispatch_at` del primer intento para medir hasta el inicio de la petición HTTP. El objetivo en condiciones normales es menos de 500 ms. La línea de envío se registra cuando termina la petición. `http_ms` mide su duración y `http_status=0` indica que no se obtuvo respuesta HTTP. Un código 2xx acredita la aceptación del evento.
- Si falta una marca, informa la medición como incompleta. No uses la hora del teléfono como sustituto. Los registros previos al cambio carecen de estas marcas. En varias instancias, revisa los registros de todas y comprueba que sus relojes estén sincronizados.
- `database_timeout`, `database_cancelled` y `database_error` corresponden al procesamiento local. Si se agotan los reintentos de lectura, revisa el evento fallido. La suscripción permanece disponible para los siguientes mensajes. Un error al guardar el resultado tiene un segundo intento sobre la misma reserva. Si ambos fallan, la reserva vence y el evento puede volver a entregarse con el mismo identificador.

Para repetir la prueba aislada, configura `MCP_TEST_DATABASE_URL` con un PostgreSQL desechable y ejecuta desde `backend` el comando `go test -count=1 -v -run '^TestMCPEventCommitToWebhook$' ./internal/mcp`. Mide desde el inicio de la escritura del mensaje hasta el transporte HTTP simulado. Excluye la recepción previa en WhatsApp, la red y la ejecución de Dot.

## Retención y comunicación

La suscripción puede expirar o renovarse. Su vigencia predeterminada es de 24 horas y el receptor puede pedir menos. Esa duración no fija la retención del diagnóstico. El esquema no garantiza una ventana histórica de la cola. El borrado en cascada de mensajes, suscripciones, permisos de sesión o cuentas puede retirar la evidencia relacionada.

Comparte solo el estado, las horas necesarias y, con el equipo autorizado, el identificador de evento y la huella de suscripción. Si hay un acuse y falta la respuesta, solicita al receptor la correlación con `event_id` y la hora del acuse. Clarín no conserva el identificador de ejecución interno de Dot. Evita adjuntar volcados de base de datos, mensajes, números de teléfono, destinos de entrega, tokens o material de sesión.
