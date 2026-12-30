# WhatsApp Business y Chat API en Clarín

## Qué hace falta para la revisión de Meta

El trámite para conectar cuentas de otros negocios se llama **Tech Provider**. Meta comprueba el negocio, la aplicación y dos permisos distintos. Hay que presentar un texto y una grabación por cada permiso. La aprobación y la elegibilidad de la línea dependen de Meta.

**Los dos vídeos de demostración de esta entrega usan datos simulados.** Sirven para ensayar el recorrido en Clarín. En la solicitud final se debe ver la aplicación conectada y, para mensajería, la recepción en WhatsApp. Un estado «Enviado» dentro de Clarín por sí solo no demuestra la recepción. No se ha presentado la solicitud.

| Grabación | Permiso | Evidencia que debe verse |
| --- | --- | --- |
| 01 · Gestión de plantillas | `whatsapp_business_management` | El administrador elige una línea, crea una plantilla y muestra la respuesta real de Meta. |
| 02 · Mensajería | `whatsapp_business_messaging` | El agente crea y envía un mensaje desde Clarín. En WhatsApp Web o el teléfono receptor se ve el mismo mensaje. |

## Preparar la aplicación

1. En el [panel de aplicaciones de Meta](https://developers.facebook.com/apps/), vincular el portafolio empresarial y el caso de uso de WhatsApp. Verificar el negocio y revisar nombre, categoría, icono, dominio, contacto, política de privacidad y procedimiento de eliminación de datos.
2. Configurar Facebook Login for Business para WhatsApp Embedded Signup, con el dominio HTTPS de Clarín y los permisos de gestión de la cuenta y envío de mensajes. Las conexiones de Estudio Meta para publicidad y publicaciones se autorizan por separado.
3. Guardar los valores del entorno en el gestor de secretos del servicio. Reiniciar el backend con los valores aplicados y revisar el diagnóstico en **Configuración → WhatsApp API**. El dominio debe admitir el SDK y las ventanas emergentes del inicio de sesión de Meta.
4. En **WhatsApp → Configuración** de Meta, registrar la URL de verificación que muestra Clarín, terminada en `/api/whatsapp/cloud/webhook`. Verificar el desafío GET y la firma SHA-256 del POST sobre el cuerpo original. Suscribir `messages`, `account_update`, `history`, `smb_app_state_sync`, `smb_message_echoes` y `user_preferences` cuando esté disponible. Confirmar que el proxy acepta el tamaño de las entregas de historial y no registra credenciales ni contenido.
5. Para las pruebas iniciales usar activos propios autorizados y destinatarios de prueba. Configurar la facturación de la cuenta del negocio. Para terceros se necesita el acceso avanzado correspondiente. Verificar en el panel los requisitos que muestre para esa aplicación antes de iniciar la revisión.

| Variable | Uso |
| --- | --- |
| `PUBLIC_URL` | Origen público HTTPS del entorno conectado a Meta. |
| `WHATSAPP_CLOUD_APP_ID` y `WHATSAPP_CLOUD_CONFIG_ID` | Identificadores de la aplicación y su configuración de inicio de sesión. |
| `WHATSAPP_CLOUD_APP_SECRET` | Intercambio de código y validación de la firma entrante. Solo en el backend. |
| `WHATSAPP_CLOUD_VERIFY_TOKEN` | Valor privado que debe coincidir con el de la verificación en Meta. |
| `WHATSAPP_CLOUD_GRAPH_VERSION` | Versión de Graph API habilitada para esa aplicación. |
| `WHATSAPP_CLOUD_TOKEN_ENCRYPTION_KEY` | Clave aleatoria de 32 bytes codificada en base64. Si ya hay una clave en uso, conservarla. Su rotación requiere recifrado, también de los secretos de Bots IA. |

## Vincular una línea sin perder la aplicación móvil

- Programar el alta con el dueño de la línea. Meta exige una versión compatible de WhatsApp Business y decide si el número es elegible. **El alta puede desvincular los equipos asociados, incluido el QR que ya usa Clarín.** Coordinar la nueva vinculación y elegir un único canal de respuesta automática para el mismo número.
- En **Configuración → WhatsApp API → Números**, elegir **Conectar número**. Dar permiso para contactos e historial de forma independiente. Completar el flujo de Meta en la cuenta correcta y confirmar en el móvil. Evitar cambios de sesión durante el alta.
- Clarín solicita la modalidad de coexistencia, recibe el código en el navegador y verifica en el servidor los activos devueltos. Comprueba `is_on_biz_app` y `platform_type` para el número seleccionado. Omite el registro de una línea nueva porque la línea ya está registrada. La suscripción a la cuenta y la sincronización de plantillas se comprueban por separado.
- Si se necesita el historial, solicitarlo de inmediato dentro de las primeras 24 horas. La ventana efectiva la controla Meta. Los chats individuales pueden incluir hasta 180 días y los identificadores de adjuntos históricos se limitan a mensajes recientes de hasta 14 días. Hay tipos de mensaje y dispositivos complementarios sin soporte. El historial importado no abre una ventana de servicio ni dispara una respuesta automática.
- Confirmar una entrada real en **Chat API**, responder una vez y verificar el mismo texto en el receptor. Enviar desde WhatsApp Business y verificar el eco en Clarín. Revisar una edición, una eliminación y los estados de entrega. Fuera de la ventana de atención, elegir una plantilla aprobada y comprobar el permiso del destinatario. Una plantilla comercial requiere consentimiento comercial específico. Una baja tiene prioridad.
- **Desconectar** en Clarín detiene el canal y elimina su credencial local. Se cancelan las importaciones pendientes sin iniciar y no se vuelven a cursar automáticamente las solicitudes inciertas. Para desvincular a un proveedor en Meta, el titular usa la configuración de la plataforma empresarial en su aplicación móvil.
- Un cambio de teléfono puede suspender temporalmente la conexión. Ante `ACCOUNT_OFFBOARDED` se detienen los envíos. Si llega `ACCOUNT_RECONNECTED` para una vinculación previamente activa con credencial vigente, se puede restaurar sin un alta nueva. La espera automática de Clarín es de hasta 24 horas. Después se requiere reconexión explícita. `PARTNER_REMOVED` retira la autorización. El aviso de reconexión no puede deshacer una desconexión manual ni una retirada de permiso.

## Grabación 01 · Configuración y plantilla

Usar un administrador de prueba y una cuenta empresarial propia. Grabar solo la ventana necesaria, sin claves, notificaciones personales ni herramientas de desarrollo. Abrir **Configuración → WhatsApp API → Plantillas**. Elegir una línea y crear una solicitud con nombre exclusivo, idioma y categoría apropiados. Completar el texto y los ejemplos ficticios. Revisar el mensaje y enviarlo a Meta una sola vez. Mostrar el registro real devuelto, incluso si su estado sigue en revisión. No declarar que Meta la aprobó hasta que el estado lo confirme.

**Texto sugerido para el revisor**

> Clarín lets an authorized administrator manage the WhatsApp Business assets that their organization connects through Embedded Signup. In Settings → WhatsApp API, the administrator selects a connected business number, views its message templates and submits a template with its language, category, content and sample values. Clarín shows the status returned by Meta. We request whatsapp_business_management to discover and manage these authorized assets, subscribe the business account to webhooks, and create and retrieve message templates. Access is restricted to the administrator’s organization.

## Grabación 02 · Envío y recepción

Colocar **Chat API** y el WhatsApp receptor de prueba uno junto al otro. Abrir una conversación válida iniciada por el receptor recientemente. Escribir un mensaje ficticio identificable, por ejemplo «Confirmamos tu cita de prueba para el martes a las 10». Pulsar Enviar una sola vez. Mantener ambas ventanas visibles hasta ver el texto idéntico y su hora en el dispositivo receptor. Opcionalmente responder desde WhatsApp y mostrar la entrada en Clarín. Si la aplicación todavía no puede usar cuentas de terceros, Meta también documenta la demostración con **API Setup** y un destinatario de prueba autorizado. Mantener ocultos los tokens.

**Texto sugerido para el revisor**

> Clarín provides a shared customer service inbox for businesses that connect their own WhatsApp Business number. Authorized agents select the connected line in Chat API, open a customer conversation and send a reply. Clarín uses whatsapp_business_messaging to send messages on behalf of that business and display incoming messages and delivery updates. Outside the customer service window, agents use approved templates with recipient permission. The recording shows the agent sending a unique test message and the same message appearing in the recipient’s WhatsApp client.

## Entrega del expediente

Adjuntar el vídeo y el texto de cada permiso por separado. Proporcionar a Meta acceso temporal de revisión con el menor alcance necesario mediante el apartado privado del formulario. Incluir instrucciones para llegar a las pantallas y confirmar los dominios autorizados. Revisar las declaraciones sobre tratamiento, conservación y eliminación de datos antes de presentar. Retirar el acceso de prueba al finalizar.

## Documentación oficial consultada

- [Requisitos de Tech Provider](https://developers.facebook.com/documentation/business-messaging/whatsapp/solution-providers/get-started-for-tech-providers)
- [App Review y evidencia por permiso](https://developers.facebook.com/documentation/business-messaging/whatsapp/solution-providers/app-review)
- [Implementar Embedded Signup](https://developers.facebook.com/documentation/business-messaging/whatsapp/embedded-signup/implementation)
- [Alta de clientes como Tech Provider](https://developers.facebook.com/documentation/business-messaging/whatsapp/embedded-signup/onboarding-customers-as-a-tech-provider)
- [Coexistencia con la aplicación móvil](https://developers.facebook.com/documentation/business-messaging/whatsapp/embedded-signup/onboarding-business-app-users)
- [Cambio de equipo y reconexión](https://developers.facebook.com/documentation/business-messaging/whatsapp/embedded-signup/reconnect-offboarded-coexistence-clients)
