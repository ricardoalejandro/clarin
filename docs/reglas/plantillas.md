# Plantillas de diseño

Estas reglas cubren el editor de documentos imprimibles. Las plantillas de mensajería corresponden a [WhatsApp API](whatsapp-api.md). Los modelos de etapas y las encuestas siguen sus propios contratos.

- **Edición.** Teclado, menú contextual y barra de herramientas comparten las condiciones de ejecución. Respetar objetos bloqueados, selección, agrupación, edición de texto y operaciones pendientes. Un atajo global no debe interceptar la escritura dentro de un texto.
- **Archivo.** Mantener compatibles los diseños históricos admitidos y el formato de Fabric. Validar dimensiones, orientación, tipos de objeto, origen de imágenes, tamaño y profundidad en el servidor. Una vista previa correcta no prueba que el documento se pueda guardar, exportar y volver a abrir.
- **Datos dinámicos.** Resolver solo los marcadores que siguen presentes en el diseño, incluidos los de grupos anidados. Verificar permisos, cuenta y contacto al preparar cada destinatario. El identificador de una oportunidad nunca sustituye al del [contacto](contactos.md).
- **Recursos.** Conservar las referencias a imágenes y miniaturas de la cuenta. Al cancelar una generación, detener las consultas pendientes y descartar resultados tardíos de otra selección.

## Comprobación

Seguir `frontend/src/app/dashboard/documents/[id]/page.tsx` y `backend/internal/domain/document_validation.go`. Probar un diseño antiguo, un marcador eliminado, un texto bloqueado y una cancelación. Referencias en `frontend/src/lib/fabric/editorCommands.test.ts`, `frontend/src/lib/documents/prepareDocumentRecipients.test.ts` y `backend/internal/domain/document_validation_test.go`.
