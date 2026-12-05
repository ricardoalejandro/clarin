# Corrección de la purga de cuentas

La entrega se verificó en producción el 5 de diciembre de 2026. El backend
conserva la fila de control de medios hasta el borrado final de la cuenta.
Los conflictos temporales producen un aviso de reintento en español.

| Identidad | Valor |
|---|---|
| Revisión de la aplicación | `f13667e8f5d2de2e0f1d4a18c1b09aa403d0bf7d` |
| Revisión de las operaciones probadas | `30bdc8bee66f14258fd350d756921a6d7786679f` |
| Imagen | `clarin-release/backend:mcp-5ea22e3c0a3b` |
| Manifiesto OCI | `sha256:2c6974dff370f8a4d219c033392f48aa1f9f1a712939498cb2b6b3716baa1013` |
| SHA-256 del binario | `6f9675e1cfa48e634e13ff1f4f828bfb1c4b3e2d8719277364623fdd655279fd` |
| SHA-256 de la proyección de fuentes | `5ea22e3c0a3bfcd1fd790ed1524fd62f988c865aad6e8f92f632afe8e5163ddb` |
| Versión pública de API e interfaz | `2026.12.04-mcp-trust1` |

La versión pública se conserva para mantener la compatibilidad con la interfaz
existente. La revisión y las huellas anteriores identifican esta actualización.

La regresión con PostgreSQL 16 reprodujo el error `40001` con el código anterior
y pasó con el parche, usando cuentas ficticias y comprobando el aislamiento.
Pasó la suite completa del backend en 24 paquetes, las pruebas nativas con
CGO y musl, 70 pruebas de configuración y migración y los 13 selftests del
sincronizador. Las pruebas posteriores del builder y del sincronizador se
ejecutaron en Ubuntu 24.04 mediante WSL.

El backend y el descargador MCP ejecutan la misma imagen y el mismo binario.
Se comprobaron los nueve servicios del proyecto, las sondas de salud,
PostgreSQL, Redis, OAuth y el rechazo HTTP 401 del MCP sin autorización.
Los siete servicios hermanos conservaron sus contenedores. PostgreSQL mantuvo
su contenedor y el límite de 1 GiB. Las cuotas temporales de los motores y el
control del arranque quedaron restaurados.

La compilación usó `GODEBUG=disablethp=1` para reducir la compactación de memoria
observada en el kernel. La configuración se limita a la etapa builder. Durante
una observación de 20 segundos con ese ajuste, los procesos de compactación y
swap registraron 0 % de CPU y el host promedió 21 %, con pico de 29,5 %.

Los recibos privados y el estado anterior para reversión están en
`/root/deploy/clarin/releases/account-purge-fix-1204`. El procedimiento habitual
está en [la guía de operación productiva](../OPERATIONS.md). La corrección y las fuentes de
operación se revisan en los PR [45](https://github.com/ricardoalejandro/clarin/pull/45)
y [46](https://github.com/ricardoalejandro/clarin/pull/46).
