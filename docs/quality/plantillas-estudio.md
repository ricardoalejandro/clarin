# Estudio de Plantillas

## Decisión técnica

El objetivo es diseñar documentos imprimibles con datos variables. La unidad de trabajo es una página en milímetros, con objetos ordenados por profundidad. Una pista de vídeo requiere información temporal y codificación multimedia que el generador de certificados, fichas y credenciales no utiliza.

Se mantienen dos dependencias del frontend, verificadas en los paquetes instalados. Esta entrega no incorpora librerías nuevas. Las cuatro composiciones, sus paletas y sus ornamentos geométricos son originales. No se importaron ejecutables, recursos de marca, interfaces, código de Adobe ni material procedente de descompilación.

| Componente aprovechado | Licencia y evidencia | Uso |
| --- | --- | --- |
| [Fabric.js 7.4.0](https://registry.npmjs.org/fabric/-/fabric-7.4.0.tgz) | [MIT](https://github.com/fabricjs/fabric.js/blob/master/LICENSE) y [aviso local con el artefacto verificado](../../frontend/THIRD_PARTY_FABRIC.md) | Objetos vectoriales, textos editables, capas, grupos, transformaciones, serialización y render independiente. Se conserva el adaptador de compatibilidad. |
| [@dnd-kit/core 6.3.1](https://registry.npmjs.org/@dnd-kit/core/-/core-6.3.1.tgz) | [MIT](https://github.com/clauderic/dnd-kit/blob/main/LICENSE). El archivo `LICENSE` del paquete identifica a Claudéric Demers. | Arrastre de capas con ratón y pulsación prolongada, controles alternativos con teclado y botones. |

MIT permite uso comercial y modificaciones. Deben conservarse los avisos de autoría y licencia en las copias o porciones sustanciales distribuidas. Ambos paquetes ya formaban parte del proyecto.

## Revisión de repositorios

Se contrastaron el propósito declarado y las licencias públicas. La licencia de cada repositorio cubre los componentes que sus titulares pueden licenciar. No concede por sí misma derechos sobre Premiere Pro.

| Proyecto | Condiciones consultadas | Evaluación para Plantillas |
| --- | --- | --- |
| [FilmCraft](https://github.com/storytold/filmcraft) | [MIT](https://github.com/storytold/filmcraft/blob/main/LICENSE-MIT) y [Apache 2.0](https://github.com/storytold/filmcraft/blob/main/LICENSE-APACHE), con [atribuciones](https://github.com/storytold/filmcraft/blob/main/ATTRIBUTION.md) y [marca separada](https://github.com/storytold/filmcraft/blob/main/docs/brand/LICENSE-brand.txt). | Se presenta como implementación independiente en Rust de un editor de vídeo no lineal. El coste de adaptar su motor de vídeo y sus modelos de proyecto excede el beneficio para documentos de página fija. |
| [QuickForge](https://github.com/Rustys90/quickforge) | [MIT](https://github.com/Rustys90/quickforge/blob/main/LICENSE). | Editor móvil en Kotlin para Android. Sus flujos de vídeo y su plataforma de ejecución difieren del editor web. |
| [Vibe Editor](https://github.com/pzxe/vibe-editor) | [Apache 2.0](https://github.com/pzxe/vibe-editor/blob/main/LICENSE). | Asistente para usar dentro de Premiere Pro. Requiere la aplicación anfitriona. |
| [OpenCut](https://github.com/OpenCut-app/OpenCut) | [MIT](https://raw.githubusercontent.com/OpenCut-app/OpenCut/main/LICENSE). | Su organización en paneles resulta útil como referencia de interacción. Las pistas, clips y códecs añadirían peso y un segundo formato de proyecto. |
| [OpenVideo](https://github.com/openvideodev/react-video-editor) | [Licencia propia](https://github.com/openvideodev/react-video-editor/blob/main/LICENSE). | La modalidad gratuita contempla particulares, organizaciones sin ánimo de lucro, evaluación y empresas de hasta tres empleados. Limita la comercialización de derivados. Otras entidades requieren licencia empresarial. Se excluyó. |
| [Konva](https://github.com/konvajs/konva) | [MIT](https://github.com/konvajs/konva/blob/master/LICENSE). | Alternativa válida para gráficos 2D. Mantener Fabric evita un segundo motor y la conversión de modelos, grupos, marcadores y exportaciones existentes. |

## Compatibilidad con imágenes de documentos anteriores

Al abrir una plantilla V2, el tamaño del marco se aplica una sola vez a la imagen original. Se comprobó la reducción y ampliación con imágenes de prueba bicolores, incluidos los píxeles de los dos extremos y el área exterior al exportar PNG y al volver a abrir la copia en V3. Una imagen de V3 con recorte y escala propios conserva sus valores. Las copias V2 que ya se sobrescribieron en V3 con un recorte incorrecto requieren el original para distinguir el defecto de un recorte intencional.

## Cómo comprobarlo

- En **Plantillas**, elegir certificado A4 horizontal, ficha A4 vertical, invitación A5 o credencial de 85 × 55 mm. Probar las paletas Marino y oro, Jade, Terracota y Violeta. Hasta pulsar **Crear y diseñar** se trabaja localmente.
- En **Propiedades**, cambiar la paleta de una composición reconocida. Se actualizan el papel y los colores originales de las capas visibles y desbloqueadas. Se conservan los colores personalizados, imágenes, textos y geometrías. **Deshacer** revierte la operación completa.
- En **Diseños**, aplicar una composición a una página existente. El editor pide confirmar antes de sustituir las capas, tamaño, guías y fondo. El nombre del archivo se conserva. **Deshacer** restaura la composición anterior y **Rehacer** recupera la elegida.
- En **Capas**, buscar por nombre, seleccionar un intervalo con Mayús o alternar capas con Ctrl o ⌘. En pantallas táctiles se ofrece selección múltiple. La búsqueda espera 500 ms y se limpia de inmediato. El orden se modifica entre elementos del mismo nivel con el filtro vacío. El bloqueo explícito persiste en el documento.
- **Vista previa** muestra los marcadores, una persona ficticia o un nombre largo. Usa la sustitución del generador sobre una copia, sin consultar contactos. Avisa si faltan valores de ejemplo. Las pruebas no guardan datos ficticios en el diseño. El botón **Exportar** conserva el comportamiento de exportación de la plantilla con sus marcadores.
- La vista se ajusta al espacio que dejan el menú principal, Eros y el panel del editor. Al cambiar el zoom manualmente se mantiene la escala. En pantallas estrechas las acciones de selección se muestran al pie y el panel lateral se abre a petición.

| Tecla | Acción |
| --- | --- |
| `?` | Consultar los atajos |
| `P` | Abrir la vista previa |
| `Mayús + 1` y `Mayús + 2` | Encuadrar página o selección |
| `Alt + ↑` y `Alt + ↓` | Subir o bajar un nivel |
| `Mayús + Alt + ↑` y `Mayús + Alt + ↓` | Llevar al frente o al fondo |
| `↑` y `↓` con foco en el asa de una capa | Cambiar el orden sin arrastrar |

## Copia privada en Estudio Meta

1. Abrir **Vista previa** desde el editor. **Guardar en Estudio Meta** aparece para administradores o personas con los permisos `meta` y `meta.publish`, en la cuenta y sesión de la plantilla. La vista local sigue funcionando si no se puede comprobar el permiso.
2. Elegir **Guardar en Estudio Meta** para comprobar la disponibilidad de la biblioteca y preparar una copia de la página actual. Se incluyen las ediciones pendientes. El JPEG conserva el texto estático y los marcadores literales, incluso si la vista anterior mostraba un nombre de ejemplo. El proceso no consulta el CRM. Los nombres, imágenes y otros datos introducidos manualmente en el diseño sí quedan visibles. Revisarlos y usar el zoom al 100 % antes de confirmar.
3. **Original** aparece seleccionado y permite guardar directamente. Para adaptar la copia a Instagram, elegir **Cuadrado** (1080 × 1080 px), **Vertical** (1080 × 1350 px) o **Historia** (1080 × 1920 px). La página queda centrada, completa y a escala. Los márgenes usan el color sólido de la página o blanco si falta un color válido. Las fotos y el texto permanecen dentro de la página. Volver a **Original** recupera el primer JPEG de esta revisión.
4. Comprobar las dimensiones, el peso y el nombre de archivo neutro. Fabric prepara cada formato en un lienzo separado, sin selección, guías ni controles. El límite es de 8 MiB, 16 millones de píxeles y 8192 px por lado. El original parte de hasta 300 ppp y puede reducir resolución y calidad. Los formatos de Instagram conservan sus medidas y solo ajustan la calidad. Al cambiar de formato se cancela la preparación anterior. El botón de guardado se habilita cuando el navegador ha decodificado el JPEG elegido y se han verificado sus límites y dimensiones.
5. **Cancelar** o Esc vuelve a la vista anterior. **Guardar copia privada** verifica nuevamente la sesión y los permisos, y envía los mismos bytes del JPEG revisado a `POST /api/meta/assets` con la cabecera de la cuenta y del usuario. El archivo ocupa cuota de la biblioteca. La acción conserva el historial de edición y la plantilla original. No publica en redes ni cambia de página.
6. Si falta espacio, se informa del problema. Si no se puede confirmar el resultado, consultar la biblioteca antes de repetir la operación para evitar duplicados. El cliente no repite automáticamente la carga.

## Verificación reproducible

Desde la raíz del repositorio, con las dependencias del proyecto instaladas, las pruebas unitarias usan Fabric y un lienzo nativo en memoria.

```sh
cd frontend
npx vitest run src/lib/fabric src/lib/documents src/components/documents src/app/dashboard/documents src/utils/documentGeneration.test.ts
npx tsc --noEmit --incremental false
```

Desde la raíz, con el frontend local ya iniciado y Chromium disponible para Playwright, se puede reproducir la sesión sintética. El puerto de ejemplo es configurable.

```sh
CLARIN_TEMPLATES_STUDIO_QA=1 PLAYWRIGHT_BASE_URL=http://127.0.0.1:3011 \
  npx playwright test tests/templates-studio.spec.ts --project=chromium --workers=1
```

La variable opcional `CLARIN_TEMPLATES_QA_EVIDENCE_DIR` permite guardar capturas locales. La prueba limita el servidor a la interfaz de bucle local, simula la sesión, las API y la conexión WebSocket de la cuenta. Se ejercitan los componentes reales del panel, Fabric y el renderizado de imágenes. La integración con base de datos, almacenamiento y permisos reales corresponde a [las pruebas de aceptación nativas](../../tests/templates-quality-live.spec.ts).

Pasaron las 167 pruebas de 22 archivos y la comprobación de TypeScript. Las pruebas de lienzo comprueban medidas, márgenes, esquinas y proporciones en los tres formatos de Instagram. Los seis recorridos para Chromium cubren la comparación byte por byte del JPEG visible y el recibido en la API simulada, la selección con teclado y el guardado de una historia a 320 px. Incluyen las vistas de 320, 375, 768, 1024, 1280 y 1440 px, el estado vacío, la recuperación tras un error, la edición de capas y el cambio de ancho al abrir Eros.

### Pruebas con el servidor y almacenamiento real de laboratorio

En una instancia desechable y local con Go, PostgreSQL, Redis y MinIO, configura el servidor de Estudio Meta con una clave única de pruebas, URL pública HTTPS de ejemplo y valores sintéticos de aplicación. No conectes ninguna cuenta externa. Usa el manifiesto privado de pruebas de Almacenamiento con el actor `admin_a`. El escenario crea una plantilla y tres objetos de prueba. Elimina el laboratorio completo al terminar.

```sh
CLARIN_TEMPLATES_BROWSER_QA=1 CLARIN_TEMPLATES_META_QA=1 \
  CLARIN_STORAGE_UI_QA_MANIFEST=/ruta/privada/fixture.private.json \
  PLAYWRIGHT_BASE_URL=http://127.0.0.1:18182 \
  npx playwright test tests/templates-interactions-live.spec.ts \
    tests/templates-quality-live.spec.ts tests/templates-studio-live.spec.ts \
    --project=chromium --workers=1
```

Las ocho pruebas de interacción y calidad usan la pantalla de acceso y verifican las modificaciones persistidas. La novena crea un certificado y guarda tres copias en la biblioteca, de 1080 × 1080, 1080 × 1350 y 1080 × 1920 píxeles. Comprueba listados, dimensiones, longitud y coincidencia del resumen SHA-256 del JPEG aprobado con la descarga posterior. Un segundo navegador sin sesión debe recibir un rechazo. La comprobación no publica las imágenes.
