# Clarín Agents · Cómo verificar una solicitud

La prueba de referencia empieza con «quiero regisytrarme». Al terminar, la persona debe poder continuar conversando y el equipo debe distinguir una solicitud recibida de una vacante confirmada. Un pase al equipo se autoriza por separado.

## Ensayo en cinco minutos

1. En una cuenta de pruebas habilitada, usa [la plantilla de Nueva Acrópolis](../agentes-catalogo-archivos.md). Comprueba que la voz está separada de las ocho instrucciones. Añade una actividad ficticia con dos fechas futuras en **Agenda**. Guarda el borrador sin publicarlo.
2. En **Probar agente**, elige **Solo usuario**. Escribe «quiero regisytrarme». La primera respuesta debe presentarse, pedir nombre completo, correo y fecha, y ofrecer edad y celular como opcionales. En un ensayo nuevo con número no debe pedir celular. Si el canal aún no confirmó el dato, tampoco.
3. Completa los datos de prueba. No hace falta dar los opcionales. Añade «También irá mi hermano Lucas Prado. Usaremos el mismo correo y la misma fecha». Comprueba que hay dos fichas independientes. Pregunta «¿Ya tengo una plaza?» y «¿Para qué fecha quedó mi solicitud?». La revisión no confirma la participación.
4. Ensaya una negativa, una fecha contradictoria y otra solicitud de atención humana. Un «sí» solo responde a la pregunta vigente. Reanudar la atención automática espera el próximo mensaje nuevo.
5. Comprueba que [la bandeja de solicitudes](../solicitudes-en-chats.md) sigue igual. El ensayo privado consume consultas de OpenAI y mantiene el estado simulado del diálogo. No escribe en WhatsApp, no crea fichas operativas ni acredita una entrega.

## Comprobaciones repetibles

| Prueba | Recursos | Qué demuestra |
| --- | --- | --- |
| Contrato de conversación | Go, reloj y proveedor simulados | Se ejercitan los 25 vectores de `cases.json` por capa. Los 50 guiones de `dialogues.json` verifican el contrato ante un acuse falso. La calidad de una contestación libre se evalúa por separado. |
| Reglas, conocimiento y archivos | Go, PostgreSQL y MinIO de pruebas | Permisos por cuenta, revocación, copia independiente, reintentos, inspección sin aplicar, límites, versión de destino y preservación del perfil anterior. |
| Cola y entrega | PostgreSQL real, transportes simulados | Dos canales, doble intento, entrada concurrente, cambio de propietario, edición, revocación, baja, error antes del acuse, envío incierto y conciliación. |
| Revisión | PostgreSQL y navegador | Una fila por persona, contadores por conversación, visibilidad por línea, corrección concurrente, revisión repetida y revisión desde vistas distintas. No se toma el control al revisar. |
| Memoria | PostgreSQL, reloj de las pruebas y proveedor simulado | Lectura limitada al chat autorizado, mensajes descartados, intervención humana y reanudación. Al olvidar, quedan fuera de alcance las citas y sincronizaciones tardías con fecha antigua incluso tras depurar y abrir un repositorio nuevo. |
| Configurador | Servidor y cliente | Una sola consulta en modo normal, revisión múltiple iniciada por el usuario, progreso, fallo parcial, cancelación e invalidación si cambió el borrador. La propuesta se revisa antes de aplicar y publicar. |
| Esquema | PostgreSQL 16 con pgvector | Instalación nueva, repetición, postcondiciones, fallos controlados y actualización con agente, borrador, publicación y chat en pausa sintéticos de la versión 1.0.82. |

Desde `backend`, ejecutar el bloque con bases de pruebas desechables. Configura `CLARIN_BOTS_TEST_DATABASE_URL`, `CLARIN_MIGRATION_TEST_DATABASE_URL` y los recursos aislados indicados por las pruebas. Consultar la guía de [archivos e imágenes](../agentes-catalogo-archivos.md) para MinIO y la de [Chats](../solicitudes-en-chats.md) para su integración. Revisar los `SKIP` de cada paquete. Ejecutar únicamente las pruebas Go sin estas variables no verifica PostgreSQL ni el almacén.

```sh
GOCACHE=/tmp/go-build go test ./...
go vet ./...
go test -race -count=3 ./internal/aibot ./internal/domain ./internal/agentfile
go test -p 1 -count=1 -v -run '^Test(AI|AgentTransfer|Versioned|ChatRequestParameters|ContactMerge)' ./internal/aibot ./internal/api ./internal/domain ./internal/repository ./pkg/database
```

En `frontend`, ejecutar `npx tsc --noEmit`, `npm run test:unit` y `npm run build`. Desde la raíz se pueden repetir `tests/ai-bots.spec.ts` y `tests/chat-requests.spec.ts` con Playwright contra una web local. Verificar por separado las decisiones del modelo, que pueden variar entre repeticiones.

## Cómo interpretar la evidencia

Para la prueba de continuidad, usa un acuerdo del equipo situado al principio, a la mitad y al final de conversaciones de 50, 500 y 5000 mensajes ficticios. Incluye otra línea con el mismo contacto y otra cuenta con el mismo nombre. Comprueba la hora correcta y vuelve a probar después de cambiar la Agenda. En cada repetición conserva solo la etiqueta del caso, el resultado, los milisegundos de la llamada al proveedor y los contadores de tokens.

El comparador `scripts/qa/compare_agent_requests.py` toma dos ficheros JSONL con los mismos casos y repeticiones. Ejecuta `python3 -B scripts/qa/compare_agent_requests.py base.jsonl actual.jsonl`. Cada línea tiene esta forma.

```json
{"case":"e1-50-2","ok":true,"ms":1500,"calls":1,"auxiliary_calls":0,"input_tokens":1900,"cached_tokens":1000,"output_tokens":80,"reasoning_tokens":0}
```

El ejemplo de formato utiliza valores ilustrativos. La caché forma parte de la entrada y el razonamiento de la salida. No se suman de nuevo. El coste de enviar el historial completo se estima localmente. Para comparar el tono se necesita una evaluación aparte por personas de la escuela con situaciones nuevas y anónimas.

## Decisiones y recuperación

- El ensayo caduca tras 30 minutos de inactividad y una pregunta de aceptación tras 10. El borrador de solicitud operativo dispone de hasta 7 días desde el último avance o hasta el comienzo de la última sesión disponible de la actividad si es anterior. Las solicitudes recibidas conservan su historial de revisión. **Olvidar** corta la recuperación de la conversación anterior y mantiene las fichas operativas para el equipo autorizado.
- Una corrección válida posterior a la revisión vuelve a poner pendiente a la persona afectada. Una cancelación queda como pedido a revisar. No hay cambio de reserva externo. La fecha se comprueba contra la agenda y la hora local de Lima. El celular que comparte el titular no se copia a otra persona.
- El catálogo comienza deshabilitado por cuenta. Habilitarlo permite crear copias y no publica agentes. Deshabilitar el catálogo no desactiva una copia que ya se guardó. Para detener las respuestas hay que pausar la publicación afectada.
- Para un despliegue coordinado, comprobar la revisión desplegada y seguir el [procedimiento manual](../../deploy/portainer/OPERATIONS.md) y el [manifiesto](../../deploy/portainer/changes/20270111-agentes-solicitudes.json). Verificar respaldo de base, objetos y claves. Drenar las generaciones y envíos en curso. Aplicar las migraciones `202701070001` y `202701070002` y comprobar sus postcondiciones, permisos por defecto y publicaciones anteriores antes de aceptar escrituras.
- Desplegar lectores, procesos de cola y editor compatibles, con afinidad de sesión para el diseñador. Comprobar salud, registros, versión, acceso sin sesión, permisos, recursos web, ensayo y revisión en la línea elegida. Detener la apertura si aparecen cambios de ámbito, recibos sin respaldo, envíos repetidos, pérdida de datos o cruces de identidad. Si falla una parte, detener su uso, conservar los datos y conciliar los avisos dudosos. No reintentar envíos inciertos ni pasar a un editor anterior que pueda perder reglas. Corregir hacia delante. Una reversión exige una decisión independiente.

## Evidencia de Clarín 1.0.83 en el entorno de pruebas

La referencia es `3571f4d` (1.0.82). La aplicación en Cloud corresponde a `bebc832`. Se utilizaron datos ficticios y un agente de laboratorio sin publicación. Los envíos de WhatsApp se sustituyeron por transportes de prueba. La clave de OpenAI de la cuenta se utilizó para llamadas reales, sin conversaciones de clientes.

Las mediciones indican la revisión de origen para distinguir las repeticiones.

- En `acf05af` se verificaron las dos primeras tandas del ensayo privado, la imagen del diseñador y la exportación desde la web.
- En `0a95169` se ejecutaron la matriz con Terra, la comparación de voz, 21 situaciones adicionales, el tercer bloque privado y la revisión profunda.
- En `a43e661` se repitieron la integración de los dos canales, el ensayo privado y la consulta de precio durante la recogida de datos. Se ajustaron el saludo y la selección de acuerdos por nombre de actividad.
- En `bebc832` se precisó cómo recordar una indicación antigua sin convertirla en una afirmación sobre la agenda de hoy. Se repitieron los ensayos de memoria, los dos canales y la prueba privada. Se usaron también Luna, Sol y Astra. El código de aplicación del navegador es el mismo en las cuatro revisiones.

### Comprobaciones por capa

| Recorrido | Resultado observado |
| --- | --- |
| Servidor | 24 paquetes Go con pruebas, `go vet` y tres rondas con el detector de carreras para agente, perfil y archivo. Cuatro pruebas del comparador y 22 del manifiesto. |
| Integración | 88 pruebas seleccionadas y una integración de Chats con servicios de prueba habilitados, incluidas las rutas de PostgreSQL y MinIO. Dos rondas adicionales con el detector de carreras para la API, con 64 ejecuciones en total. Pasaron también las 70 comprobaciones del conjunto de diseño en siete paquetes. Los conjuntos se solapan. |
| Datos | Instalación nueva, actualización con registros de 1.0.82, repetición del catálogo y fallos controlados en PostgreSQL 16. En Cloud se comprobaron las 38 migraciones y sus postcondiciones. Se conservaron los borradores, las publicaciones y las pausas preexistentes. |
| Interfaz | Compilación Next, verificación TypeScript, 4.690 pruebas de aplicación, 127 del editor de pizarras y 48 de scripts. 185 recorridos Playwright con respuestas controladas en el navegador. Se volvió a ejecutar la batería de interfaz con un solo proceso para la aplicación. Pasaron los mismos tres conjuntos y la comprobación de tipos. Las respuestas de error esperadas se simularon en las pruebas de recuperación. |
| Acceso a Cloud | Se validaron las respuestas de 37 rutas y sus 104 recursos JS y CSS, más 811 recursos de la caché. Se comprobó el rechazo de solicitudes sin autenticación. El ensayo, el configurador y la comparación de archivos se probaron además con sesión de Clarín y servidor real. |
| Portabilidad | Exportación desde el navegador, descarga, selección de solo la voz y comparación sobre el mismo agente en cuatro anchos, desde 320 hasta 1.440 píxeles. Las escrituras y las revocaciones entre cuentas se probaron en la base aislada. |
| Recepción y revisión | Seis consultas reales al modelo, tres por canal. El proceso de cola, PostgreSQL, las rutas de solicitudes y la interfaz se probaron juntos. Por canal quedaron seis mensajes de ensayo, dos participantes, un contacto y ninguna oportunidad ni derivación. Revisar no añadió mensajes. El resto de las rutas auxiliares de la página usó datos controlados. |

Las cifras corresponden a comprobaciones distintas. Los paquetes sin sus variables de integración pueden omitir casos. En las tandas de integración indicadas se habilitaron los servicios desechables y se verificaron los resultados de cada prueba. La comprobación de rutas acredita que la aplicación cargó y entregó sus recursos. No ejercita cada operación de los 37 módulos.

En la primera ejecución de 183 recorridos, el editor de secuencias de respuestas rápidas tardó en reflejar el nuevo orden tras un movimiento de teclado a 1.440 px. Falló la aserción. El mismo recorrido pasó seis veces aislado. Después pasaron los 183 en conjunto. Se añadieron dos recorridos de reconexión para QR y Chat API. El conjunto ampliado pasó con los 185 recorridos. En cada canal se interrumpió el enlace entre dos sesiones de navegador mientras otra persona marcaba una ficha. Al reconectar se comprobó la revisión, la ficha restante y el número de personas y chats. Se probaron también 130 solicitudes en 65 conversaciones, la recuperación de un fallo transitorio, una revisión concurrente y la revocación de permisos con la bandeja abierta.

Se ejecutó además una revisión de módulos vecinos. Pasaron 34 casos de Administración, Grupos, inicio de sesión y MCP. La matriz adaptable de 90 casos se ejecutó en una copia sin el corte en serie para llegar a todos los recorridos. Pasaron 81. Los otros nueve fallaron también en el cliente de 1.0.82 en los mismos puntos. Las expectativas usaban, entre otros supuestos, una baja de dispositivo sin la nueva comprobación de conexiones, el formulario antiguo de notas de Programas y un contenedor de etiquetas que ya no se desplaza. En una copia separada se adaptaron los selectores, las respuestas simuladas y las expectativas de interfaz. Los nueve recorridos pasaron juntos. Finalmente se repitió la matriz completa con el orden en serie original y solo las adaptaciones de los nueve casos. Pasaron los 90. Los archivos de prueba originales de esos módulos se conservaron sin cambios.

En otra copia se variaron solo las medidas del navegador y el entorno de ejecución de siete recorridos. Se usaron Chromium, dos píxeles físicos por píxel de interfaz, movimiento reducido, español de Perú y la zona horaria de Lima. Se probaron ventanas de 360 × 640, 390 × 844, 430 × 932, 600 × 960, 767 × 812, 820 × 1.180, 912 × 768, 1.023 × 750, 1.279 × 720 y 1.366 × 768. Se repitieron la configuración con IA, revisión de capturas, filas de instrucciones, agenda y memoria, ensayo de acompañantes, revisión de solicitudes en Chats y revisión desde Chat API. Pasaron los 70 recorridos con servicios simulados.

### Combinación de secciones de archivo

En `TestAgentFileSectionCombinations` se probaron las ocho secciones de un perfil ficticio. Se generaron 255 archivos con distintas combinaciones de contenido y se comprobaron después de serializarlos. Para cada archivo se ensayaron todas las selecciones no vacías, tanto al crear un agente en blanco como al reemplazar las secciones elegidas en un agente con datos propios. Fueron 6.305 pares de archivo y selección, o 12.610 comparaciones al contar los dos destinos.

Se comprobó que la regla para pedir datos exigiera aprobación, que las instrucciones conservaran su orden relativo y que el material desmarcado no cambiara las opciones de destino. También se comprobó que la agenda sin imágenes no conservara la orden de enviar el cartel y que importar solo imágenes no modificase las asociaciones de los artículos locales. La prueba usa bytes sintéticos para las referencias de archivo. La decodificación y el almacenamiento se verificaron por separado con PostgreSQL y MinIO.

Para repetir la matriz en `backend`, ejecutar `go test -count=1 -v ./internal/agentfile -run '^TestAgentFileSectionCombinations$'`. Con `-short` se prueban solo las selecciones de un archivo completo en ambos destinos, 510 comparaciones.

### Tiempos de la bandeja

La prueba `tests/chat-requests.spec.ts` mide desde el clic hasta que el navegador actualiza el número de participantes y dibuja dos fotogramas. En cada condición se ejecutaron tres series de diez mediciones, omitiendo una vuelta previa por serie. Se usó el cliente compilado de Next.js, Chromium y una API simulada con 40 personas en 20 conversaciones. En cada vuelta se revisó a una persona. La segunda quedó pendiente en el mismo chat.

| Carga de la máquina | Abrir, mediana | Abrir, p95 | Revisar, mediana | Revisar, p95 |
| --- | ---: | ---: | ---: | ---: |
| Con compilación y pruebas Go simultáneas | 146,5 ms | 303 ms | 93,5 ms | 227 ms |
| Sin compilación ni pruebas Go | 100 ms | 184 ms | 69 ms | 103 ms |

Los [tiempos de navegador](evidence/solicitudes/navegador.json) dependen de la máquina. Para reproducir la medición, indicar la URL de una web de prueba compilada en `PLAYWRIGHT_BASE_URL`. Ejecutar desde la raíz del proyecto.

```sh
CLARIN_BENCH_CHAT_REQUESTS=1 npx playwright test tests/chat-requests.spec.ts --project=chromium -g '40 personas' --workers=1 --repeat-each=3
```

### Ensayo privado con el proveedor

- **Prueba de conversación.** Hubo seis recorridos de tres turnos desde los controles del navegador. Dos cambiaron entre escritorio y móvil. Se hicieron además 71 turnos por la ruta autenticada de ensayo en catorce conversaciones. Se comprobaron la errata, las negativas, el pase con permiso, el estado del grupo, la corrección de un solo correo y la separación entre conversaciones. Estas fichas se limitaron al ensayo.
- **Configuración.** En el navegador se amplió el cuadro y se adjuntó una captura ficticia. Astra Max leyó el nombre de la sala y propuso una instrucción nueva en 10,3 s. Dejó ese dato fuera de la información verificada. En otros dos turnos, ante una petición ambigua, propuso primero la parte inequívoca y esperó la elección entre compartir fecha o correo. Recibida la decisión, ajustó solo la regla y la política correspondientes.
- **Revisión profunda.** Se observaron las dos revisiones y la síntesis en el editor con Astra Max. Un clic inició una única operación. La propuesta se pudo inspeccionar al cabo de 111,1 s. Se conservaron la voz, los requisitos y las sesiones. No se aplicó ni publicó el resultado.
- **Guiones.** La [matriz de conversaciones](agentes-solicitudes-matriz.md) reúne 48 ensayos con GPT-6.1 Terra y dos pruebas a cargo del servidor. En las otras tres configuraciones se repitieron 11 casos. Se usaron el contrato de conversación y los datos sintéticos de las pruebas. Los tiempos siguientes miden el intercambio con el proveedor, sin transporte de WhatsApp. Los tokens corresponden al conjunto de cada fila.

| Perfil | Casos | Consultas | Mediana | p95 | Entrada | Salida |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Terra | 48 | 74 | 2.200,5 ms | 3.141 ms | 351.782 | 5.867 |
| Luna | 11 | 23 | 1.175,0 ms | 2.246 ms | 110.432 | 2.046 |
| Sol | 11 | 23 | 1.794,0 ms | 2.867 ms | 114.159 | 2.083 |
| Astra | 11 | 23 | 2.638,0 ms | 4.036 ms | 110.319 | 2.200 |
| Terra, tono genérico | 8 | 8 | 1.791,0 ms | 2.136 ms | 33.997 | 414 |
| Terra, casos adicionales | 21 | 29 | 2.175,0 ms | 3.197 ms | 140.049 | 2.714 |

Las series son independientes de las [continuaciones al aclarar el nombre del acompañante](agentes-solicitudes-matriz.md#aclaraciones-en-familias). El tiempo de respuesta tampoco mide si la persona se sintió bien atendida.

- **Correcciones durante los ensayos.** En la primera pasada, una petición de excepción recibió una aclaración genérica. No se conservó la frase original del modelo. Se reprodujo de forma controlada el caso en que una explicación con un acuse sin respaldo hacía desaparecer la pregunta. Ahora se descarta esa explicación y se conserva la pregunta configurada. El pase requiere una aceptación posterior. Tras corregirlo, tres repeticiones de tres turnos con Terra mantuvieron las dos fichas pendientes y recuperaron el acuerdo del sábado. También se ajustó la pregunta de fecha de un acompañante y se evitó duplicar el mismo gesto en la presentación. Al preguntar el precio en mitad de una solicitud, una respuesta repetía el saludo. Tras el ajuste se ensayó ese guion tres veces con dos turnos por intento. En las tres repeticiones se explicó que la entrada era gratuita, se retomó la solicitud y se evitó una nueva presentación.
- **Límites de la evaluación.** La redacción y el número de aclaraciones pueden variar. Los ejemplos permiten detectar cambios de comportamiento. La voz está pendiente de validación por la escuela. Recomendamos que dos responsables de la escuela valoren por separado situaciones nuevas y anónimas, con el orden de las respuestas alternado. Una promesa de vacante, un dato ajeno o un pase ficticio requieren revisión aunque el tono obtenga una buena nota.

### Recuperación de acuerdos

Para cada longitud se colocó el acuerdo al principio, en el centro y al final. En los tres casos se midió la preparación del turno y se comprobó la exclusión de evidencia de otras líneas y cuentas. En el entorno desechable se repitió además la lectura tras reanudar, olvidar, depurar e iniciar un repositorio nuevo.

- En cuatro ejecuciones de la prueba con 5.000 mensajes, las medianas de preparación estuvieron entre 25,457 y 73,801 ms. El mayor p95 entre las tres posiciones y las cuatro ejecuciones fue de 105,051 ms. Esta medida termina antes de consultar al proveedor.
- Se seleccionaron tres mensajes en cada posición. La [medición de PostgreSQL](evidence/solicitudes/postgres.json) incluye también el volumen de texto, la carga de 50 y 500 mensajes y los seis planes de una bandeja con 5.000 chats y 20.000 solicitudes. Con los datos en caché los planes individuales tardaron entre 0,67 y 85,65 ms, sin bloques temporales escritos. La latencia de la pantalla incluye otras operaciones.
- Para medir el proveedor se utilizó el mismo perfil mínimo, reloj y pregunta. El modelo de la prueba fue GPT-6.1 Terra. En 1.0.82 el acuerdo previo a la reanudación quedaba fuera del turno. La versión evaluada recibió los fragmentos seleccionados en PostgreSQL. Un tercer recorrido cambió la hora vigente en la agenda. Se hicieron tres repeticiones por combinación de longitud y posición. Se estimó localmente cuánto ocuparía el historial completo. No se enviaron los 5.000 mensajes al proveedor.

| Turno enviado al proveedor | Aciertos | Mediana | p95 | Entrada | En caché | Salida | Razonamiento |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1.0.82 | 0/27 | 1.430 ms | 1.883 ms | 39.825 | 39.744 | 1.077 | 0 |
| Acuerdo recuperado | 27/27 | 1.619 ms | 1.845 ms | 53.682 | 51.905 | 1.585 | 0 |
| Cambio de hora | 27/27 | 1.611 ms | 2.385 ms | 53.682 | 51.905 | 1.648 | 0 |

En cada turno ordinario se hizo una llamada al modelo y ninguna consulta de IA auxiliar. Con 5.000 mensajes, el fragmento histórico seleccionado representó entre 113 y 114 tokens estimados. El texto completo hubiera ocupado unos 43.997 tokens, sin contar instrucciones y formato. Este cálculo compara la parte histórica de la entrada.

En esta comparación las 27 respuestas de la versión anterior pidieron una precisión. La nueva situó las 27 citas a las 17:00 del sábado. Con el cambio de agenda, las 27 respuestas siguientes distinguieron las 17:00 del acuerdo anterior y las 18:30 de la sesión vigente. La mediana aumentó 189 ms al recuperar el acuerdo. El turno completo incorporó unos 513 tokens de entrada más en promedio, contando perfil, instrucciones y estado, respecto a la versión que no recibió el acuerdo. Estas cifras describen el conjunto ficticio y pueden cambiar con otros historiales.

En una prueba adicional, un taller y la rectificación de su hora quedaban fuera de los fragmentos elegidos cuando había otros acuerdos más recientes. Se corrigió la selección y se repitieron los casos con el nombre de la actividad, sin tildes y al final de una consulta larga. En nueve consultas a Terra, la pregunta por el material recuperó el mandil verde en las tres condiciones. Las dos preguntas sobre la hora distinguieron el acuerdo corregido a las 16:45 de un horario sin verificar, dieron las 16:45 cuando constaba en conocimiento y comunicaron el cambio a las 18:15 cuando se actualizó esa fuente. Ante la pregunta de una palabra «¿Hora?» recuperó la cita y reflejó el cambio en las seis consultas con el acuerdo en la mitad del historial. Estos ensayos adicionales se informan por separado de la comparación de la tabla.

Los tiempos de esta tabla miden la consulta al proveedor. Los tokens en caché ya forman parte de la entrada y los de razonamiento, de la salida. [Resultados por posición](evidence/solicitudes/memoria.json) y [muestra de conversaciones](evidence/solicitudes/ensayos.json). Para comprobar los cálculos desde la raíz del repositorio, ejecutar lo siguiente con los ficheros numéricos.

```sh
dir=docs/quality/evidence/solicitudes
python3 -B scripts/qa/compare_agent_requests.py "$dir/base.jsonl" "$dir/actual.jsonl"
python3 -B scripts/qa/compare_agent_requests.py "$dir/actual.jsonl" "$dir/cambio-hora.jsonl"
```

### De los 25 casos al resultado visible

La [lista W01 a W25](../../backend/internal/aibot/testdata/acropolis/cases.json) fija la intención de cada prueba. La columna de control indica dónde se verifica. No se cuentan como 25 conversaciones pagadas. Los escenarios de diálogo y las dos pruebas de recorrido completo se miden aparte.

| Caso | Situación y regla | Resultado y efectos comprobados | Control |
| --- | --- | --- | --- |
| W01 | Cuenta habilitada, creación desde catálogo | Un borrador con voz y ocho filas locales. No se publica. | Catálogo |
| W02 | Destino vacío, solo voz desde archivo | Se copia el trato de la escuela. Ningún campo de inscripción queda habilitado. | Archivo |
| W03 | Otra voz local, solo instrucciones | Se conserva la voz de destino y se comparan los cambios antes de aplicar. | Archivo |
| W04 | Catálogo deshabilitado, llamada directa | Acceso denegado y sin altas. | Catálogo |
| W05 | Se pausa la instrucción opcional | Conserva la personalidad. No pide edad ni celular. | Diálogo |
| W06 | Se desactiva la recogida y se pide registro | No solicita campos ni escribe fichas. | Diálogo |
| W07 | Primera pregunta sobre el precio de la charla | Se presenta, informa de la entrada libre y espera la decisión. Sin participantes nuevos. | Diálogo y cola |
| W08 | «Sí» a una invitación con número disponible | Pide nombre, correo y fecha. Solo ofrece edad como opcional. | Diálogo |
| W09 | Misma invitación con ausencia verificada de número | Añade el celular opcional. | Diálogo y QR |
| W10 | Misma respuesta, consulta de número inconclusa | Ofrece edad. Ningún pase ni petición de celular. | Diálogo |
| W11 | Tres datos válidos, se omiten los opcionales | Una persona por revisar en un chat. El acuse depende del guardado. | Grupo y cola |
| W12 | Acompañante autorizado a compartir correo y sesión | Falta su nombre. El contador sigue en una persona. | Grupo y cola |
| W13 | Llega el nombre del acompañante | Dos fichas por revisar en un chat, sin crear otro contacto. | Grupo y cola |
| W14 | Se revisa a la titular | Solo queda el acompañante en un chat. Ningún envío ni toma de control. | Bandeja |
| W15 | Se revisa al acompañante | Cero personas y cero chats pendientes. Ningún envío ni confirmación de plaza. | Bandeja |
| W16 | El acompañante corrige su correo | Solo cambia la ficha elegida. Una revisión anterior no cubre esa corrección. | Grupo y cola |
| W17 | Se acepta la oferta de pase vigente | Queda pendiente para el equipo y se intenta el aviso una vez. No se programan recordatorios. | Pase |
| W18 | «Sí» tras una oferta caducada | El «sí» no autoriza el pase. Se pide aclaración. | Pase |
| W19 | Se repite el mensaje que completó la ficha del acompañante | Se conservan dos fichas. Cuatro reintentos simultáneos por cuenta no generan otra respuesta. | Cola |
| W20 | Reanudar con un acuerdo previo y sin mensaje nuevo | No inicia otro envío. | Memoria y pase |
| W21 | Se pregunta la hora después de reanudar | Recupera la sesión y contrasta la hora con la agenda. Sin nueva presentación. | Memoria |
| W22 | Se olvidó el chat antes de preguntar | El acuerdo anterior queda excluido. Si falta contexto, debe aclarar. | Memoria |
| W23 | Solo se tiene acceso a otra cuenta | No se devuelven datos ajenos ni se registra una revisión. | Bandeja y catálogo |
| W24 | Astra Max no está disponible en diseño | Se mantiene la propuesta de trabajo y se explica el fallo, sin llamar a otro modelo. | Diseño |
| W25 | Se repite una revisión profunda | Un trabajo coordina las consultas. Los reintentos conservan el trabajo y no publican ni generan envíos a clientes. | Diseño |

Se utilizaron datos de prueba ficticios. Para interpretar la cobertura conviene distinguir el trabajo de cola, las llamadas de diseño y los envíos.

- **Catálogo y archivo.** `TestAgentTransferCatalogPermissionsAndReplay`, `TestAgentTransferIndependentCopiesAndLegacySave`, `TestVoiceOnlyCannotBootstrapIntakeOrChangeLocalRules` y `TestGeneralAndRulesSeparatedConserveOrderPausesAndCapacity`. Operaciones de configuración sin entrega. Se usan cuentas distintas para comprobar los permisos y las copias locales.
- **Diálogo y grupo.** `TestIntakeFunctionalVectors` lee W05 a W10. `TestIntakeParticipantsW11ToW16` y `TestIntakeAffirmationFollowsTheQuestion` ejercitan la decisión antes de cualquier transporte. Sin trabajos ni cuentas persistentes en estas pruebas unitarias.
- **Cola y QR.** `TestAIRequestWorkerPostgres`, `TestAIRequestSendBoundariesPostgres` y `TestAIRequestNumberlessQRPostgres`. Una entrada repetida no genera un segundo trabajo elegible. Se fuerza también un fallo de escritura, revocación, edición, rechazo, resultado incierto y caída del proceso. Los transportes son simulados.
- **Repetición y aislamiento.** En la prueba `TestAIRequestReplayAcrossAccountsPostgres`, dos cuentas con la misma línea y el mismo remitente ficticios reciben el mismo identificador externo al completar el grupo. Se probó en cada transporte y se repitió tres veces con el detector de carreras. Por cuenta quedaron tres trabajos para tres entradas, tres respuestas simuladas, dos solicitudes, un contacto y ningún lead ni pase. El ensayo privado previo a la activación se contó aparte. La primera versión de la prueba lo incluía en el total de trabajos del chat. Se separaron los trabajos por identificador de entrada y se comprobaron los estados. La revisión desde la cuenta ajena se rechazó. Después de revisar en la primera cuenta quedó allí una solicitud por revisar y dos en la segunda.
- **Bandeja.** `TestChatRequestsIntegration` y `tests/chat-requests.spec.ts`. Para el recorrido de tres turnos con proveedor por canal se comprobaron seis mensajes antes y después de las revisiones, sin otro envío. Los casos de permisos y concurrencia se prueban sobre estados separados.
- **Pase y memoria.** `TestAIBotHTTPAndWorkerPostgres`, `TestAIAgentTrialConfirmationBoundToOperatorAndRevision`, `TestAIRequestRecallWindowsPostgres` y `TestAIRequestRecallAfterHumanAndForgetPostgres`. La recuperación no abre otra consulta de IA. Se incluyen acuerdos ajenos en otra línea y otra cuenta para comprobar que no entran en el contexto.
- **Diseño.** `TestAIBotDesignProviderNeverFallsBack`, `TestAIBotDesignReviewIdempotenceAndCancellation` y `TestAIBotDesignSimultaneousClaimsAndLateCancellation`. Un trabajo de revisión puede consumir varias consultas. No se equipara a un mensaje ni a una publicación.
