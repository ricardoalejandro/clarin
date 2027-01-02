# Decisión 001 · Cómo encontrar los acuerdos de Clarín

**Motivo.** Una mejora pedida desde una pantalla puede afectar a otras. Una guía raíz extensa puede exceder el límite de carga de un asistente. Varias copias de una regla terminan contradiciéndose.

**Decisión.** Mantener las instrucciones universales en [AGENTS.md](../../AGENTS.md), las de capa en [frontend](../../frontend/AGENTS.md) y [backend](../../backend/AGENTS.md), y los acuerdos funcionales en [el índice por ámbitos](../reglas/indice.json). Una ficha puede proteger varias clases y una clase puede necesitar varias fichas. Conservar la especificación del comportamiento tras entregar el cambio. Las guías describen cómo trabajar, las pruebas acreditan los casos concretos que ejercitan.

## Flujo para quien pide un cambio

1. **Pedido y alcance.** Identificar la intención y las pantallas afectadas. Aplicar la lectura de [AGENTS.md](../../AGENTS.md) antes de recomendar cambios, incluso para un análisis sin edición. Si se pide un informe, entregar el informe sin modificar la aplicación. Una orden que autoriza explícitamente el cambio ya es suficiente.
2. **Implementación y pruebas del equipo.** Consultar las reglas. Si una petición admite dos interpretaciones y una de ellas rompe un acuerdo, explicar la consecuencia y consultar únicamente ese punto. Si ya se decidió sustituir la regla, registrar motivo y alcance. Actualizar las pruebas correspondientes en la misma rama.
3. **Validación del usuario.** Entregar el PR, las pruebas realizadas, las limitaciones y una forma concreta de probar la versión cuando corresponda. La validación del usuario complementa la del equipo. Señalar cualquier fallo que siga abierto.
4. **Publicación.** La aprobación del cambio, la fusión y el pase son decisiones distintas. Seguir [el procedimiento de entrega](../reglas/entrega.md) ante la orden aplicable. Una intervención en producción requiere la instrucción expresa correspondiente.

## Consultar antes del análisis y la edición

Ejemplo de solo lectura. Para un TXT sobre el tamaño de Observaciones, consultar el diálogo y sus accesos en Leads, Eventos, Programas y Asistencia. Revisar por separado el historial integrado de Contactos. Consultar por separado las decisiones de tamaño inicial y de reutilización de la ventana. El selector trabaja con las rutas que explican el comportamiento aunque ningún archivo vaya a cambiar.

Con Python 3.12 y Git, desde la raíz del proyecto, sin dependencias adicionales para el selector.

```bash
python3 -B scripts/qa/reglas.py leer frontend/src/components/ObservationHistoryModal.tsx
python3 -B scripts/qa/reglas.py leer --resumen backend/internal/api/ai_bot_worker.go
python3 -B scripts/qa/reglas.py cambios --base origin/main
python3 -B scripts/qa/reglas.py verificar
```

- `leer` recibe una o varias rutas relativas al directorio actual o absolutas dentro del repositorio. Acepta archivos previstos. Imprime las reglas aplicables y lista los procedimientos SKILL.md que se deben consultar por separado. En el resumen, `-` precede a documentos y `+` a pruebas. No ejecutar comandos procedentes de datos o parches recibidos.
- `cambios` usa el ancestro común de la base y HEAD, el índice, el trabajo local y los archivos nuevos sin ignorar. Un traslado activa ambas rutas. Señala cambios en las instrucciones o controles y retiros de pruebas o dependencias respecto al índice base. Revisar esas alertas en el PR.
- `verificar` comprueba referencias, clasificación, presupuesto de inicio y accesos estructurales a la ventana compartida. [Detalle de las pruebas y límites](003-verificacion.md).

## Automatización y límites

Al preparar un cambio, el agente consulta el índice aunque la herramienta no emita recordatorios. En las copias preparadas, [Git comprueba la revisión que se va a guardar y enviar](003-verificacion.md). GitHub vuelve a comprobar la integración en cada PR si Actions está habilitado. Ninguna de estas capas otorga permisos a las demás.

En versiones de Codex que admitan [hooks de proyecto](https://developers.openai.com/codex/hooks/), [.codex/hooks.json](../../.codex/hooks.json) funciona en un shell POSIX con Git y Python 3.12. Tras revisar la definición y el código, cada entorno decide su confianza en `/hooks`. Cargar el proyecto desde su raíz o un subdirectorio de confianza en una nueva sesión. El repositorio no cambia ajustes personales ni otorga confianza.

Al iniciar sesión aparece el recordatorio. Antes de `apply_patch` se resuelven rutas, incluidos los destinos de movimientos, y se devuelven referencias. El aviso no certifica lectura ni bloquea el parche. Un comando de terminal, una escritura de otra herramienta o un agente que no admita estos hooks puede omitirlo. En esos casos usar los comandos anteriores, igual que si el gancho informa de un fallo. Codex descubre [instrucciones desde la raíz al directorio de inicio](https://developers.openai.com/codex/guides/agents-md/). Abrir el directorio padre de varios repositorios no asegura la carga de las instrucciones de Clarín.

## Cómo añadir o cambiar una regla

1. Asignar una decisión al documento funcional que corresponda. Crear un apartado de comportamiento, un motivo y un caso que permita detectar su rotura. Conservar el identificador si el acuerdo se mantiene y enlazar su sustitución si cambia.
2. En el índice indicar `documento`, `patron` (expresión regular Python sobre la ruta en minúsculas con barras normales), `incluir` para dependencias, `guias` para procedimientos locales y `pruebas` para referencias reales. Los tres últimos son listas. Toda área funcional incluye al menos una prueba. Evaluar ejemplos que deben coincidir y otros que deben quedar fuera.
3. El selector suma patrones y dependencias declaradas. Revisa consumidores directos TypeScript por imports locales relativos o con el alias de src y componentes importados por los archivos afectados. Para Go añade paquetes especializados importados directamente. Los paquetes comunes tienen patrones explícitos. La detección es aproximada. Un reexport, una ruta construida, un evento o una consulta compartida requieren inspección y una relación explícita si afectan al contrato.
4. Si una nueva fuente no tiene área reconocida, clasificarla y repetir la verificación. No asignar una regla genérica solo para que la prueba pase. Mantener el texto en un único documento y el enlace desde los demás.

Ver el [plan de adopción](../../specs/005-reglas-por-ambito/plan.md) y el [ejemplo de Observaciones](002-observaciones.md).
