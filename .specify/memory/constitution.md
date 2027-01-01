<!--
Cambio 1.0.0 → 2.0.0. El principio I pasa de compilación exclusivamente en Docker
y despliegue automático a pruebas por cambio y publicación autorizada.
Se alinean instrucciones de implementación, planificación y pruebas.
-->

# Constitución de Clarín para Spec Kit

[AGENTS.md](../../AGENTS.md) es la referencia del proyecto. Esta constitución
explica cómo aplicar sus acuerdos al especificar, planificar y verificar. Las
especificaciones históricas documentan el alcance de su momento.

## Principios fundamentales

### I. Pruebas y alcance

Cada cambio funcional exige añadir o actualizar una prueba unitaria en la capa
estable más cercana. Para corregir una regresión, demostrar que la prueba detecta
el fallo y luego que pasa. Complementarla con integración, navegador y compilación
según el riesgo. Aplicar la [guía de calidad](../../.codex/skills/clarin-quality-assurance/SKILL.md).
El análisis por sí solo no autoriza ediciones, fusión ni despliegue.

### II. Datos y seguridad

Respetar `account_id`, los permisos efectivos y el vínculo verificado con el
contacto. Parametrizar valores SQL con pgx (`$1`, `$2`…) y restringir los
identificadores dinámicos a listas permitidas. Evitar datos sensibles en registros.

Todo cambio de esquema nuevo requiere una migración Goose inmutable en
`backend/pkg/database/migrations/`, su poscondición, pruebas de instalación y
actualización con PostgreSQL sintético, compatibilidad y plan de recuperación.
Conservar las migraciones históricas de Go. Seguir el [procedimiento de base de
datos](../../DEVELOPMENT.md#3-base-de-datos) y la [guía de migraciones](../../.codex/skills/clarin-database-changes/SKILL.md).

### III. Interfaz

Preservar la coherencia visual de Clarín, la respuesta inmediata, la accesibilidad,
el foco y los borradores. Reutilizar los componentes del módulo y la paleta
Tailwind emerald/slate cuando corresponda. Aplicar el [sistema de diseño](../../.codex/skills/clarin-interface-design-system/SKILL.md).

### IV. Tiempo real

Para cambios visibles en tiempo real, reconciliar el estado canónico y enviar
eventos WebSocket solo a destinatarios autorizados. Mantener los contratos de
versión, deduplicación y orden. No sustituir eventos por sondeos periódicos.

### V. Identidad

Usar el normalizador establecido en la frontera correspondiente. Para importar
desde Kommo, seguir [la guía de importación](../../.codex/skills/clarin-kommo-integration/SKILL.md).
Un identificador de WhatsApp no es un teléfono. La integración API de Kommo
permanece inactiva salvo solicitud expresa.

### VI. Caché

Tras una escritura confirmada, invalidar las claves Redis afectadas en el ámbito
correcto. Conservar los tiempos de expiración y evitar respuestas obsoletas.

### VII. Cambios enfocados

Revisar la implementación, sus consumidores y las pruebas antes de editar.
Conservar el trabajo ajeno. Registrar en el mismo PR cualquier cambio autorizado
de comportamiento, su motivo, la regla actualizada y la prueba asociada.

## Flujo de trabajo

1. Leer las instrucciones de la raíz y las guías locales aplicables. Desde la
   raíz, ejecutar `python3 -B scripts/qa/reglas.py leer <rutas...>` sustituyendo
   el marcador por las rutas previstas. Repetir al ampliar el alcance.
2. Al preparar la especificación y el plan, registrar en **Constitution Check**
   los acuerdos vigentes, el comportamiento observado, la propuesta, los accesos
   afectados y los criterios de aceptación. Antes de sustituir un acuerdo,
   revisar la decisión anterior. Si la intención es ambigua, detener solo ese
   punto para aclararlo.
3. Verificar las versiones en [go.mod](../../backend/go.mod), [package.json](../../frontend/package.json)
   y [las instrucciones de frontend](../../frontend/AGENTS.md). Organizar el cambio
   según los límites reales del módulo y sus pruebas.
4. Al revisar el cambio, ejecutar `python3 -B scripts/qa/reglas.py verificar`
   además de las pruebas aplicables. Informar de resultados, riesgos y pasos
   pendientes. La revisión de reglas no sustituye pruebas funcionales.
5. Seguir el [flujo de PR](../../.github/pull_request_template.md). La fusión y
   la publicación son decisiones separadas. Solo con autorización de despliegue
   del PR concreto, seguir el [pase manual por Portainer](../../deploy/portainer/OPERATIONS.md)
   hasta comprobar el entorno real.

## Selección de la especificación

Antes de cualquier hook de Git, comprobar alcance y rama según la raíz.
En modo análisis no se crea una rama ni se modifican archivos. Para un PR
nuevo, partir de `origin/main` actualizado con una rama `codex/` dedicada.
Si ya existe la rama de la tarea, conservarla sin crear otra. Mantener
desactivado el commit automático y preparar solo los cambios revisados.

En una rama de trabajo `codex/`, identificar el directorio de la tarea antes
de llamar a los scripts de Spec Kit. El identificador numérico pertenece a la
especificación. Comprobar el nombre de la rama real por separado. Para cada
invocación, sustituir el ejemplo por la carpeta comprobada.

```bash
SPECIFY_FEATURE=005-reglas-por-ambito \
SPECIFY_FEATURE_DIRECTORY=specs/005-reglas-por-ambito \
bash .specify/scripts/bash/check-prerequisites.sh --json --paths-only
```

Pasar ambas variables también a las demás consultas de requisitos y al crear
un plan. Confirmar la ruta resuelta antes de escribir. Evitar depender del
último valor compartido en `.specify/feature.json`. Conservar los planes ya
existentes. Las notas de cada cambio pertenecen a su carpeta en `specs/`.
Nunca regenerar `AGENTS.md` automáticamente desde los planes.

## Gobernanza

Proponer enmiendas y aplicar las aprobadas por el responsable del proyecto.
Actualizar las instrucciones afectadas y conservar el motivo en el historial.
Incrementar la versión mayor al redefinir un principio, la menor al añadirlo
y el parche al aclarar la redacción.

**Versión** 2.0.0 · **Ratificada** 2026-04-14 · **Última enmienda** 2027-01-01
