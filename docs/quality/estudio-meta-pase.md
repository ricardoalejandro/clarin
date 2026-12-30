# Plan manual de publicación de Estudio Meta, Coexistencia y Clarín Agents

La rama parte de `367ee36`. Este documento prepara una revisión. No acredita el estado instalado ni autoriza la publicación o la reversión. La entrega incluye los manifiestos de [Estudio Meta](../../deploy/portainer/changes/20270101-estudio-meta.json), [Clarín Agents](../../deploy/portainer/changes/20270102-clarin-agents.json), [atención e imágenes de agentes](../../deploy/portainer/changes/20270103-agentes-atencion.json), [contexto y pruebas privadas](../../deploy/portainer/changes/20270104-agentes-contexto.json), [consentimiento y cupo privado](../../deploy/portainer/changes/20270105-agentes-intencion.json), [límites configurables](../../deploy/portainer/changes/20270106-agentes-limites.json), [atajos en adjuntos](../../deploy/portainer/changes/20270107-chat-atajos-adjuntos.json), [observaciones](../../deploy/portainer/changes/20270108-observaciones-listas.json), [menú y edición de adjuntos](../../deploy/portainer/changes/20270109-chat-adjuntos-interaccion.json) y [control de atención en el chat](../../deploy/portainer/changes/20270110-chat-atencion-agente.json), las [comprobaciones del laboratorio](estudio-meta-qa.md) y las reglas de [operación de Clarín](../../deploy/portainer/OPERATIONS.md).

## Por qué se requiere una revisión aparte

| Aviso de `validar` | Motivo comprobado en la rama | Decisión antes de publicar |
| --- | --- | --- |
| `review_configuration_storage_or_incompatibility` | Hay seis parámetros nuevos, bibliotecas privadas de Meta y agentes en MinIO y estados que la versión anterior no interpreta. | Comprobar la persistencia de las claves, el inventario de objetos, las cuotas y la recuperación. Mantener `compatible: false`. |
| `review_non_additive_sql` | El detector encuentra escrituras y eventos `UPDATE` en los disparadores de asistentes e inventario. Al desactivar o retirar al operador que publicó un asistente, se desactiva su publicación y se renueva su identificador. | Verificar revocación y deduplicación. Revisar la instalación de los disparadores y los bloqueos sobre tablas activas. Verificar también la protección de chat `cloud_guard_phone_insert`, limitada al teléfono de esa línea Cloud. No deshabilitar estos controles para un pase rápido. |
| `review_stack_changes` | Cambian la configuración de Compose, la migración de entornos y los contratos de validación. | Comparar la configuración resuelta del servicio con los archivos revisados. Verificar que las variables llegan solo al servidor y que las imágenes de frontend, backend y mcp-file-egress corresponden al mismo commit. |

## Revisión de dependencias antes de publicar

El 29 de diciembre se revisó el archivo de bloqueo de producción, idéntico al de la base del PR. `npm audit --omit=dev` señaló diez paquetes, con un aviso crítico, seis altos y tres moderados. Son coincidencias por versión. Corresponde al responsable de la publicación revisar las rutas afectadas, los parches y las excepciones antes de aprobar el pase.

| Grupo | Qué revisar |
| --- | --- |
| `cross-spawn` | Los avisos críticos identificados corresponden al lanzamiento de comandos en Windows. El laboratorio ejecuta Linux. Revisar también las máquinas de construcción. |
| `dompurify`, `monaco-editor`, `es-toolkit` | Contrastar el uso de `SAFE_FOR_TEMPLATES` y del compilador de plantillas de la capa de compatibilidad. La búsqueda en el código de aplicación y el editor local no encontró usos directos de esas opciones. Verificar dependencias transitivas. |
| `fabric`, `jsdom`, `parse5` | Distinguir el uso en navegador de la cadena opcional de procesamiento HTML de Node. Al actualizar, repetir la apertura de diseños anteriores y los ensayos de exportación. |
| `next`, `ws`, `semver` | Revisar las versiones corregidas y el uso efectivo en el servidor autónomo. Repetir las pruebas de sesión, recursos, caché y WebSocket. |

La comprobación cruzada del inventario público de dependencias de Pizarras en OSV encontró coincidencias para `cross-spawn`, `dompurify` y `es-toolkit`. Se consultaron solo nombres públicos y versiones de paquetes. El inventario local y el motor permanecen en la revisión verificada. Una actualización del motor requiere sus propios controles de formato, licencias, origen y colaboración.

## Orden de publicación

1. **Identificar la versión instalada.** Confirmar el SHA en el servidor autorizado, verificar su ascendencia y revisar el delta completo. Si el despliegue es anterior a la revisión base, incluir sus manifiestos y dependencias. Guardar las comprobaciones e identificadores de las imágenes previas. No conservar secretos en el informe.
2. **Preparar una recuperación verificable.** Respaldar PostgreSQL, MinIO y las claves estables mediante los mecanismos seguros del entorno. Verificar una restauración aislada. Detener la preparación ante un fallo de integridad, diferencias inexplicadas en las migraciones o imposibilidad de preservar escrituras.
3. **Revisar la configuración.** Seguir [Estudio Meta](../estudio-meta.md), [WhatsApp](../whatsapp-cloud-tech-provider.md) y [Clarín Agents](../bots-ia.md). `META_STUDIO_ENCRYPTION_KEY` debe ser exclusiva. Conservar `WHATSAPP_CLOUD_TOKEN_ENCRYPTION_KEY` para las credenciales de las líneas y asistentes. Los permisos publicitarios, sociales y de mensajería son independientes. Evitar registros de cuerpos, cabeceras de autorización, códigos de retorno OAuth y enlaces firmados. Las aplicaciones sin configurar deben quedar inactivas sin afectar al QR existente.
4. **Preparar y verificar la versión exacta.** Construir desde el commit revisado, confirmar etiquetas, versión, artefactos, servicios y catálogo de migraciones. Comparar el catálogo con el registro instalado. Comprobar `ffprobe` y `ffmpeg`, la conectividad de PostgreSQL, Redis y MinIO y las rutas HTTPS de retorno y webhook.
5. **Aplicar las migraciones pendientes según el procedimiento manual.** Reservar una ventana adecuada para los bloqueos de DDL. Si aparece un error, detener el pase y consultar el estado. Cada migración tiene una transacción independiente. No editar el historial ni asumir que se deshicieron las anteriores.
6. **Publicar los tres servicios juntos.** Comprobar que no quedan trabajadores antiguos procesando envíos. Validar salud, versión pública e interna, protección de `/mcp`, recursos sin conexión y logs de arranque e inventario. Verificar acceso por roles de dos usuarios y por cuentas con permisos distintos, sin publicar ni gastar.
7. **Habilitar por etapas.** Primero probar los borradores y el acceso de lectura. Con permiso del titular validar las autorizaciones en cuentas de prueba. Confirmar recepción, ecos, historial opcional, adjuntos, bajas y entrega única en un número elegible. Probar OpenAI en privado, limitar el piloto a un destinatario autorizado y comprobar una intervención humana. No habilitar la atención general ni activar gasto como parte de estas comprobaciones.

## Cambios de esquema y cuentas

| Migración | Efecto en cuentas existentes y nuevas |
| --- | --- |
| `202701010001_cloud_coexistence` | Estado de la línea, solicitudes, lotes, direcciones privadas y números retirados. La marca por cuenta, línea y negocio sobrevive al borrado del chat. Se comprueba al insertar la conversación para impedir que un mensaje atrasado la reactive. Las nuevas referencias de medios, mutación y retirada de dirección son nulas para mensajes y chats anteriores. El alta y la importación requieren acciones explícitas. |
| `202701010002_ai_bots` | Credenciales, perfiles, publicaciones, controles por chat e intentos separados de los flujos clásicos. Ningún asistente se activa al migrar. |
| `202701010003_meta_studio` | Autorizaciones y operaciones de salida por usuario y cuenta. Las conexiones MCP de entrada no se reutilizan. |
| `202701010004_meta_assets` | Objetos de la biblioteca y seguimiento en el inventario. Los archivos se crean bajo demanda con su propietario y cuota. |
| `202701010005_cloud_marketing` | Evidencias y preferencias comerciales sin inferir nuevos permisos de contactos anteriores. |
| `202701010006_meta_plans` | Agrupaciones privadas de actividad y referencia opcional. Las operaciones anteriores conservan su estado y quedan sin agrupar. |
| `202701020001_ai_handoff` | Añade metadatos a los intentos para agrupar mensajes y verificar el aviso al transferir. Comprueba el bloqueo sobre la tabla de intentos antes del pase. El servidor pide confirmación incluso en publicaciones previas y conserva sus mensajes configurados. |
| `202701020002_ai_agent_memory` | Añade la versión del conocimiento y el almacenamiento acotado de preferencias por conversación. Verifica caducidad, permisos, aislamiento y borrado sin alterar el chat ni la pausa. La memoria de preferencias requiere activación. |
| `202701030001_ai_agent_exclusions` | Incorpora excepciones por cuenta y agente. Desplegar todos los trabajadores antes de usar las listas. Verificar que quitar una excepción no recupera mensajes anteriores. |
| `202701030002_ai_agent_images` | Biblioteca de imágenes por cuenta con referencia al inventario. Comprobar propiedad, cupo, carga fallida, eliminación de fichas y conservación de archivos de Chats. |
| `202701030003_ai_agent_reply_fallback` | Añade el motivo operativo de una respuesta alternativa. Verificar cupos, caída de OpenAI y envío de texto si el adjunto falla antes de enviar. |
| `202701040001_ai_agent_quality_cases` | Tabla adicional por cuenta y agente para preguntas ficticias. Verificar el índice de duplicados, permisos y eliminación con el agente. Comprobar que una comparación no certifica el borrador ni altera el piloto. |
| `202701050001_ai_agent_limits` | Añade los topes por cuenta y una revisión independiente. Amplía el intervalo permitido para cada publicación, sin aumentar automáticamente ningún presupuesto. Comprobar las restricciones, el alta de cuentas y el aislamiento. |
| `202701060001_observation_format` | Añade `formatted` a `interactions` y `program_session_observations` con valor inicial falso. Comprobar la lectura literal de notas anteriores y verificar el formato opcional tras editar y recargar, también en sesiones, asistencia y traslados. |

No se requiere ejecutar una carga manual de datos de clientes ni un proceso independiente de inicialización. Comprobar el registro Goose y cada postcondición. Los permisos de uso y de publicación deben revisarse en los roles de cada cuenta.

Verificar la misma revisión en toda la flota antes de admitir nuevos mensajes. En una prueba privada, revisar que el pase use los textos guardados, que una corrección cancele la aceptación y que cada turno interpretado reserve una única consulta. Verificar los valores iniciales de las cuentas nuevas y comprobar el cambio de 500 a 5000 en una cuenta aislada. Confirmar la publicación, el saldo, el piloto y las pausas. No mezclar trabajadores anteriores que apliquen los valores fijos con servidores que permitan cambiarlos. Revisar los presupuestos de OpenAI antes de ampliar el uso.

## Si hay que detener el pase

Antes de migrar, conservar el servicio previo. Si ya hay escrituras, detener las tareas de salida y restringir las operaciones incompatibles. Reconciliar los objetos y envíos en Meta antes de decidir si se reanuda un trabajo. Conservar claves, autorizaciones, registros de bajas, archivos, identificadores y estados pendientes. Una restauración local no revierte una publicación externa. Priorizar una corrección que mantenga las escrituras. Una vuelta de versión, una restauración o un cambio de datos requieren autorización y un plan revisado por separado.
