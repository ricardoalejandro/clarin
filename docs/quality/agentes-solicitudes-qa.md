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

- El ensayo caduca tras 30 minutos de inactividad y una pregunta de aceptación tras 10. El borrador de solicitud operativo dispone de hasta 30 días desde su escritura o hasta el comienzo de la última sesión disponible de la actividad si es anterior. Las solicitudes recibidas conservan su historial de revisión. **Olvidar** corta la recuperación de la conversación anterior y mantiene las fichas operativas para el equipo autorizado.
- Una corrección válida posterior a la revisión vuelve a poner pendiente a la persona afectada. Una cancelación queda como pedido a revisar. No hay cambio de reserva externo. La fecha se comprueba contra la agenda y la hora local de Lima. El celular que comparte el titular no se copia a otra persona.
- El catálogo comienza deshabilitado por cuenta. Habilitarlo permite crear copias y no publica agentes. Deshabilitar el catálogo no desactiva una copia que ya se guardó. Para detener las respuestas hay que pausar la publicación afectada.
- Para un despliegue coordinado, comprobar la revisión desplegada y seguir el [procedimiento manual](../../deploy/portainer/OPERATIONS.md) y el [manifiesto](../../deploy/portainer/changes/20270111-agentes-solicitudes.json). Verificar respaldo de base, objetos y claves. Drenar las generaciones y envíos en curso. Aplicar las migraciones `202701070001` y `202701070002` y comprobar sus postcondiciones, permisos por defecto y publicaciones anteriores antes de aceptar escrituras.
- Desplegar lectores, procesos de cola y editor compatibles, con afinidad de sesión para el diseñador. Comprobar salud, registros, versión, acceso sin sesión, permisos, recursos web, ensayo y revisión en la línea elegida. Detener la apertura si aparecen cambios de ámbito, recibos sin respaldo, envíos repetidos, pérdida de datos o cruces de identidad. Si falla una parte, detener su uso, conservar los datos y conciliar los avisos dudosos. No reintentar envíos inciertos ni pasar a un editor anterior que pueda perder reglas. Corregir hacia delante. Una reversión exige una decisión independiente.
