# Decisión 002 · Un historial común con permisos por origen

**Motivo.** Una persona puede tener varias oportunidades o participaciones. Duplicar notas en cada una pierde contexto al cambiar de pantalla y dificulta conservar el historial cuando se elimina una oportunidad.

**Decisión.** La identidad verificada organiza el historial general. La procedencia y el ámbito de autorización de cada registro determinan dónde se puede cambiar. El vínculo general no sustituye al vínculo específico con una matrícula o una sesión. Compartir el diálogo evita reconstruir su comportamiento por módulo.

**Consecuencia.** Ante un pedido para cambiar la ventana desde Eventos, revisar las entradas y pruebas de [OBS-01 a OBS-04](../reglas/observaciones.md). Distinguir la ventana compartida del historial en línea de Contactos. Se aprobó maximizar el historial en los cuatro accesos para leer y redactar sin perder el origen. Proteger la apertura desde el primer render, incluidos los estados de carga y error. Esta decisión resuelve la propuesta que quedó pendiente en el PR 85.

**Ejemplo de aceptación.** Un contacto con dos oportunidades y dos participaciones genera una nota desde la segunda oportunidad. Las fichas autorizadas ven esa nota una sola vez. Tras eliminar la oportunidad, el historial del contacto conserva la nota y su procedencia. Una persona de otra cuenta no obtiene esa información. Una nota académica no se vuelve editable desde una oportunidad. Este escenario requiere datos sintéticos e integración cuando se modifique la persistencia.
