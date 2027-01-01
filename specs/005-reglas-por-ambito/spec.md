# Reglas compartidas y verificación de regresiones

Como responsable de Clarín, quiero pedir y autorizar un cambio sin reexplicar acuerdos ya registrados. Al recibirlo para validar, necesito conocer las funciones afectadas, las pruebas realizadas y los riesgos pendientes. La decisión de publicación sigue siendo independiente.

## Criterios de aceptación

- **R-01.** Una sesión desde la raíz o una subcarpeta puede consultar por ruta las instrucciones generales, de capa y de módulo. Una función compartida puede seleccionar varias áreas sin copias de su regla.
- **R-02.** Al ampliar el alcance, se pueden reevaluar los archivos realmente modificados, incluidos movimientos y borrados. Una nueva fuente del alcance sin clasificar produce un fallo de verificación.
- **R-03.** El verificador detecta referencias inválidas, dependencias ausentes o circulares y cadenas de instrucciones demasiado extensas. Una posible sustitución de un acuerdo se hace visible en la revisión.
- **R-04.** El piloto de [Observaciones](../../docs/reglas/observaciones.md) detecta la desconexión de un acceso en una copia aislada sin modificar las pantallas de Clarín.
- **R-05.** En Codex compatible, los avisos ofrecen orientación sin registrar el mensaje ni conceder permisos. El flujo del PR funciona independientemente de la disponibilidad de estos avisos.

No se modifica lógica de producto, infraestructura de producción, permisos ni datos. Consultar el [plan de desarrollo](plan.md) y las [tareas](tasks.md).
