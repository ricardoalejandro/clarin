# Comprobaciones para revisar la entrega

Se usó la revisión de partida `367ee36`. Las pruebas corrieron en una máquina de desarrollo con PostgreSQL 16, Redis, MinIO y Chromium desechables. Los usuarios, identificadores, teléfonos, permisos y contenidos son de prueba. La aplicación se comprobó con el servidor Go, el frontend de producción y una sesión iniciada por el formulario de Clarín en el mismo origen local. Otros recorridos interceptan HTTP y WebSocket para reproducir estados que requieren proveedores externos.

**Límite de la evidencia.** No se utilizaron autorizaciones comerciales reales, no hubo anuncios activos, gasto ni envío de mensajes a terceros. Las credenciales y respuestas de Meta, WhatsApp y OpenAI se simularon. Los dos vídeos de revisión sirven de ensayo. Antes de enviarlos a Meta, repetir los recorridos con una aplicación y destinatario de prueba autorizados y grabar la recepción efectiva en WhatsApp. Consultar la [guía del proveedor](../whatsapp-cloud-tech-provider.md).

## Qué revisar

| Sección | Caso probado | Resultado que debe mantenerse |
| --- | --- | --- |
| [Estudio Meta](../estudio-meta.md) | Guardar borradores, adaptar formatos entre redes, confirmar desde otra pestaña, cancelar, renovar permisos y recuperar una solicitud con resultado incierto | Cambiar de red no publica la pieza original. Cambiar de cuenta, sesión autorizante, destino o catálogo exige volver a comprobar la autorización. Una respuesta incierta no se reenvía automáticamente. |
| Actividad → Campañas | Crear 32 borradores desde el navegador con PostgreSQL, seleccionar dos páginas, recargar y retirar uno | El resumen muestra 32 elementos aunque la primera página muestre 30. Tras retirar uno quedan 31 y el borrador conserva su contenido. La agrupación es privada y local. |
| Publicidad | Preparar los pasos de una campaña, revisar segmentación y unidades de presupuesto, consultar resultados y exportar | La creación de campaña, conjunto y anuncio exige pausa. La activación pide una segunda decisión. La vista de campañas en Clarín no ejecuta operaciones en Meta. |
| [Biblioteca](../meta-archivos.md) | Privacidad por usuario, cuenta y membresía, versión del objeto, caducidad y recuperación de cargas | Las credenciales y los enlaces temporales no se comparten entre operadores. El original se mantiene privado. |
| [Chat API](../whatsapp-cloud-envios.md) | Onboarding de coexistencia, historial, repetición de webhooks, ecos, edición, identidad privada, mensajes con archivo, baja y ventana de servicio | Las importaciones y los ecos no disparan el asistente. El hilo correcto recibe el archivo tardío. La baja vigente prevalece sobre la selección de una plantilla. |
| [Bots con IA](../bots-ia.md) | Borrador, prueba privada, publicación piloto por QR o Cloud, intervención manual y revocación | El operador puede pausar por conversación. La respuesta pendiente debe volver a validar la publicación, el destino y la autorización. Los flujos anteriores siguen accesibles. |
| Tareas | Alta rápida, borradores por lista, calendario, selección, teclado, ratón, movimiento, vista acoplada, fallos y respuestas tardías | Cambiar de lista durante una escritura no arrastra datos de otra lista. Una edición local más reciente se conserva. Se prueban también las restricciones al retirar contenedores. |
| [Plantillas](plantillas-estudio.md) | Abrir un diseño anterior, editar capas, ordenar, cambiar paleta, deshacer, exportar y guardar una copia para redes | El diseño se conserva editable. La copia para redes se revisa por separado antes de subirla. |
| [Pizarras](pizarras-diagnostico.md) | Escenas pesadas, escrituras consecutivas, copia editable y límites del servidor | Solo diagnóstico. La prueba de duplicación de una vista de Tareas incluye la revisión de acceso que exige el contrato vigente. El producto Pizarras se mantiene sin cambios. |

### Rendimiento observado

Se midió el tiempo desde un evento de entrada hasta consultar la geometría actualizada del campo de Chat API, con 300 conversaciones sintéticas. Cada pasada tomó 30 muestras y descartó las cinco de calentamiento. Las medianas anteriores fueron 22,7 y 29,3 ms. Las posteriores fueron 3,4 y 3,5 ms. Los percentiles 90 posteriores fueron 5,9 y 4,7 ms. Estas mediciones de Chromium local se refieren al trabajo de interfaz en ese escenario. No miden la entrega por WhatsApp ni la latencia de Internet.

## Base de datos, privacidad y recuperación

1. Instalar la versión anterior y cargar una cuenta, un contacto con exclusión de comunicaciones, un chat con mensajes y una tarea. Ejecutar las seis migraciones y repetir el comando. El registro pasa de 22 a 28 entradas y la comprobación de estado confirma los mismos identificadores y sumas que en una instalación limpia. Los datos anteriores sobreviven.
2. Introducir un conflicto de nombre en el laboratorio antes de crear el último índice. Comprobar que la transacción deja 27 migraciones registradas, sin la tabla parcial de campañas. Preservar y renombrar el objeto de prueba. Reanudar y comprobar las 28 entradas. También se probó el fallo intermedio en el esquema de permisos comerciales.
3. Verificar roles, dos cuentas de un mismo usuario y dos usuarios distintos en una cuenta. Intentar asociar actividad ajena, mezclar una revisión antigua en la selección, crear una campaña desde dos pestañas y retirar una membresía. Comprobar que el lote se revierte completo si un elemento no se puede asociar y que los permisos retirados dejan de servir.
4. Seguir el [manifiesto de entrega](../../deploy/portainer/changes/20270101-estudio-meta.json) antes de habilitar el sistema. La versión anterior desconoce los nuevos estados de envío y permisos. Conservar las escrituras y conciliar en el proveedor cualquier solicitud pendiente antes de decidir la recuperación.

## Cómo repetir las pruebas

- En `backend` ejecutar `go test -count=1 ./...`, `go vet ./...` y `go build ./cmd/server`. Las integraciones optativas requieren bases sintéticas locales con el sufijo que comprueba cada suite, Redis y MinIO aislados. Consultar las variables de las pruebas y de las guías de cada módulo. Nunca apuntar los escenarios destructivos a producción.
- En `frontend` ejecutar `npm run typecheck`, `npm run test:unit` y `npm run build`. La compilación también comprueba las variantes sin conexión y los artefactos de Pizarras.
- Desde la raíz, con `PLAYWRIGHT_BASE_URL` en el origen de prueba local, ejecutar las pruebas de Chromium de `tests/meta-*.spec.ts`, `tests/cloud-*.spec.ts`, `tests/ai-bots.spec.ts`, `tests/templates-studio.spec.ts`, `tests/task-board-drag.spec.ts` y `tests/task-workspace-refinement.spec.ts`. Activar `CLARIN_TEMPLATES_STUDIO_QA=1` y `CLARIN_VISUAL_REFERENCE=1` para incluir la revisión visual. No utilizar credenciales personales ni conexiones externas reales.
- Los controles de instalación y actualización se complementan con las pruebas Python de `deploy/portainer` y `deploy/validation`. Validar el manifiesto contra el commit exacto antes de preparar una publicación.

La cobertura sintética no certifica la elegibilidad de una línea, las aprobaciones o los permisos concedidos por Meta, la entrega física ni el coste de OpenAI. La descarga directa de la biblioteca pública externa de Pizarras tuvo una restricción de red en la máquina. La comprobación con el archivo público se describe en el [diagnóstico](pizarras-diagnostico.md).
