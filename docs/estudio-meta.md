# Estudio Meta en Clarín

Entra en **Estudio Meta → Conexiones** con tu usuario de Clarín. Autoriza la cuenta de anuncios, las redes sociales o ambas. Elige lectura si solo necesitas consultar resultados. Cada operador usa su propia autorización dentro de la cuenta activa de Clarín.

## Qué puedo hacer

| Quiero | Dónde empezar | Qué debo comprobar |
| --- | --- | --- |
| Publicar en Facebook | Publicaciones → Facebook | Página y permiso para crear contenido. Elige texto, enlace, foto o reel. |
| Publicar en Instagram | Publicaciones → Instagram | Página vinculada y perfil profesional. Elige foto, carrusel, reel o historia. Las historias requieren una cuenta comercial compatible. |
| Usar un diseño de Clarín | Plantillas → Vista previa → Guardar en Estudio Meta | Revisa el formato, los campos y la imagen final. Para usar la copia privada, abre **Publicaciones → Foto → Mi biblioteca** y elige la imagen. Guardar la copia no la publica. |
| Preparar otra versión de una publicación | Actividad → detalle → Usar como base o Adaptar | La copia exige revisar el formato, elegir destino y volver a decidir la fecha. Conserva el original. |
| Planificar la semana | Publicaciones → Programar publicación | Revisa la hora local, la red y la vigencia de la autorización. Consulta el resultado en Actividad y la agenda semanal. |
| Reunir publicaciones y anuncios de una campaña | Actividad → Campañas → Nueva campaña | Elige un nombre, el objetivo y las actividades que quieras reunir. Es una agrupación privada en Clarín. |
| Comprobar el resultado de un contenido | Publicaciones → Ver publicaciones recientes → Estadísticas | En la vista previa, solicita las métricas disponibles para ese objeto. [Cobertura y permisos](meta-metricas.md). |
| Promocionar contenido de Instagram | Publicaciones → Instagram → Ver publicaciones recientes → Preparar promoción | El identificador solo se prepara si el catálogo de Ads lo admite. Verifica la elegibilidad, el público y el presupuesto en la cuenta correcta. |
| Preparar una campaña | Publicidad → Cuentas | Selecciona la cuenta y prepara campaña, conjunto, contenido y anuncio por separado. Las acciones de creación de campaña, conjunto y anuncio exigen el estado en pausa. |
| Supervisar anuncios | Publicidad → Todas las herramientas | Consulta rendimiento, diagnósticos, públicos, catálogos y cambios según el catálogo autorizado. Puedes comparar valores, revisar los datos de origen y exportar resultados. |

### Un recorrido de publicación

1. En **Publicaciones**, elige el perfil de destino. El título interno facilita encontrar la operación en Actividad. La vista previa aproxima el contenido que verá la audiencia.
2. Para un carrusel de Instagram prepara de 2 a 20 archivos. Usa JPEG para las imágenes de Instagram. Las historias de Instagram llevan una sola pieza y se preparan sin texto adjunto. Puedes usar archivos de tu [biblioteca privada](meta-archivos.md) o enlaces HTTPS públicos compatibles. Meta debe poder descargarlos cuando ejecute la publicación.
3. Guarda el borrador o pulsa **Revisar**. Comprueba la cuenta, las imágenes y el texto que efectivamente se enviarán. Si eliges una fecha, deja margen para revisar. Se admite programar desde 30 segundos en el futuro hasta un año. Clarín comprueba al revisar y confirmar que la autorización cubra las esperas mínimas del formato y un minuto adicional. Adelanta la hora o renueva la conexión si vence antes. Deja margen para posibles demoras de Meta o de la cola.
4. Confirma desde la misma sesión dentro de los diez minutos siguientes. El estado en cola o en procesamiento debe cambiar a completado antes de dar por confirmada la publicación. El procesamiento de vídeo puede continuar después de salir del editor.
5. Si el resultado queda sin confirmar, consulta el perfil o el Administrador de anuncios y verifica el identificador en Actividad antes de crear otra operación. Clarín no repite automáticamente un envío de resultado incierto.

### Organizar una campaña en Clarín

1. En **Actividad → Campañas** pulsa **Nueva campaña**. Ponle un nombre y, si te sirve, un objetivo. Elige una o más publicaciones o acciones de publicidad. Puedes buscar entre los títulos cargados sin distinguir tildes y cargar actividad anterior sin perder la selección. Se pueden añadir hasta 100 elementos a la vez.
2. Abre la campaña para ver el próximo envío y el estado de todas las actividades asociadas. Los contadores incluyen las páginas anteriores. Una acción completada indica el resultado de la operación, por ejemplo, la creación de un anuncio en pausa. Para saber si está activo y medir su rendimiento, consulta el anuncio en **Publicidad**.
3. **Añadir actividad** ofrece los elementos que aún no están agrupados. Usa **Quitar de la campaña** para cambiar de agrupación. El historial, los borradores, la aprobación y las fechas de publicación se mantienen. Solo se puede eliminar una campaña vacía.
4. Las agrupaciones son privadas por usuario y cuenta. El nombre y el objetivo se guardan cifrados. Puedes organizarlas aunque tu conexión a Meta sea de lectura. La acción tampoco cambia nada en Meta. Para crear una campaña de anuncios en Meta entra en **Publicidad**.
5. Si dos pestañas intentan modificar la misma selección, el servidor comprueba sus versiones y guarda el conjunto completo o pide actualizar. No se producen asociaciones parciales.

### Publicidad y control de gasto

- El servidor oficial [Meta Ads MCP](https://developers.facebook.com/documentation/ads-commerce/ads-ai-connectors/ads-mcp-server/ads-mcp-server-overview) publica un catálogo dinámico en `https://mcp.facebook.com/ads`. La lista depende de las cuentas, licencias, permisos y despliegue de Meta. Clarín consulta el catálogo real y valida los argumentos de cada acción antes de ejecutarla. Las herramientas desconocidas no se tratan como consultas inocuas.
- Las tres herramientas de creación de campaña, conjunto y anuncio de Meta crean en pausa. Cuando el catálogo ofrece un campo de estado, Clarín incluye `PAUSED` en los datos que revisas antes de confirmar. Si Meta omite el campo, se usa la pausa propia de esa herramienta. Comprueba el estado en Meta antes de activar un anuncio.
- Si la respuesta está vacía, se contradice o identifica otra entidad, Clarín conserva el estado sin confirmar. Comprueba el resultado en la cuenta de anuncios antes de tomar otra decisión.
- Si una creación devuelve un identificador inequívoco, puedes preparar el paso siguiente sin copiarlo. Una respuesta con más de un identificador o una cuenta distinta requiere revisión manual. Cada paso se confirma por separado. Una operación fallida no revierte los objetos ya creados.
- La segmentación utiliza los campos de la herramienta. Para un objeto abierto de creación de conjunto se ofrecen [ubicación y edad](https://developers.facebook.com/documentation/ads-commerce/marketing-api/audiences/reference/basic-targeting) y [plataformas y dispositivos](https://developers.facebook.com/documentation/ads-commerce/marketing-api/audiences/reference/placement-targeting). Los campos sin seleccionar se omiten. Comprueba las restricciones de las categorías especiales y de cada país. Los criterios avanzados se conservan al editar un campo y se pueden inspeccionar en JSON.
- Verifica las unidades que indica cada herramienta. En una regla presupuestaria, 5000 centavos equivalen a 50 unidades de la moneda de la cuenta. Un límite de 20 % se escribe como 20. Cambiar el tipo de límite borra el importe anterior. Las reglas de Ads MCP utilizan el servicio de reglas de Meta, versión `v25.0`, sujeto a permisos propios. Dejar en pausa una regla puede retirar una protección existente.
- Las operaciones con posible gasto, las eliminaciones y el tratamiento de públicos exigen, según su clasificación, escribir `AUTORIZAR GASTO`, `ELIMINAR` o `AUTORIZAR DATOS`. Revisa también la vista de parámetros exactos. Nunca pegues credenciales en un borrador.
- La herramienta de catálogo `ads_create_upload_url` proporciona instrucciones de carga temporal. Con un formulario compatible, **Elegir archivo** rellena el nombre, el tipo y el tamaño exacto de un JPEG, PNG o MP4. El archivo permanece en el equipo. Revisa los datos y confirma la solicitud del enlace. La transferencia a ese enlace y la obtención del código final se completan fuera de Clarín. Los archivos privados de publicaciones se usan en el compositor orgánico. Una previsualización de anuncios puede requerir abrir una URL de Meta con la sesión del operador.

## Configuración del servidor

Las credenciales de WhatsApp, las de publicación orgánica y las de Ads tienen autorizaciones distintas. El catálogo de conexiones MCP de Clarín para ChatGPT se mantiene separado. La presencia de una autorización para uno de los productos no concede acceso a los demás.

| Variable | Uso |
| --- | --- |
| `PUBLIC_URL` | Origen público HTTPS de Clarín, sin ruta. Registra exactamente `/api/meta/oauth/callback` bajo ese origen en Facebook Login for Business. Comprueba que el proxy conserve la consulta de retorno y no la exponga en registros. |
| `META_STUDIO_ENCRYPTION_KEY` | Clave aleatoria estable de 32 bytes en Base64 exclusiva de este módulo. Mantener idéntica en todas las réplicas y conservarla para recuperar conexiones, operaciones y archivos. |
| `META_GRAPH_VERSION` | Versión de Graph API para las solicitudes configurables. Valor inicial `v27.0`. |
| `META_ADS_APP_ID` | Aplicación registrada para Ads MCP con OAuth y PKCE. El flujo no envía el secreto de la aplicación social. |
| `META_SOCIAL_APP_ID` y `META_SOCIAL_APP_SECRET` | Login y validación de peticiones Graph para páginas y cuentas profesionales. El secreto también se requiere para funcionar con un token social aportado por el operador. |
| `META_SOCIAL_CONFIG_ID` | Opcional. Si se usa una configuración de Facebook Login for Business, selecciona en Meta sus permisos, incluidas las métricas que quieras habilitar. |

1. Aplica las migraciones y comprueba que el backend mantiene la versión de PostgreSQL prevista. Activa la sección solo para los roles elegidos. El permiso `meta` da acceso al espacio. Guardar archivos en la biblioteca privada requiere además `meta.publish` y el almacenamiento y la URL HTTPS configurados en el servidor. Se puede preparar una copia antes de vincular el perfil del usuario. Para publicar o modificar activos externos hacen falta `meta.publish` y la autorización de escritura del proveedor. Comprueba el resultado con un miembro de solo lectura y con dos cuentas de Clarín.
2. Para anuncios, abre la aplicación en el [panel de Meta](https://developers.facebook.com/apps/), añade el caso de uso **Create & manage ads with ads MCP server** y registra el retorno de Clarín en Facebook Login for Business. Con ese identificador, el inicio de sesión utiliza OAuth con PKCE. Solicita `ads_mcp_management` y `ads_read` o `ads_management` según el uso. La opción avanzada pide permisos adicionales de negocio, páginas, catálogos o contenido de marca. Un token de usuario de sistema debe cumplir el [perfil Employee que exige Meta](https://developers.facebook.com/documentation/ads-commerce/ads-ai-connectors/ads-mcp-server/ads-mcp-server-get-started).
3. Para orgánico, usa Graph API con `pages_show_list`, `pages_read_engagement` e `instagram_basic`. La publicación requiere `pages_manage_posts` e `instagram_content_publish` según la red. Algunas asignaciones de Business Manager y los informes necesitan [otros permisos](meta-metricas.md). Prueba el acceso con roles de desarrollo y solicita acceso avanzado cuando corresponda.
4. Verifica los retornos HTTPS, el acceso privado a MinIO, los límites de carga y la disponibilidad de `ffprobe`. Autoriza salidas al servidor oficial MCP, Graph y las superficies de Meta que usa cada producto. Evita registrar tokens, datos de OAuth y URLs firmadas. Guarda los valores privados en el gestor de secretos.
5. Ante revocaciones, comprueba que cesan los trabajos vinculados a la autorización anterior. Audita lo que ya salió a Meta. Tras una reconexión revisa de nuevo cada destinatario, identificador y autorización antes de confirmar.

### Comprobar una conexión nueva

1. En **Estudio Meta → Conexiones** elige **Meta Ads** con acceso de lectura y pulsa **Continuar con Meta**. Si el administrador ha preparado un token, usa **Usar un token de acceso** y después **Verificar y guardar**. No pegues un secreto de aplicación en ese campo.
2. En **Publicidad → Cuentas**, comprueba que coincidan la cuenta publicitaria, la moneda y el negocio. Abre **Todas las herramientas**. Si falta una opción, revisa primero la cuenta elegida, los activos asignados y los permisos aceptados en Meta. El catálogo puede variar incluso entre dos usuarios de Clarín en la misma cuenta.
3. Para publicaciones, autoriza la conexión de Facebook e Instagram por separado. En **Publicaciones** elige el destino y abre el contenido reciente. Si falta un perfil, verifica que se trate de una cuenta profesional vinculada a la página y que el usuario tenga acceso al activo.
4. Prepara una pieza con una imagen de prueba, guarda el borrador, recarga y ábrelo desde **Actividad**. Estos pasos permiten comprobar acceso y persistencia sin publicar contenido ni activar anuncios.

## Límites de la integración

El [directorio oficial de servidores MCP de Meta](https://developers.facebook.com/documentation/mcp) distingue Ads, herramientas de desarrollo y WhatsApp Business Tools. La publicación orgánica en este producto usa la API Graph de Facebook e Instagram. Las funciones de [WhatsApp Business](whatsapp-cloud-tech-provider.md) emplean Embedded Signup y Cloud API. La consola de desarrollo de Meta, la verificación legal, las revisiones de aplicaciones, las acciones exclusivas del administrador de cada negocio y las funciones que Meta no conceda siguen dependiendo de Meta.

Las pruebas sintéticas cubren contratos, autorizaciones y continuidad de la interfaz. Antes de aprobar el uso con clientes realiza un piloto en los activos autorizados. Verifica que se puede leer el catálogo de la cuenta real y consultar resultados. Publica o activa gasto únicamente con una autorización independiente, un presupuesto definido y una persona responsable.
