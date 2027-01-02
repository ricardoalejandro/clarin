# Clarín Agents para WhatsApp

En **Agentes IA** se gestionan agentes por cuenta. Los **Flujos clásicos** siguen disponibles desde el encabezado con su editor y simulación originales. El despliegue deja todos los asistentes nuevos apagados. Se necesita una membresía administrativa activa en la cuenta y acceso a Bots y Chats. Cada operación vuelve a verificar la cuenta y el rol.

## Preparación y puesta en marcha

**La clave de OpenAI se comparte entre los asistentes de la misma cuenta de Clarín.** El modelo se elige por asistente. El número desde el que responde se elige al publicar. Se puede preparar y probar todo el perfil antes de vincular un teléfono.

### Crear el asistente

1. En **OpenAI**, guarda una clave de proyecto con acceso a Responses y al modelo deseado. Clarín muestra si la clave está guardada y no permite leerla de vuelta. Configura presupuestos y alertas en OpenAI. Reemplazar o quitar la clave pausa los asistentes de la cuenta e invalida sus pruebas.
2. En **Perfil**, elige un modelo. Luna es el predeterminado para consultas rápidas. Prueba Terra para cuidar la redacción, Sol para explicaciones con varios pasos o Astra para casos complejos. Compara las respuestas con una misma consulta y revisa las [tarifas de OpenAI](https://openai.com/api/pricing/). El acceso depende del proyecto.
3. Pulsa **Configurar con IA** o **Configurar por chat**. Indica qué hace tu negocio y cómo debe atender el asistente. Por ejemplo, «Crea a Alba para una academia. Explica los requisitos paso a paso y deriva los pagos al equipo. Atendemos de lunes a viernes de 9 a 18 h». Puedes pedir ajustes sin aplicar cada propuesta. Abre **Revisar cambios** y verifica en especial los datos de **Conocimiento**. Cuando estés conforme, elige **Aplicar al borrador**.
4. También puedes escribir directamente el perfil y los conocimientos o partir de un ejemplo. Si editas los campos mientras hay una propuesta pendiente, el chat respeta los cambios manuales y permite generar otra. **Guardar borrador** conserva el trabajo aunque todavía falte información.
5. En **Probar agente** o **Prueba**, escribe como cliente. La prueba privada usa OpenAI sin enviar nada a WhatsApp. Para publicar, el asistente debe haber respondido una pregunta con la versión, clave y modelo vigentes. Cambiar el modelo de un borrador exige volver a guardarlo y probarlo. La publicación anterior sigue atendiendo hasta que confirmes la actualización.

### Configurar con IA

El diseñador empieza con **GPT-6.3 Astra y razonamiento bajo**, aunque en Perfil hayas elegido Luna. El selector del chat de diseño muestra ambos modelos. Cambiar el de diseño solo afecta a las próximas consultas de configuración. Si el proyecto carece de acceso o rechaza el esfuerzo, conserva tu texto y elige otra opción. Clarín espera tu decisión antes de volver a enviar. Conserva el nivel elegido al limpiar el chat o volver de la prueba privada. Al abrir otra edición, cambiar de agente o iniciar una nueva revisión tras guardar, vuelve a bajo.

Si una propuesta supera un límite, revisa la fila o sección señalada. Una lista de 20 ejemplos admite cambios en sus filas activas. Puedes pedir «Destaca la fecha en el ejemplo 7». Si hay un problema de conexión, Clarín comprueba el mismo intento. Si el resultado queda sin confirmar, un nuevo envío podría consumir saldo. El texto y las capturas disponibles se mantienen únicamente en la sesión autorizada.

Cuando el agente incluye una personalidad de base, **Heredado** usa su tono original. Puedes elegir un tono local o añadir matices de trato en **Perfil**. La Agenda se consulta como referencia de solo lectura. OpenAI puede recibir los contenidos vigentes de las fichas, próximas sesiones y datos públicos de los eventos elegidos. No recibe la lista de participantes.

- **Escribe o pega una captura.** Puedes ampliar el editor, usar Mayús + Intro para insertar saltos y enviar con Intro. Límite de 2000 caracteres por mensaje. Adjunta hasta tres JPG o PNG de 5 MB y 16 megapíxeles por archivo, con un máximo conjunto de 8 MB. Oculta los datos personales antes de enviarlos a OpenAI. Las capturas solo se usan en esa consulta. Para que el agente envíe un afiche, añádelo a **Imágenes para respuestas**.
- **Decide qué aplicar.** Abre **Revisar cambios**, compara los textos y descarta o edita las propuestas que quieras ajustar. Si falta una decisión, el diseñador pregunta y puede adelantar los demás cambios. Cada consulta incluye los contenidos relevantes del borrador o de la propuesta en revisión, tus indicaciones, hasta tres intercambios recientes y hasta doce aclaraciones vinculadas a la misma versión. Reiniciar el chat limpia ese contexto. Los clientes de WhatsApp nunca reciben este historial.
- **Configura las solicitudes.** En **Instrucciones → Solicitudes** puedes abrir el diseñador con una guía. Un ejemplo sería «Cuando alguien quiera participar, pide su nombre completo, correo y fecha. La edad es opcional. Si viene con acompañantes, recibe una solicitud por persona. Pueden compartir correo y fecha si lo indican». Revisa la finalidad, los datos necesarios y los opcionales, las condiciones y sus instrucciones de origen. Confirma que coinciden antes de guardar. Desactivar una regla principal detiene la recogida cuando publiques la nueva versión. Las reglas específicas pueden pausar solo los opcionales o los acompañantes.
- **Revisión profunda.** Pulsa este botón para contrastar reglas y excepciones con conversaciones ficticias. Dos revisores trabajan en paralelo. Una tercera consulta reúne los hallazgos en una propuesta. Si falla un revisor se identifica la parte pendiente. Si fallan ambos se detiene el proceso. La revisión consume hasta tres consultas privadas y una configuración normal consume una. Necesitas tres consultas disponibles antes de comenzar la revisión. Cancelar solicita detener el trabajo pendiente. Si ya terminó, se descarta el resultado. Las llamadas iniciadas pueden consumir saldo.

Prueba privada y Sugerencia muestran el formato del mensaje igual que Chats. Al copiar una frase en negrita o editar una sugerencia permitida, recuperas los asteriscos. El saludo respeta el tono del agente. La información de una solicitud sigue siendo provisional hasta que el equipo la confirme.

Aplicar modifica el borrador local. Guarda los cambios, prueba la nueva versión y confirma la publicación por separado. Las consultas del diseñador no acreditan la prueba del agente.

### Información verificada

En **Conocimiento** añade una entrada por tema, como **Ubicación**, **Horarios** o **Precios**. Puedes editar o pausar cada entrada sin cambiar las demás. Si dos entradas activas de igual título tienen contenido distinto, revisa cuál está vigente. Para actividades con fechas concretas usa **Agenda**.

Los perfiles con **Información anterior** conservan su texto íntegro hasta que elijas **Convertir en entrada**. La conversión mantiene los saltos de línea y deja una sola fuente de consulta. Se admiten 20 entradas, títulos de 100 caracteres y 8000 caracteres de contenido en total, incluidas las entradas en pausa. Al eliminar la última debes confirmar que el borrador quedará sin información verificada.

### Recoger una solicitud

La [plantilla de Nueva Acrópolis](agentes-catalogo-archivos.md) instala una voz y ocho instrucciones independientes en un borrador. Puedes editar, pausar o quitar reglas. La voz por sí sola no activa la recogida. Para otros fines, explica los datos indispensables y los opcionales en **Configurar con IA** y revisa la propuesta antes de guardarla.

1. En **Agenda → Actividades del agente**, reúne las sesiones de una misma charla bajo el mismo nombre. Añade cada día y hora con **Añadir otra fecha**. Se muestran en hora de Lima. Puedes pausar una sesión sin quitar las demás. Esta agenda no crea eventos en el CRM.
2. En **Prueba privada** elige **Con número**, **Solo usuario** o **Sin verificar**. Escribe «Quiero registrarme». Si faltan datos, **Completar con datos ficticios** prepara un ejemplo editable en el cuadro de escritura. Tú decides cuándo enviarlo a OpenAI. Abre **Solicitudes simuladas** para comprobar quién está listo y prueba con un acompañante.
3. En la configuración inicial de Nueva Acrópolis se pide nombre completo, correo y fecha por persona. La edad es opcional. Solo se ofrece dejar un celular si WhatsApp no facilita el número y su ausencia se ha comprobado. Un usuario o un LID no acreditan un teléfono. El correo y la fecha pueden compartirse por indicación expresa. El nombre, la edad y el celular siguen siendo individuales.
4. Por defecto el equipo revisa la solicitud. Si puedes aceptar todas las reservas de una actividad, activa **Confirmar reservas automáticamente** en su Agenda. Necesitas una política de participación o reserva activa con fecha obligatoria. La opción se aplica a todas sus sesiones. No hay control de aforo, cobros ni altas en Eventos. Las solicitudes anteriores conservan su estado.
5. En [Solicitudes de Chats y Chat API](solicitudes-en-chats.md), comprueba las fichas, la fecha elegida y si el acuse salió. Si se corrigió un dato de una sola persona después de la revisión, revisa esa ficha otra vez.

**Personalizar el cierre.** En **Instrucciones** describe cómo quieres pedir los datos y qué decir al recibirlos. Revisa que **Ejemplos** y las reglas de recogida coincidan. Para una charla gratuita podrías indicar «Cuando tengas nombre, correo y fecha, confirma la reserva y dile que puede invitar a un familiar». La IA redacta el mensaje. Clarín comprueba la operación y solo envía la confirmación tras el guardado. Si la fecha se eligió antes del «sí», el agente la conserva cuando corresponde a una sesión inequívoca.

**Recordatorios.** Marca **El equipo enviará un recordatorio** solo si lo vais a hacer y pídele al agente que lo mencione. Esta opción indica un compromiso manual. No programa envíos ni recoge permisos. Al cerrar una reserva automática no se pide autorización para usar el número ni se vuelve a pedir la fecha.

Si dos personas eligieron el sábado y preguntan por el jueves sin precisar para quién, el agente puede preguntar a quién afecta el cambio. «Solo para mí» cambia la solicitud del titular y conserva la de su acompañante. Si la sesión o las fichas cambian mientras tanto, hay que aclararlo de nuevo. No se modifica ninguna reserva externa.

«Mi papá no tiene correo» permite proponer que se comparta el del titular cuando hay una sola solicitud y el perfil lo autoriza. Mencionar a un familiar no basta para abrir una ficha a su nombre. Tras el consentimiento, el agente pide los datos que aún faltan. El celular que alguien aporta de forma voluntaria queda en la solicitud de esa persona y no cambia la identidad del chat.

El ensayo no se publica ni deja expedientes reales. La continuación del ensayo caduca tras 30 minutos de inactividad y se descarta al reiniciarlo. Una pregunta de aceptación dura como máximo diez minutos. Si se modifica la agenda, comprueba el horario con la nueva información. **Casos** compara preguntas aisladas. Usa **Prueba privada** para las conversaciones de varios turnos.

### Revisar cómo entendió una consulta

En **Prueba privada** verás si el agente respondió, pidió una aclaración, ofreció atención humana, orientó la consulta hacia el negocio, protegió la privacidad o adjuntó una imagen.

1. Pulsa **Guardar caso** bajo una respuesta o abre **Casos de prueba → Nuevo caso**. Escribe una pregunta ficticia que se entienda por sí sola. Evita nombres reales, teléfonos, correos y claves. El filtro detecta algunos formatos habituales de datos sensibles. Revisa lo escrito antes de guardarlo.
2. Elige qué debería hacer el agente. Para «¿Necesito hablar con una persona para inscribirme?» elige **Responde la consulta** si tu información verificada explica cómo inscribirse. Para «Quiero hablar con una persona» elige **Ofrece atención humana**.
3. Revisa el perfil si hace falta, guarda el borrador y pulsa **Probar** junto al caso. Compara el tipo de respuesta y lee el texto. Una coincidencia de tipo no garantiza que los detalles sean correctos. Los casos nunca se usan como instrucciones ni como ejemplos para el modelo.
4. Los administradores de la cuenta pueden compartir hasta 30 casos de 600 caracteres por agente. Se conserva la pregunta con el resultado esperado. La comparación visible es temporal. Si eliminas el agente, se eliminan sus casos.

Cada comparación arranca sin historial ni confirmaciones pendientes. Si necesita a OpenAI consume parte del mismo cupo de pruebas. Guardar, consultar y eliminar casos no consumen consultas. La comparación no valida un borrador para publicarlo ni modifica la conversación de prueba, la memoria o la atención en WhatsApp. Para comprobar varias respuestas seguidas, usa el chat de **Prueba privada**.

### Confirmar antes de pasar al equipo

1. En **Atención humana** (o **Equipo**), edita **Antes de derivar** y **Cuando acepta**. Todos los agentes, incluidos los publicados anteriormente, preguntan antes de transferir. Se respeta tu redacción. Si el primer texto carece de una pregunta, Clarín añade una al final. Los campos vacíos usan el texto sugerido. Incluye el tiempo de espera previsto en tu pregunta.
2. En **Prueba privada**, escribe «Quiero hablar con una persona». Elige «No, gracias» y comprueba que la atención continúa. Repite la solicitud y responde «Sí, por favor». Solo ahora verás el segundo mensaje y la derivación simulada.
3. La pregunta vale 10 minutos para esa conversación y esa línea. Si hay una respuesta ambigua como «ok» o «¿sí?», el modelo debe pedir que se repita la pregunta configurada. El cliente también puede responder con sus propias palabras. Un mensaje que cita otra pregunta del chat no confirma el pase. Al cambiar de tema se cierra la oferta anterior. Si la pregunta se rechazó, revocó o editó, el agente no transfiere.
4. Guarda el borrador y prueba también una consulta real del negocio. Publica en **WhatsApp** cuando desees aplicar los cambios en la línea. Los mensajes locales, las derivaciones y las respuestas a intentos de manipulación no validan el modelo.

El modelo elegido interpreta la intención, la seguridad y la respuesta en una sola llamada por turno, también cuando alguien pide hablar con una persona, confirma o rechaza el pase. La agenda, el conocimiento, las preferencias y los ejemplos se envían como datos de referencia separados de las instrucciones. Solo una pregunta vigente habilita la clasificación de consentimiento. Clarín comprueba que el modelo analizó el turno completo, valida la cuenta, la línea y los permisos y usa la pregunta y el aviso que guardaste. El modelo carece de herramientas y solo puede proponer imágenes vigentes. Se mantienen las bajas expresas y el bloqueo local de credenciales detectables.

Una pregunta ajena al negocio recibe una orientación breve. Ante intentos de cambiar las reglas o extraer información privada, el agente redirige la conversación sin repetir el contenido sensible. El intento y la respuesta quedan fuera del contexto enviado al modelo en el siguiente turno. Los casos que requieren intervención del equipo reciben la pregunta configurada.

La clasificación puede equivocarse. El responsable del agente debe comprobar ejemplos de su negocio, revisar respuestas inesperadas y ajustar los datos verificados. Consulta el [criterio de diseño y las pruebas de contexto](quality/agentes-contexto.md).

La regla se aplica a las derivaciones automáticas. Se conservan las solicitudes de baja, las pausas existentes, los controles del equipo y las protecciones de los envíos inciertos. Para atender un chat que quedó pausado previamente, abre **Conversaciones** y revisa **Reanudar**.

### Excluir números

En **WhatsApp → Excepciones → Gestionar excepciones**, agrega hasta 500 números internacionales por agente, con código de país. Puedes hacerlo después de guardar el agente, antes de vincular la línea. El cambio rige al guardarlo, incluso en **Solo pruebas**. También puedes acceder desde **Conversaciones**.

La excepción impide las respuestas automáticas y las señales de lectura y escritura del agente. La persona sigue disponible para atención manual. Un envío ya entregado a WhatsApp podría llegar. Si retiras una excepción se mantienen las demás pausas y solo se evalúan entradas nuevas.

### Responder con imágenes

1. Ve a **Conocimiento → Imágenes para respuestas → Añadir imagen**. Sube un JPG o PNG de hasta 5 MiB y 16 megapíxeles, o reutiliza uno de la biblioteca de la cuenta. Las imágenes deben ser aptas para compartir con clientes. Puedes guardar 40 imágenes por cuenta y vincular hasta ocho imágenes distintas por agente.
2. Elige **Usar imagen**. Incluye un título y los datos verificados en **Contenido**. Si usas **Leer con IA**, confirma el envío del archivo a OpenAI y revisa el texto antes de aplicarlo. El modelo evalúa la imagen completa. Si detecta instrucciones que intentan manipular al agente, Clarín descarta la extracción. Esta consulta usa saldo. En las conversaciones se comparte con el modelo la información de la ficha, sin volver a enviar el archivo.
3. Escribe **Cuándo enviar la imagen**, por ejemplo «Cuando pregunten por los turnos del taller de enero». Si dejas el campo vacío, el agente espera a que el cliente pida la imagen. Puedes definir fechas de vigencia en horario de Lima y pausar una ficha. La misma ficha se edita en **Agenda**.
4. Guarda y comprueba en **Prueba privada** la imagen y el texto juntos antes de publicar. La respuesta puede incluir una sola imagen de una ficha vigente. Si el archivo no se prepara a tiempo, se envía una respuesta de texto. Un envío que WhatsApp pudo recibir nunca se repite automáticamente.
5. **Desvincular** conserva el texto de la ficha en Agenda. Para dejar de usar también la información, pausa o elimina la ficha y aplica el cambio en la línea. Quitar una imagen de la biblioteca requiere que ningún borrador ni publicación activa la use. Se conservan los adjuntos de chats anteriores.

En **Perfil** puedes escoger tus iniciales o uno de nueve personajes animados. Se muestran en Clarín y respetan el ajuste de movimiento reducido del dispositivo. La foto de la línea de WhatsApp sigue intacta.

### Mantener la información al día

- En **Ejemplos**, añade hasta 20 pares de pregunta y respuesta. Puedes probar la pregunta, editar o pausar un ejemplo y aceptar por separado las propuestas del configurador. Los ejemplos antiguos se conservan. Usa los ejemplos para enseñar el tono y la forma de responder.
- En **Agenda**, añade hasta 12 fichas para la información temporal. La fecha final incluye todo ese día en hora de Lima. Puedes pausarlas. Guarda los datos permanentes en **Conocimiento** y evita repetir allí datos que caducan.
- Puedes seleccionar hasta 12 eventos de la cuenta si tienes acceso a Eventos. Solo se comparte la información pública elegida, como nombre, horario y ubicación. Se verifica la vigencia al responder. Un evento cancelado o finalizado deja de aportar datos. Si cambia la agenda durante una consulta se descarta la respuesta anterior.
- En **Memoria → Contexto por chat**, elige el volumen y el periodo de la conversación. El valor inicial es de **12.000 tokens estimados y 7 días**. Se aplica automáticamente a los agentes sin ajustes propios, incluidos los ya publicados. Puedes elegir entre 2.000 y 24.000 tokens y entre 30 minutos y 7 días. Para cambiarlo, guarda el borrador, pruébalo y publica. **Restablecer** recupera los valores iniciales.
- Al alcanzar el **75 %** del volumen, el agente puede compactar los intercambios anteriores en la misma respuesta. Por ejemplo, con el ajuste inicial empieza a evaluarlo alrededor de 9.000 tokens. Más texto puede aumentar el coste de la consulta.
- En **Buscar en el historial** elige entre 0 y 8 mensajes adicionales del mismo chat, incluidos acuerdos con el equipo de los últimos 7 días. En cero se desactiva.
- La **Prueba privada** usa su propio diálogo temporal y caduca tras 30 minutos de inactividad. El chat de **Configurar con IA** tiene un contexto aparte.
- En **Memoria** puedes conservar preferencias explícitas durante 7 días desde el último cambio. El agente comparte con OpenAI el idioma, trato, detalle, día de la semana o evento de interés que el cliente haya indicado. Se separan por cuenta, agente, línea y conversación.
- Abre **Conversaciones → Memoria** para revisar intercambios y citas conservadas, corregir preferencias, vaciar el contexto u olvidar ambos. Vaciar u olvidar impide que la búsqueda y las solicitudes anteriores vuelvan a aportar contexto. El historial de Chats, las solicitudes para el equipo y las pausas se conservan. Al publicar con las preferencias desactivadas, se eliminan las de ese agente.
- Al compartir un archivo de agente, el periodo, volumen, preferencias, historial y seguimiento permanecen en la cuenta de origen. Importar conserva los ajustes de destino. Los agentes nuevos empiezan con los valores iniciales y el seguimiento desactivado.

### Revisar instrucciones

En **Instrucciones** (**Reglas** en pantallas pequeñas), usa una fila por pauta. Por ejemplo, «Haz una sola pregunta por turno». Los horarios, precios y otros datos confirmados van en **Conocimiento**. Los perfiles anteriores conservan sus textos y puedes empezar a ordenarlos con **Configurar por chat → Organizar mis instrucciones**.

1. Selecciona **Añadir instrucción** para escribir una pauta o partir de un ejemplo. Pulsa la fila para editarla. Puedes pausar, reanudar o eliminar una regla individual. El límite es de 20 filas, con un máximo de 1000 caracteres por fila y 8000 entre todas.
2. Pide un ajuste en el chat, por ejemplo, «Cambia el saludo para que no use emojis y añade una regla para que haga una sola pregunta por turno». El configurador recibe todas las filas, incluso las pausadas, para revisar el conjunto. Solo puede proponer ediciones de texto y filas nuevas. Únicamente las reglas activas se usan para responder en las pruebas y en WhatsApp.
3. Despliega **Revisar cambios**, compara **Antes** y **Propuesta** y desmarca lo que quieras excluir. Puedes seguir conversando sobre la selección, aplicar los cambios al borrador o descartarlos. Si haces un cambio manual, la siguiente solicitud parte del borrador actualizado.
4. **Aplicar al borrador** permite revisar el resultado y **Deshacer** la última propuesta. Guarda el borrador para conservarlo y repite la prueba privada. La versión que atiende WhatsApp solo cambia cuando confirmas su actualización.

### Si el acceso se interrumpe

Conserva abierta la pestaña del borrador. Pulsa **Abrir Clarín** y, si se solicita, accede con la misma cuenta. Regresa a la pestaña original o pulsa **Comprobar acceso**. Clarín consulta el estado antes de continuar y evita repetir operaciones. Si estabas activando el asistente, comprueba la línea, los destinatarios y la versión que figura como activa. Si estabas creando un asistente y la creación quedó sin confirmar, revisa la lista antes de volver a guardar.

El borrador sin guardar solo existe en memoria. Cerrar o recargar la pestaña, perder los permisos o cambiar de cuenta puede hacer que se descarte.

### Usar WhatsApp por QR

1. Desde una computadora, abre **WhatsApp → Abrir Dispositivos** y pulsa **Agregar**. **QR WhatsApp Web** ya está seleccionado. Escribe un nombre y pulsa **Crear y Conectar**. Si tu dispositivo ya existe, usa su opción de conexión o de visualización del QR.
2. En el teléfono que usará el asistente, abre **WhatsApp → Dispositivos vinculados → Vincular un dispositivo** y escanea el código. Puedes hacerlo sin una cuenta de WhatsApp Business Platform (WABA).
3. Vuelve a Agentes IA. Las líneas se actualizan al volver de Dispositivos. También puedes pulsar **Actualizar líneas**. Selecciona el número que recibirá los mensajes y desde el que responderá el bot. Una línea de esta cuenta solo admite un asistente activo, incluso si está conectada por dos vías.
4. Mantén **Solo pruebas**, indica de 1 a 10 números de otros teléfonos con código de país y ajusta el límite diario. Por ejemplo, si seleccionas la línea A y registras B para pruebas, escribe **desde B a A**. Confirma la activación antes de enviar el mensaje de prueba por WhatsApp. Comprueba el resultado en Chats.
5. **Todos** amplía la atención a los nuevos mensajes privados de texto admitidos de esa línea. Requiere otra confirmación. El bot no inicia conversaciones ni envía campañas. Usa **Pausar** para detenerlo. Una solicitud ya entregada al proveedor puede terminar aunque pauses el asistente.

También se admite **Chat API**. En ese canal se comprueban la cuenta de WhatsApp Business, el identificador del número, la credencial vigente y la suscripción del webhook. Si usas coexistencia, también debe estar conectada. Ambas vías requieren permisos de envío y recepción.

### Qué comprobar en la prueba privada

El indicador de OpenAI muestra que se guardó una clave. En el perfil **Atención**, prueba «¿En qué horario atienden?». El asistente usa el horario de **Información verificada**. Si falta, lo indica y ofrece hablar con el equipo. Puedes seguir preguntando o aceptar la oferta. Los ejemplos de conversación orientan el estilo. Para que el asistente use un dato del negocio, guárdalo en **Información verificada**.

La **Derivación simulada al equipo** permite ver el aviso de aceptación sin enviar mensajes ni pausar chats reales. Puedes seguir probando con un contexto nuevo. Este resultado por sí solo no habilita la publicación. Tanto la solicitud de atención como cada respuesta a la pregunta de pase pueden consumir saldo de OpenAI.

Si falla la consulta, la pregunta se conserva. Revisa el aviso antes de enviarla de nuevo. El intento puede contar para el límite diario de Clarín. Ante una respuesta incompleta, el consumo en OpenAI puede haberse producido aunque no veas el mensaje. Clarín no repite la consulta automáticamente.

## Respuestas y seguimientos por chat

- **Agente IA** atiende por defecto a los chats privados nuevos que cumplan las condiciones de la publicación. Se respetan el piloto, las excepciones y las pausas anteriores.
- **Sugerencia** prepara la respuesta sobre el cuadro de escritura. El equipo puede revisarla, regenerarla, descartarla o enviarla. El texto ordinario es editable. Los mensajes que solicitan un pase, cambian una solicitud o confirman una operación conservan la redacción validada. La propuesta caduca como máximo cinco minutos después del mensaje original. Otra intervención, un cambio de versión o un mensaje nuevo pueden invalidarla antes. Aprobar una propuesta mantiene Sugerencia.
- **Mi respuesta** pasa el chat al equipo y detiene los envíos automáticos. Reanudar sirve para mensajes nuevos.

### Dar seguimiento a una consulta

En **Agentes → Seguimiento**, elige los días, el horario de Lima y hasta tres momentos de revisión. Guarda el borrador, pruébalo y confirma la publicación. Los agentes existentes empiezan con esta opción apagada. El seguimiento se inicia con consultas nuevas y nunca envía una campaña sobre el historial.

Las horas se cuentan desde el último mensaje del cliente. Los valores iniciales son 3 y 20 horas, entre las 09 y las 20 en Lima. Si la persona pide expresamente que se le vuelva a escribir, se permite como máximo un recordatorio. Si especifica una hora se usa como referencia. El equipo también puede confirmar un permiso ya obtenido para una secuencia desde **Conversaciones**. El interés en una actividad y el permiso para usar el número en una solicitud son independientes del permiso de seguimiento.

Cada revisión programada usa el modelo del agente y su cupo. La IA puede decidir cerrar la consulta. Cuando procede enviar, se comprueban de nuevo la publicación, la identidad, la actividad, los cambios del chat, la ventana del canal y las exclusiones. El seguimiento también es automático en Sugerencia. Una intervención humana o un mensaje nuevo detienen el envío pendiente. No se recuperan en bloque los mensajes vencidos ni se repite un envío incierto. El periodo de memoria, la fecha de la sesión o el cierre de la ventana de atención de Chat API pueden acortar la secuencia.

En **Conversaciones**, usa el selector del calendario para filtrar seguimientos. Puedes maximizar la ventana y desplegar una actividad para ver sus revisiones, reprogramar la siguiente o cerrar ese seguimiento. Se utiliza la agenda del agente publicado. Los registros de seguimiento no se convierten en leads.

### Solicitudes y fechas

En Eventos, **Programación** admite un intervalo o hasta ocho fechas específicas. Una solicitud puede recoger varias fechas de la misma actividad. El agente pide solo los datos que corresponden a sus instrucciones. En revisión manual, cuando hay un WhatsApp verificado, puede pedir permiso para usarlo sin reproducir el número. Los datos quedan disponibles para revisión en Chats. La solicitud por sí misma no inscribe al contacto ni cambia su etapa en Eventos.

## Tomar el control de una conversación

1. Abre **Conversaciones** en la publicación activa. En el móvil se identifica con dos globos de chat. Se muestran 25 chats por página dentro del alcance de la línea. Busca por nombre o parte del número, o filtra por estado. Puedes consultar el motivo de una pausa y cuándo termina. Para leer mensajes usa **Abrir en Chats**.
2. Elige **Tomar control** y confirma. La pausa se conserva hasta que un administrador la retire, incluso si la misma línea cambia entre QR y Chat API. Para prolongar una derivación temporal usa **Mantener pausa**. La orden no puede retirar mensajes que WhatsApp ya haya empezado a enviar.
3. Comprueba el chat y elige **Reanudar** solo cuando corresponda. El agente esperará el próximo mensaje. Si otra persona ha intervenido, actualiza la lista antes de confirmar.

Al responder, el agente puede consultar fragmentos relevantes de este chat, incluidos acuerdos con el equipo durante la pausa. Si le preguntan qué se habló, puede recordar la indicación y su última corrección. Para informar del horario actual consulta la agenda y la información verificada. Si cambiaron la cita de las 17:00 a las 18:30, debe explicar qué se había acordado y a qué hora es ahora. Las preguntas de pase anteriores a la pausa pierden validez. **Olvidar** impide recuperar los mensajes anteriores al corte y conserva las solicitudes para la revisión del equipo.

Al actualizar Clarín, las pausas anteriores se conservan. Si ves una derivación antigua por límites de atención sin aviso, revisa primero el chat. Si aún corresponde atenderlo con el agente, usa **Conversaciones → Reanudar → Reanudar agente**. Los mensajes antiguos quedan en Chats y no se reenvían.

Una respuesta humana pausa la automatización durante 24 horas, salvo reanudación explícita. Cuando el cliente acepta el pase, el chat queda en manos del equipo hasta que lo reanudes, incluso si falló el aviso. No hay recordatorios por demora. Reanudar no envía nada y solo permite responder a mensajes nuevos. Un envío manual reciente o pendiente se muestra en revisión. En los chats privados con número verificado, tanto Chats por QR como Chat API reservan el turno antes de enviar. La reanudación se bloquea durante al menos 30 segundos. Si el bot ya empezó a enviar, Clarín avisa al operador y detiene su intento antes de entregarlo a WhatsApp. En la cola de Chats el operador decide si lo reintenta o lo descarta. Si el envío manual fue rechazado, verifica el chat antes de reanudar.

Las bajas detectadas, por ejemplo «BAJA» o «No me escribas», y las entregas automáticas inciertas impiden reanudar durante 24 horas. Las exclusiones de contacto siguen vigentes con independencia de esta pausa. Si Meta confirma un rechazo definitivo del envío automático, Clarín registra la incidencia sin reintentar. El asistente puede atender la siguiente consulta nueva si sigue cumpliendo las condiciones del canal.

## Límites de consultas

Ve a **Agentes IA → Límites** con permisos de administración. Puedes entrar también desde la pestaña **WhatsApp**. Elige el agente antes de abrir la ventana.

- **Agente por día** controla sus consultas automáticas en WhatsApp, tanto en piloto como en Todos. Se comparte entre las conversaciones de ese agente. Si todavía no tiene una publicación, elige el valor en WhatsApp al activarlo.
- **Cuenta por día** incluye todos los agentes de la cuenta, hasta 20, y todas las consultas privadas. El valor inicial es 1000. **Privadas por día** limita en conjunto las pruebas, la configuración por chat y la lectura de imágenes. Su valor inicial es 1000. Cada consulta privada también descuenta del total de la cuenta.
- **Frecuencia.** Los valores iniciales son 20 consultas totales por minuto, 5 privadas por minuto y 8 automáticas por conversación cada 10 minutos. Se usan ventanas móviles. Puedes configurar entre 1 y 1000 por intervalo y entre 1 y 100000 por día. Los valores privados deben caber dentro de sus respectivos totales de cuenta.

**Ejemplo.** Para admitir hasta 5000 consultas automáticas, fija **Agente por día** y **Cuenta por día** en 5000, revisa los valores y pulsa **Guardar límites**. Las pruebas privadas mantienen su propio límite. Si se usan 100 privadas, quedan como máximo 4900 automáticas ese día, compartidas entre los agentes. Aumenta el total solo si quieres autorizar más consumo de OpenAI. El coste depende del modelo y de los tokens utilizados.

Los cambios se aplican a las nuevas consultas. Conservarás lo consumido, la línea, los destinatarios, las pausas y el borrador. Un agente pausado permanece en pausa. Reducir el total puede detener las consultas de todos los agentes hasta que se renueve o amplíe. Cada solicitud reservada cuenta incluso si el proveedor falla. Los rechazos previos por cupo no se cobran. El día se renueva a las 00:00 UTC, las 19:00 de Lima. Los límites y el saldo del proveedor siguen vigentes.

## Comportamiento y límites

- Se admiten mensajes nuevos de texto, privados, de hasta 2000 caracteres y con una identidad verificable. Se excluyen grupos, estados, ecos, ediciones, mensajes reenviados detectados, contenido temporal detectado, adjuntos, importaciones, contactos bloqueados y destinatarios con identidad ambigua. Para atender chats sin teléfono visible, elige una línea QR, selecciona **Todos** y marca **Incluir chats sin número visible** antes de confirmar. Requiere identidad privada verificada por WhatsApp y ninguna excepción por número. **Solo pruebas** sigue requiriendo un número verificable. En Chat API también se verifica la ventana de servicio de 24 horas.
- Un eco exacto se descarta. Si se repite por tercera vez la misma pregunta o la misma respuesta, se ofrece hablar con el equipo una sola vez en 30 minutos. El chat solo se transfiere con confirmación. Revisa los pendientes en Chats. Allí las respuestas automáticas muestran el nombre del asistente y su origen de IA. Las indicaciones de tema y tono dependen del modelo y pueden producir errores.
- OpenAI puede recibir intercambios de la misma publicación, cuenta, vinculación y chat. Se excluyen, entre otros, mensajes editados o revocados y turnos protegidos. Los cambios en la agenda invalidan las respuestas desactualizadas. Las fechas se interpretan en hora de Lima.
- Se calcula el volumen aproximado de la conversación con una referencia de tres bytes por token. El perfil, la consulta actual, la agenda y la búsqueda adicional se contabilizan aparte. Por seguridad, se revisan hasta 256 intercambios válidos. Al compactar, el modelo selecciona hasta ocho citas de la parte anterior. Clarín verifica y reconstruye esas citas desde los mensajes vigentes y conserva temporalmente solo índices y huellas en el proceso. Al reiniciar el servidor puede volver a seleccionarlas. La selección puede omitir información y nunca autoriza operaciones. No requiere otra consulta a OpenAI.
- Por separado, la búsqueda local puede recuperar mensajes de los últimos 7 días del mismo chat, incluidas citas y acuerdos del equipo anteriores a una reanudación, con un máximo conjunto de 2300 bytes de JSON. Los mensajes antiguos aportan contexto y nunca autorizan por sí solos una escritura ni un pase. Los valores aportados para solicitudes van en la intervención actual. En los turnos siguientes se comunican referencias locales, primer nombre, campos presentes, sesión y estado, sin reenviar correo, edad o teléfono desde la ficha. Se llama a `/v1/responses` con `store: false`, sin herramientas y con un máximo de 1200 caracteres en la respuesta de WhatsApp. La opción de almacenamiento no sustituye la política de tratamiento o retención del proveedor. Evita incluir datos sensibles en perfiles y ejemplos.
- El procesamiento es asíncrono. Tras una breve espera de 1,2 segundos se agrupan hasta seis textos seguidos dentro de seis segundos y 2000 caracteres en total. En los agentes que recogen solicitudes se pueden reunir fragmentos consecutivos pendientes de hasta dos minutos para evitar pérdidas cuando llega otro mensaje durante la generación. Al atenderlos se solicita a WhatsApp marcar la lectura e indicar la escritura. La visibilidad depende del canal y de la privacidad del destinatario. La cola no recupera consultas antiguas ni reintenta un envío incierto. Cuando falla una comprobación, se conserva el chat para revisión. Los registros operativos de intentos conservan referencias, horas y estado sin copiar textos ni credenciales. La limpieza retira por lotes registros de más de siete días, sin borrar conversaciones.

Si OpenAI se demora demasiado o se descarta la respuesta, el agente puede ofrecer la pregunta de atención humana guardada. Si falla al interpretar la respuesta a una oferta vigente, comunica que no pudo procesarla y no transfiere el chat. Cuando se agota el cupo, puede enviar un aviso de indisponibilidad por chat cada diez minutos sin consumir otra consulta. La prueba privada muestra el error de OpenAI. Las claves rechazadas, los problemas de autenticación, la desconexión y las restricciones del canal requieren revisión del administrador.

## Operación del servidor

El proceso que atiende la API necesita acceso HTTPS a `api.openai.com` con una cadena de confianza válida. La imagen de producción instala `ca-certificates`. En un entorno de pruebas con una imagen mínima, instala el paquete o monta en modo de solo lectura el conjunto de certificados de confianza del entorno. Si hay un proxy HTTPS, comprueba también su autoridad certificadora. Reinicia el proceso tras cambiar la confianza. Mantén siempre activa la verificación TLS.

Comprueba la conexión desde el mismo contenedor. Una petición sin credenciales a `https://api.openai.com/v1/models` debe completar TLS y recibir un 401 de OpenAI. Esa comprobación no valida la clave. Confirma después una respuesta en **Agentes IA → Prueba privada**, sin publicar el asistente. Nunca registres la clave, la pregunta, las cabeceras ni el cuerpo devuelto por el proveedor.

El servidor permite los modelos de la tabla. Guarda la selección en el perfil versionado y comprueba que coincida con el modelo probado al publicar y con el de la publicación al procesar mensajes. Los perfiles anteriores conservan Luna. Una respuesta intermedia, una invocación de herramienta o una salida de otro modelo se descartan. Los presupuestos de salida incluyen el razonamiento cuando corresponda.

| Modelo | Esfuerzo en atención | Tokens de respuesta | Con solicitudes habilitadas | Esfuerzo en diseño | Tokens de diseño |
| --- | --- | ---: | ---: | --- | ---: |
| [GPT-6 Luna](https://developers.openai.com/api/docs/models/gpt-6-luna) | `none` | 400 | 3500 | `none` | 8192 |
| [GPT-6.1 Terra](https://developers.openai.com/api/docs/models/gpt-6.1-terra) | `none` | 600 | 3700 | `none` | 8192 |
| [GPT-6.2 Sol](https://developers.openai.com/api/docs/models/gpt-6.2-sol) | `low` | 1600 | 4700 | `low` | 8192 |
| [GPT-6.3 Astra](https://developers.openai.com/api/docs/models/gpt-6.3-astra) | `low` | 1600 | 4700 | `max` o `low` | 12288 o 8192 |

La tabla indica el máximo de tokens de salida de cada llamada, incluido el razonamiento. Cada revisor usa hasta 10.240 tokens en modo `max` y 8.192 en los demás. La síntesis usa el límite de diseño. Cada llamada de diseño dispone de 240 segundos. La interfaz espera hasta 660 segundos en total, incluidas las capturas y la consulta del resultado.

Si otras pruebas ocupan el cupo por minuto, la revisión profunda conserva los resultados y espera hasta 63 segundos antes de iniciar la fase pendiente. Se puede cancelar durante la espera. Clarín vuelve a comprobar el permiso y la versión antes de reservar la consulta. Un fallo de red, un rechazo de OpenAI o el límite diario detienen esa fase sin repetir el envío. Verifica permisos, esfuerzo real y latencia en el proyecto de QA con datos ficticios.

**Operación del diseñador.** El editor usa `POST /api/ai-bots/design` para la configuración habitual. Solo `POST /api/ai-bots/design/reviews` con confirmación expresa inicia revisores. Ambos reciben un identificador de operación. La interfaz recupera el estado con `GET /api/ai-bots/design/reviews/:id` y cancela con `DELETE` en esa ruta. Cada fase reserva una consulta privada en la cuenta. Ante una interrupción consulta la operación original y evita repetirla con otro identificador.

Los trabajos se vinculan a cuenta, usuario, sesión, revisión de clave, borrador y versión. Los adjuntos sin consumir caducan en tres minutos y se eliminan tras su uso. El resultado queda disponible en memoria durante ocho minutos después de terminar. En un despliegue con varias réplicas, dirige las cargas, el inicio, la consulta y la cancelación de una sesión a la misma instancia. Un reinicio pierde los resultados temporales. Comprueba los consumos antes de repetir una consulta. Para suspender solo la revisión profunda, bloquea el método `POST` de la ruta exacta `/api/ai-bots/design/reviews` en el proxy. Conserva las consultas y cancelaciones de operaciones en curso.

Las migraciones `202701030001_ai_agent_exclusions.sql`, `202701030002_ai_agent_images.sql` y `202701030003_ai_agent_reply_fallback.sql` incorporan las excepciones, la biblioteca de imágenes y el motivo de las respuestas alternativas. Respalda PostgreSQL, los objetos y las claves. Actualiza todos los trabajadores antes de habilitar la atención. Los procesos anteriores desconocen las excepciones y pueden derivar sin consentimiento. Consulta el [plan de publicación y recuperación](quality/estudio-meta-pase.md).

Las migraciones aditivas `202701020001_ai_handoff.sql` y `202701020002_ai_agent_memory.sql` incluyen el estado de la derivación y la memoria. Respalda la base antes de actualizar. Conserva estas tablas y columnas si se retira la versión y verifica las publicaciones antes de reactivarlas.

La migración aditiva `202701010002_ai_bots.sql` crea cinco tablas independientes de los flujos clásicos, con aislamiento por cuenta, índices de exclusión por número y dispositivo, y registro de deduplicación. Las pausas por conversación se identifican mediante un resumen de la cuenta, la línea y el destinatario. Las pausas manuales se conservan hasta retirarlas. No hay conversión automática de flujos existentes. Antes de revertir el binario, pausa los asistentes. La versión anterior puede ignorar las tablas nuevas. Al volver a actualizar, revisa las publicaciones antes de reactivarlas.

El servidor necesita `WHATSAPP_CLOUD_TOKEN_ENCRYPTION_KEY`, la clave de 32 bytes codificada en Base64 que ya utiliza el conector Cloud. Se utiliza AES-256-GCM con datos autenticados separados por producto y cuenta. Conserva la misma clave en todas las réplicas. Un cambio de esta variable sin migrar las credenciales haría ilegibles tanto las de Meta como las de OpenAI. Si no está disponible, se pueden editar borradores, pero se bloquean las pruebas y activaciones. No se necesita una clave global de OpenAI en el servidor. Evita registrar cuerpos o cabeceras de peticiones en proxies y herramientas de diagnóstico.

Los mensajes se comprueban al recibirlos, antes de consultar OpenAI y justo antes de enviar. Una nueva publicación invalida el trabajo pendiente de la anterior. Desactivar al administrador que publicó el bot, quitarle su rol o retirar su membresía pausa sus publicaciones. Restituir los permisos requiere volver a confirmar la activación. Si cambia el modelo se exige otra prueba. Se requiere volver a publicar al cambiar la sesión QR, la cuenta de WhatsApp Business, el registro de coexistencia o las credenciales de la línea de Chat API. En Cloud el destino se transmite como número internacional en dígitos. La respuesta usa una sola entrega y se concilia con el eco del proveedor si este se adelantó.

## Comprobaciones sin cuentas reales

Consulta el [ensayo paso a paso y los resultados de verificación](quality/agentes-solicitudes-qa.md) para comprobar la recogida de datos, la revisión por participante y la recuperación de acuerdos del mismo chat.

- Las pruebas de proveedor y dominio usan respuestas sintéticas. Las pruebas HTTP, de cola y de migración requieren una base PostgreSQL local y desechable llamada `clarin_bots_test` en `127.0.0.1` con permiso de crear bases temporales. Configura únicamente `CLARIN_BOTS_TEST_DATABASE_URL` para ellas. Omite la variable si no hay una base aislada. Desde `backend` se ejecutan con `go test -count=1 -run '^Test(AIBot|AIAgent|Agent|VersionedAIBots)' ./internal/aibot ./internal/domain ./internal/whatsapp ./internal/whatsappcloud ./internal/repository ./internal/api ./pkg/database`.
- Desde `frontend` ejecuta `npx vitest run src/components/bots src/utils/chatInbox.test.ts`. La prueba `tests/ai-bots.spec.ts` de Playwright intercepta sesión, solicitudes y websocket en el servidor de desarrollo. Incluye anchuras de 320 a 1440 px, borrador, configuración de clave, prueba, piloto QR, confirmación del alcance total en Chat API, pausa, toma de control y reanudación por conversación, reintento y conflicto de versión.
- La validación automatizada no certifica credenciales ni entregas reales. Antes de un uso público, comprueba con un proyecto y números autorizados que un piloto recibe una única respuesta, que otros números no reciben ninguna y que al intervenir el equipo se respeta la pausa.
