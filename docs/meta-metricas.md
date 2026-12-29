# Estadísticas de publicaciones en Estudio Meta

En **Publicaciones**, selecciona la página de Facebook o el perfil profesional de Instagram. En la vista previa pulsa **Ver publicaciones recientes**. Abre **Estadísticas** debajo de una publicación. En móvil, primero pulsa **Ver vista previa**.

Clarín consulta Meta al abrir la fila o pulsar **Actualizar estadísticas**. Puedes seguir editando el borrador mientras se completa la consulta. Publicar, programar y abrir el listado de recientes no requieren permisos de estadísticas.

## Permisos opcionales

En **Conexiones → Facebook e Instagram**, elige **Conectar** o **Renovar**. Abre **Estadísticas de publicaciones** y selecciona solo las redes necesarias. Ambas opciones empiezan desmarcadas. La autorización de lectura de estadísticas es independiente del permiso para publicar.

| Red | Permiso adicional | Condiciones |
| --- | --- | --- |
| Facebook | `read_insights` | Hace falta `pages_read_engagement` y acceso de análisis a la página. Meta recibe el token de la página. |
| Instagram | `instagram_manage_insights` | Se requiere un perfil profesional vinculado a la página, `instagram_basic` y `pages_read_engagement`. Meta recibe el token de usuario de Facebook. |

Con una configuración fija de Facebook Login for Business (`META_SOCIAL_CONFIG_ID`), los permisos se eligen en Meta. Para el acceso manual, revisa los permisos del token de usuario antes de conectarlo. **Renovar sustituye la conexión anterior y cancela las operaciones pendientes de esa autorización**. Revisa la agenda antes de renovar.

Si el rol de página se obtuvo mediante Business Manager, Meta indica que las estadísticas de Instagram pueden exigir además `ads_management` y `ads_read`. Las opciones de estadísticas de Clarín no solicitan esos permisos. La opción independiente de Business Manager puede solicitar `business_management` para leer contenido y `ads_read` al habilitar la publicación. La conexión social no solicita `ads_management` ni reutiliza credenciales de Ads MCP. Si Meta deniega las estadísticas, el resto del editor sigue disponible según los permisos concedidos.

Para perfiles de Instagram de terceros, comprueba los requisitos de acceso avanzado y revisión de la aplicación en Meta.

## Qué significan las cifras

El periodo es **desde la publicación** (`lifetime`). La fecha de la fila indica cuándo se publicó. La del panel indica cuándo Clarín consultó a Meta, en la zona horaria del navegador. La actualización de las cifras depende de Meta. Un cero significa que Meta devolvió el valor cero. Si omite una métrica, Clarín omite esa cifra.

| Red | Métricas que puede mostrar el panel |
| --- | --- |
| Instagram | `views` cuenta visualizaciones orgánicas. `viewers` estima las cuentas únicas. `total_interactions` refleja interacciones netas. `shares` cuenta las veces que se compartió. `saved` indica las veces que se guardó y se solicita solo para el feed y los reels. |
| Facebook | `post_media_view` y `post_total_media_view_unique` muestran visualizaciones y espectadores únicos. Son totales de la publicación y pueden incluir anuncios. El panel muestra una selección de reacciones. `post_reactions_like_total` agrupa Me gusta y Me importa. `post_reactions_love_total` y `post_reactions_wow_total` indican Me encanta y Me asombra. |

Las cifras de Facebook no equivalen a un desglose exclusivamente orgánico. Evita sumarlas a las del administrador de anuncios. El panel no utiliza las antiguas impresiones de página ni las métricas de monetización.

## Alcance de la consulta

La ruta privada `POST /api/meta/insights` requiere sesión de la cuenta activa y permiso de Estudio Meta. La solicitud identifica la generación de la conexión social, red, página, perfil de Instagram cuando corresponda y publicación. Las métricas son fijas por red.

El servidor comprueba la vinculación vigente en Meta y exige que la publicación siga entre las primeras 25 de esa página o perfil. Para Instagram también confirma el identificador del creador. Las colaboraciones sin autoría verificable y los anuncios quedan fuera. Si una publicación ya no aparece, actualiza la lista. El servidor vuelve a comprobar la membresía, la conexión y el destino antes de responder.

Las estadísticas no se guardan en la base de datos, el historial de operaciones ni el almacenamiento del navegador. La respuesta es privada y lleva `Cache-Control: private, no-store`. Si Meta no ofrece datos, la aplicación admite una nueva consulta manual.

## Fuentes de Meta

- [Guía de estadísticas de Instagram](https://developers.facebook.com/documentation/instagram-platform/insights) y [referencia de métricas por publicación](https://developers.facebook.com/documentation/instagram-platform/reference/instagram-media/insights)
- [Feed de Instagram con Facebook Login](https://developers.facebook.com/documentation/instagram-platform/instagram-graph-api/reference/ig-user/media) y [campos del contenido, incluida su autoría](https://developers.facebook.com/documentation/instagram-platform/reference/instagram-media)
- [Estadísticas de Facebook Pages y sus publicaciones](https://developers.facebook.com/documentation/pages-api/platforminsights/page), [tareas de página](https://developers.facebook.com/documentation/pages-api/overview#tasks) y [referencia de métricas de Facebook](https://developers.facebook.com/docs/graph-api/reference/insights)
- [Métricas de páginas retiradas y sustituciones recomendadas](https://developers.facebook.com/documentation/pages-api/platforminsights/page/deprecated-metrics)
