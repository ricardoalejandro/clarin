# Compilación de QA de Clarín

La CPU se mide cada segundo, sin tope predeterminado en ninguna tarea. Los picos y las muestras perdidas son informativos. Sigue la [política de recursos y cierre](../portainer/OPERATIONS.md#5-medición-del-vps-y-cierre). Conserva los límites de memoria, los controles de integridad y los recursos de los servicios existentes.

Desde la raíz del repositorio, usa el operador instalado en el VPS. `status` consulta el estado, `sync` envía las fuentes al árbol privado de QA en `/root/deploy/clarin/qa/manual-source` y `build` utiliza ese árbol y las recetas del operador. El espejo productivo se gestiona exclusivamente mediante el [pase manual](../portainer/OPERATIONS.md).

```powershell
python -B deploy/validation/remote.py status
python -B deploy/validation/remote.py sync
python -B deploy/validation/remote.py build --only backend
```

Solo cuando el usuario solicite limitar una compilación de QA concreta, añade a ese comando `--limitar-cpu PORCENTAJE`. El perfil disponible acepta entre 5 y 60 por ciento de una vCPU y supervisa el trabajo en su propio grupo. Se restaura al terminar, fallar o cancelar. No establezcas valores persistentes. Comprueba el estado al cerrar la tarea. Las llamadas posteriores omiten el parámetro y vuelven al modo pasivo.

## Primera instalación en Dokploy

> Este apartado y los siguientes documentan la instalación histórica. No ejecutes este Compose ni uses estas rutas antiguas como procedimiento actual.

Esta configuración levanta una instancia vacía en `vps_kvm2`. El proyecto de
Dokploy es **Clarin CRM**, el entorno es **validacion** y el servicio Compose es
**clarin-crm**. El proyecto `Clarin` que contiene Ghost se conserva intacto.

La fuente de los cambios es la copia local
`C:\proyectos\009.New_clarin\code-clarin`, inicialmente en el commit
`4d280332e69140038653be684c10eb40c9840654`. El servidor recibe una copia en
`/root/deploy/clarin/source`; las compilaciones y pruebas se ejecutan allí.
Los archivos de configuración privada quedan fuera del checkout.

## Servicios y acceso

- Aplicación: <https://clarin-preview-179-236-90-70.sslip.io>.
- Archivos: <https://clarin-media-preview-179-236-90-70.sslip.io>.
- Ocho servicios: PostgreSQL, Redis, MinIO, firmante offline, puente Codex,
  backend, worker de vistas previas y frontend. Backend y worker comparten imagen.
- Imágenes propias `clarin-validation/*:${CLARIN_IMAGE_TAG:-4d280332}` previamente
  construidas en el VPS. Dokploy despliega el Compose sin reconstruir imágenes.
- PostgreSQL, Redis y MinIO fijan por defecto los digests observados en el
  servidor antiguo. Los volúmenes nuevos se llaman `clarin_validation_*`.
- Traefik recibe la aplicación y MinIO por HTTPS. API, WebSocket y MCP conservan
  sus rutas y los límites de tamaño de solicitudes. La consola MinIO queda
  disponible exclusivamente en la red interna.

## Configuración privada

El siguiente comando se ejecuta como root **en el VPS nuevo**:

```bash
python3 /root/deploy/clarin/source/deploy/validation/generate_env.py
```

Crea `/root/deploy/clarin/config/validation.env` y
`/root/deploy/clarin/config/access.txt` con permisos `0600`, dentro de un directorio
`0700`. Genera credenciales propias; si los archivos ya existen, conserva los
secretos. El archivo de acceso es privado y contiene los datos del administrador
inicial. Consultarlo por un canal privado; su contenido no debe entrar en Git,
logs, informes ni salidas de herramientas.

`environment.template.json` contiene únicamente plantillas públicas por servicio.
El generador resuelve sus referencias desde el archivo maestro en memoria y
escribe `/etc/dokploy/clarin-validation-config/{servicio}.env`, también con permisos
`0600` y directorio `0700`. Las variables de un servicio no se incluyen en el
archivo de otro. Estos archivos derivados pueden regenerarse sin rotar el maestro.

Dokploy monta `/etc/dokploy` y lee los archivos mediante `env_file` en formato
`raw` (requiere Docker Compose 2.30 o posterior). El Compose guardado en el panel
no contiene valores secretos; el proceso no usa `saveEnvironment` ni necesita
mostrar los archivos o pasar sus valores a una herramienta de API. La validación
sintáctica se hace sin mostrar configuración expandida:

```bash
docker compose -f /root/deploy/clarin/source/deploy/validation/compose.json config --quiet
```

Las integraciones externas, Eros, estados de WhatsApp y funciones offline
permanecen desactivados. El token nuevo de `codex-bridge` protege únicamente
la comunicación interna; su volumen Codex comienza sin una sesión autenticada.
No se copian dispositivos, mensajes, colas, sesiones WhatsApp ni claves de
producción. Los endpoints de base de datos, Redis y MinIO pertenecen al stack
nuevo. La configuración no depende del proxy WARP del VPS antiguo.

## Recursos y verificación

La instalación original agrupó los servicios bajo `clarinvalidation.slice`. Los límites permanentes de los contenedores pertenecen a su configuración de ejecución. El constructor utiliza un contenedor independiente y un socket Unix privado. Las unidades de trabajo carecen de cuota de CPU predeterminada.

### Medición de CPU del anfitrión

La etapa `builder` del backend establece `GODEBUG=disablethp=1` para que los
compiladores de Go usen páginas normales y reducir la compactación de memoria
observada en el kernel durante esta tarea. El ajuste queda en esa etapa del
Dockerfile. La imagen de ejecución parte de otra base.

El monitor pasivo lee los ocho primeros contadores de la fila agregada `cpu` de
`/proc/stat` del anfitrión cada segundo de reloj monotónico. Acepta intervalos
de 0,95 a 1,10 s. Para cada intervalo, `T` es la suma de sus ocho deltas y
`B = T − Δidle − Δiowait`. El campo `cpu` mide `100 × B / T`, la CPU usada
según Hostinger e incluye `steal`. Ningún umbral activa controles por defecto.

`execution` mide `100 × (B − Δsteal) / T`. El estado y `samples.jsonl`
distinguen `iowait`, `steal` y `nonidle` (100 − %idle). Cada muestra conserva
la duración real, sus límites UTC y los ticks. Los promedios dividen las sumas
de ticks. El estado `last_600` resume los últimos 600 intervalos consecutivos
y vuelve a estar disponible 600 muestras válidas después de un hueco.

Para contrastar la medida en Linux, ejecuta `LC_ALL=C mpstat -P ALL 1` en
paralelo si está instalado. Usa `100 − %idle − %iowait` en la fila `all`.
Al comparar con el panel del proveedor, registra el inicio y fin de la ventana
en UTC. La prueba local del guardián se ejecuta con
`python3 -B deploy/validation/cpu_guard.py selftest`.

Las pruebas se ejecutan únicamente en el servidor nuevo. La comprobación final
incluye salud de contenedores, `/health`, `/api/version`, acceso del administrador,
dashboard, WebSocket, escritura/lectura en MinIO nuevo, ausencia de dispositivos
WhatsApp y respuesta no autenticada de `/mcp`. Comprobar también que Ghost y la
producción antigua continúan funcionando. El despliegue queda gestionado por
Dokploy; el flujo histórico `make deploy` del VPS antiguo no se usa en esta etapa.

## Migración posterior, pendiente de autorización

El diagnóstico de lectura confirmó PostgreSQL **16.11**, codificación `UTF8`,
collation `en_US.utf8` y extensiones `plpgsql` y `pg_trgm`. La base antigua ocupa
aproximadamente **930 MB**; los objetos MinIO ocupan aproximadamente **14,4 GB**.

La migración posterior requiere un respaldo lógico consistente de PostgreSQL
con `pg_dump` versión 16 en formato personalizado, verificación de checksum y
contenido del archivo, y restauración comprobada con `pg_restore` en un destino
aislado. Las escrituras de producción deben coordinarse en el corte final para
no perder cambios posteriores a la instantánea. Los adjuntos MinIO y las claves
de cifrado necesarias se inventarían y trasladarían por separado; una copia de
PostgreSQL no contiene los archivos multimedia.

Este procedimiento está documentado para preparar la migración. En la primera
etapa no se generan respaldos ni se restauran datos, y el dominio productivo
continúa apuntando al sistema antiguo.
