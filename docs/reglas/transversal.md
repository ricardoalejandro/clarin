# Servicios y componentes transversales

- **Navegación y sesión.** Al tocar el arranque, menús o rutas compartidas, revisar ingreso, selección y cambio de cuenta, autorización del servidor y tamaños de pantalla. Las restricciones visuales no sustituyen autorizaciones.
- **Estado local y sincronización.** Identificar la versión offline y el ámbito de cada caché antes de modificar persistencia, eventos o recuperación. Verificar desconexión, reconexión, orden de versiones y cierre de sesión. Conservar los datos privados dentro de la cuenta y usuario autorizados.
- **Funciones compartidas.** Buscar importadores de componentes, tipos y utilidades, y consumidores de respuestas HTTP y WebSocket. Probar los flujos que comparten el contrato. Un ajuste de búsqueda, calendario o exportación puede afectar a varias vistas.
- **Informes y asistentes.** Verificar ámbito y permisos antes de agregar o proyectar información. Conservar filtros, fechas y procedencia. No incorporar contenido privado a Eros o a un proveedor externo por el hecho de que aparezca en pantalla.
- **Infraestructura.** Revisar configuración, compatibilidad y dependencias de inicialización. Mantener las operaciones del servidor separadas de los cambios del repositorio según la [guía de entrega](entrega.md).
