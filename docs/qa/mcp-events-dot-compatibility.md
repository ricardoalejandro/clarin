# Prueba aislada de MCP Events con Dot

Esta prueba comprueba el host real de ChatGPT. Las pruebas automáticas del
protocolo no demuestran que Dot interprete una imagen, un PDF o una nota de voz.
El recorrido utiliza una cuenta, línea, remitentes y base de datos ficticios.
`send_chat_message` devuelve una respuesta simulada al panel QA; no escribe a
ningún número real de WhatsApp.

Esta validación utiliza una conexión **nueva y temporal**, llamada
**Clarín QA Events**. Se retira al terminar las pruebas. La función definitiva
se habilita en la conexión del asistente que ya existe; la conexión independiente
de lectura permanece como está.

El registro de esta prueba se hace exclusivamente en el panel privado QA
`/qa/`. Ese panel solicita una URL de retorno y muestra un Client ID. Si aparecen
campos de permiso de conexión, línea, modo de descarga o dominios de adjuntos,
se está viendo la configuración normal de Clarín: abrir el origen QA indicado
por el operador y conservar ese otro formulario sin guardar.

## Aislamiento y arranque

El servidor vive exclusivamente en `events_compatibility_test.go`. Ninguna ruta
`/qa/`, inicio de sesión de prueba ni proveedor sintético se incluye en el
binario productivo. La prueba crea y elimina una base aleatoria en el clúster
PostgreSQL desechable indicado explícitamente por el operador.

Aplicar primero los controles de CPU y el procedimiento de fuentes de
`deploy/portainer/OPERATIONS.md`. Preparar un directorio privado de la tarea,
con modo `0700`, y archivos de configuración/estado `0600`. No utilizar el
PostgreSQL, las credenciales, las sesiones ni los volúmenes productivos.

Configurar en ese entorno privado:

| Variable | Valor |
| --- | --- |
| `MCP_TEST_DATABASE_URL` | Conexión al clúster PostgreSQL QA desechable. |
| `MCP_EVENTS_COMPAT_LISTEN` | Listener loopback, por ejemplo `127.0.0.1:18091`; dentro del contenedor aislado admite `0.0.0.0:18091` con la condición siguiente. |
| `MCP_EVENTS_COMPAT_CONTAINER` | Solo `1` permite el listener `0.0.0.0`, y únicamente si existe `/.dockerenv`. Fuera de un contenedor permanece bloqueado. |
| `MCP_EVENTS_COMPAT_PUBLIC_ORIGIN` | Origen HTTPS QA, sin ruta ni barra final. |
| `MCP_EVENTS_COMPAT_SETUP_KEY` | Clave aleatoria privada de al menos 32 caracteres. |
| `MCP_EVENTS_COMPAT_STATE_PATH` | Ruta absoluta a un archivo privado para el estado agregado. |
| `MCP_EVENTS_COMPAT_DURATION` | Opcional; `30m` por defecto, entre `1m` y `2h`. |
| `MCP_EVENTS_COMPAT_FIXTURES_DIR` | Directorio privado con `fixture.ogg` y `fixture.mp4` sintéticos. |

Publicar temporalmente el origen HTTPS QA hacia el listener, conservando TLS y
el `Host`. El código de prueba adapta metadata, recurso y origen OAuth dentro
del entorno aislado; mantiene la comprobación de retorno exacto de ChatGPT,
PKCE y consentimiento. No modifica la configuración de origen de producción.

Para exponer QA sin modificar la configuración compartida de Traefik, ejecutar
el binario de pruebas en un contenedor propio, conectado a la red del proxy y a
la red privada del PostgreSQL QA. Usar etiquetas Docker exclusivas del router
QA para su host HTTPS y su puerto interno; no publicar puertos del contenedor
en el anfitrión. No conectarlo a la red de PostgreSQL productivo. Las claves y
credenciales pertenecen al archivo de entorno privado, nunca a las etiquetas.
El listener `0.0.0.0` requiere tanto `MCP_EVENTS_COMPAT_CONTAINER=1` como la
presencia real de `/.dockerenv`; el valor por defecto sigue siendo loopback.
Al cerrar la tarea se retira ese contenedor y su router QA, sin alterar los
servicios ni la configuración compartida del proxy.

Desde `backend`, dentro del controlador de CPU de la tarea:

```bash
go test ./internal/mcp -run '^TestMCPEventsDotCompatibilityServer$' -count=1 -v -timeout 40m
```

La clave QA y los valores de conexión nunca se pasan por salida estándar ni se
incluyen en el repositorio o el recibo de pruebas. El archivo de estado contiene
solo fases, contadores, tamaños y SHA-256 de los archivos ficticios.

## Archivos de prueba

El harness genera estos originales:

- PNG: mitad izquierda roja y mitad derecha azul.
- PDF: contiene la clave `CLARIN-PDF-4729`.
- DOCX: contiene la clave `CLARIN-DOCX-8136`.

Preparar además una nota de voz OGG/Opus con una frase sintética conocida y un
MP4 pequeño con escenas de prueba conocidas. Se pueden generar con herramientas
locales, como eSpeak y FFmpeg, dentro del presupuesto de CPU. No se necesita un
servicio de IA ni una API de pago. Anotar la frase y las escenas en el recibo
privado para contrastarlas con la respuesta de Dot.

Un tono de audio solo permite comprobar reconocimiento de tono o duración; no
demuestra comprensión de voz. Si faltan `fixture.ogg` o `fixture.mp4`, aparecen
como faltantes y la prueba completa no puede aprobarse. El límite por archivo
original es 32 MiB; los bloques nativos pequeños de imagen/audio admiten hasta
4 MiB. Los recursos originales se recuperan por el `/mcp` autenticado.

## Recorrido con Dot

1. Abrir el origen QA en `/qa/` e iniciar sesión con la clave privada de la tarea.
2. En ChatGPT, añadir un servidor MCP personalizado llamado **Clarín QA Events**
   con la URL `/mcp` del origen QA. Seleccionar **OAuth** y **Cliente OAuth
   definido por el usuario**. Copiar el campo **URL de devolución de la llamada**.
3. En el panel QA, pegar esa URL exacta en **Registrar conexión de prueba** y
   pulsar **Registrar**. Copiar el **Client ID** que muestra el panel.
4. Volver a ChatGPT y pegarlo en **ID de cliente de OAuth**. Dejar el secreto
   vacío, usar autenticación del cliente `none` y ámbitos `mcp:send mcp:events`,
   separados por un espacio. Aceptar la advertencia, crear el complemento y
   aceptar el consentimiento de **Clarín QA**. Mantener abierta la pestaña QA.
5. En tu Dot, seleccionar la conexión QA y pedir:

   > Suscríbete a whatsapp.assistant.message.received. Cuando llegue un mensaje,
   > recupera su contenido y adjuntos con las herramientas de esta conexión,
   > responde a su pregunta y usa send_chat_message para devolver la respuesta
   > al chat_id del evento. No basta con confirmar que existe un archivo: analiza
   > lo solicitado. Esta conexión solo contiene fixtures.

6. Cuando haya una suscripción activa, pulsar **Emitir fixtures autorizados y
   uno ajeno**. El mensaje ajeno debe producir cero filas de eventos y cero
   entregas a Dot. El filtro se ejecuta en Clarín antes de la cola.
7. Comparar las respuestas simuladas de Dot con el texto, colores, claves, frase
   de voz y escenas conocidos. Marcar únicamente las interpretaciones realmente
   comprobadas. Recuperación o acuse HTTP 2xx por sí solos no equivalen a ello.
8. Pulsar **Terminar prueba completa** únicamente cuando los seis escenarios se
   hayan comprobado. Sin estas verificaciones, un vencimiento devuelve un fallo
   explícito de compatibilidad pendiente, nunca una aprobación automática.

## Cierre y criterio de despliegue

Registrar los resultados por formato. Si alguno no se interpreta, detener la
decisión de multimedia y acordar con el usuario la alternativa antes de añadir
transcripción, conversiones o servicios con costo. No sustituir esa decisión
por una entrega de metadatos presentada como interpretación.

Al terminar, cerrar el listener, retirar la ruta HTTPS temporal, verificar que
la base QA se eliminó y conservar solamente las evidencias sanitizadas y fuentes
necesarias. El harness no sustituye la comprobación posterior con el número real
autorizado ni las verificaciones productivas de OAuth, salud y versión.
