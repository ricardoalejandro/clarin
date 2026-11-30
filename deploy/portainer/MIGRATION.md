# Migración posterior de la producción de Clarín

**Estado: procedimiento preparado, no ejecutado.** La primera puesta en marcha
de Portainer usa una base nueva y vacía. En esa etapa no se crea un respaldo de
producción, no se restauran datos y no se trasladan sesiones de WhatsApp.
La ejecución de este documento corresponde a una solicitud posterior explícita.

## Origen, destino y datos que deben conservarse

- Origen: conexión SSH `vps`, aplicación en `/root/proyect/clarin`.
- Destino: conexión SSH `vps_kvm2`, fuentes en `/root/deploy/clarin/source`,
  servicios del stack `clarin` administrados por Portainer.
- El diagnóstico de lectura identificó PostgreSQL **16.11**, base de unos
  **930 MB**, codificación `UTF8`, collation `en_US.utf8` y extensiones
  `plpgsql` y `pg_trgm`.
- Los objetos MinIO están separados de PostgreSQL y ocupaban aproximadamente
  **14,4 GB**. Estas medidas deben actualizarse antes de planificar la ventana.

La unidad de migración comprende la base, los objetos referenciados y las claves
necesarias para descifrarlos. Deben conservarse UUID, relaciones, `account_id`,
usuarios, contactos, leads, chats, mensajes, inventarios de archivos y claves de
objetos. `Contact` sigue siendo la entidad padre; leads y chats no se fusionan.
No se regeneran identificadores ni se corrigen datos automáticamente durante
una restauración.

Los archivos, manifiestos de objetos, listas de restauración y configuración
privada se guardan fuera de Git, en directorios `0700` y archivos `0600`.
Los informes contienen conteos, tamaños y hashes, no filas personales, claves,
tokens, sesiones, URLs firmadas ni contenido de `.env`.

## 1. Preparación y controles de recursos

1. Confirmar los hosts y rutas; revisar cambios existentes y el estado de los
   servicios. Comprobar que el destino elegido no contiene trabajo nuevo que
   deba conservarse antes de sustituirlo.
2. Actualizar tamaños de base y objetos. Reservar espacio para el dump, una base
   de prueba, los objetos y los archivos temporales, además del margen operativo.
3. Registrar versión PostgreSQL, extensiones, `datcollate`, `datctype`, versión de
   collation, roles, permisos, funciones y triggers. El destino debe usar
   PostgreSQL 16 y una configuración de locale compatible; no cambiar locale ni
   descartar permisos silenciosamente para hacer pasar la importación.
4. Inventariar en privado las claves de cifrado y sus identificadores/versiones,
   incluidas las claves del vault, tokens cifrados de proveedores y claves
   derivadas de otros secretos. No rotar JWT u otros secretos hasta comprobar si
   también participan en el cifrado de datos existentes. Las contraseñas propias
   de PostgreSQL/Redis/MinIO del destino no necesitan ser las del origen.
5. Medir CPU en ambos servidores mediante deltas de `/proc/stat`, con reloj
   monotónico y muestras válidas al menos cada segundo. Pausar trabajo intensivo
   al 55 %, detenerlo al 60 % o al perder medición, y reanudar con menor
   presupuesto tras un minuto continuo por debajo del 40 %.

Los límites deben cubrir los procesos reales de exportación, restauración,
transferencia, verificación y descompresión, incluidos los que ejecuta Docker.
Limitar solo SSH o el cliente Docker no limita el trabajo del servidor de base
de datos. Identificar la conexión de migración mediante un `application_name`
propio y registrar su PID para cancelar exclusivamente su consulta si el monitor
lo exige. Los cambios en servicios compartidos requieren autorización explícita.

## 2. Respaldo lógico consistente de PostgreSQL

Usar un cliente `pg_dump` de PostgreSQL 16 y el formato personalizado. Ejecutar
un solo trabajo y desactivar la compresión para reducir CPU. La conexión se
configura mediante el mecanismo privado de credenciales; no incluir una URL con
contraseña en argumentos, ejemplos, logs o informes.

La forma del comando, para la etapa futura, es:

```bash
pg_dump --format=custom --compress=0 --file=/ruta/privada/clarin.dump
sha256sum /ruta/privada/clarin.dump > /ruta/privada/clarin.dump.sha256
pg_restore --list /ruta/privada/clarin.dump > /ruta/privada/clarin.restore.list
```

Preparar los permisos privados antes de ejecutarlo. La salida de `pg_restore
--list` permanece en el archivo privado; no debe volcarse a la conversación.
Comprobar que el dump terminó con código cero, tiene tamaño razonable, puede
leerse completo y contiene esquema, datos, secuencias y objetos esperados.
Conservar su hash en un manifiesto. Transferir por SSH y verificar el mismo
SHA-256 en el destino antes de restaurar.

`pg_dump` proporciona una instantánea consistente de la base, pero no captura
los cambios posteriores ni sincroniza automáticamente MinIO. Un dump inicial
sirve para ensayar; el corte final necesita una instantánea y una copia de
objetos coordinadas con las escrituras detenidas.

## 3. Restauración de prueba aislada

1. Crear una base de prueba nueva con nombre inequívoco, distinta de la base que
   utiliza el backend. Usar `template0`, `UTF8` y locale compatible. Reproducir
   los roles necesarios con un mapeo explícito de propietarios y permisos.
2. Restaurar con `pg_restore --exit-on-error --jobs=1` contra esa base de prueba.
   No usar `--clean`, `DROP DATABASE` ni un destino ambiguo. La selección de
   propietario/permisos debe respetar el inventario del origen; no ignorarlos
   para ocultar errores.
3. Verificar extensiones y versiones, particularmente `pg_trgm`. Comparar tablas,
   índices, funciones, secuencias, constraints y triggers, incluidos los estados
   de validación y habilitación registrados en el origen.
4. Comparar conteos agregados por tabla y por cuenta, incluidos usuarios,
   contactos, leads, chats, mensajes, dispositivos, `media_assets` y
   `storage_objects`. Comparar UUID y referencias de forma privada sin modificar
   relaciones ni regenerar IDs. Comprobar que las secuencias restauradas no
   produzcan colisiones.
5. Comprobar claves foráneas y referencias entre cuentas, y buscar huérfanos por
   consultas de conteo. Verificar que no existan constraints sin validar o
   triggers inesperadamente deshabilitados respecto del origen.
6. Si cambia la versión de collation, resolver y probar el ordenamiento y los
   índices antes de continuar; no aceptar únicamente que la restauración termine.

No arrancar el backend normal contra esta base de prueba: su inicialización
ejecuta migraciones y puede reconectar dispositivos o iniciar procesos
automáticos. `EROS_ENABLED=false` no constituye un modo global de aislamiento.
Las primeras comprobaciones de la restauración se realizan mediante SQL. Un
ensayo de aplicación con datos restaurados requiere aislamiento de salida y de
automatizaciones preparado antes del primer arranque.

## 4. Inventario y traslado de MinIO y claves

- Crear un manifiesto privado de buckets, claves, versiones aplicables, tamaños,
  metadatos y hashes verificables. Resumir públicamente solo cantidades y bytes.
- Conservar exactamente los nombres de bucket, claves y prefijos por cuenta que
  utiliza la base. Los IDs de objetos y sus referencias no se renombran durante
  la copia. Registrar también políticas, CORS, lifecycle y metadatos requeridos.
- Copiar mediante las APIs S3/MinIO hacia un destino de prueba aislado y repetir
  la comprobación de cantidades, tamaños y hashes. El ETag no se toma como hash
  del contenido cuando hay multipart o cifrado; en esos casos comprobar un
  checksum fiable o calcular el hash durante lectura/copia controlada.
- Comparar el inventario con las referencias de PostgreSQL, incluyendo archivos
  de chats, avatares, campañas, documentos y vistas previas. No borrar candidatos
  porque su nombre parezca antiguo: preservar referencias y aislamiento por
  `account_id`.
- Trasladar en privado las claves de cifrado necesarias con sus identificadores
  originales y probar una muestra autorizada de descifrado/lectura. No sustituir
  claves de datos por las claves nuevas de la instalación vacía.
- Las sesiones WhatsApp, claves del firmante offline y autenticación de Codex se
  inventarían por separado si la migración posterior las incluye. No se copian
  implícitamente por contenerse junto a la configuración de la aplicación.

No aplicar sincronizaciones con borrado global ni sobrescribir objetos nuevos
del destino sin comprobar antes qué contienen y qué referencias los protegen.
Una restauración de PostgreSQL por sí sola no traslada los adjuntos.

## 5. Corte final y validación

1. Elegir la ventana y registrar un punto de reversión. Mantener el origen
   disponible y sus datos intactos durante el ensayo y el corte.
2. Detener las escrituras y procesos automáticos del origen: backend, workers,
   campañas, integraciones y dispositivos deben quedar coordinados. Detener un
   proceso no implica cerrar o revocar la sesión de WhatsApp. Nunca mantener dos
   instancias reconectando el mismo dispositivo o consumiendo la misma cola.
3. Con las escrituras detenidas, generar el dump final consistente y completar
   el diferencial final de objetos. Verificar hashes y manifiestos en destino.
4. Restaurar la base final solo después de confirmar el destino y resolver qué
   ocurre con cualquier dato creado durante la validación. Conservar el respaldo
   verificado y las claves fuera de los directorios de compilación/limpieza.
5. Configurar los dominios productivos y volver a compilar el frontend con sus
   URLs productivas, pues estas se incorporan durante el build. Revisar API,
   WebSocket, MinIO, CORS, OAuth y webhooks antes de cambiar tráfico.
   Retirar `LOGIN_TURNSTILE_REQUIRED=false`, usado exclusivamente en la base
   vacía de preview, y configurar Turnstile para el dominio definitivo antes de
   habilitar acceso a datos reales. Mantener `ENV=production`; comprobar que la
   configuración pública exige el desafío, que sin token el login falla y que
   un acceso legítimo con desafío válido funciona.
6. Arrancar el destino una vez que el origen esté detenido. Validar migraciones,
   salud, versión, login, permisos por cuenta, dashboard real en navegador,
   referencias/lectura de archivos, WebSocket y ausencia de duplicación de
   automatizaciones. Activar cada proveedor/dispositivo de manera controlada.
7. Cambiar dominios/tráfico al destino y repetir las comprobaciones. Registrar
   errores, colas y resultados agregados sin publicar datos personales.

## 6. Reversión y cierre

Si falla la validación antes de aceptar nuevas escrituras, detener el destino y
devolver tráfico y procesos al origen conservado. Si el destino ya aceptó
escrituras, primero detenerlas y reconciliar/exportar esos cambios; un cambio de
DNS hacia una copia antigua perdería información y no es una reversión válida.

No borrar la base ni los objetos del VPS antiguo hasta que se acuerden la
aceptación y el periodo de conservación. Mantener al menos un respaldo final
comprobado con sus hashes y claves necesarias. Los volúmenes de datos, dumps y
manifiestos de la migración quedan excluidos de cualquier limpieza de cachés o
imágenes de compilación.

Al terminar o cancelar, detener únicamente los procesos de migración, restaurar
los límites temporales, apagar sus monitores y registrar media/pico de CPU,
intervalo, cruces de umbral, `steal`, `iowait`, espacio utilizado y validaciones
realmente ejecutadas. Este documento no acredita que esas operaciones se hayan
realizado.
