# Comprobaciones para revisar la entrega

Se usó la revisión de partida `367ee36`. Las pruebas corrieron en una máquina de desarrollo con PostgreSQL 16, Redis, MinIO y Chromium desechables. Los usuarios, identificadores, teléfonos, permisos y contenidos son de prueba. La aplicación se comprobó con el servidor Go, el frontend de producción y una sesión iniciada por el formulario de Clarín en el mismo origen local. Otros recorridos interceptan HTTP y WebSocket para reproducir estados que requieren proveedores externos.

**Límite del ensayo inicial.** No se utilizaron autorizaciones comerciales reales, no hubo anuncios activos, gasto ni envío de mensajes a terceros. Las credenciales y respuestas de Meta, WhatsApp y OpenAI se simularon. Los dos vídeos de revisión sirven de ensayo. Antes de enviarlos a Meta, repetir los recorridos con una aplicación y destinatario de prueba autorizados y grabar la recepción efectiva en WhatsApp. Consultar la [guía del proveedor](../whatsapp-cloud-tech-provider.md).

## Prueba adicional con OpenAI

Se reprodujo un 502 en la prueba privada de Bots. En la imagen mínima del entorno de demostración, el cliente de Go no encontraba la autoridad certificadora. Una consulta sin credenciales al catálogo de OpenAI reprodujo el fallo de confianza y, después de instalar los certificados del entorno, completó TLS con el 401 esperado. La imagen de producción ya incluye el paquete de certificados. No se comprobó el servidor de producción.

La primera comprobación de conectividad obtuvo texto de OpenAI, pero aceptó una derivación cuando faltaba el horario. El criterio de aceptación para una pregunta informativa dentro del alcance incluye leer la respuesta en el chat, comprobar que respeta la información disponible y poder continuar la conversación.

- `tests/ai-bots.spec.ts` simula una cuenta sin líneas a 1900 y 375 px. Comprueba la respuesta, el foco, los cambios de contexto, la derivación al aceptar la oferta, el consumo y la ausencia de una invitación a elegir una línea inexistente.
- Para comprobar el comportamiento del modelo, usar `node tests/ai-bots-live-smoke.mjs` únicamente en un entorno local con una cuenta de QA sin líneas ni publicaciones, con OpenAI ya configurado. Usa las credenciales de prueba `CLARIN_QA_USER` y `CLARIN_QA_PASSWORD` del entorno y requiere autorización explícita mediante `CLARIN_BOTS_LIVE_QA=1`. Abre `http://localhost:3001` por defecto. La prueba de respuestas utiliza hasta seis consultas facturables con datos ficticios e incluye una espera para respetar las cinco por minuto. Crea un borrador temporal, comprueba la oferta ante un reembolso, la solicitud de atención, el consentimiento, un horario ausente, ese horario tras guardar los datos y una repregunta sobre el sábado. Por último elimina solo el borrador creado. Nunca activa una línea.

### Configuración y modelo por asistente

- En una cuenta de pruebas sin publicaciones ni dispositivos, el ensayo local anterior admite `CLARIN_BOTS_QA_SUITE=design` para preparar y refinar el perfil sin guardarlo (dos consultas), `models` para probar el mismo ejemplo con los cuatro modelos (cuatro consultas), `detail` para contrastar instrucciones de varios pasos con Luna y Sol (dos consultas) y `replies` para las respuestas y el consentimiento (seis consultas). Se requiere autorización para el gasto. Espacia los ensayos para respetar las cinco consultas privadas por minuto. Los borradores sintéticos se retiran al finalizar.
- Las pruebas de navegador simulan el retorno de Dispositivos y exigen selección y confirmación explícitas. Cubren las propuestas pendientes, la corrección manual, los fallos de red, la configuración de un perfil sin nombre inicial y el reinicio de la prueba tras cambiar de modelo.
- PostgreSQL comprueba la separación de cuentas, los permisos, el cupo compartido y las revisiones de la clave. Ni diseñar un perfil ni cambiar el modelo del borrador puede publicar cambios. Una línea QR publicada debe seguir usando el perfil y el modelo que se probaron y confirmaron.

### Instrucciones y recuperación de Bots

- Con `CLARIN_BOTS_QA_SUITE=instructions`, el ensayo local con OpenAI hace dos consultas facturables con datos ficticios. Se autoriza igual que las demás pruebas privadas. Esta variante permite una línea vinculada en la cuenta de QA sin publicaciones. El navegador solo permite escrituras de autenticación y las dos solicitudes de diseño. Comprueba que una corrección conserva la identidad de la fila, una adición admite otra edición, una regla pausada sigue en pausa y una selección parcial se puede deshacer. El borrador de prueba se descarta sin guardarlo.
- En el navegador con respuestas simuladas, comprobar el filtro por fila, la revisión de cambios y el regreso al editor de 320 a 1440 px. Deshacer la primera regla guardada sobre un perfil antiguo y volver a guardar debe enviar una lista vacía. Un cliente antiguo que omite la lista debe preservar las instrucciones existentes.
- Interrumpir la activación y la lectura posterior por separado. Al volver del portal debe producirse una lectura y ninguna escritura automática. Verificar la conservación de la línea y los destinatarios editados, la revisión de un guardado confirmado por lectura y el rechazo de datos de otra cuenta. Un 403 de Clarín debe retirar el contenido privado.
- Con PostgreSQL desechable, verificar que editar el borrador no cambia la publicación, que se debe probar cada nueva revisión y que al responder solo se envía el texto de las reglas activas.

## Qué revisar

| Sección | Caso probado | Resultado que debe mantenerse |
| --- | --- | --- |
| [Estudio Meta](../estudio-meta.md) | Guardar borradores, adaptar formatos entre redes, confirmar desde otra pestaña, cancelar, renovar permisos y recuperar una solicitud con resultado incierto | Cambiar de red no publica la pieza original. Cambiar de cuenta, sesión autorizante, destino o catálogo exige volver a comprobar la autorización. Una respuesta incierta no se reenvía automáticamente. |
| Actividad → Campañas | Crear 32 borradores desde el navegador con PostgreSQL, seleccionar dos páginas, recargar y retirar uno | El resumen muestra 32 elementos aunque la primera página muestre 30. Tras retirar uno quedan 31 y el borrador conserva su contenido. La agrupación es privada y local. |
| Publicidad | Preparar los pasos de una campaña, revisar segmentación y unidades de presupuesto, consultar resultados y exportar | La creación de campaña, conjunto y anuncio exige pausa. La activación pide una segunda decisión. La vista de campañas en Clarín no ejecuta operaciones en Meta. |
| [Biblioteca](../meta-archivos.md) | Privacidad por usuario, cuenta y membresía, versión del objeto, caducidad y recuperación de cargas | Las credenciales y los enlaces temporales no se comparten entre operadores. El original se mantiene privado. |
| [Chat API](../whatsapp-cloud-envios.md) | Onboarding de coexistencia, historial, repetición de webhooks, ecos, edición, identidad privada, mensajes con archivo, baja y ventana de servicio | Las importaciones y los ecos no disparan el asistente. El hilo correcto recibe el archivo tardío. La baja vigente prevalece sobre la selección de una plantilla. |
| [Bots con IA](../bots-ia.md) | Configuración por chat, modelo por asistente, prueba privada, publicación en Solo pruebas por QR o Cloud, intervención manual y revocación | El operador puede pausar por conversación. La respuesta pendiente debe volver a validar la publicación, el destino y la autorización. Los flujos anteriores siguen accesibles. |
| Tareas | Alta rápida, borradores por lista, calendario, selección, teclado, ratón, movimiento, vista acoplada, fallos y respuestas tardías | Cambiar de lista durante una escritura no arrastra datos de otra lista. Una edición local más reciente se conserva. Se prueban también las restricciones al retirar contenedores. |
| [Plantillas](plantillas-estudio.md) | Abrir un diseño anterior, editar capas, ordenar, cambiar paleta, deshacer, exportar y guardar una copia para redes | El diseño se conserva editable. La copia para redes se revisa por separado antes de subirla. |
| [Pizarras](pizarras-diagnostico.md) | Guardado, exceso de tamaño, cuota, colaboración, importación y copia editable | Si el guardado requiere esperar, se conserva lo último editado. Revisar tanto la URL como el contenido al recargar una vista creada desde Tareas. |

### Rendimiento observado

Se midió el tiempo desde un evento de entrada hasta consultar la geometría actualizada del campo de Chat API, con 300 conversaciones sintéticas. Cada pasada tomó 30 muestras y descartó las cinco de calentamiento. Las medianas anteriores fueron 22,7 y 29,3 ms. Las posteriores fueron 3,4 y 3,5 ms. Los percentiles 90 posteriores fueron 5,9 y 4,7 ms. Estas mediciones de Chromium local se refieren al trabajo de interfaz en ese escenario. No miden la entrega por WhatsApp ni la latencia de Internet.

En Plantillas se usó el mismo método en el nombre de un documento con 300 figuras. Al crear una copia del lienzo en cada cambio de texto, las medianas eran 17,8 y 12,5 ms. Con el campo nativo y una sola entrada de historial al confirmar, se midieron 0,8 y 0,7 ms. Volver al nombre de partida cancela el cambio. La prueba comprueba que Deshacer funciona en el primer clic y que un guardado pendiente respeta la escritura posterior.

| Control | Medianas de dos pasadas (ms) | Percentiles 90 (ms) |
| --- | ---: | ---: |
| Nombre de plantilla con 300 figuras | 0,8 y 0,7 | 1,8 y 2,6 |
| Texto del carrusel | 4,5 y 2,6 | 7,8 y 5,2 |
| Formulario de anuncios | 6,9 y 3,5 | 16,6 y 12,7 |
| Perfil del asistente | 2,2 y 2,1 | 2,9 y 5,8 |
| Material de consulta del asistente | 2,9 y 2,2 | 5,6 y 5,2 |
| Prueba de conversación | 1,3 y 1,4 | 8,6 y 7,6 |
| Alta de tarea en una columna | 1,8 y 1,3 | 3,7 y 4,5 |

El ensayo genera cambios de texto entre fotogramas con otros procesos de prueba en la máquina. Los valores varían con el equipo y la carga. El intervalo termina al leer la geometría, antes de medir la presentación del fotograma. Los picos observados no permiten prometer una respuesta idéntica en cada pulsación.

## Base de datos, privacidad y recuperación

1. Instalar la versión anterior y cargar una cuenta, un contacto con exclusión de comunicaciones, un chat con mensajes y una tarea. Ejecutar las seis migraciones y repetir el comando. El registro pasa de 22 a 28 entradas y la comprobación de estado confirma los mismos identificadores y sumas que en una instalación limpia. Los datos anteriores sobreviven.
2. Introducir un conflicto de nombre en el laboratorio antes de crear el último índice. Comprobar que la transacción deja 27 migraciones registradas, sin la tabla parcial de campañas. Preservar y renombrar el objeto de prueba. Reanudar y comprobar las 28 entradas. También se probó el fallo intermedio en el esquema de permisos comerciales.
3. Verificar roles, dos cuentas de un mismo usuario y dos usuarios distintos en una cuenta. Intentar asociar actividad ajena, mezclar una revisión antigua en la selección, crear una campaña desde dos pestañas y retirar una membresía. Comprobar que el lote se revierte completo si un elemento no se puede asociar y que los permisos retirados dejan de servir.
4. Seguir el [manifiesto de entrega](../../deploy/portainer/changes/20270101-estudio-meta.json) antes de habilitar el sistema. La versión anterior desconoce los nuevos estados de envío y permisos. Conservar las escrituras y conciliar en el proveedor cualquier solicitud pendiente antes de decidir la recuperación.

## Primera ronda del 29 de diciembre

Los recuentos se solapan. Go registra casos y subcasos por separado. Las pruebas de navegador con respuestas simuladas y las de servicios locales responden a preguntas distintas. Ninguna mide el tiempo de entrega de un mensaje o de aprobación de un anuncio en Meta.

| Capa | Resultado | Qué se verificó |
| --- | --- | --- |
| Servidor Go | 3 356 pasaron en el recorrido general. Las integraciones opcionales requieren servicios aparte. | Compilación, `go vet` y una selección con el detector de carreras, con 265 casos aprobados en 7 paquetes. |
| Servicios del laboratorio | 3 720 pasaron en 11 paquetes y 8 se omitieron en esa ejecución. | En pruebas separadas se comprobaron autorización de medios, rendimiento de identificación, cuotas, almacenamiento en SQL, estados de WhatsApp y lecturas de inventario. Para Pizarras se probó el guardado con una sesión emitida por el inicio de sesión local. La petición externa a una biblioteca de Pizarras se comprobó por separado, con los límites descritos en el [diagnóstico](pizarras-diagnostico.md). |
| PostgreSQL y publicación | 116 pruebas de base de datos aprobadas. Las suites de Portainer y validación terminaron sin fallos con 5 y 2 omisiones respectivamente. | Arranque en blanco, actualización, repetición y recuperación tras fallo. Una base de ensayo con una versión preliminar de la migración fue rechazada por diferencia de huella. Se conservó aparte y se repitió en una base sintética nueva sin modificar el registro. |
| Interfaz | Pasaron 4 213 pruebas de Vitest en 574 archivos, 127 de la variante de Excalidraw y 48 controles de Node. | TypeScript sin emitir archivos, compilación de producción con las 40 páginas estáticas previstas y comprobaciones de recursos y licencias. |
| Chromium | 103 de 103 para Meta, WhatsApp Cloud, asistentes y Plantillas. 74 de 74 para Tareas. | Respuestas de proveedores simuladas. Apertura, estados vacíos y de error, permisos, teclado, gestos y tamaños aplicables entre 320 y 1440 px. |
| PostgreSQL y MinIO desde Chromium | 8 de 8 en el editor de plantillas. 23 de 23 en Contactos, Programas y Encuestas. | Imágenes privadas, marcos, filtros, exportación, reapertura y conflictos de revisión. En el traspaso de Plantillas a Meta se comprobó además que la lectura privada devolviera los mismos bytes y que la anónima quedara denegada. |
| Otras secciones | Se abrieron 23 rutas desde una sesión local autenticada. Otros 23 escenarios de administración, permisos MCP y Pizarras pasaron en Chromium. | La apertura de una ruta no acredita todos los procesos de esa sección. La comparación adicional de Chats y Almacenamiento con la versión anterior se detalla más abajo. |

### Accesibilidad y respuesta de los controles

Se ejecutaron 40 recorridos con axe-core 4.14.1 y Chromium sobre 120 capturas de estado. Se activaron las reglas automáticas WCAG 2.0 y 2.1, A y AA, incluyendo contraste. Los 40 recorridos terminaron. El informe conserva **28 avisos de etiqueta visible y nombre accesible** en Tareas, agrupados en 11 combinaciones de texto. No aparecieron otros tipos de infracción en estas capturas. Conviene verificar el uso por voz antes de considerar cerrada esa revisión.

Se consultó el árbol de accesibilidad real del navegador en los cuatro recorridos de Tareas que cubren los avisos.

| Superficie | Apariciones | Información disponible en Chromium |
| --- | ---: | --- |
| Mes compacto | 10 | En una celda «22 +2» el botón anuncia «Ver 2 elementos del 22 de agosto de 2026». |
| Responsable | 7 | Las iniciales son decorativas. El control expone el nombre de la tarea y el nombre completo de la persona. |
| Nombre de tarea | 7 | El botón anuncia «Abrir tarea» y su título. La ubicación de la segunda línea se transmite como descripción accesible. |
| Personalizar vista | 4 | La agrupación visible y la modalidad de subtareas forman parte de la descripción de «Personalizar vista». |

Las pruebas automáticas no sustituyen una sesión con lectores de pantalla, dictado y distintas tecnologías de asistencia. Se mantuvieron los nombres completos y las descripciones sin ocultar controles al analizador.

### Integridad de los flujos existentes

- Las pruebas de Contactos verifican las cinco entradas al panel, la recepción del cambio de foto por WebSocket y la cancelación de una vista previa. Se recorrieron 205 observaciones con cursores limitados y se editó y restauró la más antigua. El CSV respetó el filtro aplicado.
- En Programas se actualizó la navegación de prueba para la vista móvil vigente de Participantes y Sesiones. En escritorio se abrió la sección de encuestas. Se comprobó el detalle de la encuesta en los seis anchos, los dos tramos de 55 respuestas, la recuperación de errores, la exportación y el rechazo del borrado con historial. Al archivar y desarchivar se conservaron las referencias.
- En Tareas se confirmó la existencia del borrador antes de simular una sesión nueva y se exigió que desapareciera inmediatamente al cambiar de usuario. En el editor se cubrieron la vuelta al título de partida, el aviso de salida y el guardado de una única acción al terminar de escribir.
- El [diagnóstico de Pizarras](pizarras-diagnostico.md) diferencia los problemas iniciales de las correcciones. Incluye escenas pesadas, aviso superpuesto, duplicación y recuperación de un guardado interrumpido.

## Segunda ronda de integración

- **Persistencia de Tareas.** En entornos aislados se comprobó que el servidor primero valida los permisos y después ofrece compartir el acceso si procede. Se ensayaron una selección restaurada al cancelar, una decisión que quedó obsoleta al cambiar de versión, el rechazo de una asignación inválida y el reintento con la versión actual. La comprobación en navegador usa la API, PostgreSQL y los permisos de usuarios de prueba del laboratorio. Se releen las tareas para verificar la decisión guardada.
- **Borradores de Bots.** Atrás con una regla en edición ofrece conservar el trabajo. Al seguir editando se recupera el texto. Un rechazo de la clave en la última prueba del día conserva la pregunta y muestra el motivo aunque el contador ya haya llegado al límite.
- **Pizarras.** Se repitieron las pruebas de historial, colaboración, reconexión, invitaciones, duplicación y creación desde Tareas. Se contrastó la posición del encuadre al empezar a seguir una presentación sin movimiento. El análisis de 303 direcciones del recorrido de red y la comprobación de 101 acciones dieron resultado favorable. La prueba de carga distinguió el guardado de escenas de 1.000, 10.000 y 34.000 elementos del aviso por superar 16 MiB con 50.000. El archivo editable conservó la modificación incluso cuando no se podía enviar. Una pizarra de 67 elementos se importó en el servidor local y se volvió a exportar tras recargar. Se compararon posición, tamaño, texto y grupos.

- **Tareas y Pizarras.** Al crear una pizarra con el detalle de una tarea abierto, en una de seis repeticiones el cierre del detalle sobrescribió la dirección de la nueva vista. El historial nativo reutilizaba una marca interna de Next. Ahora las escrituras notifican al enrutador. La prueba comprueba el identificador exacto, Atrás, Adelante, recarga y una única creación. Se ejecutó ocho veces consecutivas sin perder la vista. Al cambiar de entorno se limpia el enlace a la tarea anterior. Las vistas integradas no añaden entradas con la misma dirección.
- **Selectores de Tareas.** A los 499 ms, Enter no debe asignar a la persona que figuraba antes de cambiar el texto. A los 500 ms, debe confirmar una única vez la opción vigente. Los ensayos incluyen responsable, colaborador y catálogo, composición con IME, búsqueda sin resultados y limpieza.
- **Diseños.** Las ocho composiciones se importaron por separado en el servidor de ensayo. Se comprobó la reapertura, la descarga y la igualdad de capas y campos. Se exportaron imágenes PNG y JPEG a 1.080 × 1.080, 1.080 × 1.350 y 1.080 × 1.920 px. La [evaluación de alternativas](plantillas-estudio.md) distingue los ensayos aislados de los componentes realmente distribuidos.
- **Respuestas de proveedores.** Los ensayos privados de instrucciones de Bots con OpenAI y textos ficticios no mandan mensajes a WhatsApp. La prueba automatizada del cambio entre formatos de Instagram usa dos archivos privados simulados. La imagen individual y el orden del carrusel son selecciones independientes durante la edición.

### Comprobaciones del servidor

La compilación y `go vet` pasaron. El recorrido conjunto de `go test -count=1 -p=1 ./...` con las integraciones locales habilitadas registró **4.082 pruebas y subpruebas aprobadas, 31 omitidas y cero fallos**. De las omitidas, otras ejecuciones con requisitos específicos comprobaron 29 en servicios aislados. Quedaron fuera el servidor interactivo de compatibilidad con un cliente Dot externo y el acceso HTTPS directo a la biblioteca pública de Excalidraw. La validación independiente de su contenido se describe en [Pizarras](pizarras-diagnostico.md#descarga-independiente-de-la-biblioteca-pública).

En una ejecución con compilación y análisis concurrentes, el p95 de entrega de avisos MCP superó el máximo de 500 ms y alcanzó 579 ms. Se mantuvo el umbral. Al repetir cinco veces cada variante con 20 muestras por ejecución sin compilaciones concurrentes, los diez p95 estuvieron entre 54,6 y 132,7 ms. Las dos variantes también pasaron dentro del recorrido completo. Se mide desde la creación del mensaje hasta el inicio de HTTP en el laboratorio, sin incluir la entrega final del proveedor.

La medición independiente de identificación de contactos usó 100.000 registros sintéticos. El p95 fue de 1,5 ms para un teléfono con prefijo y separadores, 393 ms para la búsqueda por dígitos sin prefijo explícito, 467 ms para un fragmento de cuatro cifras y 571 ms para un nombre compuesto. Una búsqueda de estrés con 99.999 coincidencias tardó 1,11 s. Son mediciones del repositorio sin interfaz ni red. Los valores dependen de la carga y pueden variar en producción.

### Comprobaciones de la interfaz

Cada grupo se ejecutó por separado. Una misma función puede figurar en varios grupos.

| Grupo | Evidencia |
| --- | --- |
| Pruebas de interfaz | Pasaron 4.525 comprobaciones de Vitest en 589 archivos, 127 de la variante de Excalidraw y 48 de los scripts del proyecto. En una ejecución anterior, la primera descarga de un lote tardó más que el sondeo de la prueba. Ahora se espera la confirmación de la operación y se comprueban el orden de los ficheros y el CRC del ZIP con tres y con 49 destinatarios. Las 25 comprobaciones de generación se repitieron tres veces antes de ejecutar de nuevo el conjunto completo. |
| Compilación | Se comprobaron los tipos de la aplicación y los recorridos modificados. El servidor local respondió con el identificador de compilación previsto. Los CSS, scripts y archivos de fuentes incluidos en la carga inicial se compararon byte a byte con la salida de Next. |
| Bots y Plantillas | Pasaron 65 recorridos en Chromium. Se comprobó qué cambia en cada instrucción, cómo se deshace y qué se conserva al interrumpir la sesión. En el estudio se probaron edición, guardado, cancelación, paletas, teclado, tamaños y descargas. |
| Intercambio de diseños | Un usuario con el único permiso de Plantillas descargó, importó y abrió una copia de cada diseño de la galería. El resultado coincidió con el archivo importado. Por separado se importaron los ocho ejemplos entregados, con sus 186 capas. En la primera ejecución se alcanzó el límite de acceso de la cuenta de pruebas. Se conservó ese límite y se repitió con el usuario de diseño desde el formulario de acceso, cerrando el aviso de novedades. |
| Pizarras | Pasaron 57 recorridos en Chromium. Dos casos exclusivos de Firefox se ejecutaron en ese motor. Se comprobaron por separado cuatro escenarios de rendimiento y exceso de tamaño. |
| Chats y accesos | Pasaron 83 recorridos de historial QR, grupos, mensajes fijados, sesiones, almacenamiento, participación en eventos y mensajería MCP. |
| Firefox | Pasaron 23 casos, incluidos cuatro de Chats, quince de edición y dibujo y cuatro de recuperación. |
| Chat API, Estudio Meta y Tareas | 158 recorridos en Chromium con datos de prueba. Se comprobó el cambio de cuenta, la autorización, el estado en pausa de los anuncios, los adjuntos, la agenda, las acciones de teclado y el movimiento de tarjetas. |
| Compatibilidad | 18 comprobaciones de administración, geometría de texto, edición y exportación con Fabric, formularios y encuestas. El ensayo de PDF contrasta dimensiones físicas y píxeles. |
| Trabajo con datos persistentes | 10 recorridos de Plantillas y Pizarras con servidor, base y almacenamiento de laboratorio. Dos ejecuciones de asignación de colaboradores. Se guardaron copias privadas de las tres imágenes, se recargaron los datos y se contrastó su contenido. |
| Trabajo sin conexión | Diez escenarios del entorno sin conexión v5 con los artefactos de la aplicación. Los cuatro casos de recuperación se repitieron cuatro veces en Chromium y una en Firefox. |

#### Comprobación del entorno privado

- Se comprobó el servidor de la versión 1.0.82 desde su contenedor y desde el proxy. Respondieron PostgreSQL, Redis y MinIO. Estaban disponibles FFmpeg y FFprobe. Se verificaron las seis migraciones, el rechazo de MCP sin autorización y el estado de los servicios. La línea QR volvió a figurar conectada tras reiniciar el servidor. No se activó ningún asistente.
- La comprobación con sesión real abrió Bots, Plantillas, Pizarras, Estudio Meta, Tareas, Chat API y la configuración de WhatsApp. Volvió a Bots y cerró únicamente la sesión de comprobación. En el primer recorrido se observaron 90 respuestas HTTP 200 de la API. Tras el ajuste de Eros se repitió a 1440 px y con emulación táctil de 375 px, con 89 y 91 respuestas correctas, respectivamente. Ninguna de las tres ejecuciones registró fallos de página ni errores HTTP durante la sesión. En la vista móvil se exigió la respuesta JSON del módulo correspondiente y se comprobó que el ancho del documento no excediera el de la pantalla. Después de cerrar la sesión, el servidor rechazó el acceso privado. Se bloquearon las conexiones externas del navegador de prueba.
- Se contrastaron las 37 rutas de la revisión y los 125 recursos iniciales con la compilación. Además, se volvió a solicitar cada uno de los 125 recursos de la revisión anterior para verificar su disponibilidad tras el cambio. En el entorno desplegado se repitieron cuatro recorridos de recuperación del acceso y 18 de Chats, campañas, Coexistencia, Tareas y Pizarras. Las acciones de edición y envío de estos recorridos usan datos locales simulados.
- Se alcanzaron por HTTPS los servidores de OpenAI, Graph y Ads MCP sin credenciales. Esta comprobación verifica el transporte. La aplicación comercial de Meta no estaba configurada en el entorno privado. La sincronización de Coexistencia requiere el secreto de la aplicación y no se ejecutó con una línea comercial. Las comprobaciones de conexión, historial y archivos usaron el laboratorio.

#### Inicio de sesión y actualización

La vista de acceso puede cerrar un registro antiguo si el navegador ya no tiene copia utilizable. En una primera prueba el registro desaparecía antes de poder comprobar su recuperación. Ahora se prepara en un documento vacío del origen de ensayo. Al abrir Clarín se comprueba que la primera navegación use el servicio local. Si este rechaza una lectura mientras se retira, debe ser un 503 con la marca local de v5, seguido de la respuesta JSON 200 de Clarín. En la segunda recarga se exige el 200 sin rechazo previo.

Se comprobó el aviso de inactividad vigente y se provocó dos veces el fallo de carga de un archivo. La prueba identifica la recarga por el documento nuevo. Tras el segundo fallo debe verse el botón **Reintentar**, que vuelve al acceso y retira la marca de recuperación. El laboratorio local comprueba la configuración real con Turnstile desactivado. La prueba conserva el requisito de cargar Turnstile para entornos públicos.

#### Teclado y lectura

Se ejecutó axe-core 4.14.1 con las reglas de WCAG 2.0 y 2.1 A y AA sobre 104 estados de Bots y Plantillas, de 320 a 1900 px de ancho. La segunda ejecución no informó infracciones automáticas. Algunas combinaciones de fondos y atributos requieren valoración manual. Las comprobaciones automáticas no certifican la accesibilidad de toda la aplicación.

En el lienzo de Plantillas, la vista acoplada de Eros tenía dos etiquetas sin una función accesible. Ahora el panel se identifica como región, los modos forman un grupo y solo uno se anuncia como seleccionado. En la versión anterior la prueba obtuvo cero controles seleccionados. En la corregida se verificó la selección al acoplar y que el lienzo mantuviese el zoom al variar el espacio disponible. Los cinco casos de acoplamiento y navegación relacionados con Plantillas, Chat API, Tareas y Pizarras pasaron en Chromium.

En Plantillas se encontraron dos diferencias entre la etiqueta visible y el nombre que comunica el navegador. En el selector de fuente se verificó además que, con una búsqueda sin terminar, se podía elegir una de las opciones anteriores. La prueba reproduce el problema con un clic y con Enter, separa los instantes de 499 y 500 ms y comprueba que Escape cierra la búsqueda sin aplicar cambios. En Bots se revisaron el botón de la clave de OpenAI, el texto y estado de cada regla y el desplazamiento por teclado en la conversación privada.

## Cómo repetir las pruebas

- En `backend` ejecutar `go test -count=1 ./...`, `go vet ./...` y `go build ./cmd/server`. Las integraciones optativas requieren bases sintéticas locales con el sufijo que comprueba cada suite, Redis y MinIO aislados. Consultar las variables de las pruebas y de las guías de cada módulo. Nunca apuntar los escenarios destructivos a producción.
- En `frontend` ejecutar `npm run typecheck`, `npm run test:unit` y `npm run build`. La compilación también comprueba las variantes sin conexión y los artefactos de Pizarras.
- Desde la raíz, con `PLAYWRIGHT_BASE_URL` en el origen de prueba local, ejecutar las pruebas de Chromium de `tests/meta-*.spec.ts`, `tests/cloud-*.spec.ts`, `tests/ai-bots.spec.ts`, `tests/templates-studio.spec.ts`, `tests/task-board-drag.spec.ts` y `tests/task-workspace-refinement.spec.ts`. Activar `CLARIN_TEMPLATES_STUDIO_QA=1` y `CLARIN_VISUAL_REFERENCE=1` para incluir la revisión visual. No utilizar credenciales personales ni conexiones externas reales.
- Para comprobar la recuperación, usar un origen completo del laboratorio con el frontend y la API de la misma versión. Habilitar los service workers en el contexto de prueba, fijar `CLARIN_E2E_BASE_URL` al origen local y ejecutar `tests/pwa-runtime-recovery.spec.ts`. Para `tests/offline-v5-shell.spec.ts` se necesitan los artefactos de `npm run build`.
- Para verificar las asignaciones de Tareas con tres usuarios del laboratorio, activar `CLARIN_TASKS_LOCAL_QA=1` para `tests/tasks-collaborator-live.spec.ts`. El escenario requiere el manifiesto local sintético de Almacenamiento y comprueba los códigos 422, 409, 409 y 200, la lectura posterior y la ausencia de duplicados. Al terminar, se completa la tarea creada y se archiva su entorno de prueba.
- Los controles de instalación y actualización se complementan con las pruebas Python de `deploy/portainer` y `deploy/validation`. Validar el manifiesto contra el commit exacto antes de preparar una publicación.

La cobertura sintética no certifica la elegibilidad de una línea, las aprobaciones o los permisos concedidos por Meta, la entrega física ni el coste de OpenAI. La descarga directa de la biblioteca pública externa de Pizarras tuvo una restricción de red en la máquina. La comprobación con el archivo público se describe en el [diagnóstico](pizarras-diagnostico.md).

## Comprobación adicional de Chats y Almacenamiento

En la primera ronda pasaron 56 de 65 escenarios complementarios en Chromium. Los otros nueve también fallaron al compilar por separado la base `367ee36` con las mismas dependencias y datos sintéticos. La segunda ronda separó las diferencias de simulación de un problema real de posición de lectura.

| Recorrido | Hallazgo | Comprobación |
| --- | --- | --- |
| [Historial QR](../../tests/chat-attention.spec.ts) | La fecha se desplaza a la página anterior y la burbuja se mueve 38 px. Al medir filas virtuales, en la tercera carga la burbuja podía quedar por encima de la zona visible. | Se mantiene la posición de la burbuja aunque desaparezca la fecha de su fila. En las transiciones de 50 a 100, 150 y 200 mensajes, se exige que la burbuja siga montada en cada fotograma de la restauración y que su posición cambie como máximo 1 px. Se comprueban el borrador, los cambios de chat y las alturas variables. |
| [Filtros y participantes](../../tests/groups-pins.spec.ts) | Reducir el ancho de un navegador de escritorio mantiene el puntero del ratón. El simulador omitía la revisión de identidad y el orden de participantes, lo que generaba avisos adicionales. | En 320 y 375 px se simula el tacto y se conserva el mínimo de 44 px. En 768 y 1440 px se mantiene el máximo de 184 px en la cabecera sin avisos. Un 503 de recuperación se comprueba aparte con la advertencia visible y los filtros accesibles. |
| [Fijados de grupo](../../tests/groups-pins.spec.ts) | En escritorio el menú se muestra al pasar el puntero por la fila o enfocarla. | Se utiliza el gesto real y se mantiene pendiente el primer intento. Una actualización entrante antes del error debe conservar su texto y el contador al deshacer el fijado. Después se confirma el segundo intento. |
| [Audio y vídeo](../../tests/storage-self-service.spec.ts) | La prueba antigua exigía una URL de objeto local. El reproductor actual comprueba acceso con HEAD y solicita contenido autenticado desde el mismo origen. | Se verifica el objeto elegido, el orden HEAD y GET, la lectura por rangos cuando se solicita y el avance del tiempo de reproducción. Al cerrar, el contenido desaparece. |
| [Recuperación de archivos](../../tests/storage-self-service.spec.ts) | Una verificación HEAD no transporta el cuerpo JSON de una descarga. | Se distingue el fallo de acceso, que impide el GET, del fallo de decodificación y del error de descarga de una imagen. Se comprueba el reintento y la reproducción posterior. |

En Eventos la acción de fórmula se identifica como **Todas (AND)**. La prueba comprueba tanto el nombre accesible como `formula_mode` en la solicitud. Se conservaron las reglas del producto.

Consulta el [plan de publicación y recuperación](estudio-meta-pase.md) antes de preparar el despliegue.
