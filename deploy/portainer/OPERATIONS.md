# Pase manual a producción de Clarín

El objetivo es **activar y verificar en dos minutos** cuando ya hay imágenes preparadas y el VPS tiene margen. Distingue el tiempo total del comando, el de preparación, el de migración y la fase `startup`, que incluye activación y comprobaciones. La compilación en frío y los cambios de datos pueden alargar el total. Conserva las comprobaciones de salud aunque se supere el objetivo.

**Ruta habitual.** Valida el manifiesto al crear el PR. Prepara una sola vez la revisión probada. Al recibir la orden de pase, usa [`publicar`](#3-analizar-preparar-y-publicar) y revisa [el recibo](#4-historial-y-recuperación-manual). Reserva la instalación del operador para cambios de herramientas.

El pase se solicita expresamente para un PR concreto. Fusionar, publicar una rama o completar QA no activa producción. La reversión requiere otra decisión explícita.

## 1. Entregar un PR listo

Usa la [plantilla del PR](../../.github/pull_request_template.md). Para cada cambio desplegable, añade un JSON nuevo en `deploy/portainer/changes/` siguiendo [este ejemplo](changes/20261213-manual-releases.json). Conserva los manifiestos publicados. Las descripciones y comprobaciones se leen como texto, sin ejecutar instrucciones del JSON.

| Campo | Qué consignar |
| --- | --- |
| `summary` y `services` | Resultado observable y servicios afectados. Declara juntos `backend` y `mcp-file-egress`. Si cambia `frontend`, el plan incluye también ambos para publicar una versión compatible. |
| `database` y `migrations` | `none` sin cambios, `queries` para consultas sobre esquema existente, `expand` para ampliaciones compatibles, `data` para transformaciones y `contract` para retirar estructuras. En los tres últimos casos, enumera exactamente los nuevos IDs sin extensión. En los dos primeros usa `[]`. |
| `configuration` y `storage` | Nombres de variables en mayúsculas, sin valores, y un booleano para el impacto en almacenamiento. |
| `checks` | Lista no vacía de comprobaciones específicas y resultados esperados. El operador revisa las pruebas. |
| `compatible` y `recovery` | Indica si la versión anterior puede leer y escribir con el cambio aplicado. Explica cómo volver a ella preservando las escrituras posteriores. |

Declara también cualquier dependencia de otros PR, tareas programadas o procesos auxiliares. Los cambios de configuración, almacenamiento, infraestructura, servicios auxiliares, datos, incompatibilidades o rutas sin clasificar requieren un plan aparte. Ante una entrega histórica sin manifiesto, revisa el delta y completa la declaración en una revisión trazable antes de continuar. Conserva los bloqueos cuando el impacto siga sin resolverse.

**Base de datos.** Incluye cada SQL obligatorio en el mismo PR, en `backend/pkg/database/migrations/`. Sigue la [guía de Goose](../../DEVELOPMENT.md#3-base-de-datos). Prueba la instalación limpia y la actualización desde la versión anterior con un administrador existente y dos cuentas sintéticas. Verifica valores predeterminados, datos previos y cuentas nuevas, repetición, fallo con reversión de la transacción y compatibilidad de la versión anterior. El registro de Goose cubre las migraciones nuevas. El arranque mantiene las operaciones históricas de Go, que precisan su propia verificación.

**QA.** Trabaja en un árbol físico independiente, con directorios reales y archivos modificables de un solo enlace. Comprueba inventario y SHA-256 antes y después de aplicar parches. Conserva las fuentes de recuperación por separado. Reutiliza las pruebas pertinentes si coinciden fuentes, dependencias, configuración y condiciones. Repite las afectadas cuando cambien esas entradas o quede un fallo abierto. Conserva resultados y limitaciones ligados al SHA revisado.

Comprueba que la evidencia cubra el mismo árbol Git que se publicará. Si la suite completa de Go ya pasó para esas entradas, la receta manual de la imagen evita repetir `go test ./...`. Si falta evidencia, hubo fallos o cambiaron las entradas, completa primero la QA correspondiente por separado. El pase conserva la compilación o la validación del artefacto preparado, las pruebas específicas y las comprobaciones de salud. Distingue en el informe las pruebas reutilizadas de las ejecutadas durante el pase.

## 2. Identificar el código y el entorno

Ejecuta el cliente desde la raíz del repositorio en una copia de confianza, con Git, Python 3.11 o posterior y OpenSSH. Sustituye los marcadores entre ángulos. Examina `git status --short --branch` y conserva el trabajo ajeno. El cliente empaqueta blobs del commit, por lo que excluye ediciones locales sin confirmar.

```powershell
git fetch origin main
git fetch origin refs/pull/<PR>/head
python -B deploy/portainer/clarin_release.py validar --base <SHA_BASE_PR> --ref <SHA>
```

Usa los 40 caracteres del SHA comprobado en GitHub. Para validar un PR en desarrollo usa su base común y la revisión confirmada, o `HEAD` si coincide. Para el pase el cliente contrasta el PR con su referencia remota. Acepta la punta del PR o un commit de `origin/main` con el mismo árbol. Comprueba cualquier diferencia antes de elegir la revisión. La base de producción debe ser antecesora del objetivo y estar disponible en Git local.

Confirma el alias `ssh vps_kvm2` y la huella indicada en el README del entorno. El host es `srv2210725`, la sesión abre en `/root` y el espejo está en `/root/deploy/clarin/source`. El stack Compose `clarin` se administra en Portainer. El [registro de instalación](README.md) conserva antecedentes. El stack vivo es la referencia para imágenes, configuración, límites, overrides y volúmenes.

Solo para instalar o actualizar el operador de confianza, revisa su código y fija la revisión aprobada de la herramienta. Esta operación es independiente del PR de aplicación. El servidor requiere los recursos del constructor BuildKit y el monitor pasivo de la entrega.

```powershell
python -B deploy/portainer/install_release.py --sha <SHA_HERRAMIENTA>
```

### Versión pública y notas de publicación

Antes del primer pase de Novedades privadas, revisar e instalar por separado la revisión aprobada del operador. Preparar de nuevo la interfaz si el recibo anterior usa un identificador con el número de PR. El operador calcula un identificador estable de 24 dígitos hexadecimales para cada nueva compilación de interfaz. Un pase exclusivo de backend conserva el identificador de la interfaz activa. Para identificar el código exacto consultar el commit del manifiesto privado y el recibo del pase.

- Publicar interfaz y API juntas. Confirmar que la consulta pública de versión devuelve únicamente `version` y coincide con `X-Clarin-Version`, `/sw.js` y el manifiesto offline. Invalidar en el proxy las respuestas anteriores de `/api/version` y `/health` si estaban almacenadas. Las pestañas anteriores conservan el aviso de actualización y necesitan recargar para usar el nuevo botón de Novedades.
- Publicar en Novedades solo los cambios que el usuario pueda notar, entender y aprovechar. Antes de escribir, comprobar si se puede explicar qué cambia en su trabajo y dónde lo verá. Omitir el mantenimiento interno, las mejoras técnicas imperceptibles y los ajustes menores sin utilidad clara. Si el PR combina varios tipos de cambios, mencionar solo lo que sea útil para el usuario. Si nada lo justifica, dejar intactos el archivo y la versión de la última entrada. Documentar los detalles técnicos en el PR y mantener el manifiesto de entrega cuando corresponda.
- Cuando el cambio lo merezca, abrir una entrada al principio de `backend/internal/api/novedades.txt`. Usar `## AAAA-MM-DD · v1.0.N` con el número del PR en lugar de N, títulos cortos con `###` y viñetas con `- `. Explicar en segunda persona qué se puede hacer y dónde. Comprobar el número al crear el PR y volver a compilar el backend para incluir el texto. Una corrección relevante de la misma entrega amplía la entrada y conserva el número. El historial cambia sin volver a mostrar el aviso a quien ya lo vio.
- La versión de producto aparece dentro de Clarín. Mantener el identificador técnico de compilación para las comprobaciones del operador. En la primera visita con conexión, la interfaz consulta `POST /api/changelog/claim` si `/api/me` indica novedades. Una sola pestaña obtiene el resumen más reciente por usuario. La preferencia es común a todas sus cuentas. `GET /api/changelog` entrega el historial funcional a petición y, solo en superadministración global, el historial técnico de `CHANGELOG.md`. Evitar secretos o datos de cuentas en ambos archivos.
- Los monitores externos deben usar el código HTTP y `status` de `/health`. Para la comprobación detallada del pase conservar la consulta directa a `http://127.0.0.1:8080/health` dentro del contenedor de backend. Verificar los monitores externos que dependieran de campos retirados antes del cambio.

## 3. Analizar, preparar y publicar

Cada acción vuelve a comprobar su propia entrada. `validar` es local. `estado` consulta el manifiesto del espejo y si hay monitor. Por sí solo no prueba qué contenedores están sirviendo tráfico. `analizar` procesa el paquete en el VPS y registra el delta completo desde el espejo, incluidos antecesores aún sin publicar. Utilízalo para revisar dudas o bloqueos sin compilar ni sustituir servicios.

```powershell
python -B deploy/portainer/clarin_release.py estado
python -B deploy/portainer/clarin_release.py analizar <PR> --sha <SHA>
```

Revisa los servicios y los PR acumulados. Si el delta incorpora trabajo fuera del alcance autorizado, acláralo antes del pase. El servidor contrasta el inventario y las huellas del espejo, las fuentes recibidas y los manifiestos. Detén el pase ante diferencias sin explicación.

**Preparación anticipada.** Una vez revisada la evidencia de QA del SHA, usa su identificador en `--qa`. Utiliza una letra o número inicial y un máximo de 80 caracteres alfanuméricos ASCII, puntos, guiones y guiones bajos. Es una referencia del operador. La herramienta registra el dato y valida su formato, sin certificar las pruebas ni recuperarlas automáticamente.

```powershell
python -B deploy/portainer/clarin_release.py preparar <PR> --sha <SHA> --qa <REF_QA>
```

`prepared` significa que las imágenes están disponibles y verificadas, y que se comprobó el plan y el estado de migraciones. La preparación conserva el stack y los datos productivos. Reutiliza el mismo SHA al publicar. Las imágenes se vuelven a comprobar por ID, revisión, versión, huella de las fuentes y receta. Si las entradas cambian, revisa de nuevo el impacto y QA.

Cuando ya exista un recibo `analyzed` o `prepared` de ese PR y SHA, añade `--reutilizar <ID_INTENTO>` para omitir otra transferencia de fuentes. Sirve para analizar, preparar o publicar. El operador vuelve a verificar cada archivo, el manifiesto, la base productiva y las recetas antes de usar la copia. Ante discrepancias, detente y revisa la causa. Un análisis previo solo ahorra la transferencia y una preparación completa permite reutilizar además las imágenes.

**Activación manual.** Ejecuta este comando al recibir la solicitud de despliegue. Se puede publicar directamente si no se preparó la entrega, asumiendo el tiempo de compilación correspondiente. Evita repetir análisis y preparación por rutina.

```powershell
python -B deploy/portainer/clarin_release.py publicar <PR> --sha <SHA> --qa <REF_QA> --reutilizar <ID_PREPARACION>
```

1. El operador en el VPS guarda el estado anterior en privado y resuelve servicios por las etiquetas `com.docker.compose.project=clarin` y `com.docker.compose.service`. Preserva las imágenes anteriores, los montajes y los volúmenes persistentes, incluidas las sesiones.
2. Compara los IDs y SHA-256 del SQL con `migrate catalog` del binario y consulta `migrate status` en modo de solo lectura. Las pendientes deben estar declaradas en el delta. Al publicar, `migrate pending` ejecuta Goose antes de la activación. Cada archivo tiene su propia transacción. La versión en servicio debe seguir funcionando con el esquema ampliado.
3. Revalida el estado vivo y limita el cambio a las imágenes previstas. El backend y `mcp-file-egress` comparten imagen. Si solo cambia backend, la versión pública puede conservar el identificador del frontend. Para identificar el código exacto consulta el SHA y los IDs de imagen del recibo.
4. Envía una sola actualización del stack a Portainer. Comprueba imágenes y servicios, salud, PostgreSQL, Redis, logs de arranque, `/api/version` interno y público, manifiesto de la interfaz, `/sw.js`, descubrimiento OAuth y HTTP 401 de `/mcp` sin autorización. Verifica el estado de migraciones y promueve las fuentes al espejo conservando las anteriores.
5. Revisa las comprobaciones específicas del PR que excedan las sondas comunes. Confirma `published`, comprobaciones y cierre antes de informar éxito. `no_runtime_change` indica que no hubo cambio de servicios. No atribuyas pruebas de flujos de usuario a una sonda de salud.

## 4. Historial y recuperación manual

```powershell
python -B deploy/portainer/clarin_release.py historial
python -B deploy/portainer/clarin_release.py detalle <ID_INTENTO>
```

El historial privado del VPS está en `/root/deploy/clarin/historial`. El cliente guarda recibos saneados en `.private/clarin-historial` en la raíz del entorno, fuera de Git. Usa el identificador del intento para recuperar PR, SHA anterior y objetivo, archivos cambiados, servicios, imágenes, migraciones, QA, tiempos por fase y métricas disponibles. Mantén snapshots, logs, entornos, credenciales y datos de sesión en privado. El directorio remoto debe tener modo `0700` y los archivos privados `0600`.

- Ante `blocked`, resuelve la causa indicada sin ocultar cambios en el manifiesto.
- Ante `failed`, `unconfirmed`, una desconexión o un intento aún en curso, consulta el historial y concilia en modo de lectura el estado de Portainer, contenedores, migraciones y espejo. Una respuesta perdida puede corresponder a una actualización aplicada. Nunca repitas el PUT automáticamente. Si falló la sincronización del espejo, identifica primero qué versión está atendiendo tráfico.
- Informa el ID, la fase, el estado comprobado y las opciones. Conserva evidencias, imágenes y fuentes. Espera una decisión explícita para revertir. Confirma compatibilidad, disponibilidad del estado anterior y ausencia de cambios ajenos. Si no se pueden demostrar, detente y prepara una recuperación específica.

Para una reversión autorizada usa el **ID de la publicación** que se quiere deshacer.

```powershell
python -B deploy/portainer/clarin_release.py revertir <ID_PUBLICACION> --confirmar-reversion
```

Exige `reverted` y las comprobaciones de la versión anterior. Esta acción recupera imágenes compatibles y, si corresponde, el espejo anterior. Conserva las escrituras de usuarios y migraciones confirmadas. `migrate down` está deshabilitado. Una corrección de datos o restauración de respaldo necesita un plan independiente y autorización expresa.

## 5. Medición del VPS y cierre

**Todas las tareas de Clarín usan medición pasiva de CPU cada segundo en el VPS.** Esto incluye diagnóstico, QA independiente, compilación, transferencia, migración, mantenimiento, publicación y reversión. Por defecto quedan desactivadas las cuotas de CPU, las pausas, la congelación, las detenciones por umbral y las esperas por carga. Registra los picos y los huecos de medición sin condicionar el trabajo. Conserva los límites existentes del host, los servicios y los contenedores compartidos.

**Excepción por tarea.** Aplica restricciones de CPU únicamente cuando el usuario las solicite expresamente para esa tarea. Guarda el estado previo, limita solo los procesos propios indicados y comprueba el ajuste efectivo. Al terminar, fallar o cancelar, restituye el estado original y verifica que se retiraron los controles temporales. La tarea siguiente comienza sin restricciones adicionales de CPU.

- Mantén una sola operación activa. Conserva `MemoryHigh=4G` en el cgroup de la tarea y el límite de 4 GiB de BuildKit. Verifica la memoria efectiva y mantén `GODEBUG=disablethp=1` en la compilación de Go.
- Si `/tmp` del anfitrión usa `tmpfs`, las pruebas de Go interrumpidas pueden dejar temporales que siguen ocupando RAM en el cgroup de compilación. Para ejecutar Go directamente en el VPS, asigna a `GOTMPDIR` un directorio privado por intento en disco, con modo `0700`, fuera de las fuentes y de las cachés. Aplica esa variable solo al proceso de prueba.
- Si la compilación deja de avanzar, compara `memory.current` con `memory.high`, revisa `shmem` en `memory.stat` y observa si aumentan los eventos `high` y la presión de memoria en `memory.pressure`. Identifica el intento propietario de los temporales antes de retirarlos. Evita vaciar `/tmp`, las cachés de compilación o la caché del anfitrión.
- Lee la fila agregada `cpu` de `/proc/stat` en ventanas consecutivas de un segundo monotónico. Para la suma de deltas `T` de los ocho primeros campos, Hostinger mide `100 × (T − Δidle − Δiowait) / T`. La ejecución resta además `Δsteal`. Registra `steal`, `iowait`, `100 − %idle`, picos, promedios ponderados por ticks y muestras perdidas. Al contrastar con `mpstat`, alinea las ventanas de la fila `all`.
- Al terminar, fallar o cancelar, confirma el cierre de los procesos propios y del monitor y la restitución de la configuración temporal de memoria. Preserva los artefactos de recuperación. Retira únicamente temporales propios sin montajes, descriptores ni referencias activas.

La [constancia de diciembre de 2026](releases/2026-12-05-account-purge.md) ilustra una entrega histórica.
