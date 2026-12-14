# Migración de la producción de Clarín

El stack `clarin` de Portainer tiene un juego de volúmenes de validación y usa
otro juego para el corte productivo. Una restauración de ensayo conserva su
propio volumen y puede examinarse aunque producción siga recibiendo mensajes.
Los informes agregados de cada ejecución quedan en el directorio privado de la
migración de cada VPS. La existencia de un volumen por sí sola no acredita una
restauración verificada.

## Origen, destino y datos que deben conservarse

- Origen: conexión SSH `vps`, aplicación en `/root/proyect/clarin`.
- Destino: conexión SSH `vps_kvm2`, fuentes en `/root/deploy/clarin/source`,
  servicios del stack `clarin` administrados por Portainer.
- El diagnóstico de lectura identificó PostgreSQL **16.11**, base de unos
  **930 MB**, codificación `UTF8`, collation `en_US.utf8` y extensiones
  `plpgsql` y `pg_trgm`.
- El inventario de noviembre de 2026 identificó dos buckets de Clarín,
  `clarin-media` y `clarin-media-private`, con **10.912 objetos y 12.376.426.261
  bytes** en total. Hay un tercer bucket de respaldos en ese servidor. Contrastar
  sus referencias con `deploy/migration/media_references.sql` antes del corte.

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

## Herramientas utilizadas en los dos VPS

- `runtime.py` prepara los ocho ambientes de servicio en el directorio privado
  `/etc/clarin/validation/production` del destino. `private_relay.py` transmite
  su entrada por SSH binario. Conserva las credenciales de infraestructura del
  destino y lleva la configuración funcional de la instalación anterior.
- `postgres_rehearsal.py` comparte una instantánea entre `pg_dump` y el inventario
  SQL. `postgres_relay.py` verifica la transferencia y `restore` compara el
  inventario detallado en un clúster sin red. `final-snapshot` y
  `restore-candidate` reservan el volumen que después abrirá Portainer.
- `media_stage.sh` inicia MinIO en una red interna con su volumen exclusivo.
  `media_relay.py` copia a través de SSH, conserva los metadatos y compara la
  lectura en destino con SHA-256. En el corte, repetir `--final` y al terminar
  `--final --inventory-only` hasta verificar que el inventario final tenga cero
  objetos pendientes y cero sobrantes. Detener el servidor de ensayo antes de
  entregar ese volumen a Portainer.
- `redis_snapshot.py` comprueba el RDB, inicializa el AOF y prueba un segundo
  arranque desde ese AOF. Para el corte usa la opción `--final` después de
  detener los productores. Las expiraciones del origen siguen transcurriendo
  mientras los archivos se trasladan.
- `migrate_aux.py` verifica por digest las imágenes de Eros y del firmante e
  instala los artefactos offline. El propietario autoriza una sesión nueva de
  Codex en el volumen exclusivo `clarin_migration_codex_home`.
- `maintenance.py` publica una respuesta HTTP 503 durante el corte. El acceso
  del operador puede conservarse con una excepción para su IP pública exacta.
  Verificar desde otra conexión que las rutas normales están en mantenimiento.
  Ejecutar `source_services.py inspect` en el origen y comprobar que las
  campañas en ejecución o programadas para esta ventana han terminado. Usar
  `source_services.py stop` y `verify-stopped` para guardar el estado inicial y
  detener los cinco servicios con `docker stop`. Mantener PostgreSQL,
  Redis y MinIO disponibles para las copias finales, con la entrada de
  escrituras de clientes y trabajos externos cerrada.
- `portainer_api.py deploy --production` aplica el Compose con los volúmenes
  finales de PostgreSQL, Redis y MinIO. `file-check --production` contrasta
  el contenido del panel con el Compose local. Validar en el dominio principal
  el acceso, los adjuntos históricos a través del CRM y la continuidad de los
  dispositivos y campañas antes de retirar el mantenimiento. Para este corte
  se acordó completar después el DNS del dominio de medios y la autorización de Eros.

El ensayo del 30 de noviembre verificó 301 tablas, 225 distribuciones por
cuenta, las relaciones y el administrador. El respaldo en formato personalizado
ocupó 346.470.190 bytes y su copia comprimida con zstd ocupó 53.155.960 bytes.
La medición con tráfico concurrente arroja unos 9–10 minutos para PostgreSQL.
El diferencial final de objetos, el RDB, el arranque y las pruebas se suman a
esa ventana. El inventario del ensayo encontró las 3.957 claves de archivo
activas en MinIO con sus tamaños correctos. La copia final debe repetir el
cruce con los datos vigentes del corte.

`postgres_rehearsal.py check-live` usa el identificador del respaldo final
para comparar el historial de campañas
y destinatarios antes y después del arranque. Confirmar también la reconexión
de las sesiones de WhatsApp que estaban activas al detener el origen.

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
5. Medir pasivamente la CPU en ambos servidores mediante deltas de `/proc/stat`
   en ventanas consecutivas de un segundo monotónico. Seguir la [política de
   recursos](OPERATIONS.md#5-medición-del-vps-y-cierre) durante la exportación,
   transferencia, restauración y verificación. Preservar los límites de memoria
   y los de los servicios compartidos. Aplicar restricciones de CPU solo si el
   usuario las solicita expresamente para esta tarea y retirarlas al cerrarla.

Identificar la conexión de migración con un `application_name` propio y
registrar su PID para poder cancelar exclusivamente su consulta.

## 2. Respaldo lógico consistente de PostgreSQL

Usar un cliente `pg_dump` de PostgreSQL 16 y el formato personalizado.
Conservar la compresión desactivada en esta receta. La conexión se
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
- El emparejamiento de WhatsApp reside en PostgreSQL. El volumen de sesiones
  de archivos estaba vacío en el origen. Conservar el material del firmante
  offline con sus permisos originales y verificar su identidad pública. El
  propietario autentica el puente de Codex en un volumen nuevo del destino.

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
5. Verificar API, WebSocket, MinIO, CORS y OAuth en los dominios canónicos.
   El dominio principal y el frontend ya utilizan `clarin.naperu.cloud`.
   Comprobar que `/api/version` y el manifiesto del frontend siguen mostrando
   la misma versión. Validar el certificado público de `media.clarin.naperu.cloud`.
   Mantener `ENV=production` y `LOGIN_TURNSTILE_REQUIRED=true`. Verificar la
   carga del widget, el rechazo de un login sin token y el acceso de una persona.
6. Arrancar el destino una vez que el origen esté detenido. Validar migraciones,
   salud, versión, login, permisos por cuenta, dashboard real en navegador,
   referencias/lectura de archivos, WebSocket y ausencia de duplicación de
   automatizaciones. Activar cada proveedor/dispositivo de manera controlada.
7. Retirar la página de mantenimiento en el VPS nuevo y repetir las comprobaciones. Registrar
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

Al terminar, fallar o cancelar, detener únicamente los procesos de migración,
restaurar los ajustes temporales, apagar sus monitores y registrar media y
pico de CPU, intervalo, huecos, `steal`, `iowait`, espacio utilizado y validaciones
realmente ejecutadas. Este documento no acredita que esas operaciones se hayan
realizado.

## 7. Registro histórico del primer arranque en Portainer

> Las instrucciones de esta sección documentan el corte inicial. Sus cuotas,
> pausas y cambios de reinicio están fuera del procedimiento vigente. Para
> tareas nuevas sigue [OPERATIONS.md](OPERATIONS.md).

<details>
<summary>Consultar los controles de la migración histórica</summary>

En `vps_kvm2`, el guard de migración debe estar tomando muestras de todo el
servidor. Desde `/root/deploy/clarin/migrate-20261130`, ejecutar lo siguiente
antes del primer despliegue productivo.

```sh
python3 startup_guard.py arm
python3 startup_guard.py ready
```

Portainer verifica el permiso de arranque antes del despliegue. Los ocho
contenedores de producción comparten `clarinvalidation-production.slice`.
El controlador conserva la política de reinicio de cada contenedor y desactiva
sus reinicios automáticos hasta la entrega. Mantener el controlador como único
responsable de los límites y las políticas de reinicio durante esta ventana.
El límite inicial es 20 % de un núcleo, equivalente al 10 % del VPS de dos
vCPU. Al 55 % de CPU agregada del servidor se congela el grupo. Después de
60 segundos continuos por debajo del 40 %, la pausa se levanta con la mitad
del presupuesto. Al alcanzar el 60 % o caducar una medición, el grupo queda
congelado y se detienen los procesos ya protegidos. Los contenedores recién
creados permanecen congelados mientras Docker confirma su política.
La puerta permanece cerrada hasta que se reconcilie el intento anterior.

```sh
python3 startup_guard.py status
python3 startup_guard.py resume
python3 startup_guard.py ready
```

Usar `resume` después de la ventana de enfriamiento y de retirar cualquier
creación pendiente en Portainer. El reinicio del despliegue es explícito.
Si terminó el vigilante, usar `rearm` para recuperarlo con el grupo detenido.
Si el VPS se reinició durante el corte, el permiso temporal de arranque caduca.
Para recuperarlo, preservar los volúmenes, retirar en Portainer los contenedores
del intento interrumpido, restaurar primero el monitor de CPU del VPS y usar
`recover-boot`.

Cuando el vigilante anuncie `budget_api=1`, se puede solicitar un ajuste con
`python3 startup_guard.py --budget 15 budget`. Cada incremento requiere un
minuto continuo por debajo del 40 %, puede sumar como máximo veinte puntos de
un núcleo y respeta un techo de 0,30 vCPU o la cuota preexistente si fuera menor.
El monitor verifica el margen agregado del VPS y comprueba que los contenedores
pertenezcan al slice, que sus reinicios estén protegidos y que el límite se
haya aplicado en el kernel antes de confirmar el cambio.

Después de verificar los ocho servicios, ejecutar
`python3 startup_guard.py release`. El comando coteja sus cgroups y restaura
los límites originales.
Para cancelar un intento retirado, usar `cancel` con el slice vacío. El estado
y las transiciones del vigilante están en `/run/clarin-startup-guard-production`.

</details>
