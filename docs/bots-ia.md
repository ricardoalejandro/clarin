# Atención de eventos con IA en Clarín

Un bot puede atender varias líneas de **WhatsApp Web**. Cada línea se asigna a un solo bot, incluso si está en pausa. Para empezar, guarda el bot y prueba una conversación sin conectar ninguna línea. **Activar bot** habilita las respuestas reales. Los flujos anteriores siguen disponibles en **Bots → Flujos**.

## Preparar la cuenta

1. En el servidor, genera 32 bytes aleatorios en Base64 con `openssl rand -base64 32`. Guarda el resultado como secreto `BOT_AI_ENCRYPTION_KEY` en el entorno del backend. Usa el mismo valor en todas las instancias y entre reinicios. Si lo pierdes, tendrás que volver a ingresar las claves de OpenAI. El servidor aplica las migraciones al arrancar.
2. Como administrador de la cuenta, entra en **Configuración → IA de Bots** o en **Bots → Conectar IA**. Introduce la clave de API de OpenAI, selecciona el modelo y el límite mensual y pulsa **Verificar y conectar**. La clave se cifra en el servidor y es independiente de Eros. El modelo se comparte entre los bots de la cuenta.
3. Para administrar y probar bots hace falta acceso a **Bots**, **Eventos** y **Chats**. Para editar la ficha pública se requieren **Eventos** y **Bots**. Antes de activar, revisa qué datos compartirá tu organización con el proveedor de IA.

## Crear el primer bot

1. En **Perfil**, define el nombre, tono, instrucciones y los temas adicionales que puede atender. En **Personalidad y memoria**, elige avatar, extensión y uso de emojis. Mantén desactivada la consulta de asistencias anteriores si la línea no debe responder sobre ellas.
2. En **Biblioteca**, redacta un artículo o importa un archivo `.txt` en UTF-8 de hasta 12 000 caracteres. Vincúlalo a los bots que pueden usarlo. Admite hasta 100 artículos por cuenta y 50 por bot. Incluye solo datos que se puedan compartir con los contactos. Modificar un artículo cambia su contenido para todos los bots vinculados, descarta el contexto anterior y cancela los seguimientos y confirmaciones pendientes de esos bots.
3. En **Eventos**, abre la configuración del evento y su **Ficha del bot**. Mantén **Solo el equipo** para un evento interno. Para compartirlo, elige **Informar** o **Informar e inscribir**. Añade descripción, precio, lugar, requisitos y preguntas frecuentes. El afiche usa un enlace HTTPS público sin parámetros. El bot responde por texto y puede compartir el enlace.
4. Usa las fechas de **Datos** o configura una agenda pública con zona horaria y cupos. Elige **Una fecha** o **Intervalo continuo** para una actividad. Para los días 5 y 12, usa **Turnos a elegir** si cada persona elige uno o **Serie de sesiones** si la inscripción cubre ambos. Guarda la ficha y activa el evento.
5. En **Bots → Eventos**, vincula hasta 50 eventos. Solo se ofrecen fichas habilitadas de eventos activos y vigentes. Marca **También inscribir con confirmación** por separado. El enlace a la ficha abre Eventos en otra pestaña.
6. El seguimiento empieza desactivado. En **Seguimiento**, configura espera, horario, zona y mensaje. Guarda el bot. Para crear una variante, **Duplicar bot** copia su estilo, contexto y permisos sobre eventos, sin líneas asignadas ni seguimiento activo.

## Probar antes de activar

En **Conversación de prueba** o **Probar**, usa datos ficticios. La simulación consulta OpenAI y consume tokens. Parte de una ficha vacía, sin enviar WhatsApp ni modificar contactos, inscripciones o seguimientos. La comprobación de colisiones con contactos existentes se realiza únicamente al atender una conversación real.

| Mensaje de prueba | Resultado esperado |
| --- | --- |
| ¿Qué eventos tienen? | Ofrece los eventos autorizados y omite los internos. |
| Me interesa el taller, lo estoy pensando | Muestra la intención de pasar a Evaluando para ese evento. |
| Quiero inscribirme el día 12 | Solicita en un solo mensaje los datos necesarios que falten. |
| Soy Ana López y tengo 30 años | Si faltan el correo y el celular, solicita ambos juntos. |
| Mi celular es 999 999 999 y mi correo es ana@example.org | Pide una última confirmación con el evento y la fecha. |
| Sí, confirmo | Muestra la acción simulada. |
| Prefiero hablar con alguien | Indica la derivación al equipo. |

Elige una o varias líneas conectadas, guarda y pulsa **Activar bot** cuando el equipo esté listo. El bot atiende mensajes de texto nuevos en chats individuales de WhatsApp Web. Agrupa mensajes consecutivos durante unos segundos. Los grupos, el historial importado, WhatsApp Cloud y las campañas quedan fuera de este flujo.

## Cómo se atiende a cada persona

- El tablero del evento muestra los estados de interés junto al resto de participantes. Una consulta sin confirmar no ocupa una plaza ni incorpora al contacto a la lista de asistentes para campañas. La tarjeta puede mostrar el resumen, la próxima acción y el acceso al chat. El equipo puede tomar el control o revisar la inscripción.
- El bot pide juntos nombre completo, celular, correo electrónico y edad que falten. Usa el teléfono disponible en la ficha si es válido. Nunca infiere un número a partir del identificador de WhatsApp. También puede recoger DNI de ocho dígitos o dirección ofrecidos voluntariamente. Confirma por separado antes de reemplazar datos existentes. Los conflictos de identidad o inscripciones de terceros se derivan al equipo.
- La inscripción requiere una afirmación explícita en ese mismo chat dentro de 30 minutos. Clarín vuelve a comprobar disponibilidad, permisos y cupo. Los registros de participación y los datos de Contactos siguen disponibles aunque se reinicie la memoria del chat.
- Si se habilita, el seguimiento recuerda una inscripción incompleta o atiende la solicitud de un recordatorio. Se coordina por contacto, con un máximo de dos intentos en 72 horas. El segundo requiere solicitud expresa. Una respuesta, una intervención humana o un rechazo cancela el pendiente. El sistema respeta la franja horaria y no envía campañas ni avisos generales del evento.
- **Revisión** reúne chats pausados por atención humana, incidentes, dudas de envío o errores. **Reanudar** espera el próximo mensaje del contacto. Rechazar un evento solo afecta a ese evento. Una baja expresa de los mensajes activa **No contactar** y bloquea la reanudación. El bot no elimina contactos.

## Memoria y consumo

Clarín selecciona fragmentos de los artículos vinculados y hasta cinco fichas detalladas por consulta. Puede mencionar otros títulos habilitados para pedir precisión. El contexto reciente usa un resumen breve y hasta 12 mensajes, con una ventana de hasta 30 días. Los mensajes borrados o editados dejan de utilizarse como historial. Los acuerdos pendientes quedan ligados al chat donde se hicieron.

La consulta opcional de asistencias se limita a la propia persona y a eventos asociados con ficha habilitada, incluidos los finalizados. Busca registros con asistencia efectiva cuando se pregunta por el pasado. No equivale a una lista de eventos disponibles. La información de otros contactos y las notas internas quedan fuera del contexto de la IA.

En **Consumo**, revisa los tokens del mes de la cuenta y de cada bot. El administrador puede ajustar los límites mensuales y el máximo diario por contacto. Los períodos se calculan en UTC. El panel avisa al 50 %, 80 % y 95 %. El importe en USD se estima con tarifas configurables por millón de tokens y el consumo confirmado. La factura del proveedor puede diferir.

Antes de cada consulta se reserva un límite conservador. Una consulta extensa puede bloquearse aunque quede saldo. Tras la respuesta se concilia con el consumo informado. Una llamada de resultado incierto mantiene la reserva para evitar consumos duplicados. El límite de tokens se aplica también a la clasificación de mensajes fuera de tema.

**Pausar bot** detiene la atención en todas sus líneas. Para liberar una línea, pausa el bot, desmárcala y guarda. Guardar cambios en un bot activo cancela las confirmaciones y seguimientos pendientes. Desactivar la conexión de IA pausa todos los bots de la cuenta. Al reconectarla, activa cada bot por separado.
