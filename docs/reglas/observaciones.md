# Observaciones · acuerdos verificables

Los identificadores son estables. La cobertura estructural y las pruebas de uso se revisan por separado.

## OBS-01 · Ventana reutilizada

Leads y Eventos abren ObservationListHistory, que usa ObservationHistoryModal. Programas y Asistencia comparten ese mismo diálogo, con el contexto de cada acceso, también en móvil. Mantener la expansión en línea del historial de Contactos. Una nota larga se amplía por separado. Al abrir el historial completo, conservar la fila de origen.

## OBS-02 · Propuesta pendiente

Abrir siempre maximizada en escritorio requeriría un cambio de producto independiente. El tamaño actual tampoco constituye una regla permanente. No alterar el tamaño durante una tarea de documentación.

## OBS-03 · Identidad y permisos

- Save observations on the verified Contact and show one history with author, timestamp and source across all linked opportunities, event memberships, chats and programs. Keep unlinked records isolated until ownership is established. Preserve operational call and academic references.

Respetar los modos de consulta, solo añadir y gestión. Un cambio de cuenta, contacto, matrícula o sesión invalida la acción anterior. En el servidor comprobar la autorización, el origen y la pertenencia del cursor a la misma consulta. El historial común no convierte una nota de asistencia en una nota editable desde otro programa.

## OBS-04 · Borrador y regreso al origen

- Keep the Contact composer free-form and support Ctrl/Cmd+Enter. Preserve existing interaction types, provenance, authors and timestamps. Keep academic history read-only outside its source. Opening Message temporarily maximizes the CRM window. Restore the previous mode, geometry, scroll, expansion and focus when closing it.

Conservar el borrador protegido de Asistencia al refrescar o cancelar un descarte. Una respuesta tardía no borra texto posterior ni cambia de matrícula. La protección al cerrar se activa por acceso. Comprobar foco, desplazamiento y origen con teclado y puntero.

## Verificación

Ejecutar `python3 -B scripts/qa/observaciones.py` para comprobar las conexiones. En frontend ejecutar `npx vitest run src/components/programs/ObservationHistoryModal.test.tsx src/components/crm-detail/ObservationListPreview.test.tsx`. Si cambia la interfaz, probar además las cuatro entradas en escritorio y móvil. Si cambian las consultas, incluir el historial de dos cuentas y dos matrículas con PostgreSQL sintético.
