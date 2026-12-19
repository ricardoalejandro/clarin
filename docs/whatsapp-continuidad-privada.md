# Recuperación de una conversación privada de WhatsApp Web

Cada línea conserva su propia conversación con el mismo contacto. Al volver a vincular una línea con un QR, Clarín reconoce al titular por la identidad autenticada en la cuenta. Un número por sí solo resulta insuficiente para recuperar un titular retirado. Quien reutilice el teléfono con otro identificador de WhatsApp (LID) no recibe su historial.

## Cuándo se comprueba el historial

Clarín revisa los privados incluidos en una transferencia inicial, reciente o completa que terminó sin errores. También revisa el chat vigente al terminar una sincronización manual. Para comprobar una conversación existente, seleccionar la línea correcta, verificar el destinatario y solicitar el historial desde esa conversación. El teléfono principal puede devolver solo parte de los mensajes. Cada petición consulta páginas anteriores al ancla conocida. Una respuesta vacía no acredita que se haya recuperado todo.

La revisión usa una sola cuenta, sesión y línea activa por operación. Para vincular la raíz antigua sin dispositivo deben cumplirse todas estas condiciones.

- Coinciden el contacto y la dirección completa del destinatario, o existe una equivalencia entre número y LID que WhatsApp confirmó en la sesión actual. Una ficha del CRM por sí sola no aporta esa prueba.
- Existe una coincidencia de mensaje de WhatsApp en ambas historias y un saliente de autoría verificada. Se contrastan dirección, fecha, autor, tipo, contenido y referencias disponibles.
- Todas las filas del historial que se incorpora tienen respaldo. Se aceptan las copias verificadas, el período autenticado de un dispositivo y los salientes de origen conocido con autor compatible. También sirve una cita directa que vincule una entrada a un saliente probado. La proximidad temporal no identifica al destinatario de una entrada.
- La revisión descarta direcciones contradictorias, mensajes compartidos con otra línea del mismo destino, períodos incompatibles y varias raíces candidatas. Si quedan dudas, la historia se mantiene separada para consulta.

El chat vigente mantiene la capacidad de envío. Los mensajes y chats originales conservan sus identificadores y su dispositivo de origen. Un alias permite consultar una sola vez cada copia comprobada. Las restricciones de privacidad de las réplicas se combinan de forma conservadora. La lectura explícita se aplica a las copias. La vinculación no crea mensajes, contactos ni oportunidades. Tampoco inicia envíos o automatizaciones. Se reutiliza el esquema existente, sin migración ni reparación global al arrancar.

## Diagnóstico de solo lectura

Desde la raíz del repositorio, en un entorno autorizado con conexión de PostgreSQL configurada de forma privada, asignar a `ACCOUNT_ID`, `DEVICE_ID` y `ROOT_ID` los UUID de la cuenta verificada, la línea conectada y su chat operativo. El siguiente comando utiliza la misma consulta que la aplicación. El resultado contiene identificadores internos y conteos. Mantenerlo privado.

```bash
{
  echo 'BEGIN READ ONLY;'
  echo "SET LOCAL statement_timeout='15s';"
  echo 'PREPARE review_private(uuid,uuid,uuid) AS'
  sed -n '/^const privateHistoryReviewSQL = /,/^`$/ { /^const /d; /^`$/d; p; }' backend/internal/repository/private_history_recovery.go
  echo ';'
  echo "EXECUTE review_private(:'account', :'device', :'root');"
  echo "SELECT id,binding_revision FROM chats WHERE account_id=:'account' AND (id=:'root' OR canonical_chat_id=:'root');"
  echo 'ROLLBACK;'
} | psql -X -v ON_ERROR_STOP=1 -v account="$ACCOUNT_ID" -v device="$DEVICE_ID" -v root="$ROOT_ID"
```

|Resultado|Interpretación|
|---|---|
|Sin filas|No existe una pareja elegible en la cuenta y sesión seleccionadas. Comprobar el estado, la recepción y el vínculo del dispositivo.|
|`verified`|La próxima revisión puede vincular esta historia. La aplicación repite la comprobación bajo bloqueo antes de escribir.|
|`linked`|La historia ya es un alias de la conversación operativa.|
|`insufficient` o `empty`|Falta evidencia o la historia está vacía.|
|`conflict` o `ambiguous`|Hay discrepancias, varias candidatas o una separación establecida por revisión. Mantenerlas separadas.|

## Separación controlada

Requiere autorización de mantenimiento para esa cuenta y pareja concretas. Usar la raíz, el historial y las dos revisiones del diagnóstico. En una ventana sin tráfico de la línea, preparar la consulta `privateHistoryUnlinkSQL` de `backend/internal/repository/private_history_recovery_integration_test.go` en una transacción explícita con cinco parámetros de tipo `uuid,uuid,uuid,bigint,bigint` en este orden.

1. Cuenta.
2. Chat operativo.
3. Chat histórico.
4. Revisión actual del chat operativo.
5. Revisión actual del chat histórico.

Ensayar primero con `ROLLBACK`. Si las revisiones cambiaron o el par dejó de coincidir, el resultado devolverá cero chats y debe repetirse el diagnóstico. El resultado esperado es dos chats y tantas réplicas como duplicados vinculados. La confirmación de una separación autorizada debe realizarse en una nueva transacción comprobando los mismos resultados antes de `COMMIT`. Invalidar las cachés de chats y mensajes de la cuenta y volver a abrir la bandeja. La raíz antigua queda sin emisor y bloqueada para nuevas vinculaciones automáticas. La separación conserva los mensajes, las lecturas y ediciones posteriores y todas las restricciones de privacidad, incluidas las revocaciones.

## Verificación aislada

En `backend`, configurar `INTEGRITY_TEST_DATABASE_URL` únicamente para una base desechable llamada `program_survey_integrity_test`. Las pruebas crean cuentas y conversaciones sintéticas.

```bash
go test -mod=readonly -p 1 ./internal/repository ./internal/whatsapp -run '^Test(PrivateHistoryRecovery|PrivateWebChatLines|WhatsAppGroupContinuity|PrivateHistoricalCopy|HistoryNotificationMatchesPendingPage|HistoryPartialCommitAndContinuation)' -count=1 -v
```
