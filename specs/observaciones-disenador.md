# Observaciones y configuración de agentes

Alcance aprobado tras el PR 85 para todas las cuentas. El historial necesita más espacio para trabajar. En el diseñador, una propuesta que excede el espacio disponible debe poder corregirse sin reconstruir la consulta. La voz y la presentación de la respuesta se comprueban por separado.

Conservar el historial integrado de Contactos, permisos, cuotas, memoria, agenda, modos de atención y publicación vigente. No habilitar Sugerencia en Chat API. No ampliar la paginación académica ni alterar formularios ajenos. Usar datos ficticios, transporte simulado y cuentas aisladas. Una respuesta de prueba no autoriza activar un agente ni enviar mensajes.

## O1 · Historial

- O1.01 Abrir maximizado desde Leads, Eventos, Programas y Asistencia, incluso al cargar, sin resultados y con error. Revisar 320 a 1440 px, giro, teclado, zoom de 80 a 150 %, barra lateral y Eros.
- O1.02 Recorrer 201 notas en Leads y Eventos sin huecos ni duplicados. Descartar cargas tardías al cambiar el origen. Respetar el conjunto devuelto por Programas.
- O1.03 Mantener separadas dos matrículas de la misma persona y restaurar foco y posición en cada origen.
- O1.04 Continuar el borrador protegido de Asistencia o descartarlo expresamente. Ante error, conservar el texto. Al reabrir, ocupar todo el área útil.
- O1.05 Compartir una sola nota entre oportunidades del mismo contacto verificado. Mantener aislados registros sin vínculo y cuentas distintas. Respetar consulta, gestión y solo añadir.
- O1.06 Preservar tamaño de notas individuales, confirmaciones y ficha anterior. Cerrar primero la capa superior.

## A1 · Motor de configuración

- A1.01 Comenzar en Astra bajo en una edición nueva de cualquier agente. Conservar el modelo de atención.
- A1.02 Mantener la elección manual durante consultas sucesivas, al borrar el chat y al volver de probar. Reiniciar en bajo al cambiar de agente, cuenta o revisión.
- A1.03 Ante falta de acceso o esfuerzo no permitido, conservar el texto y esperar la decisión del operador. Evitar sustituciones o reenvíos automáticos.
- A1.04 Admitir una consulta normal con dos disponibles. Exigir tres para iniciar una revisión profunda explícita. Verificar el motor en ambas revisiones y en la síntesis.
- A1.05 Resolver la omisión en bajo y respetar máximo explícito. Rechazar selecciones parciales o inválidas antes de reservar.

## D1 · Recuperación

- D1.01 Distinguir rechazo, cancelación confirmada, descarte tras terminar e incertidumbre. Avisar de un posible consumo si corresponde.
- D1.02 Mantener texto, capturas locales, última propuesta válida y casillas en la sesión autorizada. Abrir la fila por identidad o la lista si aún no existe. Bloquear propuestas obsoletas.
- D1.03 Comunicar solo causas verificadas. Ante causa desconocida mostrar un aviso neutro y referencia cuando exista. No aplicar, publicar ni enviar al fallar.
- D1.04 Recuperar el mismo intento tras perder la respuesta inicial. Evitar generar dos veces por clic, demora o interrupción. No mostrar una síntesis fallida como propuesta parcial.
- D1.05 Distinguir un fallo con HTTP 200 de una propuesta rechazada al validarla en pantalla. Ocultar contenido al perder autorización.

## D2 · Capacidad del perfil

Usar 970 caracteres de personalidad, 11 instrucciones de 5303 caracteres en conjunto y 20 ejemplos de 7373 caracteres en conjunto. Incluir filas pausadas.

- D2.01 Permitir consultas sobre otros campos y explicar por qué no cabe el ejemplo 21.
- D2.02 Editar el ejemplo 7 conservando orden, identificadores y otros 19 ejemplos.
- D2.03 Aceptar 995 caracteres y cinco emojis simples. Detectar el sexto y comprobar por separado 8000 y 8001 en el total.
- D2.04 Un cambio de estilo conserva condiciones, campos de solicitud, agenda y modelo de atención.
- D2.05 Admitir una explicación sin cambios. Respetar las filas pausadas. Validar de nuevo la selección completa, dependencias y descartes antes de aplicar al borrador.

## F1 · Lectura y edición

- F1.01 Comparar el mismo cuerpo y pie de imagen en Chats, Prueba privada y Sugerencia. Verificar énfasis y emojis.
- F1.02 Probar asterisco abierto, enlace con guion bajo, lista larga, citas, código, saltos, bandera y emoji compuesto en móvil y escritorio.
- F1.03 Editar la cadena original. Cancelar recupera el texto. Aprobar transmite lo revisado. Una sugerencia vencida no ejecuta acciones.
- F1.04 Copiar el cuerpo, una palabra y una línea con emoji. Conservar los marcadores de segmentos completos y excluir los controles.

## F2 · Voz y efectos

- F2.01 Presentarse y responder al inicio. Mantener el trato sin repetir saludos ni datos.
- F2.02 Separar dos solicitudes, corregir solo la fecha de la persona indicada y continuar atendiendo.
- F2.03 Diferenciar pendiente, fallo de guardado y revisión. Solo una [reserva local autorizada y guardada](reservas-agente.md) permite confirmar la reserva.
- F2.04 Respetar sobriedad y peticiones sin emojis. Mantener la voz propia de otros perfiles.
- F2.05 Mantener el texto aprobado y ejecutar cada efecto una sola vez. Diferenciar fallo previo de imagen de entrega incierta.
- F2.06 Evitar duplicar el gesto inicial y conservar los posteriores. Priorizar adjunto, fecha y pregunta sobre adornos.
- F2.07 Preservar los textos de pase. Exigir aceptación de una oferta vigente. Invalidar operaciones obsoletas tras un turno nuevo, caducidad o intervención humana.

## Evidencia

Consultar [Observaciones](../docs/reglas/observaciones.md) y [Agentes](../docs/reglas/agentes-ia.md). Los casos de capacidad y transporte están en designer_feedback_test.go, los de voz en intake_test.go y los de trabajos en ai_bot_design_test.go. Complementar las pruebas de componentes y PostgreSQL con comprobaciones visuales. Los tiempos reales de proveedor requieren medición aparte.
