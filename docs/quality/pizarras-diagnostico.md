# Pizarras · diagnóstico del guardado bajo carga

**Hay dos fallos reproducibles de guardado.** Un cambio voluminoso puede quedar atascado al reintentar. Además, una pizarra grande que el servidor acaba de guardar puede rechazar el siguiente cambio por el tamaño del JSON que devuelve PostgreSQL. Ambos casos producen HTTP 400 con `invalid_whiteboard_payload`. La frecuencia de guardado de invitados también puede activar un límite previsto de HTTP 429.

Esta revisión usó exclusivamente pizarras sintéticas. El mensaje de error, el tamaño y el tipo de sesión del incidente original se desconocen. Los resultados explican escenarios posibles y permiten distinguirlos. No hubo cambios de código, configuración, datos de usuarios ni despliegues de Pizarras.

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

## Verificación y límites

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

## Prioridades sugeridas para una corrección posterior

1. Medir el cambio serializado en UTF-8 antes de elegir transporte y operación. Cuando la escena sea válida y el cambio exceda el presupuesto, preparar un guardado completo que respete la secuencia confirmada. Separar los rechazos definitivos de los resultados inciertos. Ante pérdida de confirmación conservar el identificador y el contenido hasta conocer el resultado.
2. Aplicar el límite de la escena a la misma representación compacta en lectura y escritura, manteniendo límites previos de entrada, recursos y cantidad de objetos. Añadir pruebas que guarden, relean desde PostgreSQL y muevan un solo objeto justo a cada lado del límite.
3. Mostrar avisos distintos para cambio grande, escena grande y exceso de frecuencia. Mantener la copia editable accesible cuando se autorice. En 429 comunicar cuándo reintentar y agrupar los cambios pendientes respetando el límite.
4. Mantener fijo el origen del lienzo de invitados. Superponer el aviso sin bloquear las herramientas ni capturar el trazo en curso y comprobar también la desaparición de la franja.
5. Registrar solo métricas de diagnóstico, como código, transporte, tamaño del cambio y de la escena compacta, cantidad de elementos modificados, tiempo hasta confirmación y motivo de reintento. Evitar contenido del lienzo, imágenes, enlaces de acceso y credenciales.
