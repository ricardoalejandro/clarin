# Leads y oportunidades

- Lead detail changes stage through a viewport-aware portaled listbox limited to the current pipeline plus canonical `Sin etapa` (`stage_id: null`). It must reuse board mutation/reconciliation/rollback and existing won/lost/reopen confirmations; lost keeps its required reason.

El tablero y la ficha respetan las [reglas compartidas del CRM](contactos.md). Probar dos oportunidades de la misma persona en pipelines diferentes. Cambiar la etapa de una no modifica la otra. Eliminar una oportunidad conserva el historial del contacto verificado. Una solicitud relativa a un participante de Evento no crea una oportunidad.
