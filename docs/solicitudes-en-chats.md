# Solicitudes en Chats y Chat API

Una persona puede escribir por WhatsApp en nombre de varias. Clarín mantiene una fila por participante dentro de la conversación. Si Elena solicita la inscripción de Lucas y la suya, el equipo verá **2 personas · 1 conversación**.

## Dónde revisar

- **Lista de chats.** El portapapeles violeta de cada fila indica cuántas personas quedan por revisar en esa conversación. El filtro **Solicitudes** muestra cuántas conversaciones tienen trabajo pendiente en las líneas elegidas. En pantallas estrechas el filtro conserva el icono y el contador.
- **Bandeja de solicitudes.** El portapapeles de la cabecera abre las solicitudes de todas las líneas de WhatsApp de la cuenta, tanto QR como Chat API. La bandeja empieza en **Por revisar**. También permite consultar **Revisadas** y **Todas**.
- **Filtros.** Selecciona la actividad, la fecha de participación, la línea, el agente o el tipo de solicitud. Los valores se aplican juntos al pulsar **Aplicar**. **Cancelar** conserva la consulta anterior. La fecha corresponde al día de la actividad.
- **Una conversación.** En Chats, pulsa la cabecera de la conversación y busca **Solicitudes** en el panel de detalles. En Chat API, pulsa el portapapeles junto al nombre. Cada actividad agrupa al titular y sus acompañantes. Desde la bandeja también puedes pulsar el nombre de la conversación para abrir la línea correspondiente. Si queda fuera de las líneas seleccionadas, Clarín ajusta el filtro al abrir el chat.
- **Teclado.** Usa Tab y Mayús + Tab para recorrer los controles, e Intro o Espacio para activarlos. Escape cierra primero el calendario, después los filtros y por último la bandeja. Tras una revisión, el foco vuelve a una acción de consulta.

## Qué cambia al revisar

| Estado | Qué ve el equipo | ¿Suma al contador? |
| --- | --- | --- |
| Faltan datos | Un borrador todavía vigente, solo dentro de su chat | No |
| Por revisar | Una solicitud recibida, un cambio o una cancelación | Sí |
| Revisada | El participante sigue accesible con la fecha y la identidad disponible del revisor | No |

**Reserva confirmada** indica que la actividad de la Agenda del agente admite reservas automáticas y que los datos quedaron guardados. Puede coexistir con **Por revisar**. Ese contador organiza el trabajo del equipo. Si figura **Recordatorio manual**, el equipo debe gestionarlo. Ninguna de estas marcas acredita un mensaje entregado, un permiso de contacto o una inscripción en Eventos.

**Ver datos** muestra el nombre, el correo, el día elegido y los datos aportados, como edad, celular, ciudad, servicio o cantidad. Un campo opcional vacío se omite. El aviso de recepción se muestra por separado. Si el envío falló o quedó sin confirmar, aparece una advertencia. Solo se atribuye un estado de entrega o lectura al mensaje saliente de la misma cuenta, línea y conversación.

**Marcar revisada** registra la revisión de una persona. La revisión no confirma una plaza ni envía mensajes. Tampoco modifica la ficha del contacto ni la atención humana. Una corrección posterior puede devolver esa persona a **Por revisar**. Los demás participantes conservan su estado. **Pendientes** sigue reservado a la atención general del chat.

| Ejemplo | Conversaciones con solicitudes | Personas por revisar |
| --- | ---: | ---: |
| Elena completó sus datos y faltan los de Lucas | 1 | 1 |
| Lucas completó los suyos | 1 | 2 |
| El equipo revisó a Elena desde la bandeja | 1 | 1 |
| Otra persona abrió el chat | 1 | 1 |
| El equipo revisó a Lucas desde el panel | 0 | 0 |

## Acceso y actualización

Cada lectura y cada revisión requieren una sesión de la cuenta activa, pertenencia vigente y permiso de Chats. El servidor comprueba además la línea, el contacto y la vinculación actual de la conversación privada. Los grupos, una línea eliminada, una identidad sustituida o una conversación reasignada no heredan solicitudes. Se puede revisar una solicitud aunque el agente esté pausado. Un teléfono o un correo coincidente no une las filas de dos chats.

El servidor guarda la revisión y su registro de auditoría en una transacción. Dos operadores que revisan a la vez la misma versión no la descuentan dos veces. Si una edición cambió la solicitud, Clarín vuelve a consultar los datos. Un reintento de la misma operación conserva su identificador y detecta si hubo una corrección posterior.

Al confirmar la transacción se notifica a las sesiones autorizadas de la cuenta mediante `chat_requests_changed`. El aviso solo identifica la cuenta, la línea y el chat. Cada vista consulta de nuevo sus datos con los permisos actuales. La acción local se actualiza de inmediato y las notificaciones remotas próximas entre sí se agrupan durante 100 ms. Al recuperar la conexión o volver a la pestaña se actualiza el estado.

La lista habitual pide únicamente contadores. La bandeja abre 40 filas por página y el panel del chat abre 12. **Ver más solicitudes** usa un cursor. Las opciones de filtro se consultan al desplegarlas. Los datos personales de las solicitudes permanecen en memoria de la vista y las respuestas de estas rutas se entregan con `Cache-Control: private, no-store`.

## Verificación reproducible

Las siguientes mediciones proceden de datos sintéticos. Los tiempos de SQL y del navegador se midieron por separado en una máquina compartida. No deben sumarse ni interpretarse como latencia de producción.

### PostgreSQL

La prueba creó una base desechable con las migraciones reales, 5.000 conversaciones privadas y 20.000 solicitudes adicionales, dos pendientes y dos revisadas por chat. Ejecutó `ANALYZE`, hizo las lecturas parametrizadas del repositorio y volvió a ejecutarlas con `EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON)`. La tabla recoge una muestra por sentencia con caché caliente. Los planes no registraron lecturas físicas ni escrituras de bloques temporales.

| Orden | Sentencia | Tiempo de ejecución | Aciertos de bloques compartidos |
| ---: | --- | ---: | ---: |
| 1 | Contadores y hasta 200 marcas de chat | 47,42 ms | 45.400 |
| 2 | Totales y selección de la página de solicitudes | 38,04 ms | 45.403 |
| 3 | Datos de la página de 40 participantes y límite de continuación | 1,03 ms | 504 |
| 4 | Opciones del panel de filtros | 69,31 ms | 75.872 |
| 5 | Recuento de la lista de chats filtrada por Solicitudes | 48,99 ms | 60.403 |
| 6 | Página de 50 chats del mismo filtro | 48,50 ms | 61.255 |

Usa el PostgreSQL de QA en `127.0.0.1` o `localhost`. La variable `DATABASE_URL` debe apuntar a `clarin_cloud_dev` o `program_survey_integrity_test` en el puerto de QA, 15439 por defecto o el valor de `CLARIN_STORAGE_QA_POSTGRES_PORT`. La prueba necesita permisos para crear y eliminar su propia base temporal. No utiliza cuentas reales.

```bash
cd backend
CLARIN_RUN_CHAT_REQUESTS_INTEGRATION=1 CLARIN_BENCH_CHAT_REQUESTS=1 \
  go test -v ./internal/api -run '^TestChatRequest(sIntegration|Parameters)$' -count=1 -timeout 180s
```

Se puede omitir `CLARIN_BENCH_CHAT_REQUESTS` para ejecutar solo las comprobaciones funcionales. Incluyen la concurrencia entre operadores, reintentos, sesiones antiguas, revocación de permisos, cambios de vinculación, avisos de entrega y separación de líneas y cuentas.

### Navegador

Playwright ejercitó las páginas de Chats y Chat API con sesión, API y WebSocket de prueba. El ensayo local usó los componentes reales servidos mediante Vite, Chromium 156 sin interfaz gráfica, un proceso de prueba y una ventana de 1280 × 870. En cada vuelta se cargaron 40 personas en 20 chats, se abrió la bandeja y se revisó a la primera persona. Se descartó la primera vuelta y se conservaron las diez siguientes. El reloj del navegador arrancó al recibir el clic y terminó dos fotogramas después de observar el resultado en el DOM. Para la revisión se esperó tanto la lista de 39 personas como el cambio de la marca del chat de 2 a 1.

| Acción | Muestras en ms | Mediana | Máximo |
| --- | --- | ---: | ---: |
| Abrir 40 filas | 149, 96, 90, 97, 89, 96, 98, 98, 91, 89 | 96 ms | 149 ms |
| Revisar y actualizar el contador | 250, 215, 228, 211, 188, 227, 195, 205, 239, 203 | 213 ms | 250 ms |

Para repetir el mismo escenario con el frontend de QA, inicia ese frontend, configura `PLAYWRIGHT_BASE_URL` con su origen local y ejecuta desde la raíz del repositorio. El resultado refleja la compilación, el navegador y la carga de esa máquina.

```bash
CLARIN_BENCH_CHAT_REQUESTS=1 npx playwright test tests/chat-requests.spec.ts \
  --project=chromium --workers=1 --reporter=list
```

El archivo también recorre la revisión por teclado y toque en Chats a 320, 375, 768, 1024, 1280 y 1440 píxeles de ancho, y comprueba la navegación y el detalle en Chat API a 320 y 1280. En ambos canales prueba también el acceso desde una línea distinta de la que está seleccionada. Para una sola vuelta de la prueba de 40 personas, omite la variable de medición.

```bash
cd frontend
npx vitest run src/components/chat/ChatRequests.test.tsx
```

Las pruebas de componentes cubren además los cambios de cuenta con la bandeja abierta, los avisos repetidos, la reconexión, las correcciones simultáneas, la paginación y la carga de filtros bajo demanda.
