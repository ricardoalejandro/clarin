# Difusiones

El listado de destinatarios se prepara antes de enviar. Un contacto puede haber cambiado de preferencias o haber salido de un evento mientras esperaba su turno. La captura histórica de la campaña sirve como referencia, nunca como permiso para escribirle.

- **Selección.** Mantener los filtros de [Contactos](contactos.md) y distinguir el conjunto filtrado de la página cargada. Rechazar los filtros avanzados inválidos para evitar ampliar accidentalmente la audiencia. Mostrar los contactos no elegibles en el recuento que corresponda.
- **Entrega.** Comprobar que exista un contacto vigente de la cuenta antes de enviar. Excluir los grupos, las bajas y los destinatarios marcados para no contactar. Si falla la comprobación de privacidad, omitir el envío. En una difusión de evento exigir también la participación activa.
- **Reintento individual.** Validar que el destinatario pertenece a esa campaña, que el estado sea `failed` y que siga cumpliendo los requisitos. Una baja posterior sigue siendo vinculante.
- **Formularios compartidos.** Preservar el borrador de Programas al ocultar la ventana e impedir que una ventana suspendida procese atajos o confirme dos veces. Las campañas de anuncios de Meta tienen su propio circuito.

## Comprobación

Revisar `frontend/src/components/CreateCampaignModal.tsx` y `CampaignService.validateRecipientPrivacy` en `backend/internal/service/service.go`. Probar cambios de preferencias y de participación entre la selección y el envío con destinatarios ficticios. Referencias en `backend/internal/api/campaign_contacts_test.go`, `backend/internal/service/group_campaign_boundary_test.go` y `frontend/src/components/programs/ProgramCampaignSuspension.test.tsx`.
