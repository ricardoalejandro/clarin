# Archivos privados de publicaciones de Meta

La carga exige una cuenta activa, una sesión válida y permisos de Meta y publicación. El compositor envía un archivo por solicitud a `POST /api/meta/assets` en el campo `file` de un formulario multipart. El servidor comprueba la cuota real de la cuenta en ambos depósitos de MinIO, las reservas simultáneas y el contenido del archivo.

| Archivo | Límite de Clarín | Comprobación local |
| --- | --- | --- |
| JPEG y PNG | 8 MiB, 16 777 216 píxeles, hasta 8192 por lado | Firma, dimensiones y decodificación |
| MP4 y MOV | 50 MiB, hasta 6 horas | Contenedor, pista H.264 o HEVC y fotograma decodificable mediante `ffprobe` |

Cada red conserva sus propios requisitos. Por ejemplo, las imágenes de Instagram deben ser JPEG. El servidor mantiene el archivo original, incluidos sus posibles metadatos. Retira los datos de ubicación u otra información sensible antes de subirlo.

## Acceso y publicación

El compositor guarda una referencia interna `asset:<uuid>.jpg` o su equivalente. La vista previa usa `GET /api/meta/assets/:id` con la sesión del propietario en esa cuenta. La membresía también queda vinculada al archivo. Quitar y volver a agregar al usuario deja inaccesibles sus archivos anteriores.

El trabajo confirmado crea una URL HTTPS con firma de acceso para `/api/meta/media/:id.ext`. El plazo se calcula desde la hora aprobada o programada, con un máximo de 70 minutos para cubrir hasta una hora de procesamiento y 10 minutos tras completarse. La URL es estable entre pasos y solo funciona durante el procesamiento, la espera o esos minutos finales. La suspensión, el cambio de conexión, la revocación de permisos, la cancelación o un resultado fallido o incierto impiden nuevas descargas. Las copias ya recibidas por Meta quedan sujetas a sus políticas.

Cualquier persona con la URL temporal podría usarla mientras siga vigente. Clarín entrega la URL al proveedor y excluye la consulta de sus registros de acceso. Configura también el proxy y los servicios de observabilidad para omitir los parámetros de consulta, los cuerpos y las cabeceras de autorización. El origen público procede de `PUBLIC_URL` y debe usar HTTPS. La firma utiliza el secreto de la aplicación social con un propósito separado. Permite solicitudes GET y HEAD con un único rango de bytes.

## Inventario y recuperación

La migración `202701010004_meta_assets.sql` crea el registro privado y su activación del inventario incremental. La ruta de MinIO incorpora la cuenta, el usuario y un identificador nuevo. El catálogo general conserva una referencia privada sin mostrar nombres ni conceder acceso al archivo. No se añaden puntos de control históricos al inventario de la versión anterior.

El servidor registra la reserva antes de escribir el objeto. Cada cinco minutos revisa hasta diez cargas sin activar de más de una hora. Antes de limpiar una carga verifica la ruta, las referencias vigentes, los registros de recuperación, la antigüedad, la huella del contenido y la versión del objeto. Una discrepancia conserva el objeto para revisión. Una interrupción deja la operación pendiente para otro intento.

Los archivos activados siguen ocupando espacio aunque se retiren del borrador o se revoque la membresía. Esta limpieza automática solo cubre cargas incompletas. Si hay que revertir el binario, cancela antes las publicaciones pendientes, revisa las que estén en ejecución y conserva la tabla y los objetos privados.

## Pruebas locales

`TestMetaAssetFormats`, `TestMetaAssetVideoProbe` y `TestVersionedMetaAssetsIsolation` comprueban formatos, vídeos sintéticos y cambios de esquema. `TestMetaAssetsPrivatePublication` requiere PostgreSQL aislado en `CLARIN_META_TEST_DATABASE_URL` y MinIO de pruebas en `127.0.0.1`. Activa esa prueba con `CLARIN_META_TEST_MINIO=1` y las variables de acceso del MinIO desechable. Utiliza una base creada para la prueba y dos depósitos de nombres aleatorios. No usa cuentas ni conexiones reales de Meta.
