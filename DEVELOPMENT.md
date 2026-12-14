# Clarin CRM — Guía de Desarrollo

## Inicio Rápido

```bash
# Levantar todos los servicios
docker compose up -d

# Ver logs
docker compose logs -f backend
docker compose logs -f frontend

# Rebuild después de cambios
docker compose build backend && docker compose up -d backend
docker compose build frontend && docker compose up -d frontend
```

## Estructura de Servicios

| Servicio | Puerto | Descripción |
|----------|--------|-------------|
| frontend | 3001 | Next.js App Router |
| backend | 8080 | Go Fiber API + WebSocket |
| postgres | 5432 | PostgreSQL 16 |
| redis | 6379 | Redis 7 |

## URLs de Desarrollo

- **Frontend:** http://localhost:3001
- **Backend API:** http://localhost:8080/api
- **Producción:** https://clarin.naperu.cloud

## Comandos Útiles

```bash
# Makefile shortcuts
make build        # Build todos los servicios
make up           # Levantar servicios
make down         # Detener servicios
make logs         # Ver todos los logs
make shell-back   # Shell en container backend
make shell-front  # Shell en container frontend

# Rebuild individual
docker compose build backend
docker compose build frontend

# Logs específicos
docker compose logs --tail=50 backend
docker compose logs --tail=50 frontend

# Restart limpio
docker compose down && docker compose build && docker compose up -d
```

## Flujo de Desarrollo

### 1. Backend (Go/Fiber)

```
Leer código existente → Modificar → docker compose build backend → Verificar errores → docker compose up -d → Verificar logs
```

**No hay Go instalado localmente.** Todo se compila dentro de Docker.

### 2. Frontend (Next.js/React)

```
Leer código existente → Modificar → docker compose build frontend → Verificar errores → docker compose up -d → Verificar logs
```

### 3. Base de Datos

Cada PR declara si cambia la base de datos. Si corresponde, incluye el SQL, los datos iniciales, las comprobaciones y la compatibilidad con la versión anterior. Un cambio de consulta que use columnas existentes puede requerir pruebas SQL sin necesitar una migración.

1. Añade un archivo en `backend/pkg/database/migrations/` siguiendo [el ejemplo de api_keys](backend/pkg/database/migrations/202612130001_api_keys.sql). Usa `YYYYMMDDHHMM_descripcion.sql`, con un prefijo único y mayor que el último, y un nombre en minúsculas. Empieza con `-- +goose Up` y limita la espera de bloqueos. Goose administra la transacción de cada archivo. Evita la interpolación de variables y las operaciones que no admiten transacciones.
2. Define valores predeterminados para registros nuevos y cómo completar los existentes sin sobrescribir datos personalizados. En datos por cuenta, cubre también la creación de cuentas futuras. Mantén el esquema obligatorio fuera de `SeedAdmin` y de las rutinas opcionales de inicialización.
3. Registra en `migrationChecks` una consulta de lectura por ID que devuelva un único booleano. El catálogo rechaza las migraciones sin verificación. `verifyInstalled` comprueba el resultado antes del commit y al consultar el estado. Prueba columnas, índices, valores predeterminados y datos obligatorios en PostgreSQL. Una tabla preexistente puede tener otra definición aunque `IF NOT EXISTS` termine correctamente.
4. Conserva los archivos publicados. El binario incorpora los SQL y calcula SHA-256 con saltos de línea LF. Cada aplicación registra la versión en `goose_db_version` y el ID, la huella, la revisión y la hora en `schema_migrations`, en la misma transacción. Para corregir un cambio publicado, agrega otra migración.

#### Comandos de desarrollo y QA

Ejecuta los comandos desde la raíz con Go disponible. Salvo el catálogo, requieren `DATABASE_URL` inyectada en privado y dirigida al entorno aislado. Para identificar una aplicación con el commit exacto, inyecta `CLARIN_REVISION` con los 40 caracteres hexadecimales en minúsculas. Si se omite, se registra la versión del binario.

| Comando | Efecto |
| --- | --- |
| `make migrate-catalog` | Lista los IDs y las huellas del código local sin conectar a PostgreSQL. |
| `make migrate-status` | Consulta en modo de solo lectura el historial y las comprobaciones de las migraciones aplicadas. |
| `make migrate-pending` | Aplica las migraciones Goose pendientes en una base ya inicializada. |
| `make migrate` | Ejecuta el proceso completo de migración, incluido el código histórico de Go. Permite ensayar una instalación limpia. |

El arranque normal también ejecuta las migraciones históricas antes de Goose. Estas operaciones antiguas quedan fuera del registro nuevo. Los comandos de migración finalizan sin iniciar el servidor ni ejecutar los datos opcionales de arranque.

En PostgreSQL 16 aislado, inyecta `CLARIN_MIGRATION_TEST_DATABASE_URL` para la base desechable `clarin_migration_test`. Desde `backend`, ejecuta `go test -mod=readonly -p 1 ./pkg/database ./cmd/server -run '^TestVersioned' -count=1 -v` y comprueba que `TestVersionedPostgres` se ejecutó. La prueba usa un esquema mínimo. Ensaya también la instalación limpia y la actualización desde la versión anterior con un administrador existente, dos cuentas y datos sintéticos.

#### Publicación y recuperación

Sigue el [procedimiento de producción](deploy/portainer/OPERATIONS.md). Compara los archivos del PR con `migrate catalog` del binario candidato y con `migrate status` del destino. Registra las huellas y el resultado. Si algo falla, detén la activación y vuelve a consultar el estado. Las migraciones anteriores ya confirmadas permanecen aplicadas.

Amplía primero el esquema de forma compatible y retira las estructuras antiguas en otra entrega, una vez cerrado el plazo de reversión. Reserva los cambios largos o incompatibles para una ventana específica. `migrate down` está deshabilitado. La recuperación manual permite volver a imágenes compatibles o publicar una corrección. Restaurar una copia de la base requiere un plan autorizado para conservar las escrituras posteriores.

## Paleta de Colores UI

| Uso | Color | Ejemplo |
|-----|-------|---------|
| Primario | emerald | `bg-emerald-600`, `text-emerald-500` |
| Neutro | slate | `bg-slate-800`, `text-slate-300` |
| Fondo oscuro | slate-900 | `bg-slate-900` |
| Bordes | slate-700 | `border-slate-700` |
| Hover | emerald-700 | `hover:bg-emerald-700` |

## Variables de Entorno

Definidas en `.env` y referenciadas en `docker-compose.yml`:

```
POSTGRES_HOST, POSTGRES_PORT, POSTGRES_USER, POSTGRES_PASSWORD, POSTGRES_DB
REDIS_HOST, REDIS_PORT
JWT_SECRET
KOMMO_BASE_URL, KOMMO_ACCESS_TOKEN, KOMMO_ACCOUNT_ID
```
