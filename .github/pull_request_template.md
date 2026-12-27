## Qué cambia

Indica el comportamiento observable, las cuentas afectadas y las dependencias de otros PR.

## Entrega

- [ ] Revisé si el cambio merece aparecer en Novedades. Si el usuario puede notar y entender una mejora relevante, expliqué en palabras sencillas qué cambia y dónde en `backend/internal/api/novedades.txt`, con la versión `1.0.N` de este PR. Omití los detalles internos y los ajustes imperceptibles. Si ninguna mejora lo justifica, dejé la última entrada intacta.

- [ ] Añadí un manifiesto nuevo en `deploy/portainer/changes/` para los cambios desplegables o expliqué por qué este PR no cambia el sistema activo.
- [ ] Identifiqué servicios, procesos auxiliares, almacenamiento y nombres de variables nuevas. Excluí datos reales, credenciales, valores privados y respaldos.
- [ ] Declaré el impacto en PostgreSQL. Si corresponde, incluí las migraciones Goose, su comprobación y la inicialización de cuentas existentes y futuras.
- [ ] Validé el manifiesto contra la base real del PR y revisé el orden de publicación.

## Evidencia

Indica revisión, pruebas ejecutadas, resultados y limitaciones. Si hay migraciones, incluye instalación limpia, actualización sobre la versión anterior con datos sintéticos, repetición y fallo controlado.

## Recuperación

Explica si la versión anterior puede leer y escribir después del cambio. Indica cómo conservar las escrituras nuevas y cualquier paso que necesite autorización independiente.

La fusión no publica en producción. La activación y la reversión son decisiones manuales separadas. [Guía de entrega](../deploy/portainer/OPERATIONS.md).
