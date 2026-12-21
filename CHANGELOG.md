# Changelog — Clarin CRM

## 2026-12-21

### Versión 1.0.70 — Chats y novedades

- WhatsMeow pasa a la revisión 6986d8707c02. Se comprueba la recuperación de mensajes ordinarios y se protege el contenido oculto y de una sola vista.
- Las descargas de historial y archivos respetan el proxy del entorno si no hay una ruta dedicada. La lectura local de un chat desconectado evita intentos de confirmación en WhatsApp.
- La consulta de participantes parte del grupo activo. Los estados de contactos quedan en memoria por cuenta, línea y sesión, con caducidad, revocación y confirmación de lectura según la privacidad de WhatsApp.
- Los reenvíos reutilizan una carga por lote y comprueban los reintentos por destino. Compartir en Mi estado requiere una confirmación y la validación del original.
- La migración aditiva 202612210001_product_release guarda la última entrega vista por cada usuario. La versión del producto y el identificador técnico de la compilación se muestran por separado.

## 2026-11-20

### Build 1 — Más espacio para el lienzo de Utilitarios

- Al ocultar el menú lateral, «Mostrar menú» comparte la cabecera con las pestañas y el guardado. El lienzo recupera 44 px de altura.

## 2026-11-19

### Build 1 — Confirmación de guardado sin saltos

- Utilitarios confirma el guardado en el indicador de la cabecera, conservando la posición y el tamaño del editor, las pestañas y la selección.
- Los errores y la recuperación de borradores mantienen sus avisos y acciones.

## 2026-11-18

### Build 1 — Guardado fiable y formato de texto por selección

- Utilitarios guarda con Ctrl+S, Cmd+S y Guardar, además del autoguardado; conserva el borrador ante errores y permite confirmar una copia antes de recuperar la versión guardada.
- El Editor de texto y código admite TXT, Markdown, CSV, LOG, YAML, INI, HTML, CSS, JavaScript, TypeScript y SQL, junto a JSON, XML y JSON con comentarios.
- Documentos permite renombrar y eliminar desde cada fila, sin abrir el fichero; Escape conserva el foco y los paneles de trabajo.
- Pizarra aplica color, fuente y tamaño al fragmento, al texto futuro o al objeto completo según la selección, conservando historial, portapapeles y formatos anteriores.
- El motor local de Pizarra 0.18.1-clarin.9 comparte medidas entre edición y exportación, con validación de rangos y preservación de revisiones anteriores.

## 2026-11-15

### Build 1 — Más espacio en Utilitarios

- Navegación de iconos y biblioteca recogida por defecto, con preferencias visuales independientes por cuenta y usuario.
- Una cabecera para documentos y pestañas; herramientas en una fila con opciones secundarias en «Más».
- JSON/XML aprovecha el espacio sin reiniciar documentos ni historial y mantiene el zoom y los paneles en un pie compacto.
- QR, Imagen/Base64 y Criptografía integran sus acciones en barras y encabezados; Mis claves abre creación, importación y opciones avanzadas a demanda.
- Controles adaptados a ratón y pantalla táctil, biblioteca superpuesta cuando falta ancho y pestaña activa siempre visible.

## 2026-11-14

### Build 1 — Biblioteca personal de Utilitarios

- Hojas con pestañas, nombres, carpetas, favoritos y búsqueda por nombre y contenido; cerrar conserva el documento y eliminar programa el borrado físico de sus archivos.
- Autoguardado con recuperación de conflictos y fallos temporales, protección al salir y actualización entre dispositivos; una referencia a una clave eliminada ya no bloquea los siguientes guardados.
- JSON/XML admite hasta 60 MiB por panel, con 30 MiB recomendado, búsqueda completa, edición por tramos y codificaciones UTF-8, UTF-16, Windows-1252 e ISO-8859-1.
- Biblioteca protegida de claves AES, RSA y EC, certificados X.509, PEM/DER, JWK y P12/PFX; generación de CSR, certificados de prueba y firma y verificación de JWT.
- Duración efectiva de sesión visible y diagnóstico de cierres; el autoguardado y las consultas de fondo conservan la política de inactividad.

## 2026-11-02

### Build 2 — Vista amplia en Clarin

- Ctrl/Cmd + Shift + F permite ocultar por completo el menú principal en escritorio y recuperarlo con el mismo atajo o con «Mostrar menú».
- La vista amplia conserva el estado de cada sección y la preferencia de menú compacto; al cambiar de sección, cuenta o tamaño móvil vuelve la navegación habitual.
- Pizarras mantiene su maximización y ofrece una salida visible también cuando el editor es compacto.

### Build 1 — Calendarios de Clarin Work

- El selector propone hoy como fecha de entrega y espera a Aplicar para guardarla; conserva las fechas existentes.
- Entrar en Calendario muestra la agenda sin volver a abrir formularios anteriores.
- La vista mensual ajusta todas las semanas al espacio disponible y ofrece el inventario completo de cada día mediante «+N más».

## 2026-10-25

### Zoom de fotografías y administradores primero

- Ctrl + rueda y el pellizco con dos dedos amplían la imagen dentro de su visor, conservando las ventanas de Contactos, Leads, Eventos, Programas y Chats.
- Las imágenes adjuntas mantienen sus comentarios y marcas; desplazar o pellizcar no crea anotaciones.
- Los administradores aparecen primero en los integrantes del grupo, también al buscar y cargar más páginas, conservando el orden de los demás participantes.

### Recuperación de identidades de integrantes

- Recuperación automática de nombres y relaciones de teléfono de los integrantes ya sincronizados, usando los dispositivos vinculados y sin crear Contactos ni enviar mensajes.
- Reanudar una sesión existente recupera identidad sin importar ni fusionar registros CRM.
- Los datos comprobados aparecen durante la recuperación, aunque otros números sigan esperando un reintento. Los dispositivos desconectados continúan al volver.
- Participantes, ficha y Reportería comparten la identidad comprobada. El usuario público se muestra separado del teléfono cuando WhatsApp lo entrega.
- Las exportaciones comprueban que el reporte siga vigente; los cambios de identidad, grupo o datos CRM requieren regenerarlo.

### Compartir mensajes sin bloqueos generales

- Reenviar permite enviar una copia de textos y archivos compatibles, también del historial antiguo, aunque el reenvío nativo no esté habilitado.
- El selector distingue la copia del reenvío de WhatsApp y conserva los límites conocidos y los resultados para evitar duplicados.
- Los audios antiguos sin clasificación pueden compartirse como archivo adjunto mediante una elección explícita.
- Los mensajes eliminados, de visualización única o sin contenido disponible permanecen protegidos individualmente.

## 2026-10-24

### Identidad de participantes y procedencia de mensajes

- Los integrantes aprovechan los nombres disponibles para su identidad de WhatsApp, incluso cuando no se conoce su teléfono; los usuarios públicos recibidos se muestran por separado.
- Los mensajes conservan los indicadores de reenvío entregados por WhatsApp y muestran «Reenviado» o «Reenviado muchas veces» también después de recargar.
- El nuevo envío nativo conserva la procedencia y registra los resultados para evitar copias por reintentos. Permanece deshabilitado hasta verificarlo con dispositivos reales.

### Entornos recuperables e integrantes de WhatsApp

- Opciones visibles para carpetas y Entornos, con inventario del servidor, confirmación y eliminación recuperable del Entorno completo. General permanece protegido.
- Restauración por operación que conserva lo previamente archivado o eliminado, sin borrar adjuntos ni pizarras. Los cambios simultáneos se revalidan dentro de la transacción.
- Identidad de integrantes resuelta mediante alias comprobados, con nombre disponible, teléfono confirmado y etiquetas de administrador y Tú.
- Ficha del integrante con foto temporal, información de perfil y grupos sincronizados en común, sin crear contactos al consultarla.
- Mensaje abre o reutiliza el privado desde el dispositivo del grupo, sin enviar automáticamente y conservando el borrador y el contexto del grupo.

## 2026-10-23

### Build 1 — Eliminar listas y carpetas conservando su contenido

- Eliminar una lista o carpeta permite enviar todo a Papelera o conservar el contenido dentro del mismo Entorno.
- La confirmación muestra el inventario real, valida permisos y destinos, y contempla eventos, subtareas, pizarras e historial archivado.
- La restauración recupera únicamente los elementos enviados por esa operación; lo eliminado anteriormente conserva su estado.
- Los reintentos y la actualización en tiempo real evitan operaciones duplicadas y contenido obsoleto, también desde Configuración.

## 2026-10-18

### WhatsApp: grupos y fijados personales

- Conversaciones grupales integradas en la bandeja con filtros, autores y citas identificados, menciones, participantes, permisos reales y recibos por integrante.
- Los grupos conservan No leídos y su historial, completamente separados de Leads, campañas y Pendientes comerciales.
- Fijar y desfijar conversaciones para cada usuario, con orden estable y sincronización entre sus sesiones.
- Recuperación de medios históricos disponibles bajo demanda, conservando restricciones de visualización única.
- Actualización controlada de whatsmeow, adaptación de identidades telefónicas/LID y compilación fijada con Go 1.27.2.

## 2026-10-12

### Eventos: configuración, contactos y bitácoras

- Configuración del evento desde su tablero con Datos, Etapas y Reglas, borradores independientes y avisos de cambios simultáneos.
- Etapas compactas con arrastre, teclado y posición directa; eliminación con reasignación explícita y protección de pipelines compartidos.
- Incorporación de contactos con búsqueda paginada, selección de todos los resultados disponibles, revisión previa y confirmación recuperable sin duplicados.
- Listado de eventos con orden global y distribución por sus etapas reales, incluido «Sin etapa».
- Bitácoras con capturas verificables, notas conservadas al actualizar, cierre y reapertura explícitos, historial y exportación CSV/XLSX.
- Work corrige la carga de listas vacías y evita conservar tareas de una vista anterior después de mover la última tarea.

## 2026-10-11

### Diagnóstico de imágenes en Plantillas

- La carga identifica las imágenes que fallaron por su nombre y explica si no están disponibles, requieren acceso o agotaron el tiempo de espera, sin mostrar enlaces privados.
- El aviso conserva el reintento y explica por qué guardar y exportar permanecen bloqueados cuando faltan recursos. La cabecera indica «Carga incompleta».
- Reintentar o cambiar de plantilla cancela el diagnóstico anterior para que sus errores no reaparezcan en la nueva carga.

### Ajustes tras la revisión de Chats y Contactos

- Las filas de chats dejan de repetir «Leído · pendiente» y «Pendiente de atención»; se conservan el filtro Pendientes y los contadores de no leídos.
- Las etiquetas mantienen su color y tamaño, con texto blanco u oscuro según el contraste real del fondo.
- El acceso online renueva el documento del navegador para que las vistas previas de adjuntos y fotos de contacto no hereden restricciones del login. La entrada offline conserva su sesión desbloqueada.
- El visor de una imagen abierta durante el envío adopta su URL definitiva al confirmarse, y salir del chat durante la preparación de una imagen evita un envío tardío.

### Chats y Contactos: lectura, escritura y navegación

- No leídos se reconcilia al llegar al final de la conversación, incluso con mensajes entrantes antiguos. Leer sin responder conserva el estado Pendiente.
- Escritura continua durante el envío, borradores al cambiar de conversación y reintentos que reutilizan el mensaje y archivo originales. En celular, Enter añade una nueva línea.
- Mensajes consecutivos más legibles, acciones táctiles, filtros con Aplicar y navegación Atrás que conserva el contexto de la conversación.
- Medios cargados según su uso, errores con reintento explícito y archivos eliminados identificados sin solicitudes repetidas.
- Detalles se adapta al ancho disponible, protege notas sin guardar y conserva el acceso a contacto, etiquetas y contexto comercial. Contactos actualiza las páginas cargadas sin saltar al inicio.

### Almacenamiento y diseño de plantillas

- Resumen, filtros y ubicaciones de archivos con cargas independientes, consultas paginadas y estados recuperables durante la actualización del catálogo.
- Consumo expresado en GiB con bytes exactos, alcance de visibilidad y fecha de verificación. Los archivos recuperables siguen formando parte del espacio ocupado.
- Vista previa de audio y vídeo por streaming, desplazamiento mediante rangos y cancelación al cerrar. Retirada, restauración y purga conservan la revisión de usos y permisos actuales.
- Biblioteca de plantillas renovada y editor adaptable con herramientas, capas, grupos, menú contextual, dibujo libre, colores y edición no destructiva de imágenes.
- Guardado con protección del borrador, historial completo y resolución de conflictos entre sesiones mediante recarga o copia.
- Exportación PNG, JPEG y PDF con perfiles Ligero, Equilibrado e Impresión, resolución personalizable, vista previa y peso exacto antes de descargar.
- Validación de documentos e imágenes, referencias de medios autorizadas por cuenta y generación sin interpretar HTML activo de campos personalizados.

## 2026-09-21

### Respuestas rápidas y atención de conversaciones

- Editor de respuestas rápidas por mensajes ordenables, con formato de WhatsApp, vista previa y pies de imagen que se envían junto a su archivo.
- Preparación editable desde el chat, conservación de borradores y reintentos que no repiten bloques ya confirmados.
- Bandejas Todos, No leídos y Pendientes. Pendientes prioriza a quienes esperan más tiempo y permite pasar al siguiente sin perder la conversación abierta.
- Lectura compartida entre asesores, contadores reconciliados y atención limitada a los mensajes recibidos antes de responder; los mensajes nuevos siguen pendientes.
- Información del mensaje muestra el usuario que envió la respuesta y su origen. Los mensajes históricos sin autor registrado conservan esa condición explícita.

## 2026-09-15

### Offline web v5 — mismas pantallas, edición local segura

- Un superadmin activo también puede solicitar acceso offline para una cuenta concreta. La copia no hereda privilegios globales: continúa limitada a las cuentas, módulos, capacidades y recursos que se aprueben expresamente.
- Clarín continúa en las mismas rutas y componentes de Tareas, Contactos, Programas y Pizarras cuando falta Internet; solo muestra un indicador discreto de modo offline y no instala aplicaciones, servicios, extensiones ni certificados en la PC.
- El superadmin autoriza exactamente el perfil de navegador, usuario y cuenta. El usuario elige hasta 20 recursos raíz; únicamente esos recursos y sus dependencias necesarias se cifran en el navegador, sin mezclar usuarios o cuentas.
- Las funciones editables admitidas por los recursos seleccionados guardan cambios localmente y los sincronizan de forma idempotente al recuperar conectividad. Los archivos y otras funciones no transportables permanecen explícitamente disponibles solo online.
- La contraseña actual de Clarín se usa de forma transitoria para desbloquear la copia, nunca se persiste. IndexedDB conserva solo registros cifrados; CacheStorage contiene exclusivamente el shell público verificado por SHA-256 y dos generaciones recuperables.
- Cerrar por completo el navegador y abrir la misma dirección sin conexión permite volver a desbloquear una copia vigente. Una caída de Cloudflare u origen ofrece esperar o entrar offline, y volver a tener red no cambia automáticamente de identidad ni abandona la sesión offline.
- Leases firmados de hasta 24 horas, bloqueo tras 30 minutos de inactividad, ACL y capacidades vivas, límites previos al procesamiento, recibos exactos y política server-wins protegen revocaciones, conflictos, reintentos y pérdida de respuestas sin repetir mutaciones.

### Offline web v4 — acceso desde el navegador

- Acceso offline desde la misma dirección de Clarin, sin instalador, servicio Windows ni certificados de cliente.
- El superadmin autoriza cada perfil de navegador, usuario y cuenta; el usuario elige los recursos que se guardan cifrados.
- Desbloqueo con la contraseña de Clarin, vigencia máxima de 24 horas, bloqueo por inactividad e indicador visible del modo offline.
- Consulta de contactos, programas y pizarras; creación y completado local de tareas cuando existe permiso y almacenamiento persistente.
- Reconexión sin cambiar de identidad, operaciones idempotentes y conservación de conflictos; cambios de sesión invalidan el acceso local previo.
- Activación independiente del flujo nativo retirado. El navegador no acredita una PC física y borrar sus datos puede eliminar las copias locales.

## 2026-08-25

### Build 2 — Pizarras contextuales dentro de Clarin Work
- ✨ Las listas y carpetas pueden añadir varias Pizarras como vistas operativas sin duplicar escenas, revisiones ni archivos.
- 🧭 La misma pizarra se abre desde Work y desde el Hub de Pizarras con su ubicación real, navegación contextual y una experiencia full-bleed responsiva.
- 🔒 El acceso combina permisos de Tareas y Pizarras con la ACL efectiva de la Lista o Carpeta; grants, enlaces públicos e invitados no pueden saltarse esa herencia.
- ♻️ Archivo, Papelera, restauración y purga preservan la ubicación, retención y limpieza reference-safe de cada pizarra contextual.
- 🛡️ Un interruptor de rollout permite desactivar la experiencia sin volver a un backend antiguo ni degradar el aislamiento de datos.

## 2026-08-02

### Build 2 — Traslados inmediatos e identidad fija de carpetas
- 🐛 Mover una tarea entre listas reconcilia de inmediato el alcance activo: desaparece del origen, actualiza ubicación y contadores, y no sobrevive como fila paginada residual ni requiere F5.
- 🔄 HTTP y WebSocket comparten una reconciliación canónica por lote; `operation_id` evita efectos duplicados sin descartar versiones, filtros ni conteos autoritativos.
- 📁 Las carpetas usan exclusivamente el icono estándar `folder` en interfaz, API y PostgreSQL; nombre y color siguen editables, mientras las listas conservan íntegro su catálogo de iconos.
- ✅ 220 pruebas Vitest, suite Go completa, builds y 59 flujos Playwright Chromium validan movimiento, rollback, paginación, iconos y migración antes del despliegue.

### Build 1 — Resultados visuales y enlaces públicos irrepetibles
- 📊 “Exportar resultados” genera un Excel completo con resumen, embudo, gráficos editables por pregunta, respuestas, textos completos y evolución compatible de Programa.
- 🔒 Las respuestas públicas permanecen anónimas, las de Programa conservan su `program_participant_id` exacto y todo texto de usuario se escribe sin fórmulas, macros ni conexiones externas.
- 🔗 Cada `/f/:slug` queda reservado globalmente para siempre: archivar conserva la URL, eliminarla la retira con `410` y ninguna cuenta puede reutilizarla.
- ⚡ Respuestas y textos se escriben incrementalmente; el informe también es válido sin respuestas y la descarga ofrece estado pendiente, reintento y protección contra doble envío.
- ✅ PostgreSQL concurrente, Excelize, LibreOffice, 199 pruebas frontend y 56 flujos Chromium forman el gate de esta entrega.

## 2026-08-01

### Build 3 — Grants directos coherentes hasta la mutación
- 🐛 Un usuario con acceso directo `Editar` sobre una tarea privada puede modificarla sin recibir acceso ni revelar el Entorno o la lista que la contiene.
- 🔒 Cambiar realmente de lista sigue exigiendo permiso `Editar` en el destino; la excepción se limita a mutaciones dentro de la tarea ya compartida.
- ✅ El smoke aislado post-despliegue valida la matriz Ver/Editar/Administrar y la revocación en tiempo real antes de retirar todos los registros QA.

### Build 2 — Entornos privados, permisos explícitos y Encuestas trazables
- ✨ Clarin Work incorpora Entornos entre la cuenta y su jerarquía, con General migrado sin cambiar IDs, creación privada atómica y catálogos paginados para carpetas y listas.
- 🔒 Ver, Comentar, Editar y Administrar se resuelven por actor en backend; tareas privadas pueden reemplazar la herencia, Compartidas conmigo no revela breadcrumbs y las revocaciones emiten tombstones mínimos.
- 🧭 Lista y Tablero reconocen destinos laterales reales, priorizan listas, autoexpanden carpetas y conservan selección y orden ante cancelación o conflicto.
- 🪟 Creación comparte el editor ampliable del detalle, acepta Ctrl/⌘ + Enter e imágenes pegadas, reintenta adjuntos sin duplicar la tarea y restaura una geometría flotante sana tras móvil o zoom.
- 📊 Las aplicaciones de Encuestas ahora se eliminan solo sin interacción, se archivan/restauran con historia y muestran respuestas textuales completas mediante paginación lazy.
- ✅ Migraciones idempotentes, aislamiento por cuenta, ACL concurrente, almacenamiento inventariado, unit tests, builds y Playwright forman el gate previo al despliegue.

### Build 1 — Comentarios anclados confiables y completos
- 🐛 Resolver y reabrir comentarios de adjuntos tipa explícitamente UUID, booleanos y versiones en PostgreSQL, eliminando el error `500` sin perder hilos existentes.
- ✨ Los hilos resueltos se agrupan en una sección plegable, permanecen de solo lectura y pueden reabrirse para continuar la conversación.
- ✏️ Autor y administradores pueden editar o eliminar comentarios; una raíz con respuestas conserva ancla y trazabilidad como “Comentario eliminado”.
- 🔄 Resolver, reabrir, editar y eliminar registran actividad transaccional y se sincronizan mediante un único evento WebSocket sin cerrar ni recargar el visor.
- ✅ Estados pendientes por hilo evitan doble clic; los conflictos `409` recargan la colección canónica sin perder el texto editado y el cambio de archivo limpia operaciones residuales.

## 2026-07-31

### Build 4 — Clarin Work estable, enfocado y sin estados residuales
- ⚡ Todas las búsquedas usan un contrato compartido de 500 ms, indicador pendiente y cancelación/descarte de respuestas remotas obsoletas.
- 🔄 Los contadores laterales muestran trabajo abierto, explican el desglose total/completado/cancelado y se actualizan con cada creación, movimiento, cierre, reapertura, restauración o envío a Papelera sin F5.
- ✨ Lista, Tablero, Calendario y Gantt ocultan inicialmente tareas completadas/canceladas; “Mostrar cerradas” y la selección explícita de estados conservan acceso inmediato, mientras Resumen mantiene el histórico.
- 🪟 Filtros y Configuración usan ventanas de trabajo movibles, redimensionables, acoplables y maximizables; los filtros se preparan como borrador y consultan una sola vez al aplicar.
- 🎨 La identidad de carpetas, listas y estados admite paleta profesional y color personalizado normalizado con previsualización de contraste.
- 📎 El visor PDF usa el worker local compatible, fases y tiempos acotados, y destruye descargas, renders, documentos y URLs al cerrar o cambiar de tarea; Word solo reintenta conversiones fallidas mediante una acción explícita.
- 📐 La skill global de diseño fija búsquedas a 500 ms, inventarios derivados inmediatos, ventanas complejas, colores seguros y ciclos de vida asíncronos como requisitos obligatorios.

### Build 3 — Vistas configurables, progreso real y adjuntos comentables
- ✨ Lista permite agrupar por estado, lista, responsable, prioridad, tipo o vencimiento, conservar grupos contraídos y reordenar o cambiar propiedades mediante un handle estable y acciones atómicas.
- 🔒 Mover varias tareas ahora prepara el destino antes de confirmar; Papelera exige la frase canónica y archiva padres/subtareas en una sola transacción sin convertir “Completada” en eliminación.
- ✨ El progreso puede ser manual o calcularse desde subtareas reales, preservando el último valor manual; las fechas de Clarin Work usan un picker portaled con hora, todo el día, zona horaria y rangos vinculados.
- 📅 Gantt incorpora escalas Día–Año y Flexible, zoom de 8–120 px/día, virtualización, handles visibles y reprogramación transaccional opcional de dependencias.
- 📎 PDF, imagen, TXT y Word convertido se previsualizan en un visor seguro con zoom, páginas y comentarios anclados; un worker aislado y durable inventaría los derivados por cuenta.
- 💄 Carpetas y listas ofrecen 24 colores y más de 48 iconos validados; el panel de filtros usa contraste, blur, foco modal y el mismo contrato de capas.
- ✅ Las pruebas unitarias cubren agrupación, orden, cursor, fechas, escalas virtualizadas, anchors, progreso, clasificación de archivos y contratos masivos.

### Build 2 — Administración de cuentas sin invalidar la experiencia
- 🐛 Asignar o cambiar una cuenta del propio superadministrador conserva la invalidación segura, renueva la sesión transparentemente y evita el falso `401` posterior al guardado.
- ✨ Las asignaciones existentes permiten editar su rol entre Agente, Admin, Super Admin o un rol personalizado sin quitar y volver a agregar la cuenta.
- 🔒 El backend devuelve la colección canónica, audita rol anterior y nuevo, e impide retirar la cuenta activa de la propia sesión.
- ✅ Pruebas unitarias cubren renovación propia, cambios a otros usuarios, cuenta activa, colección vacía y fallo de renovación después de un cambio persistido.

### Build 1 — Detalle legible, descripción amplia y menús correctos
- 💄 Detalle y creación comparten un contraste medido: flotante 18%, acoplado 8% y maximizado/móvil 45%, con blur, borde y sombra sin bloquear indebidamente el workspace.
- ✨ La descripción incorpora tirador visible, resize por puntero o teclado, altura recordada y un editor ampliado que conserva el mismo borrador y permanece abierto ante errores.
- 🐛 El menú de columna se renderiza en un portal, se ajusta al viewport y queda por encima de tarjetas y contenedores con `overflow`.
- 💄 Los grupos de Lista se contraen con una transición accesible de 200 ms y el sidebar contraído oculta el logotipo para mostrar un único control centrado.
- ✅ Helpers y pruebas unitarias cubren contraste/bloqueo, resize, editor, posicionamiento/flip, acordeones y cabecera contraída; Playwright verifica los flujos visuales completos.

## 2026-07-30

### Build 7 — Destinos laterales claros, selección mínima y capas coherentes
- 🐛 Las carpetas activas ya pueden permanecer contraídas: el clic en su fila selecciona y alterna el acordeón, mientras el chevron solo expande o contrae.
- ✨ Arrastrar una o varias tareas hacia la navegación usa la posición real del puntero, resalta con claridad listas y carpetas, autoexpande destinos intencionales y mantiene una sola escritura atómica.
- 💄 La selección del tablero deja visible únicamente el control de completar; seleccionar aparece en hover, foco, modo múltiple, modificadores de teclado o pulsación táctil prolongada.
- 💄 Calendario, creación, detalle y propiedades comparten un contrato de capas portaled; los pickers permanecen por encima de su diálogo y la ventana flotante usa un velo sutil no bloqueante.
- ✅ Nuevas pruebas unitarias cubren acordeones, selección adaptativa, histéresis/autoscroll lateral, capas y densidad responsiva; Playwright verifica los flujos integrados.

### Build 6 — Movimientos profesionales, mazos y creación desde calendario
- ✨ El detalle permite trasladar tareas entre listas con un selector buscable; padre y subtareas cambian juntos y conservan la categoría equivalente del flujo.
- ✨ El tablero incorpora selección por checkbox y rango con Shift, barra de acciones masivas y un mazo animado de hasta tres cartas que representa todo el grupo.
- 🔒 Los movimientos masivos de estado o lista son account-scoped, atómicos, conservan el orden relativo y producen una única escritura y un único evento en tiempo real.
- ✨ Las listas y carpetas del panel izquierdo aceptan tareas como destinos; una carpeta siempre solicita elegir su lista concreta.
- ✨ Calendario permite crear directamente en días o franjas horarias mediante un composer compacto, y “Más opciones” conserva fechas, lista, responsable y borrador.
- 💄 El control de lista del detalle, el estado en vista Lista, la navegación contraída y el botón primario usan el lenguaje visual accesible de Clarin Work.
- ✅ Las pruebas unitarias cubren selección, rango, mazo, deduplicación masiva, destinos y fechas del composer; pasan a ser obligatorias para todo cambio funcional estable.

### Build 5 — Tablero estable, búsquedas confiables y navegación cómoda
- 🐛 Crear una tarea con búsqueda o filtros activos ya no permite que una recarga WebSocket la haga desaparecer: HTTP y tiempo real comparten un identificador y se reconcilian una sola vez.
- ⚡ La búsqueda espera 500 ms, cancela solicitudes anteriores y muestra su estado pendiente sin renderizar respuestas obsoletas.
- ✨ Las carpetas funcionan como acordeones múltiples persistentes y siguen aceptando listas durante un arrastre; la navegación incorpora scroll temático e indicadores de desbordamiento.
- 💄 El tablero admite desplazamiento con Ctrl o botón central, respira en ambos bordes y limita el color de cada columna al contenido real.
- ✅ Vitest, React Testing Library, pruebas backend y escenarios Playwright cubren creación, deduplicación, acordeones, paneo, columnas y la regresión completa del Kanban.

### Build 4 — Papelera segura con retención configurable
- ✨ Papelera separa tareas de listas y carpetas, conserva su ubicación original y permite restaurarlas con reglas estructurales claras.
- 🔒 Mover listas o carpetas a Papelera exige escribir su nombre exacto; la eliminación permanente es manual, irreversible, posterior al plazo y exclusiva de administradores.
- ⚙️ Cada cuenta puede conservar elementos entre 7 y 365 días o elegir “Nunca”; cambiar la política solo recalcula elegibilidad y jamás purga automáticamente.
- 🐛 Completar o reabrir una tarea no inicia retención: únicamente `deleted_at` o `archived_at` creados por “Mover a Papelera” cuentan para el plazo.
- 🗄️ La purga de árboles es atómica y los adjuntos sin referencias pasan por una cola durable con revalidación antes de eliminarse del almacenamiento.

### Build 3 — Jerarquía visual, creación profesional y retirada segura de Navegador
- ✨ Bandeja general queda fija arriba; las listas independientes y carpetas muestran una jerarquía clara, reordenable con mouse, touch o teclado y recuperable ante conflictos.
- 💄 Carpetas y listas se personalizan con nombre, paleta de contraste e iconos de catálogo, visibles también en selectores agrupados y breadcrumbs.
- ✨ Crear una tarea ahora abre una ventana flotante, movible, redimensionable, acoplable y maximizable que recuerda su geometría y protege borradores al cerrar.
- 🔒 Orden, ubicación, herencia de flujo e iconos se validan por cuenta y se persisten con una sola escritura estructural por gesto.
- 🗄️ El Navegador compartido se retira de frontend, API, permisos e infraestructura; su información y volumen se respaldan fuera de Git antes de eliminar el estado productivo.

### Build 2 — Clarin Work aprovecha el espacio y ordena proyectos visualmente
- ✨ Las listas se arrastran entre carpetas, se reordenan y regresan a “Sin carpeta” con previsualización, teclado, confirmación de flujo y rollback exacto.
- 💄 Las vistas principales ocupan una barra estable de dos filas; la búsqueda se expande sin desplazar el lienzo y Tablero, Calendario y Gantt aprovechan toda la superficie.
- ✨ Estado y prioridad usan selectores accesibles con color y significado, mientras los colaboradores se buscan y administran como participantes adicionales.
- 🐛 Retirar el último colaborador representa correctamente la colección vacía devuelta por el servidor.
- 🔒 Ubicación, orden, herencia de flujo y remapeo de estados se resuelven en una única transacción aislada por cuenta.

### Build 1 — Kanban estable incluso durante arrastres prolongados
- 🐛 La tarjeta activa deja de participar como destino de su propia colisión, eliminando el parpadeo y el error React #185 al mantenerla entre columnas.
- ⚡ El tablero transfiere una tarjeta una sola vez al cruzar de columna y confirma su posición final al soltar, conservando la animación fluida sin ciclos de índices.
- ✅ Una prueba de navegador estresa 90 tareas, mouse, teclado, Escape, soltado exterior, columnas vacías/contraídas y rollback ante errores o conflictos.

## 2026-07-29

### Build 3 — Mitigación inicial del arrastre Kanban
- 🐛 Se redujo la frecuencia del ciclo de medición que aparecía al mover fichas repetidamente entre columnas.
- ⚡ La previsualización del orden se agrupó por cuadro de animación como primera protección mientras se investigaba la oscilación de índices.
- 🔧 Los lineamientos de Clarin Work incorporan estabilidad referencial y una prueba de estrés obligatoria para límites entre columnas.

### Build 2 — Clarin Work ordena, filtra y coordina el trabajo
- ✨ El tablero Kanban permite mover tareas entre estados con mouse, pulsación táctil prolongada o teclado, incluso hacia columnas vacías o contraídas.
- 🔄 El orden manual y el cambio de estado se guardan como una sola operación, se reconcilian en tiempo real y se recuperan con seguridad ante conflictos.
- ✨ Los filtros combinables y las vistas privadas guardadas permiten enfocar responsables, colaboradores, fechas, prioridad, tipo y contenido sin perder el ámbito elegido.
- ✨ La creación rápida conserva lista, responsable buscable, fecha y prioridad; la creación completa mantiene el borrador y las tareas aparecen de inmediato en su lista o carpeta.
- 💄 Las tarjetas, columnas, estados vacíos, métricas y superficies responsivas hacen de Clarin Work un espacio más claro, compacto y agradable de usar.
- 🔒 Las listas, flujos, estados, vistas y movimientos validan cuenta, versión y orden durable, también cuando un tablero reúne varios flujos.
- 🔧 Se documentaron los contratos de Clarin Work y su matriz de verificación en una skill local obligatoria para futuras modificaciones.

### Build 1 — Conversaciones y detalle profesional de tareas
- ✨ Cada tarea incorpora actividad, comentarios, menciones, archivos, dependencias y subtareas reales dentro del mismo contexto de trabajo.
- ✨ El responsable se elige mediante búsqueda y los colaboradores permanecen diferenciados del dueño de la tarea.
- 💄 El detalle puede acoplarse, moverse, redimensionarse o maximizarse, y recuerda su geometría sin bloquear innecesariamente el tablero.
- 🐛 Escape cierra la creación y cancela ediciones en curso sin guardar cambios accidentales.

## 2026-07-22

### Build 3 — Google Sync vuelve a la ficha única
- 🐛 La ficha canónica recupera la sincronización individual con Google Contacts en Contactos, Leads, Chats, Eventos y Programas.
- ✨ El estado sincronizado, la actualización y la desvinculación confirmada se muestran de forma coherente en móvil y escritorio.
- 🔄 Los cambios de contacto y los errores de conexión se aíslan para evitar estados cruzados entre fichas.

### Build 2 — Programas académicos, ficha única y encuestas reutilizables
- ✨ Programas administra planes de clase, varios temas por sesión, instructores, participantes y asistencia P/F/T desde móvil y escritorio.
- ✨ Cada participante conserva una participación independiente por programa, con incorporación corregible, padrón activo, historial de retiros y seguimiento individual.
- ✨ Contactos, Leads, Chats, Eventos y Programas comparten una ficha canónica sin duplicar ni contradecir la identidad del contacto.
- ✨ Las encuestas se separan en plantillas reutilizables e instancias con destinatarios, resultados e historial propios por programa.
- 🔄 Los antiguos programas de tipo evento se trasladan de forma idempotente al módulo Eventos, conservando participantes y trazabilidad.
- 🔒 Se refuerzan el aislamiento por cuenta, la inmutabilidad de instancias publicadas, las cargas de archivos y las migraciones sin pérdida de historial.
- 💄 La experiencia móvil incorpora acordeones, búsquedas con espera inteligente, exportaciones coherentes y superficies responsivas de edición y observaciones.

## 2026-07-13

### Build 4 — Inicio y reintento confiables de Eros
- 🐛 Eros mantiene activa la ejecución durante el breve desfase de persistencia que puede ocurrir al iniciar un turno.
- 🔄 Reintentar una consulta fallida crea un turno limpio y no reutiliza identificadores de una ejecución anterior rota.

### Build 3 — Eros recuerda, aclara y decide el análisis
- ✨ Eros conserva selecciones estructuradas para reutilizar “esa lista” sin repetir filtros ni copiar datos sensibles.
- ✨ Las dudas reales se presentan como alternativas interactivas con una opción de texto libre y continuidad durable.
- ⚡ El nivel de análisis ahora es automático; el modelo permanece bajo control exclusivo del administrador.
- 🐛 Cada mensaje usa un contexto MCP aislado y los fallos totales de herramientas ya no se presentan como respuestas exitosas.

### Build 2 — Leads consistentes y Eros durable
- 🐛 Ganadas, perdidas y archivadas vuelven a mostrar los leads reales del pipeline seleccionado.
- ✨ Eros incorpora tareas rápidas de consulta, filtros operativos combinables y exportación segura.
- ✨ La ventana de Eros ahora puede moverse, redimensionarse, maximizarse o acoplarse al lado derecho.
- ✨ La mascota vive en la cabecera, anima las fases reales de trabajo y respeta movimiento reducido.
- ⚡ Las consultas continúan al cerrar Eros, navegar o recargar, con recuperación y cancelación durable.
- 🔒 Las herramientas de Eros quedan vinculadas a una sola cuenta, usuario y ejecución mediante contexto efímero.

### Build 1 — Importación Kommo sin oportunidades duplicadas
- 🔒 Si un contacto ya tiene una oportunidad abierta, el Excel la omite como duplicada y no modifica ningún lead.
- ✨ Ganados, perdidos, archivados y eliminados permanecen como historial y permiten una nueva oportunidad.
- ✨ La vista previa separa oportunidades a crear, contactos nuevos, existentes Kommo, duplicados evitados e inválidos.
- 🔧 Las importaciones de una misma cuenta se serializan y revalidan antes de crear para evitar carreras.

## 2026-07-12

### Build 2 — Importación Kommo segura y Eventos más fluidos
- 🔒 El importador de leads bloquea cualquier cambio en la estructura aprobada del Excel de Kommo.
- ✨ La vista previa distingue oportunidades nuevas, contactos nuevos y casos que requieren revisión manual.
- ✨ Los leads locales sin ID de Kommo se pueden vincular, conservar como oportunidad separada u omitir sin decisiones automáticas riesgosas.
- ✨ Se conserva el nombre del contacto, el título de la oportunidad y el nuevo campo `Atención` del export de Kommo.
- 🐛 Los eventos vuelven a abrirse con un solo clic; moverlos usa ahora un control de arrastre dedicado.
- 🔧 Eventos incorpora participantes desde contactos y mantiene su historial independiente de los leads.

## 2026-07-11

### Build 1 — Mejoras integrales del chat de WhatsApp
- 🐛 Reacciones idempotentes: sin duplicados visuales y con soporte para retirar una reacción.
- ✨ Selector de emojis con búsqueda y nombres en español.
- ✨ Pegado de imágenes y archivos desde el portapapeles con `Ctrl+V` / `Cmd+V`.
- 🐛 El texto escrito pasa a ser el pie del adjunto y se restaura si se cancela o falla el envío.
- 🐛 Adjuntos con nombre original, reintento sin duplicar la subida y reconciliación segura entre API y WebSocket.
- 🐛 Protección frente a doble envío, historial duplicado y eventos fuera de orden, incluidas reacciones en grupos.
- 🔒 Validaciones de cuenta reforzadas en operaciones sensibles del chat y webhook Cloud firmado e idempotente.
- 🔒 Descargas de medios aisladas por cuenta y protegidas frente a URLs internas inseguras.
- 🔧 WhatsMeow actualizado con correcciones de mensajes propios, envío multidispositivo y emparejamiento.

## 2026-03-27

### Build 1 — Eros AI Revamp
- ✨ Eros ahora usa exclusivamente OpenAI (se eliminó soporte Gemini)
- ✨ Selección de modelo AI después de validar API key (GPT-4o, GPT-4.1, etc.)
- ✨ Pantalla de configuración personalizada: rol, persona e instrucciones custom
- ✨ Atajo Ctrl+I / Cmd+I para abrir/cerrar Eros desde cualquier página
- 🔧 Nuevos campos en usuario: eros_model, eros_role, eros_instructions
- 🔧 Nuevo endpoint POST /api/ai/models para listar modelos disponibles
- 🔧 buildSystemPrompt acepta rol e instrucciones personalizadas

## 2026-03-26

### Build 3 — Sistema de Versionamiento
- ✨ Sistema de versionamiento con detección automática de actualizaciones
- ✨ Banner no intrusivo cuando hay nueva versión disponible
- ✨ Modal de changelog accesible desde el sidebar
- ✨ Endpoint `/api/version` con changelog embebido
- 🔧 Header `X-Clarin-Version` en todas las respuestas API

### Build 2 — Archivo y Bloqueo desde Eventos
- ✨ Archivar/bloquear leads desde la página de eventos
- ✨ Modal de razón de archivo con opciones predefinidas
- ✨ Observaciones automáticas al archivar/bloquear
- 💄 Mejora de estilos de selección en listas

### Build 1 — Mejoras de UX
- 🐛 Fix Ctrl+Enter para enviar mensajes
- 💄 Mejora de estilos de selección en listas
- ✨ Sincronización de contactos Google
- ✨ Auto-desync Google al archivar/bloquear
