# Plan de desarrollo · Decisiones y pruebas de Clarín

**Resultado esperado.** Al pedir un cambio en Eventos que afecte a Observaciones, el agente debe localizar las reglas compartidas y los demás accesos antes de editar. La revisión debe detectar una entrada desconectada aunque el agente haya olvidado consultar las instrucciones.

**Alcance.** Instrucciones del repositorio, especificación, herramientas de desarrollo y controles ligeros. Sin cambios en la aplicación, los datos, la configuración personal de los desarrolladores, las protecciones remotas ni el despliegue. Se parte de la revisión `073d818`. El número de archivos es una referencia de esa revisión, no una constante exigida para futuras versiones.

## 1. Conservar los acuerdos y ordenar la documentación

- Inventariar las reglas globales y por módulo. Conservar la semántica de cada acuerdo vigente al moverlo. Mantener visible el aislamiento por cuenta, la obligación de probar, los límites de autorización y el acceso al índice.
- Alinear Spec Kit, sus plantillas y las instrucciones de implementación con Goose, las pruebas obligatorias por cambio funcional y la publicación manual por Portainer. Conservar el bloque de Next.js.
- Registrar las decisiones transversales con su motivo. Separar acuerdos vigentes, propuestas y comportamiento observado. Si una solicitud ambigua contradice un acuerdo, explicar el efecto y consultar solo ese punto. Registrar los reemplazos ya autorizados junto con sus pruebas.

**Aceptación.** El conjunto de instrucciones de inicio por ruta cabe en los 32 KiB predeterminados de Codex. Las reglas trasladadas tienen destino localizable. Las plantillas activas ya no recomiendan prácticas incompatibles.

## 2. Localizar las reglas automáticamente

- Clasificar rutas y patrones por capa y módulo, incluir las relaciones compartidas y resolver las dependencias relevantes. Mostrar reglas y pruebas antes de editar desde la raíz o un subdirectorio.
- Repetir el análisis con los cambios reales de Git. Incluir archivos nuevos, renombrados y borrados. Verificar documentos, rutas de prueba y dependencias del índice. Identificar archivos sin clasificación específica.
- Ofrecer una integración previa a la edición para las herramientas compatibles. Explicar el comportamiento si la herramienta no ejecuta esa integración.
- En las copias de desarrollo de confianza instalar [controles independientes de Git](../../docs/decisiones/003-verificacion.md). Comprobar el índice preparado y la revisión de cada rama enviada. Respetar controles existentes y evitar que cambiar de rama sustituya el verificador instalado.

**Aceptación.** Auditar todo el alcance inicial de Go y TypeScript, detectar un archivo nuevo sin clasificar y demostrar la selección cruzada sin mantener un inventario manual por archivo. Distinguir cobertura de rutas y cobertura funcional.

## 3. Ensayar Observaciones

- Proteger la ventana compartida entre Leads, Eventos, Programas y Asistencia. Mantener la expansión propia de Contactos y respetar permisos, borradores protegidos, procedencia y contexto académico.
- Mantener la maximización de escritorio como propuesta separada. Ejecutar las pruebas existentes y comprobar que la desconexión de una entrada se detecta en una copia aislada.

**Aceptación.** El cambio del diálogo localiza los cuatro accesos. La prueba negativa falla por la razón prevista y vuelve a pasar al restaurar la conexión. Las pruebas de interfaz existentes siguen pasando.

## 4. Verificar antes del PR

- Ejecutar comprobaciones ligeras de integridad, diferencias de Git y selección de pruebas. Señalar cambios de reglas protegidas para revisión. Mantener separadas las pruebas de producto exigibles según el cambio.
- Probar en repositorios aislados un archivo corregido sin preparar, un envío desde otra rama y la retirada del índice. Verificar las ramas de desarrollo y el resultado integrado del PR con controles de GitHub separados.
- Confirmar en Git que solo cambia material de desarrollo. Entregar evidencia reproducible con resultados y limitaciones. Activar el bloqueo de fusión requeriría configurar la regla de rama tras comprobar el flujo en GitHub.
- Medir con el uso los incidentes repetidos, las falsas alarmas y la duración del control. Extender los casos de regresión por riesgo, empezando por permisos, aislamiento entre cuentas, identidad y envíos.

**Aceptación.** Un documento o una prueba referenciada que desaparece se detecta. La verificación funciona sin cuentas reales, secretos, compilación de producción ni envío de mensajes. Una comprobación de archivos no acredita por sí sola que una persona o IA leyó y entendió su contenido.

## Recuperación

El cambio se entrega en una rama independiente. Si se detectan falsos positivos, corregir el patrón o la comprobación concreta con un ejemplo reproducible. Si se decide retirar la propuesta, descartar la rama o revertir el PR de herramientas sin tocar datos o servicios.
