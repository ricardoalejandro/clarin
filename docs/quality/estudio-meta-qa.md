# Comprobaciones para revisar la entrega

Se usó la revisión de partida `367ee36`. Las pruebas corrieron en una máquina de desarrollo con PostgreSQL 16, Redis, MinIO y Chromium desechables. Los usuarios, identificadores, teléfonos, permisos y contenidos son de prueba. La aplicación se comprobó con el servidor Go, el frontend de producción y una sesión iniciada por el formulario de Clarín en el mismo origen local. Otros recorridos interceptan HTTP y WebSocket para reproducir estados que requieren proveedores externos.

**Límite del ensayo inicial.** No se utilizaron autorizaciones comerciales reales, no hubo anuncios activos, gasto ni envío de mensajes a terceros. Las credenciales y respuestas de Meta, WhatsApp y OpenAI se simularon. Los dos vídeos de revisión sirven de ensayo. Antes de enviarlos a Meta, repetir los recorridos con una aplicación y destinatario de prueba autorizados y grabar la recepción efectiva en WhatsApp. Consultar la [guía del proveedor](../whatsapp-cloud-tech-provider.md).

## Prueba adicional con OpenAI

Se reprodujo un 502 en la prueba privada de Bots. En la imagen mínima del entorno de demostración, el cliente de Go no encontraba la autoridad certificadora. Una consulta sin credenciales al catálogo de OpenAI reprodujo el fallo de confianza y, después de instalar los certificados del entorno, completó TLS con el 401 esperado. La imagen de producción ya incluye el paquete de certificados. No se comprobó el servidor de producción.

La primera comprobación de conectividad obtuvo texto de OpenAI, pero aceptó una derivación cuando faltaba el horario. El criterio de aceptación para una pregunta informativa dentro del alcance incluye leer la respuesta en el chat, comprobar que respeta la información disponible y poder continuar la conversación.

- `tests/ai-bots.spec.ts` simula una cuenta sin líneas a 1900 y 375 px. Comprueba la respuesta, el foco, los cambios de contexto, la derivación al aceptar la oferta, el consumo y la ausencia de una invitación a elegir una línea inexistente.
- Para comprobar el comportamiento del modelo, usar `node tests/ai-bots-live-smoke.mjs` únicamente en un entorno local con una cuenta de QA sin líneas ni publicaciones, con OpenAI ya configurado. Usa las credenciales de prueba `CLARIN_QA_USER` y `CLARIN_QA_PASSWORD` del entorno y requiere autorización explícita mediante `CLARIN_BOTS_LIVE_QA=1`. Abre `http://localhost:3001` por defecto. La prueba genera cuatro consultas facturables con datos ficticios. Crea un borrador temporal, verifica un reembolso que debe derivarse, un horario ausente, el horario tras guardar datos y una repregunta sobre el sábado. Por último elimina solo el borrador creado. Nunca activa una línea.

### Configuración y modelo por asistente

- En una cuenta de pruebas sin publicaciones ni dispositivos, el ensayo local anterior admite `CLARIN_BOTS_QA_SUITE=design` para preparar y refinar el perfil sin guardarlo (dos consultas), `models` para probar el mismo ejemplo con los cuatro modelos (cuatro consultas), `detail` para contrastar instrucciones de varios pasos con Luna y Sol (dos consultas) y `replies` para los casos originales (cuatro consultas). Se requiere autorización para el gasto. Espacia los ensayos para respetar las cinco consultas privadas por minuto. Los borradores sintéticos se retiran al finalizar.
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
| [Pizarras](pizarras-diagnostico.md) | Escenas pesadas, escrituras consecutivas, copia editable y límites del servidor | Solo diagnóstico. La prueba de duplicación de una vista de Tareas incluye la revisión de acceso que exige el contrato vigente. El producto Pizarras se mantiene sin cambios. |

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

## Alcance de las pruebas del 29 de diciembre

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
- El [diagnóstico de Pizarras](pizarras-diagnostico.md) recoge las pruebas de carga y los 16 recorridos comparativos del aviso de colaboración. No se modificó el comportamiento de Pizarras.

## Cómo repetir las pruebas

- En `backend` ejecutar `go test -count=1 ./...`, `go vet ./...` y `go build ./cmd/server`. Las integraciones optativas requieren bases sintéticas locales con el sufijo que comprueba cada suite, Redis y MinIO aislados. Consultar las variables de las pruebas y de las guías de cada módulo. Nunca apuntar los escenarios destructivos a producción.
- En `frontend` ejecutar `npm run typecheck`, `npm run test:unit` y `npm run build`. La compilación también comprueba las variantes sin conexión y los artefactos de Pizarras.
- Desde la raíz, con `PLAYWRIGHT_BASE_URL` en el origen de prueba local, ejecutar las pruebas de Chromium de `tests/meta-*.spec.ts`, `tests/cloud-*.spec.ts`, `tests/ai-bots.spec.ts`, `tests/templates-studio.spec.ts`, `tests/task-board-drag.spec.ts` y `tests/task-workspace-refinement.spec.ts`. Activar `CLARIN_TEMPLATES_STUDIO_QA=1` y `CLARIN_VISUAL_REFERENCE=1` para incluir la revisión visual. No utilizar credenciales personales ni conexiones externas reales.
- Los controles de instalación y actualización se complementan con las pruebas Python de `deploy/portainer` y `deploy/validation`. Validar el manifiesto contra el commit exacto antes de preparar una publicación.

La cobertura sintética no certifica la elegibilidad de una línea, las aprobaciones o los permisos concedidos por Meta, la entrega física ni el coste de OpenAI. La descarga directa de la biblioteca pública externa de Pizarras tuvo una restricción de red en la máquina. La comprobación con el archivo público se describe en el [diagnóstico](pizarras-diagnostico.md).

## Comparación de casos fuera de los módulos renovados

Se ejecutaron 65 escenarios complementarios en Chromium contra la aplicación compilada. Pasaron 56. Para los nueve restantes se construyó `367ee36` en otra carpeta y se sirvió en otro puerto local, con las mismas dependencias y datos sintéticos. Los nueve fallaron también en la base. Se conservaron las aserciones originales que detectaron esas diferencias. Son nueve escenarios, no nueve causas independientes.

| Caso y prueba | Resultado en ambas versiones | Alcance |
| --- | --- | --- |
| [Historial QR](../../tests/chat-attention.spec.ts#L164) | La fila usada como ancla queda fuera del área visible al cargar otra página. | Se observó un desplazamiento de 22 px al volver a medir las filas virtualizadas. El sondeo no mostró pérdida de mensajes. |
| [Filtros de grupo](../../tests/groups-pins.spec.ts#L76), 320 y 375 px | El control Tipo mide 32 px de alto. El umbral táctil de la prueba es 44 px. | Dos escenarios de geometría. |
| Misma prueba, 768 y 1440 px | La cabecera mide 232 px frente al máximo esperado de 184 px. | Dos escenarios de geometría. Revisar el umbral junto al diseño actual de Chats. |
| [Acciones de una fila con pendientes](../../tests/groups-pins.spec.ts#L143) | El contador intercepta el clic dirigido al menú del grupo. | No se alcanzó la verificación posterior de recuperación del fijado. |
| [Audio y vídeo de Almacenamiento](../../tests/storage-self-service.spec.ts#L363) | El navegador recibe una ruta de contenido autenticada y la prueba exige una URL `blob:`. | Dos aserciones de transporte. No prueban por sí mismas un fallo de reproducción. |
| [Error al abrir un vídeo](../../tests/storage-self-service.spec.ts#L398) | No se encontró el aviso que espera la prueba al simular la descarga fallida. | Revisar el manejo de errores del reproductor y el contrato de la simulación. |

En Eventos la acción de fórmula se identifica como **Todas (AND)**. Se actualizó la prueba al nombre accesible existente y se añadió la comprobación de `formula_mode` en la solicitud. Pasaron tanto la variante estricta como la de auditoría. No se cambiaron las reglas del producto.

Consulta el [plan de publicación y recuperación](estudio-meta-pase.md) antes de preparar el despliegue.
