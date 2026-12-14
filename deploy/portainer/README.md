# Clarín con Portainer, Compose y Traefik

La [política de recursos vigente](OPERATIONS.md#5-medición-del-vps-y-cierre)
establece medición pasiva de CPU cada segundo para todas las tareas de Clarín,
incluida QA. Solo se aplican restricciones de CPU por solicitud expresa del
usuario para una tarea concreta. Al terminar, fallar o cancelar se retiran.
Se mantienen los límites de memoria y los ajustes de servicios compartidos.
Las secciones siguientes conservan el registro de la instalación inicial y sus
herramientas de preparación. Las órdenes históricas que alteran límites de CPU
o servicios compartidos quedan fuera del procedimiento vigente.

Primera puesta en marcha en `vps_kvm2`, con base de datos vacía. El código y los
cambios se mantienen en `C:\proyectos\009.New_clarin\code-clarin`; el VPS recibe
una copia en `/root/deploy/clarin/source` y ejecuta las compilaciones y pruebas.
La producción del VPS antiguo continúa atendiendo a sus usuarios.

La sincronización usa la clasificación de finales de línea del índice Git:
restaura LF para los archivos versionados `i/lf`, preservando las ediciones de
contenido hechas en Windows. Los binarios, los archivos `-text` y los finales
CRLF o mixtos intencionales se conservan byte a byte. Esto mantiene los hashes
del SBOM y las evidencias de licencias sin modificar ni omitir sus controles.
La copia local no se reescribe. Después de cambiar esta regla se requiere una
sincronización completa; `--ops-only` rechaza una copia de aplicación divergente.

## Servicios y panel

- `infra.compose.json`: un Traefik independiente y Portainer CE con volumen propio
  `clarin_portainer_data`. Reutiliza los certificados del Traefik anterior.
- `compose.json`: PostgreSQL, Redis, MinIO, backend, frontend y worker de vistas
  previas. Backend y worker utilizan la misma imagen previamente compilada.
- Eros, integraciones externas y funciones offline permanecen desactivados. El
  puente Codex y el firmante offline no se instalan en esta etapa; sus fuentes
  permanecen en el repositorio para una activación posterior explícita.
- Panel: <https://dokploy.naperu.cloud>, con administrador y contraseña propios.
- Aplicación: <https://clarin.naperu.cloud>. Los enlaces anteriores de
  `clarin-preview-179-236-90-70.sslip.io` redirigen a este dominio conservando
  la ruta y los parámetros. El inicio de sesión se realiza en el dominio canónico.
- Archivos: <https://clarin-media-preview-179-236-90-70.sslip.io>.

La distribución pública histórica de MinIO ya no permite descargar la imagen.
Se trasladó únicamente el artefacto oficial existente del VPS antiguo, sin datos
ni volúmenes, y se verificó su identificador SHA-256 antes y después. MinIO queda
fijado al digest original con `pull_policy: never`; su restauración requiere
cargar ese mismo artefacto, no sustituirlo por una imagen de terceros.
La transferencia se hizo por un stream SSH, sin conservar un archivo OCI/TAR
permanente. Antes de retirar el VPS antiguo se preservará una exportación de la
imagen, su identificador y su checksum fuera de los VPS, por ejemplo en la PC y
fuera de Git. Ese artefacto contiene únicamente la imagen; los datos y volúmenes
se respaldarán por el procedimiento de migración correspondiente.

Traefik publica exclusivamente HTTP/HTTPS y redirige hacia HTTPS. Portainer sirve
HTTP en el puerto 9000 de la red Docker `clarin-proxy`; sus puertos de
administración no se publican en el host. El socket Docker local permite que
Portainer administre este único servidor sin un agente adicional.

El stack de aplicación debe crearse mediante la API de Portainer como Compose
standalone para que el editor y las acciones del panel puedan administrarlo.
La configuración canónica permanece en la PC. Los cambios estructurales hechos
desde el editor del panel deben incorporarse a esa copia antes del siguiente
despliegue. Reinicios y registros pueden consultarse directamente en el panel.

## Configuración privada

Ejecutar como root **en el VPS nuevo**, después de sincronizar las fuentes:

```bash
python3 /root/deploy/clarin/source/deploy/portainer/generate_config.py
```

El generador lee el maestro ya existente
`/root/deploy/clarin/config/validation.env` y conserva su contenido y credenciales.
Resuelve `environment.template.json` en memoria y genera seis archivos por
servicio bajo `/etc/clarin/validation`. Todos quedan con permisos `0600`, dentro
de directorios `0700`. Portainer monta ese directorio con la misma ruta y en
modo lectura para que su proceso Compose encuentre los archivos `env_file`.

También crea, de forma idempotente, el archivo privado
`/etc/clarin/portainer/admin-password`, utilizado únicamente para inicializar al
administrador, y `/root/deploy/clarin/config/portainer-access.txt` para entregar
el acceso inicial de manera privada. Una contraseña cambiada posteriormente
desde Portainer debe actualizarse por el procedimiento operativo adecuado; el
generador nunca rota las credenciales del panel ni de Clarín implícitamente.

El maestro identifica la instancia vacía mediante su URL original de vista
previa. La plantilla fija el dominio canónico del frontend, backend y worker. El
generador falla si falta, si contiene una estructura inválida o si los destinos
privados atraviesan enlaces simbólicos. Sus salidas contienen solo estado y rutas;
las credenciales y archivos de sesión permanecen fuera de Git y de los logs.

El backend exige Turnstile en `clarin.naperu.cloud`. El generador obtiene
`TURNSTILE_SITE_KEY` y `TURNSTILE_SECRET_KEY` del maestro privado, las entrega
solo al backend y fija `LOGIN_TURNSTILE_REQUIRED=true`. Si falta alguna clave,
la generación falla antes de reemplazar los archivos de servicio. El frontend
consulta la configuración al abrir el formulario de acceso.

Tras desplegar, comprobar que la configuración pública exige el widget, que un
intento con datos sintéticos sin token devuelve HTTP 400 por verificación faltante
y que una persona puede entrar desde el dominio canónico. En el modo gestionado
Cloudflare decide si solicita un clic. Las pruebas históricas de login automático
de la instancia vacía dejan de ser aplicables al activar Turnstile. Backend y
worker comparten la misma identidad de administrador inicial.

## Orden de instalación

1. Confirmar host, rutas, cambios locales y servicios actuales. Iniciar la
   medición pasiva de CPU antes de las tareas intensivas.
2. Preparar los archivos privados y copiar certificados/configuración de Traefik
   al directorio neutral `/etc/clarin/traefik`, preservando permisos y contenidos.
3. Arrancar solo Portainer y comprobar el acceso del administrador y la conexión
   al Docker local antes de publicar su router HTTPS.
4. Detener el Traefik anterior y activar el nuevo con los puertos 80/443. Mantener
   los recursos anteriores disponibles para reversión hasta la verificación.
5. Compilar backend y frontend secuencialmente en el constructor controlado del
   VPS. Por cada imagen, exportar un Docker TAR temporal privado en
   `/root/deploy/clarin/build-artifacts` y
   detener BuildKit antes de cargar ese archivo en el Docker que usa Portainer.
   Comprobar la identidad de la imagen cargada y eliminar su TAR únicamente tras
   una importación correcta. Reiniciar el constructor para la siguiente
   compilación. La compilación y la
   importación quedan separadas para reducir su superposición de memoria y CPU.
6. Crear el stack `clarin` desde su API de Compose standalone, usando
   `compose.json` y las imágenes ya construidas; esperar salud real del runtime.
   `portainer_api.py deploy` comprueba antes que las imágenes de backend y
   frontend correspondan a la versión completa del manifiesto sincronizado.
   Si se interrumpe una compilación, retomar el componente pendiente con
   `build --only` para la misma versión. La sincronización conserva el
   identificador al repetir un envío con los mismos archivos de aplicación.
7. Ejecutar las pruebas de acceso, dashboard en navegador, WebSocket, salud,
   versión y escritura/lectura/borrado de un archivo sintético en MinIO.
   La prueba de versión compara el identificador de `/sw.js`, el cuerpo y
   la cabecera de `/api/version` con el manifiesto. Esto detecta imágenes
   compiladas en momentos distintos incluso si tienen el mismo commit.
8. Cuando Portainer y Clarín estén validados, retirar Ghost, su MySQL, Dokploy y
   su PostgreSQL administrativo, junto con los volúmenes que sean exclusivos de
   esas aplicaciones. Preservar los volúmenes de Clarín, Portainer y certificados.

`platform_ops.py` coordina la preparación y sustitución de la plataforma. El script
de configuración de esta carpeta no copia ni modifica certificados/ACME, y las
definiciones Compose contienen únicamente plantillas y referencias a secretos.

## Verificación y recursos

Las pruebas de esta configuración se ejecutan únicamente en el VPS:

```bash
python3 /root/deploy/clarin/source/deploy/portainer/test_configuration.py
docker compose -f /root/deploy/clarin/source/deploy/portainer/infra.compose.json config --quiet
docker compose -f /root/deploy/clarin/source/deploy/portainer/compose.json config --quiet
```

El despliegue conserva los límites de solicitudes de API, MCP, OAuth, offline y
whiteboards, y usa volúmenes nuevos `clarin_validation_*`. Las pruebas Go se
ejecutan con concurrencia uno; la compilación frontend incluye TypeScript y la
compilación productiva. Una respuesta de aceptación de la API de Portainer no
se considera una verificación de salud.

<details>
<summary>Registro histórico de controles de CPU de la instalación inicial</summary>

El monitor calcula el CPU agregado del VPS, separado de `steal`, `iowait` y
`100 - idle`, mediante muestras válidas al menos cada segundo. Pausa las cargas
de la tarea al 55 %, las detiene al 60 % o al perder medición y reduce el
presupuesto tras un minuto continuo por debajo del 40 %. Sus controles deben
abarcar el constructor, los ejecutores, las importaciones y los daemons Docker.
La retirada de cuotas usa el valor vacío de `CPUQuota=` admitido por este host.
La importación mantiene además un límite combinado sobre el padre efectivo de
Docker y containerd, `clarin-provision.slice`. Ese límite conserva su propio
snapshot, separado del de las dos unidades individuales. Por ejemplo,
`daemon_limits.py apply-parent --budget 10` limita ese grupo al 10 % de un núcleo,
equivalente al 5 % del total de este VPS de dos vCPU. Los procesos de kernel que
trabajan fuera del cgroup siguen contando en la medición agregada del VPS.

### Inicio o continuación de los controles

Con las fuentes sincronizadas y los helpers actuales ya instalados en
`/root/deploy/clarin/ops`, comprobar primero si hay un monitor o watchdog activo.
Si ambos están inactivos y no queda una restauración pendiente, iniciar una
ejecución con un directorio de estado nuevo. Cada orden debe terminar
correctamente antes de comenzar una carga intensiva:

```bash
export CLARIN_GUARD_STATE_DIR="/root/deploy/clarin/logs/cpu-portainer-$(date -u +%Y%m%dT%H%M%SZ)"
install -m 0644 /root/deploy/clarin/source/deploy/validation/clarinbuild.slice /run/systemd/system/clarinbuild.slice
systemctl daemon-reload
systemctl start clarinbuild.slice
python3 /root/deploy/clarin/ops/cpu_guard.py --state-dir "$CLARIN_GUARD_STATE_DIR" start --budget 10
python3 /root/deploy/clarin/ops/daemon_limits.py apply-parent --budget 10
python3 /root/deploy/clarin/ops/cpu_guard.py --state-dir "$CLARIN_GUARD_STATE_DIR" verify
python3 /root/deploy/clarin/ops/daemon_limits.py verify-parent
```

El presupuesto del guard es el 10 % de un núcleo para las tareas; el presupuesto
del padre es otro 10 % de un núcleo combinado para su grupo completo. Cada uno
equivale al 5 % del total de este VPS. La verificación exige que `cpu.max` del
kernel coincida con lo solicitado; una propiedad de systemd por sí sola puede
ser ignorada en las unidades delegadas de Docker/containerd. El control operativo
es `apply-parent` con sus verificadores, no la aplicación individual heredada.

Si ya hay un monitor activo, conservar su directorio de estado y los snapshots
existentes. Su `--state-dir` puede consultarse con
`systemctl show clarinvalidation-monitor.service -p ExecStart --value`. Reutilizar
ese valor en `CLARIN_GUARD_STATE_DIR` y ejecutar únicamente `status`, `verify` y
`verify-parent` antes de continuar. No iniciar otro monitor ni aplicar nuevamente
cuotas sobre un snapshot pendiente; tampoco borrar snapshots para forzar un
nuevo inicio. Si solo queda activo el watchdog, o las unidades están inactivas
pero persisten snapshots, comprobar y completar la restauración pendiente.

</details>

## Limpieza y migración futura

La limpieza se realiza por una lista explícita de recursos cuya pertenencia y
referencias se han comprobado. Después de las verificaciones se retiran
constructores detenidos, cachés de compilación, contextos duplicados, archivos
temporales e imágenes anteriores sin uso. Los volúmenes activos, certificados y
configuración privada del sistema nuevo permanecen. Al finalizar se detienen
los monitores y se restauran los límites temporales, sin detener Clarín.

Con las verificaciones de runtime y navegador en estado correcto, el orden
operativo es el siguiente. Mantener activa la medición pasiva durante las
eliminaciones. Los comandos describen el procedimiento y su ejecución debe
quedar acreditada en los reportes del VPS.

```bash
python3 /root/deploy/clarin/source/deploy/portainer/platform_ops.py cleanup
python3 /root/deploy/clarin/source/deploy/portainer/cleanup_build.py --dry-run
python3 /root/deploy/clarin/source/deploy/portainer/cleanup_build.py
```

`cleanup_build.py` exige que la plataforma ya esté en fase `cleaned`, que ambos
reportes sean correctos y que los seis contenedores actuales estén sanos. Detiene
y retira únicamente el constructor verificado, su entrada de Buildx y las cachés
que tengan identidad comprobada y ninguna referencia. Después retira los
directorios temporales de contextos, exportaciones Docker TAR y QA, el socket del
constructor y los archivos de sincronización reconocidos. Conserva cualquier
volumen referenciado, recurso
de identidad desconocida o directorio aún montado por otro contenedor; el reporte
privado `logs/build-cleanup.json` enumera esas omisiones. El volumen histórico de
Buildx sin etiquetas necesita una comprobación explícita antes de eliminarlo.

<details>
<summary>Registro histórico de retirada de cuotas de la instalación inicial</summary>

Tras registrar el disco final y confirmar que no quedan compilaciones ni tareas
de QA activas, restaurar primero las cuotas individuales mientras el padre
combinado continúa limitado. Restaurar después la cuota original del padre, con
el monitor todavía activo; cerrar el monitor al terminar esas comprobaciones:

```bash
if [ -f /root/deploy/clarin/ops/daemon-limits.json ]; then
  python3 /root/deploy/clarin/ops/daemon_limits.py restore --state-file /root/deploy/clarin/ops/daemon-limits.json
fi
python3 /root/deploy/clarin/ops/daemon_limits.py restore-parent --state-file /root/deploy/clarin/ops/daemon-parent-limits.json
python3 /root/deploy/clarin/ops/daemon_limits.py status-parent
python3 /root/deploy/clarin/ops/cpu_guard.py --state-dir "$CLARIN_GUARD_STATE_DIR" stop
systemctl show clarin-provision.slice docker.service containerd.service clarinbuild.slice -p Id -p CPUQuotaPerSecUSec
systemctl stop clarinbuild.slice
```

`CLARIN_GUARD_STATE_DIR` debe señalar el directorio del monitor activo de esta
ejecución. Los comandos de restauración deben usar los mismos snapshots que la
aplicación de cuotas: el predeterminado del padre es
`/root/deploy/clarin/ops/daemon-parent-limits.json`; si se utilizó `--state-file`,
repetir ese argumento con su archivo correspondiente al restaurar. El cierre
normal usa `stop` sin `--terminate-work`. El constructor y las pruebas se
ejecutan en `clarinbuild.slice`. Los contenedores de la aplicación se ejecutan
en `clarinvalidation.slice` y siguen atendiendo si el monitor detiene una compilación.
La verificación final debe confirmar monitores inactivos, cuotas
restauradas, panel accesible y Clarín funcionando.

</details>

Se registran disco antes/después, imágenes activas y media/pico de CPU, intervalo
de muestreo, huecos y valores relevantes de `steal` e `iowait`. El
espacio recuperado se calcula con esas mediciones, considerando también el peso
de las nuevas imágenes de aplicación y de Portainer.

El respaldo y la restauración del VPS antiguo pertenecen a una etapa posterior.
Su PostgreSQL 16 utiliza `pg_trgm`, UTF8 y collation `en_US.utf8`; MinIO contiene
los adjuntos por separado. La copia de base de datos no incluye esos archivos ni
sustituye las claves de cifrado necesarias para interpretarlos. En esta primera
etapa no se generan respaldos ni se importan datos o sesiones de producción.
El procedimiento pendiente está detallado en [MIGRATION.md](MIGRATION.md).
