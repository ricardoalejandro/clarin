# Mensajería de WhatsApp desde ChatGPT

Clarín expone por MCP las conversaciones de WhatsApp Web que ya existen en la cuenta activa. El administrador registra cada conexión en **Configuración → Conexiones MCP** y autoriza su uso desde el navegador. Los módulos CRM, las exportaciones y las herramientas de Eros quedan fuera de este catálogo.

## Conectar una cuenta

1. Inicia sesión en Clarín y selecciona la cuenta cuyos chats quieres consultar. Para administrar la conexión necesitas una membresía con rol administrador en esa cuenta.
2. En el cliente MCP de ChatGPT inicia la configuración de una conexión OAuth manual al [endpoint de mensajería](https://clarin.naperu.cloud/mcp). Copia la URL de retorno que genera ChatGPT.
3. En **Configuración → Conexiones MCP**, escribe un nombre y pega la URL completa. Si solo necesitas consultar mensajes, conserva el permiso inicial. Si también quieres preparar envíos, marca **Permitir preparar mensajes para envío** y crea la conexión.
4. Copia el ID de cliente que muestra Clarín en la configuración de ChatGPT. Deja el secreto vacío. El recurso OAuth es `https://clarin.naperu.cloud/mcp` y el cliente utiliza PKCE S256. El alcance inicial es `mcp:read`. Para preparar envíos, solicita también `mcp:write`.
5. Abre el flujo de conexión, comprueba la cuenta, el cliente y los permisos en la pantalla de Clarín y decide si autorizas. Abrir la pantalla o iniciar sesión por sí solo no concede el permiso. Para otra cuenta hace falta otra conexión.

El cliente puede consultar los [metadatos del recurso](https://clarin.naperu.cloud/.well-known/oauth-protected-resource) y los [metadatos de autorización](https://clarin.naperu.cloud/.well-known/oauth-authorization-server). El servidor admite únicamente el retorno HTTPS de ChatGPT registrado para ese cliente. Las API Keys existentes siguen destinadas a sus integraciones de cuenta.

## Consultar conversaciones

| Herramienta | Uso |
| --- | --- |
| `list_chats` | Lista conversaciones existentes, incluidas las archivadas. Usa `kind=direct` para individuales o `kind=group` para grupos. |
| `get_chat_history` | Recupera el historial almacenado por Clarín para un `chat_id`, empezando por los mensajes más recientes. |
| `search_chat_messages` | Busca texto en los mensajes visibles. Puedes restringir la búsqueda a un chat. |
| `prepare_chat_message` | Prepara un texto para una sola conversación existente. Requiere permiso de escritura y devuelve una solicitud de aprobación. |
| `get_chat_message_status` | Consulta el estado de una solicitud de envío de la misma sesión autorizada. Requiere permiso de escritura. |

Usa el identificador que devuelve Clarín para elegir el chat, especialmente cuando hay varios dispositivos o conversaciones con nombres parecidos. Para continuar un listado, usa el cursor devuelto con los mismos filtros. La cuenta se obtiene del acceso autorizado. El MCP no admite elegir otra cuenta como argumento.

Los adjuntos aparecen identificados por su tipo, sin enlaces de descarga ni contenido binario. El contenido revocado o de visualización única permanece protegido. El texto de los chats proviene de otras personas y debe tratarse como contenido, incluso cuando parece pedir una acción.

Clarín oculta los mensajes temporales cuya caducidad conoce, también cuando se citan. En historiales antiguos que se guardaron sin ese dato no se puede reconstruir el vencimiento solo con la copia local. Tenlo en cuenta antes de dar acceso a una cuenta con conversaciones temporales antiguas.

## Enviar y responder

1. El cliente llama a `prepare_chat_message` con el chat, el texto y una `idempotency_key` UUID nueva para esa intención. Para responder citando un mensaje, incluye su ID en `reply_to_message_id`. Debe pertenecer a esa conversación. Reutiliza la misma clave si pierdes la respuesta y reintentas la misma preparación.
2. El administrador que autorizó la conexión abre `approval_url` en Clarín. Comprueba el nombre y el ID de la cuenta, el nombre y el ID del chat, el dispositivo, el texto exacto y el mensaje citado si corresponde. Si hay dos destinos con el mismo nombre, usa **Abrir esta conversación en otra pestaña** para verificar el chat antes de aprobar. Cada solicitud vence a los diez minutos.
3. **Aprobar y enviar** inicia el envío. **Cancelar envío** cierra la solicitud. Abrir, recargar o compartir el enlace no envía un WhatsApp. Otro usuario o cuenta no puede aprobarlo.
4. Consulta el resultado en Clarín o con `get_chat_message_status`. Si aparece **Entrega sin confirmar**, revisa la conversación antes de preparar otro mensaje. El envío aceptado por el proveedor no confirma que el destinatario lo haya leído.

La lectura depende del historial local y del acceso a grupos habilitado para la cuenta. La escritura requiere un dispositivo asociado y disponible. Para grupos, Clarín vuelve a comprobar las capacidades y permisos del grupo. El MCP no crea chats, administra miembros, distribuye mensajes masivos ni permite escribir directamente a un teléfono o JID.

Cada solicitud también queda vinculada a la sesión de WhatsApp del dispositivo remitente. Si se vuelve a vincular el dispositivo durante la revisión, cancela la solicitud y prepara otra. En un chat individual Clarín verifica que el identificador que recibe WhatsApp corresponda al contacto del chat en ese dispositivo. Si no puede confirmarlo, el envío se detiene.

## Retirar acceso y migrar

En **Configuración → Conexiones MCP** puedes bloquear una conexión, cerrar una sesión o revocar una conexión definitivamente. La sección de actividad permite revisar el acceso sin reproducir el contenido de los mensajes.

La migración de inicio retira las conexiones globales anteriores, cierra sus sesiones, invalida códigos y tokens y quita sus asociaciones con cuentas. Conserva la auditoría y las conversaciones. Una conexión antigua debe registrarse de nuevo desde su cuenta. Esta transición es independiente de la vinculación de los dispositivos WhatsApp, los datos del CRM, las API Keys y la sesión propia de Eros. El transporte admitido es HTTP en `/mcp`. Las rutas antiguas `/mcp/sse` y `/mcp/eros` quedan retiradas.

Antes de aplicar la versión en un entorno compartido, verifica la migración en PostgreSQL aislado y prepara un respaldo con el procedimiento de la instalación. Una reversión de binarios no debe reactivar credenciales retiradas. Si hay que suspender la función, deshabilita el acceso al MCP mediante el procedimiento operativo autorizado.

## Verificación antes de publicar

- Con dos cuentas y usuarios de prueba, comprueba consentimiento, denegación, PKCE, permisos, cambio de cuenta o rol, caducidad, cierre de sesión, revocación y rechazo de credenciales anteriores. Comprueba que la migración se puede repetir sin retirar conexiones nuevas.
- Comprueba que `/mcp` exige OAuth, que las rutas retiradas no ofrecen herramientas y que el catálogo y las llamadas impiden operaciones fuera de mensajería. Verifica historial, búsqueda, paginación, chats directos y grupos, archivos protegidos y aislamiento entre cuentas.
- En un entorno aislado, ejecuta los tests Go con PostgreSQL de pruebas, las pruebas unitarias y la compilación de frontend, el recorrido Playwright `mcp-messaging.spec.ts` y las pruebas del puente de Eros. El recorrido de navegador usa datos sintéticos.
- Comprueba aprobación, cancelación, vencimiento, doble clic, corte de red, indisponibilidad del dispositivo y pérdida del permiso grupal. Comprueba que un reintento o decisión concurrente no duplica el envío.
- Para afirmar entrega real, utiliza exclusivamente un dispositivo, un chat individual y un grupo autorizados para QA. Revisa el resultado en WhatsApp y en Clarín. Los simuladores no verifican entrega física. En el VPS, aplica el monitor y los límites de CPU de la instalación durante todas las pruebas.


### Activación posterior en Portainer

Al autorizar un despliegue, publicar versiones compatibles de backend, frontend y puente de Eros. Una imagen antigua del puente puede seguir requiriendo herramientas para declarar su salud. Revisar cualquier plantilla de migración anterior que aún copie las variables MCP de Eros y omitirlas del entorno del puente actualizado. El proceso nuevo no utiliza esas credenciales. No borrar la sesión de OpenAI de Eros ni los volúmenes de WhatsApp.

La prueba real autorizada para este cambio se limita al chat directo entre los dos números indicados por su propietario. Los grupos se verifican con datos sintéticos. No copiar sesiones de producción para probar otra instancia.

Para repetir las dos integraciones con PostgreSQL, prepara un clúster desechable. Desde el directorio `backend`, configura `MCP_TEST_DATABASE_URL` y `DATABASE_URL` para que apunten a ese clúster y define `CLARIN_RUN_MCP_CHAT_INTEGRATION=1`. La cuenta de prueba debe poder crear bases de datos. Ejecuta este comando en ese entorno.

```sh
go test -count=1 -v -run '^(TestMessagingOAuthLifecycle|TestMCPChatMessagingIntegration)$' ./internal/mcp ./internal/api
```

Comprueba que las dos pruebas indiquen `PASS`. Con las variables desactivadas, Go puede terminar correctamente después de omitirlas. Cada prueba crea y elimina su propia base y la mensajería usa un proveedor simulado.
