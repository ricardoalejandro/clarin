# Pizarras · guardado bajo carga

## Cambios verificados en la versión candidata

Las mediciones iniciales de la revisión `367ee36` se conservan más abajo para reproducir los fallos. El origen exacto del incidente descrito por el usuario sigue sin conocerse. Las pruebas usan pizarras sintéticas y servicios aislados.

| Situación | Qué hace Clarín | Prueba |
| --- | --- | --- |
| Cambio de texto, trazo o conjunto de elementos voluminoso | Mide el JSON en UTF-8, incluidos los escapes del servidor y la envoltura del invitado. Si el cambio supera 1 MiB o 2.000 elementos, elige la escena completa con la secuencia esperada cuando cabe. | [Límites y transporte](../../frontend/src/lib/whiteboardsSave.test.ts), [dos ediciones y recarga](../../tests/whiteboards-save-races.spec.ts) |
| Rechazo confirmado | Tras la corrección prepara una operación nueva con la edición actual. Si faltan recursos, usa los identificadores del rechazo para volver a subir solo los necesarios. | [Intercalaciones de invitado](../../frontend/src/components/whiteboards/GuestWhiteboardSave.test.tsx) |
| Resultado incierto, ACK que necesita sincronización o nueva base | Conserva la operación original, su secuencia y su contenido. Una respuesta abreviada que requiere la escena se resuelve mediante la petición HTTP idempotente antes de dar por confirmado el guardado. Las ediciones posteriores quedan pendientes. | [Confirmaciones](../../frontend/src/lib/whiteboardsSave.test.ts), [colaboración y reconexión](../../tests/whiteboards-isolation.spec.ts) |
| Frecuencia limitada | La respuesta 429 incluye una espera. La edición sigue disponible y al vencer el plazo se agrupan los cambios pendientes. Después de tres denegaciones se necesita un reintento explícito. Una importación conserva la intención de sustituir la página, incluidos los datos de extensión. | [Espera y reanudación](../../frontend/src/hooks/useWhiteboardSaveCooldown.ts), [importación](../../tests/whiteboards-isolation.spec.ts) |
| Exceso del tamaño total | Se mantienen los límites de 16 MiB y 50.000 elementos. El cliente avisa cuando puede anticipar el exceso. El servidor rechaza con 413 los excesos de tamaño comprobados en escritura. El editor conserva el trabajo y ofrece una copia editable si se permite. | [Representación guardada](../../backend/internal/whiteboard/scene.go) |
| PostgreSQL amplía el JSONB | Antes de confirmar, se comprueba el resultado de la propia escritura. Si los espacios adicionales sobrepasan el límite se comprueba el contenido compacto. Si la expansión numérica sigue superando el máximo, se revierte la transacción. Se preservan números grandes sin convertirlos en valores de coma flotante. La duplicación compara representaciones equivalentes en Pizarras y Work. | [Pruebas con PostgreSQL y MinIO](../../backend/internal/api/whiteboard_scene_limits_integration_test.go) |
| Aviso durante un gesto | La franja se superpone sin desplazar el lienzo y permite seguir dibujando. En Chromium se mantuvo la altura prevista del gesto de 80 px a 390 y 1.440 px de ancho. | [Geometría durante el trazo](../../tests/whiteboards-save-races.spec.ts) |
| Segunda modificación de la misma figura | La referencia del último guardado se conserva separada de los objetos mutables del editor. Se comparan los valores persistidos al volver a abrir y al exportar. | [Prueba en navegador con servidor real](../../tests/whiteboards-local-live.spec.ts) |

El diagnóstico bajo `clarin.whiteboard.save` se consulta desde las medidas de rendimiento de la propia página. El registro está acotado. Incluye el transporte, el resultado, duraciones y contadores. Omite escenas, texto, enlaces, personas, credenciales e identificadores de operaciones.

### Cómo repetir la verificación de la versión candidata

1. Iniciar una instancia desechable con PostgreSQL, Redis, MinIO, API Go y la aplicación web. Reservar la cuenta sintética del arnés de almacenamiento. El acceso normal usa el formulario de Clarín y una sesión sin materiales de autenticación en el informe.
2. Ejecutar `TestWhiteboardSceneRouterPersistsAndReloadsRepresentativeElements` con las pruebas de Pizarras y de almacenamiento habilitadas. Incluye tamaño exacto, un byte adicional, edición posterior, duplicación y reversión atómica ante expansión numérica. Para el recorrido de la API desplegada, `TestWhiteboardDeployedRuntimePersistsControlledScene` exige bucle local y usuario sintético de la cuenta indicada.
3. Para el recorrido de navegador real, exponer el laboratorio en `http://127.0.0.1:13001`, establecer `PLAYWRIGHT_BASE_URL`, `CLARIN_STORAGE_UI_QA_MANIFEST` y `CLARIN_WHITEBOARDS_LOCAL_QA=1`, y ejecutar `tests/whiteboards-local-live.spec.ts`. Se crea una pizarra de prueba y se retira al finalizar.
4. En el servidor web local con API simulada, ejecutar las pruebas de aislamiento, historial, guardados y Work. Para las cargas usar `CLARIN_WHITEBOARD_PERF=1` y [el perfil de prueba](../../tests/whiteboards-editor-performance.spec.ts).

En una muestra de Chromium 156 a 1.440 × 900 con el editor de invitado y transporte simulado, las escenas de 1.000, 10.000 y 34.000 rectángulos produjeron una escritura por gesto y una exportación completa. En la muestra de 50.000 la escena ocupaba 21.078.345 bytes. Se mostró el aviso de tamaño, se evitó el envío y la copia local conservó los 50.000 elementos. La cantidad que cabe depende de los datos de cada objeto. No hay garantía de guardado de cualquier escena de 50.000 elementos. Bajo carga se observan pausas perceptibles.

### Origen y dependencias

El motor y el archivo de dependencias de la aplicación permanecen iguales a los de la revisión de partida. Se verificó la distribución `0.18.1-clarin.9` contra [su referencia de suministro](../../frontend/third_party/excalidraw/supply-chain-2026-11-17.json). El inventario del motor tiene 248 componentes. Se conservan el formato y los avisos legales. Las comprobaciones incluyen la distribución local, un recorrido de red con WebSocket y la ventana de enlace explícito simulada en el dominio reservado `whiteboard-link.invalid`.

### Primera vista compartida durante una presentación

Una repetición con tres sesiones de Chromium mostró un seguidor en el contador del presentador y ningún envío de encuadre. El editor puede diferir la actualización de la lista de seguidores y el primer fotograma todavía podía encontrarla vacía. En un lienzo inmóvil no había un segundo desplazamiento para disparar el envío.

La sesión ahora registra cada seguimiento al recibirlo y envía el encuadre actual por el canal que ya limita la frecuencia. El cambio de cámara sigue fuera del historial de dibujo. La salida de la sala, la desconexión y el fin de la presentación retiran los seguimientos correspondientes. El protocolo permite distinguir a quienes ya seguían por avatar antes de la presentación. Durante la presentación tanto el avatar como la invitación generan el mismo evento de seguimiento.

La [prueba de varias sesiones](../../tests/whiteboards-isolation.spec.ts) exige un envío nuevo al seguir por avatar, otro al aceptar la invitación y otro al aceptar como invitada que llegó más tarde. La [prueba del controlador](../../frontend/src/components/whiteboards/useWhiteboardPresentation.test.tsx) simula un editor que devuelve un estado atrasado al registrar dos seguidores consecutivos.

## Diagnóstico original · antes de la corrección

**Se reprodujeron dos fallos de guardado.** Un cambio voluminoso quedaba atascado al reintentar y una pizarra grande recién guardada podía rechazar el cambio siguiente por la expansión del JSON en PostgreSQL. Ambos casos producían HTTP 400 con `invalid_whiteboard_payload`. La frecuencia de guardado de invitados podía activar un límite previsto de HTTP 429.

**Si el editor avisa de un fallo**, mantener abierta la pestaña y guardar una copia editable antes de recargar. En el editor de miembros se encuentra en «Exportar editable». La vista compartida ofrece «Exportar copia editable» cuando el enlace lo permite. La exportación de prueba conservó una edición posterior al rechazo. La copia local no confirma que el servidor haya recibido los cambios ni garantiza que una escena demasiado grande se pueda volver a importar.

## 1. El reintento vuelve a enviar el cambio que ya fue rechazado

En Chromium se seleccionaron todos los objetos de una pizarra compartida, se movieron un píxel a la derecha y se esperó al autoguardado. Al recibir «Datos de pizarra inválidos» se movieron otro píxel, se esperaron 2,6 segundos y se exportó una copia editable. Finalmente se pulsó «Reintentar guardado».

| Escena sintética | Bytes del cambio | Bytes de la escena | Primer envío | Copia local tras el segundo gesto | Reintento |
| --- | ---: | ---: | --- | --- | --- |
| 1.600 notas de 80 caracteres | 1.186.575 | 1.186.635 | `x = 401` | `x = 402` | `x = 401` |
| 48 trazos de 480 puntos con presión | 1.193.659 | 1.193.719 | `x = 401` | `x = 402` | `x = 401` |

En los dos casos la coordenada inicial del primer objeto era 400. No hubo otro autoguardado después del segundo gesto. El reintento manual envió un cuerpo idéntico, incluido el identificador de operación. La prueba de navegador reprodujo el rechazo mediante transporte simulado. Después se reprodujeron las solicitudes capturadas de ambas escenas en la ruta real de invitado con sesiones sintéticas válidas, PostgreSQL y MinIO. Los dos intentos de `PATCH` por escena dieron 400. En cada caso se probó la escena del primer envío con `PUT` y una nueva operación. La respuesta fue 200 y PostgreSQL confirmó `x = 401` en la secuencia 1. Este último paso fue una comprobación del diagnóstico y no ocurre automáticamente en la interfaz.

Se contrastó la ruta de miembro con el mismo tipo de documento, generado con las funciones del frontend antes de pasar por el editor. Los metadatos de edición explican que los tamaños difieran de los del navegador.

| Notas cambiadas a la vez | Bytes del cambio | Resultado de `PATCH` | Resultado de `PUT` |
| ---: | ---: | --- | --- |
| 1.000 | 724.070 | 200 | Sin probar |
| 1.300 | 942.389 | 200 | Sin probar |
| 1.600 | 1.160.708 | 400 | 200 |
| 1.800 | 1.306.254 | 400 | 200 |
| 2.000 | 1.451.800 | 400 | 200 |
| 2.001 | Se eligió escena completa | Sin enviar | 200 |

El [plan de escritura](../../frontend/src/lib/whiteboards.ts#L915) elige `PATCH` si cambian de 1 a 2.000 elementos. El [cliente de colaboración](../../frontend/src/lib/whiteboardsApi.ts#L1043) devuelve el control a HTTP si el mensaje supera 900.000 bytes. El [método HTTP](../../frontend/src/lib/whiteboards.ts#L1097) continúa siendo `PATCH`. La API de [miembros](../../backend/internal/api/whiteboard_handler.go#L807) y la de [invitados](../../backend/internal/api/whiteboard_share_handler.go#L339) aplican un [límite de 1 MiB](../../backend/internal/service/whiteboard_service.go#L473) al cambio serializado con secuencia y estado. Este límite es independiente de los 16 MiB de la escena.

El [cliente considera terminal un 400](../../frontend/src/lib/whiteboards.ts#L36). Tanto el [editor de miembros](../../frontend/src/components/whiteboards/WhiteboardEditor.tsx#L1913) como el [de invitados](../../frontend/src/components/whiteboards/GuestWhiteboardEditor.tsx#L495) conservan la operación pendiente. Esto protege la idempotencia si se pierde una confirmación, pero impide recuperar este rechazo definitivo al volver a pulsar Guardar.

## 2. La representación de PostgreSQL puede superar el límite después de guardar

Se generaron rectángulos mediante `elementsFor` del [perfil de rendimiento](../../tests/whiteboards-editor-performance.spec.ts#L10). A cada escena se le aplicó el guardado completo por la ruta de miembro. Después se leyó a través del repositorio y se movió un único rectángulo de `x = 400` a `x = 401` incrementando su versión.

| Rectángulos | JSON compacto, bytes | JSON recuperado, bytes | Guardar todo | Mover un objeto |
| ---: | ---: | ---: | --- | --- |
| 10.000 | 4.181.402 | 4.701.413 | 200 | 200 |
| 34.000 | 14.314.622 | 16.082.633 | 200 | 200 |
| 36.000 | 15.160.082 | 17.032.093 | 200 | 400 |
| 38.000 | 16.005.542 | 17.981.553 | 200 | 400 |
| 50.000 | 21.078.302 | Sin persistir | 400 | No procede |

El [repositorio](../../backend/internal/repository/whiteboard_scene_repository.go#L110) lee `scene_json` de PostgreSQL como JSONB. Los bytes recuperados aquí miden su representación textual, no el espacio físico ocupado en disco. Al compactar esa representación con `json.Compact`, sin eliminar ningún campo, su longitud volvió a coincidir con la columna de JSON compacto.

[MaterializeScenePatch](../../backend/internal/whiteboard/scene.go#L19) compara los bytes recibidos con 16.777.216 antes de interpretar los elementos. En las escenas de 36.000 y 38.000 rechazó la lectura original y aceptó el mismo cambio sobre los bytes compactados. Comparten esa función las rutas de [miembros](../../backend/internal/api/whiteboard_handler.go#L860), [invitados](../../backend/internal/api/whiteboard_share_handler.go#L393) y [WebSocket](../../backend/internal/api/whiteboard_ws.go#L860). La reproducción HTTP de esta tabla usó la primera ruta.

Los recuentos son ejemplos de esta geometría. Los caracteres, los puntos de un trazo y otros metadatos cambian el umbral. En la última fila la escena compacta ya excede el máximo y su rechazo es el esperado. El formato admite hasta 50.000 elementos sujetos también al límite de bytes.


## 3. Una sucesión de cambios pequeños puede activar HTTP 429 en enlaces compartidos

La [protección de la ruta de invitados](../../backend/internal/api/whiteboard_security_limits.go#L87) mide el cuerpo HTTP completo. El cliente incluye la escena junto al cambio cuando recurre a REST. Para `PATCH` el máximo por sesión y minuto es de 60 solicitudes hasta 1 MiB, 20 hasta 4 MiB y 6 por encima de 4 MiB. Hay límites adicionales por enlace e IP. `PUT` tiene un presupuesto separado de seis por sesión y minuto. Estas son protecciones previstas.

En una sesión nueva con 12.000 rectángulos, mover un objeto produjo un cambio de 473 bytes en una solicitud de 5.025.506 bytes. Se aceptaron seis movimientos consecutivos y el séptimo recibió 429 sin cabecera `Retry-After`. Con 34.000 rectángulos se observó el mismo límite al séptimo intento y cada solicitud ocupó 14.315.266 bytes. Este escenario requiere el transporte HTTP de invitado, por ejemplo durante una interrupción de la colaboración en tiempo real. No se debe generalizar a todos los usuarios.

El [cliente de invitados](../../frontend/src/components/whiteboards/GuestWhiteboardEditor.tsx#L585) clasifica el 429 como transitorio y usa [dos esperas de 1 y 2,5 segundos](../../frontend/src/lib/whiteboards.ts#L36). Puede agotar los tres intentos antes de que acabe la ventana de un minuto. Esta consecuencia se deduce del código. La respuesta 429 sí se observó en la prueba.

## 4. Un aviso durante el trazo puede cambiar la figura de un invitado

Si aparece una franja de aviso mientras el puntero está presionado, conviene revisar la última figura antes de continuar. En la vista compartida, [el mensaje de estado ocupa una fila antes del editor](../../frontend/src/components/whiteboards/GuestWhiteboardEditor.tsx#L993). En la [vista de miembros](../../frontend/src/components/whiteboards/WhiteboardEditor.tsx#L3039) el aviso se superpone y conserva el origen del lienzo.

Se ejecutaron ocho escenarios dos veces cada uno (16 recorridos) con la interfaz compilada en Chromium a 1440 × 900, zoom al 100 %, un lienzo sin objetos y transporte simulado. Con la cabecera estabilizada se arrastró la herramienta de rectángulo 130 píxeles hacia la derecha y 80 hacia abajo. El simulador emitió por WebSocket un aviso `rate_limited` para `cursor.update`. El aviso de colaboración y el límite HTTP de guardado son mecanismos distintos.

| Momento del aviso | Invitado, figura guardada | Miembro, figura guardada |
| --- | ---: | ---: |
| Sin aviso | 130 × 80 | 130 × 80 |
| Antes de pulsar | 130 × 80 | 130 × 80 |
| A mitad del trazo | **130 × 27** | 130 × 80 |
| Después de soltar | 130 × 80 | 130 × 80 |

El contenedor del invitado descendió 53 px a mitad del gesto. La diferencia de altura se encontró en el objeto enviado a guardar. La misma instancia del lienzo siguió montada, el primer objeto conservó su ID y se pudo añadir un segundo. En otras pruebas durante la apertura, una variación de la cabecera de −33 px coincidió con una figura de 113 px de alto. Las dimensiones dependen del ancho y del texto del aviso.

Para reproducirlo, usar las utilidades de [aislamiento de Pizarras](../../tests/whiteboards-isolation.spec.ts), con una sesión editable, y esperar la sincronización inicial. Interrumpir la entrega de sincronizaciones con `pauseSyncFor`. Tras mover el puntero 65 × 40, llamar a `rateLimitFor`, esperar a que aparezca el aviso y terminar el recorrido sin soltar antes el botón. Comparar la posición del editor antes y después, y la geometría recibida por el transporte. Reanudar la sincronización y dibujar de nuevo. Repetir sin aviso y en ambos editores.

Una ejecución concurrente de la [prueba unitaria de invitado](../../frontend/src/components/whiteboards/GuestWhiteboardSave.test.tsx#L221) observó una lista vacía en el componente simulado tras un aviso. La misma suite pasó cinco veces por separado. El navegador reprodujo el cambio de geometría, sin evidencia de borrado de la escena por ese aviso.

## Verificación inicial y límites

Se trabajó sobre el código de Pizarras de `367ee36` con [Excalidraw `0.18.1-clarin.9`](../../frontend/vendor/excalidraw-clarin/UPSTREAM.md), basado en [v0.18.1, a2ec288](https://github.com/excalidraw/excalidraw/commit/a2ec2889babf7d2295469c6d90ebe77fae57df84), [MIT](../../frontend/vendor/excalidraw-clarin/LICENSE). El paquete instalado es un enlace local al árbol Git `75eadba4e8626e318c97a189d74e24730bae878e` del proveedor, con [adaptaciones de Clarín](../../frontend/vendor/excalidraw-clarin/PATCHES.md) de tipografía, presión, trazos y exportación. Se mantuvo el formato `excalidraw` versión 2 y no se modificaron el motor, sus dependencias ni sus licencias.

| Prueba | Resultado observado |
| --- | --- |
| Compatibilidad | 4 de 4 archivos en la comprobación estructural y en la del adaptador. 5 pruebas del ciclo de formato con el paquete instalado. 60 casos de conciliación, incluidos 54 de origen, 14 claves exactas y 6 rechazos. |
| Vitest y Go | 361 pruebas frontend en 49 archivos. 62 del núcleo Go. Otra selección de 43 en cuatro paquetes Go incluyó cuatro escenarios Redis entre instancias. Las selecciones se solapan. |
| API con PostgreSQL 16 y MinIO temporales | Pasó el [recorrido de persistencia](../../backend/internal/api/whiteboard_scene_integration_test.go), incluida la recuperación de imágenes, borrado y deshacer, operación repetida, cambio concurrente, rechazo sin escritura parcial y aislamiento entre cuentas. |
| Chromium con transporte simulado | Pasaron dos recorridos de [historial](../../tests/whiteboards-history-controller.spec.ts), cuatro de [guardado](../../tests/whiteboards-save-races.spec.ts) y tres de [colaboración](../../tests/whiteboards-isolation.spec.ts). Incluyen ráfagas de una y dos sesiones con 5 y 9 objetos, reapertura, carga de imagen fallida, desconexión, confirmación perdida, revocación, conservación de herramienta y zoom, y recuperación tras límite de sincronizaciones. |
| Recursos del editor | Las comprobaciones del proyecto pasaron sobre 69 archivos de distribución, 155 direcciones trazadas y 99 acciones de dos vistas. En ese recorrido no se observaron destinos externos no permitidos. |

El [perfil de navegador](../../tests/whiteboards-editor-performance.spec.ts) abrió, desplazó un rectángulo y exportó los 1.000, 10.000 y 50.000 elementos iniciales. Hubo un solo envío por gesto. Los tiempos entre la edición y la confirmación simulada fueron 2,23 s, 4,28 s y 11,40 s. Las tareas más largas de cada recorrido duraron 1,06 s, 1,44 s y 4,93 s. En la prueba de 50.000, la API simulada aceptó una escena que la API real rechaza por tamaño. El perfil mide el trabajo del navegador y no acredita persistencia real.

Se tomó una muestra por tamaño en Chromium 156 sobre Linux, 1440 × 900, Next en desarrollo y máquina compartida. Son indicios de bloqueo perceptible bajo carga y no una estimación de latencia en producción. Se registró un aviso de React por variables de tamaño del área visible aplicadas antes de la hidratación y un aviso de mapas de fuentes del paquete de desarrollo. No aparecieron excepciones de página en los tres perfiles. No se inspeccionaron sesiones, registros ni tráfico de producción.

### Repetición en entorno aislado

Las comprobaciones de formato y del núcleo no necesitan datos de una cuenta.

```sh
npm --prefix frontend run verify:whiteboards:fixtures
npm --prefix frontend run test:whiteboards:compat
node .codex/skills/clarin-excalidraw-development/scripts/verify-reconcile-goldens.mjs
(cd frontend && npx vitest run --maxWorkers=2 src/lib/whiteboard src/components/whiteboards src/components/offline-v3/OfflineWhiteboardsView.test.tsx)
(cd backend && go test -mod=readonly -count=1 ./internal/whiteboard)
```

Para los casos de volumen se usó un arnés temporal fuera del repositorio con `go test -overlay`. Se partió de la preparación de la prueba de persistencia, en una base descartable exclusiva y un prefijo de almacenamiento único. Se registraron `GET`, `PATCH` y `PUT` de miembros y las rutas de invitados con su comprobación de cuota. Se emplearon el límite de 64 MiB de Fiber y el contador de solicitudes en memoria. Las comprobaciones de Redis usaron un servicio local separado. Se retiraron la base y los objetos de prueba al terminar.

Para repetir los casos principales se puede reutilizar `elementsFor` del perfil, con `buildWhiteboardSceneWritePlan` y `buildWhiteboardSavePayload`. En los textos se repitió el mismo contenido de 80 caracteres en `text` y `originalText` con fuente 1 y tamaño 16. Los trazos sintéticos llevan coordenadas decimales y presión por punto. Al comparar `PATCH` con `PUT` se conservó la misma secuencia esperada y se asignó una operación distinta a la escena completa tras confirmar el rechazo. Los tamaños exactos dependen de los datos y de los metadatos generados por el editor.

Los recorridos de navegador usaron sesiones, HTTP y WebSocket simulados. El arnés local concedió acceso al origen de bucle local de Chromium, redirigió al mismo origen simulado las llamadas del dashboard al puerto de API de desarrollo y habilitó la excepción de scripts de Next prevista por las pruebas locales. La política de producción no se cambió. Sin estas adaptaciones la conexión de desarrollo y la API local en otro puerto impedían iniciar el recorrido. La comprobación de red cubre el entorno simulado.

### Descarga independiente de la biblioteca pública

La comprobación opcional de «Software Architecture» por HTTPS directo devolvió un rechazo de conexión TCP en este entorno, incluso al repetirla con permisos de red. El cliente de Clarín exige el origen oficial, comprueba las direcciones y establece una conexión directa. Se mantuvieron sus controles intactos.

La misma [biblioteca pública de Excalidraw](https://libraries.excalidraw.com/libraries/youritjang/software-architecture.excalidrawlib) devolvió HTTP 200 en el canal de salida del entorno. En una ejecución aislada pasé esos 44.591 bytes por la función de validación de Clarín con el transporte HTTP simulado. Reconoció la versión 1 y convirtió los siete elementos a la versión 2. Esta comprobación distingue la validación del contenido del acceso de red. No acredita el acceso directo en producción. Los dos fallos de guardado se reprodujeron sin consultar bibliotecas externas.
