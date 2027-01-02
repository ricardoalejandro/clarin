# Catálogo y archivos de Clarín Agents

Cada filial trabaja sobre **su propia copia**. Una importación crea o modifica un borrador. La línea, el público, las pruebas y la publicación se administran por separado en [Agentes IA](bots-ia.md).

## Habilitar la plantilla de Nueva Acrópolis

1. Como superadministrador, abre **Admin → Cuentas**. Elige **Nueva Cuenta** o **Editar** en la filial correspondiente.
2. Marca **Mostrar la plantilla oficial de Nueva Acrópolis al crear agentes** y guarda. La opción viene desactivada. El cambio queda registrado con cuenta, actor, fecha y valor anterior y nuevo.
3. En esa cuenta, un administrador con acceso a **Agentes IA** y **Chats** abre **Agentes IA → Nuevo agente**. Si la pantalla ya estaba abierta, actualiza la lista. La primera vez se muestra directamente el formulario nuevo.
4. Elige **Importar skill Nueva Acrópolis**, lee los datos que podrá pedir y despliega las ocho instrucciones. Escribe el nombre y pulsa **Crear borrador**. Para empezar sin voz ni reglas, elige **Empezar en blanco**.
5. Completa la información verificada y la Agenda de la filial. Revisa las reglas y haz una prueba privada antes de activar la línea.

La voz define presentación y trato. Las ocho filas son editables y locales. Por ejemplo, al retirar la fila de datos opcionales comprueba que la solicitud deja de incluir edad y celular. Las otras copias permanecen iguales.

En un agente con esa voz, abre **Archivo** (las dos flechas, **Importar o exportar agente**) y pulsa **Comparar con la plantilla**. Puedes comprobar la versión de voz, los datos solicitados y las filas iguales, propias, personalizadas o ausentes. La comparación usa el último borrador guardado y es de solo lectura. Una copia recibida por archivo admite comparación por contenido si la filial tiene el catálogo habilitado. No adquiere procedencia oficial.

Desmarcar la opción en Admin corta el acceso directo al catálogo, incluso si alguien conservó una vista previa. Se mantienen los agentes creados, su voz, sus cambios y las opciones de empezar en blanco o importar un archivo.

## Duplicar o compartir una configuración

1. Guarda el agente de origen. En **Archivo → Exportar**, marca únicamente las secciones que quieras copiar.
2. Pulsa **Revisar archivo** y abre cada sección. Comprueba que el texto y las imágenes pueden compartirse. Usa **Atrás** para corregir la selección o cancela y edita el agente original. **Descargar archivo** genera un JSON firmado.
3. En la misma cuenta u otra filial de la misma instalación, abre **Nuevo agente → Importar archivo**. Para duplicar, elige **Crear agente nuevo** y dale otro nombre. Para cambiar una copia existente usa **Archivo → Importar archivo** y comprueba el destino.
4. Selecciona las secciones que quieras recibir. En instrucciones generales puedes usar **Elegir filas**. Para recoger datos, revisa y acepta las reglas junto a sus filas de origen. Cuando corresponda, marca **Reemplazar** expresamente.
5. Pulsa **Comparar**. Comprueba agente, revisión y diferencias. Confirma con **Crear borrador** o **Guardar cambios**. **Atrás** permite revisar antes de guardar. Cerrar la comparación descarta la operación.

| Selección | Resultado |
| --- | --- |
| Solo base de voz | Copia el estilo institucional. Un agente nuevo queda sin instrucciones ni recogida de datos. Uno existente conserva sus reglas. |
| Personalidad y tono | Copia los ajustes locales de estilo. La base de voz se elige aparte. |
| Instrucciones de atención | Copia temas, límites y filas generales elegidas. Al combinar se conservan los temas y límites locales ya definidos. |
| Reglas de solicitudes | Incluye los datos configurados y sus filas vinculadas. Las pausas se conservan. Una regla sin su fila de origen requiere corrección en el agente original. |
| Ejemplos ficticios | Requiere confirmar que son inventados. Se excluyen ejemplos con indicios de datos personales reconocibles. |
| Información verificada | Copia las entradas seleccionando la sección completa. Revisa horarios, precios y ubicaciones. |
| Agenda | Copia fichas y sesiones. Las referencias a eventos de cada cuenta se quedan en esa cuenta. |
| Imágenes | Con Agenda se vinculan a sus fichas nuevas. Solas pasan a la biblioteca. Al omitirlas, las fichas importadas pierden también su condición de envío. |

**Ejemplo entre filiales.** Alfa exporta voz, instrucciones y reglas. Beta, sin acceso al catálogo, puede elegir solo la voz y conservar su horario, agenda y reglas. Si después desea la recogida de solicitudes, vuelve a importar el mismo archivo, marca las reglas y revisa qué cambiaría. Actualizar el borrador deja la publicación anterior en servicio hasta una nueva prueba y activación voluntaria.

## Copias entre instalaciones

Si Clarín no puede verificar el origen de un archivo, puede tratarse de otra instalación, de un cambio de clave o de un archivo modificado. La comprobación local sigue siendo obligatoria para actualizar un agente existente.

1. Abre **Importar archivo**. Si reconoces el origen y confías en él, elige **Revisar como copia externa**. El destino queda limitado a un agente nuevo.
2. Escribe el nombre. Elige las secciones o pulsa **Seleccionar todo**. Para copiar las reglas de solicitudes, acepta expresamente los datos permitidos.
3. Pulsa **Comparar**. Revisa las instrucciones, los ejemplos, las fechas y las imágenes. Si coinciden con lo que esperas, marca la revisión y pulsa **Crear borrador**. Ante una duda, cancela y comprueba el archivo con quien te lo entregó.
4. Revisa en **Agenda** si corresponde confirmar reservas y si el equipo asumirá los recordatorios. Ambos ajustes quedan desactivados en la copia externa. Comprueba la conversación en **Prueba privada** antes de publicar.

La cuenta de destino necesita acceso local a la plantilla para incluir la voz de Nueva Acrópolis en esta modalidad. En su ausencia se omite la voz y puedes copiar las demás secciones. La copia no adquiere procedencia oficial. Se validan el formato, las secciones, las instrucciones vinculadas, las imágenes y los límites de almacenamiento. La comparación incluye todo el contenido del archivo y caduca a los diez minutos. Editarlo exige volver a comparar.

## Privacidad y validez

- El archivo es legible por quien lo reciba. La firma garantiza integridad, no confidencialidad. Comparte el archivo por un canal autorizado y elimina las copias que ya no necesites.
- Se excluyen claves de integración, conversaciones, memoria de personas, permisos, líneas, destinatarios, identificadores de eventos locales, resultados de prueba y publicaciones. Los filtros de texto detectan algunos patrones de credenciales y datos personales. Revisa manualmente nombres, imágenes y texto libre. Desmarcar Agenda deja intactas las fechas que alguien haya escrito en una instrucción.
- Las filiales **no intercambian claves**. El servidor verifica el formato `clarin-agent`, esquema 1, con una firma HMAC-SHA256 basada en su `JWT_SECRET`. Archivo, comparación y catálogo tienen propósitos de firma distintos. La voz se identifica por versión y huella de su recurso inmutable.
- La rotación de la clave invalida las firmas anteriores y las comparaciones en curso. Los agentes ya guardados se conservan. Vuelve a exportarlos desde la instalación actual para actualizar un borrador local. Para crear un borrador independiente desde otra instalación, revisa la copia externa. Nunca copies el secreto entre instalaciones para importar un archivo.
- El archivo firmado carece de fecha de caducidad propia. La autorización de una comparación dura **10 minutos** y queda vinculada a cuenta, gestor, sesión, selección y revisión de destino. Cambiar de sesión, rotar la clave de OpenAI o editar el destino obliga a comparar otra vez.

## Límites y recuperación

| Situación | Cómo continuar |
| --- | --- |
| La cuenta ya tiene 20 agentes | Abre un agente existente y revisa una actualización selectiva. |
| Faltan filas disponibles | Máximo de 20 instrucciones, 1.000 caracteres por fila y 8.000 en total. Con 17 filas locales caben hasta 3 nuevas. Omite secciones o filas generales, o confirma un reemplazo. |
| No hay espacio para las imágenes | Hasta 8 imágenes distintas por agente, 40 en biblioteca y 5 MiB por imagen JPEG o PNG. El JSON admite 55 MiB. Comprueba la cuota o vuelve a comparar sin imágenes. La biblioteca reutiliza imágenes idénticas de la propia cuenta. |
| El archivo está incompleto o alterado | Vuelve a descargarlo desde el agente original. Si la versión de voz o el esquema son incompatibles, verifica la versión de Clarín. |
| Ha cambiado el borrador o la sesión | Actualiza la lista, vuelve a elegir el destino y revisa de nuevo los cambios. |
| El guardado quedó sin confirmar | Actualiza la lista para comprobar si se guardó. Un reintento dentro del mismo diálogo, con la misma operación y selección, evita crear duplicados. Abrir otro diálogo inicia una operación distinta. |

Las vistas previas no reservan un agente ni guardan imágenes. Una confirmación fallida deja los objetos temporales en limpieza hasta que puedan retirarse. Una transferencia que conserva el mismo borrador mantiene las pruebas previas. Un cambio efectivo exige volver a probar antes de publicar.

## Pruebas reproducibles

Usa datos ficticios. Las pruebas de interfaz interceptan las llamadas externas. Los casos de almacenamiento requieren servicios locales desechables y se omiten si no están configurados.

Desde `backend`, para la parte de integración configura `CLARIN_BOTS_TEST_DATABASE_URL` con la base local aislada `clarin_bots_test` en `127.0.0.1` y permiso de crear bases temporales. Para imágenes usa además `CLARIN_META_TEST_MINIO=1`, `MINIO_ENDPOINT` en `127.0.0.1` y credenciales de prueba en `MINIO_ACCESS_KEY` y `MINIO_SECRET_KEY`.

```sh
go test -count=1 ./internal/agentfile
go test -count=1 -v -run '^Test(AdminAgentCatalog|AgentTransfer)' ./internal/api
```

Desde `frontend` se comprueban permisos, selección, cancelación y doble clic.

```sh
npx vitest run src/app/dashboard/admin/AdminPage.test.tsx src/components/bots/AgentTransferDialog.test.tsx
```

Desde la raíz, con la interfaz de prueba disponible en `PLAYWRIGHT_BASE_URL`, se comprueban la copia de voz en móvil y la revisión de una copia externa en móvil y escritorio.

```sh
npx playwright test tests/ai-bots.spec.ts --project=chromium -g 'copiar solo la voz|revisar copia externa'
```

Comprueba en la salida de Go que se ejecutaron los casos de PostgreSQL y MinIO. Las verificaciones cubren dos filiales, revocación del catálogo, edición independiente, archivo alterado, caducidad, conflictos de revisión, límites, reutilización de imágenes, limpieza tras una carga interrumpida y publicación anterior intacta.
