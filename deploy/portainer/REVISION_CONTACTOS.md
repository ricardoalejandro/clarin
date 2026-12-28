# Publicación de la revisión de contactos

La migración `202612290001_contact_review` añade tablas e índices vacíos. El primer arranque no unifica contactos. La consulta de sugerencias puede registrar conflictos para que la pérdida posterior de una prueba de identidad no anule la protección.

## Compatibilidad

El verificador de la versión 1.0.76 rechaza un catálogo que ya contiene la nueva migración. El servidor anterior tampoco aplica la nueva validación de confirmaciones, el manejo de rutas de chats agrupados ni las protecciones de Google. El manifiesto declara `compatible: false`. El bloqueo `review_configuration_storage_or_incompatibility` exige revisión y un plan coordinado de cambio de versión conforme a [Operaciones](OPERATIONS.md). No se debe desactivar el control ni iniciar una actualización automática.

## Preparación

1. Identificar el SHA que realmente está publicado mediante el manifiesto o recibo vigente. Revisar su relación con el SHA de destino, el resultado de `validar` y los cambios acumulados. Si no hay evidencia, mantener pendiente la publicación.
2. Comprobar en una copia aislada que la versión actual parte de un catálogo íntegro. Probar el respaldo y su restauración fuera del servicio activo. Registrar la hora de corte y los recuentos por cuenta de contactos, oportunidades, conversaciones, mensajes, participaciones y exclusiones. Guardar la evidencia fuera de Git, sin publicar datos personales.
3. Preparar imágenes del mismo origen para backend, mcp-file-egress y frontend. Acordar la ventana de mantenimiento y la recuperación hacia adelante. No hay claves nuevas ni traslado de objetos. Reservar espacio para los recibos privados en PostgreSQL y sus respaldos.

## Activación autorizada

1. Tras la autorización específica y la revisión de compatibilidad, suspender las escrituras del servidor anterior, incluidas las de sincronización. Verificar que no queden procesos antiguos aceptando confirmaciones.
2. Usar el migrador de destino para aplicar las pendientes. Comprobar el catálogo, sus huellas, las tablas de la revisión y los recuentos previos. Verificar que no haya operaciones aplicadas por el arranque.
3. Publicar los tres servicios juntos. Comprobar contenedores, salud, registros, versión de API, cabeceras, interfaz y manifiesto de uso sin conexión. Pedir la recarga de las pestañas antiguas.
4. En una cuenta de prueba, confirmar que una selección individual permite comparar, que una selección masiva no permite unificar y que una revisión vencida falla sin escrituras. Revisar descartes, conflictos, dos oportunidades distintas, etapas, historial y exclusiones.
5. Con líneas de prueba autorizadas verificar entrada, respuesta, citas y reacciones por dirección privada y teléfono, separación por línea y rechazo ante cambio de titular. Confirmar con una cuenta de Google de prueba que se mantiene únicamente el vínculo elegido y que un error no genera otra alta. Registrar el resultado y reanudar el servicio una vez verificado.

## Incidencias

Detener las confirmaciones si falla alguna comprobación y conservar los registros de auditoría y los recibos privados. Verificar en modo lectura qué operaciones se aplicaron antes de intentar otra acción. Si hubo escrituras posteriores, conciliarlas con el respaldo en un entorno aislado antes de preparar una corrección hacia adelante. Una restauración o reparación de datos necesita autorización independiente. Nunca ejecutar una migración descendente, restaurar automáticamente ni volver a habilitar escritores antiguos sobre contactos ya consolidados.
