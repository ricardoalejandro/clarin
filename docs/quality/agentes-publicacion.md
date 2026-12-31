# Publicación coordinada de Clarín Agents 1.0.84

Esta entrega requiere el procedimiento de [Operaciones](../../deploy/portainer/OPERATIONS.md) para cambios con revisión manual. El manifiesto mantiene los bloqueos de compatibilidad y actualización de datos. Fusionar el código no activa el seguimiento.

## Antes de actualizar

1. Comparar el identificador exacto de la versión desplegada con la revisión aprobada. Revisar las diferencias acumuladas, el catálogo de migraciones, las huellas y las tres migraciones de esta entrega. Si difieren de la revisión probada, volver a evaluar el conjunto.
2. Verificar el respaldo y su restauración. Conservar la clave de cifrado existente, los artefactos anteriores y las evidencias de envíos en curso. No copiar credenciales, conversaciones ni datos de contacto a registros de diagnóstico.
3. En la ventana autorizada, detener nuevas escrituras, drenar la cola y los envíos y comprobar que no queden trabajadores de la versión anterior. Registrar los recuentos de cuentas, pilotos, publicaciones activas, pausas, reanudaciones, eventos y solicitudes. Revisar duración prevista y bloqueos en las tablas afectadas.
4. Validar los límites y el saldo del piloto. Un agente sin ajustes de contexto propios pasa a siete días y 12.000 tokens estimados. Pueden aumentar los tokens por respuesta. Cada revisión proactiva que consulta el modelo utiliza cuota, incluso si decide cerrar el seguimiento.

## Migración y comprobación

Ejecutar una sola vez el migrador de la revisión aprobada. Cada migración tiene su propia transacción. Un error en la segunda puede dejar la primera aplicada.

| Migración | Efecto y verificación |
| --- | --- |
| `202701080001_event_sessions` | Las fechas concretas, las fechas adicionales de la solicitud y el permiso de canal quedan a nulo en filas anteriores. Se conserva el intervalo original. |
| `202701080003_ai_suggestions` | Se copia el instante de reanudación anterior al nuevo límite de memoria. Antes de admitir escrituras, comprobar que ningún `context_after` difiera de `resumed_at` y que ningún `suggesting_since` tenga valor. No se reanuda ningún chat. Las propuestas y sus consumos adicionales empiezan vacíos. |
| `202701080004_ai_followups` | La cola empieza vacía y los perfiles previos mantienen desactivado el seguimiento. Comprobar el índice de vencimientos y los vínculos por cuenta. |

Comprobar los dos registros de migraciones y los recuentos anteriores. Publicar backend y mcp-file-egress coordinadamente, luego frontend. La versión anterior desconoce los campos nuevos y las decisiones de seguimiento. Evitar escrituras simultáneas de versiones distintas.

Verificar salud, versión, registros, carga de la aplicación y actualización de clientes sin conexión. En una cuenta de ensayo aislada comprobar [los cambios de modo](agentes-contexto.md), las pausas heredadas, dos fechas vigentes de una solicitud y la ausencia de inscripciones automáticas. Activar el seguimiento solo en el piloto elegido, con permiso, después de guardar, probar y confirmar la publicación.

## Si hay una incidencia

Pausar los agentes afectados y detener las salidas en la ventana autorizada. Mantener las tablas y los comprobantes. Conciliar los intentos inciertos con el proveedor antes de decidir cualquier acción manual. No reproducir mensajes vencidos ni reintentar automáticamente envíos inciertos. Si falla una migración, revisar qué transacciones quedaron confirmadas y resolver la causa antes de reintentar las pendientes. Preferir una corrección compatible con las escrituras nuevas. Cualquier reversión o restauración necesita autorización separada y un plan que preserve los datos posteriores.
