# Pizarras

Excalidraw aporta el motor de edición. Clarín conserva la autoridad sobre documentos, revisiones, recursos, permisos y colaboración. Mantener la versión exacta del motor, los avisos de licencia y el control de conexiones externas.

- **Guardado.** Conservar la secuencia de base, la operación y su contenido ante una respuesta incierta. Una confirmación válida por WebSocket evita una segunda escritura. Si hace falta reconciliar la escena, recuperar el resultado del mismo intento antes de aplicar otro cambio. Nunca sobrescribir silenciosamente el trabajo concurrente.
- **Recuperación.** Ante un rechazo, una espera o un exceso de tamaño, mantener la copia editable y mostrar qué se puede reintentar. Medir el cuerpo que se transmite y distinguir un cambio parcial de una escena completa. Evitar que el aviso desplace el lienzo durante un trazo.
- **Acceso.** Resolver cuenta y permisos en el servidor para cada carpeta, documento, invitación, recurso y conexión. Volver a validar el acceso antes de entregar la escena. Preservar las revisiones y los recursos que todavía tengan referencias.
- **Compatibilidad.** Abrir y volver a guardar documentos anteriores sin perder campos desconocidos. Mantener el adaptador de Clarín y los recursos autorizados. Una actualización del editor requiere comprobar formato, origen de las conexiones y licencias.

## Comprobación

Revisar `frontend/src/lib/whiteboardsSave.ts` y [el diagnóstico de guardado](../quality/pizarras-diagnostico.md). Reproducir confirmación perdida, edición simultánea, retirada de acceso y reapertura de un archivo antiguo. Referencias en `frontend/src/lib/whiteboardsSave.test.ts`, `frontend/src/lib/whiteboardFormatCompatibility.test.ts` y `backend/internal/api/whiteboard_ws_authorization_test.go`.
