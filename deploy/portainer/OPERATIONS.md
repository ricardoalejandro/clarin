# Operación de producción de Clarín

El servidor actual es `vps_kvm2`, identificado como `srv2210725`. La sesión SSH
abre en `/root`. Las fuentes se mantienen en
`C:\proyectos\009.New_clarin\code-clarin` y se sincronizan al espejo
`/root/deploy/clarin/source`. Portainer administra el stack Compose `clarin`.
El [README de instalación](README.md) conserva el registro de la puesta en marcha.

## Estado que debe comprobarse antes de operar

- Consultar `git status --short`, la rama y su revisión local. En el espejo del
  VPS, comprobar `deployment-manifest.json` y las huellas de sus archivos. Un
  espejo sin directorio Git se verifica con ese manifiesto.
- Resolver los contenedores mediante las etiquetas
  `com.docker.compose.project=clarin` y `com.docker.compose.service`.
  Los nombres visibles pueden conservar el prefijo `clarin-validation-`.
- Comparar el stack vivo de Portainer, sus imágenes, montajes y límites con el
  plan de la entrega. Guardar el estado anterior en el directorio privado de la
  tarea, con permisos `0700` y archivos `0600`.
- Los datos productivos utilizan volúmenes `clarin_migration_*`, incluidos
  PostgreSQL, Redis, MinIO, sesiones de WhatsApp y Codex. Verificar sus montajes
  antes de limpiar recursos. El nombre de un volumen o directorio es una pista
  de procedencia, y sus referencias determinan su uso actual.
- `production_stack.py` transforma la base de validación en el stack productivo.
  Conserva los volúmenes migrados y configura PostgreSQL con 1 GiB de RAM. El
  stack vivo es la referencia para preservar modificaciones posteriores.
  Conservar también los overrides vigentes y comprobar el plan contra el
  snapshot de Portainer antes de aplicarlo.

## CPU y memoria durante el trabajo

Medir en el Linux anfitrión por SSH la línea agregada `cpu` de `/proc/stat`,
usando sus ocho primeros contadores y ventanas consecutivas de un segundo
monotónico. Con
`T = Δ(user + nice + system + idle + iowait + irq + softirq + steal)`,
la medida de Hostinger es `100 × (T − Δidle − Δiowait) / T`. La ejecución
es `100 × (T − Δidle − Δiowait − Δsteal) / T`. Registrar también
`steal`, `iowait` y `100 − %idle`. Los campos `guest` ya están incluidos
en `user` y `nice`.

Contrastar con `100 − %idle − %iowait` en la fila `all` de
`LC_ALL=C mpstat -P ALL 1`. Los promedios se calculan dividiendo las sumas
de ticks. Conservar las ventanas de cada fase y los cruces al reanudar una tarea.
La [guía del monitor](../validation/README.md#medición-de-cpu-del-anfitrión)
describe sus muestras, verificación y cierre.

Limitar la concurrencia y la CPU de la tarea antes de iniciarla. Al 55 %,
pausar las cargas intensivas y aplazar nuevas cargas. Al 60 % o al perder la
medición, detener el trabajo. Reanudar con un presupuesto menor tras un minuto
continuo de muestras válidas por debajo del 40 %. El presupuesto del cgroup se
expresa como porcentaje de una vCPU. En un VPS de dos vCPU, una cuota del 32 %
de una vCPU permite como máximo aproximadamente el 16 % del total.

El helper canónico `deploy/validation/cpu_guard.py` termina los procesos al
60 %. Para conservar una compilación en curso, un controlador que admita
suspensión puede detener exclusivamente el cgroup de la tarea mediante
`cgroup.freeze=1`. Debe confirmar `frozen=1` en `cgroup.events`, comprobar
que `usage_usec` deja de crecer, bloquear nuevas cargas y aplicar la ventana
de recuperación anterior. La pérdida de medición necesita un vigilante
independiente que mantenga la detención segura. El arranque de producción y
su reversión requieren su propio control.
Si el usuario cancela la tarea, terminar sus procesos, cerrar los monitores y
restaurar las cuotas temporales después de asegurar la recuperación pendiente.

El tamaño de la reducción y la rampa de cuota son decisiones operativas.
Elegirlas con la carga de referencia y el margen observado del host. Evitar
reiniciar compiladores por cambios preventivos de política mientras avanzan.
Si el controlador llega a su cuota mínima, diagnosticar la carga y consultar su
política de recuperación antes de insistir con nuevos intentos.
Los servicios compartidos requieren la autorización indicada en las
instrucciones del workspace. Verificar las cuotas efectivas del kernel y
restaurarlas desde sus snapshots al terminar.

Si aparecen picos con poca CPU de la tarea, atribuirlos con diferencias de
`/proc/<pid>/stat` y cgroups en la misma ventana. Registrar nombres de procesos
y porcentajes, manteniendo argumentos, entornos y datos privados fuera de la
salida. Los procesos del kernel, como `kcompactd0` y `kswapd0`, cuentan en el
total del VPS aunque trabajen fuera del cgroup de la tarea.

La etapa builder de Go establece `GODEBUG=disablethp=1` para reducir la
compactación de RAM provocada por sus asignaciones. La etapa runtime parte de
su propio `FROM`. Comprobar que el ajuste está limitado a la compilación.
Conservar la evidencia observada y los umbrales del monitor ante nuevos picos.

## Fuentes y pruebas

Materializar QA en un directorio privado independiente a partir de la revisión
y del manifiesto verificados. Antes de aplicar parches, exigir directorios
reales en toda la ruta y archivos modificables con un único enlace físico.
Verificar el inventario y SHA-256 antes y después. Las fuentes históricas
necesarias para recuperación deben conservar su inventario y sus huellas.
Los blobs OCI inmutables pueden compartir enlaces por contenido verificado.

Ejecutar las pruebas aplicables al cambio en ese árbol y relacionar sus
resultados con la revisión exacta que se compilará. Para SQL, triggers y
transacciones, usar PostgreSQL aislado con cuentas ficticias. Comprobar
aislamiento entre cuentas, confirmación errónea, rollback y éxito según el caso.
Los cambios de documentación se verifican mediante el diff y sus referencias.
Repetir una suite cuando cambien sus fuentes, dependencias o condiciones
relevantes, o cuando quede un fallo por resolver.

El builder canónico ya limita la concurrencia de Go y comparte su caché entre
pruebas y compilación. Mantener compatibles sus flags cuando se reutiliza esa
caché. Las variantes de flags deben responder a una necesidad comprobada.

## Publicación y comprobación

1. Publicar la revisión revisable en una rama `codex/` y conservar sus pruebas.
   Revisar los cambios locales existentes antes de incorporarlos. La revisión
   desplegada y el manifiesto de fuentes deben permitir identificar el contenido
   exacto de la aplicación y sus operaciones.
2. Compilar en el VPS con el entorno y las bibliotecas del runtime. Verificar el
   binario, su revisión, su huella y el contenido de la imagen.
   Seleccionar una referencia inmutable por entrega y comprobarla antes de
   publicar. Pasar explícitamente esa referencia al build y al plan Compose
   para seleccionar el artefacto verificado.
3. Capturar el stack productivo vigente y sus imágenes antes de seleccionar la
   candidata. Preparar una reversión a ese estado con sus datos y límites.
   Comprobar nuevamente que el estado vivo coincide antes de activar.
4. Aplicar la actualización autorizada mediante Portainer. El backend y
   `mcp-file-egress` deben seleccionar la misma imagen. Verificar el conjunto
   de servicios que cambiará y conservar los recursos de los demás.
5. Comprobar salud, logs de arranque, PostgreSQL, Redis, `/api/version` y
   compatibilidad con el build de la interfaz. Para MCP, comprobar OAuth y el
   HTTP 401 de `/mcp` sin autorización. Inspeccionar logs de forma privada y
   comunicar resultados agregados.
6. Registrar las revisiones, las huellas y los resultados en un recibo
   sanitizado. Sincronizar el espejo por manifiesto y comprobar que una
   compilación posterior incluirá el parche publicado.
7. Retirar los temporales específicos cuando sus procesos hayan terminado y
   comprobar que carecen de montajes, descriptores o referencias activas.
   Preservar las fuentes, recibos e imágenes necesarios para recuperación.
   Restaurar cuotas y cerrar monitores al acabar las comprobaciones.

La [constancia del 5 de diciembre de 2026](releases/2026-12-05-account-purge.md)
identifica la entrega de purga y sus comprobaciones.
