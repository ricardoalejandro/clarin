# Puente privado de Eros

El backend de Clarín usa este servicio para conversar con OpenAI mediante una conexión administrada. Eros trabaja con los datos que incluye la solicitud. El servicio no participa en la integración de mensajería de WhatsApp desde ChatGPT.

## Funcionamiento

- El backend llama al puente por `EROS_CODEX_BRIDGE_URL` dentro de la red privada. El servicio requiere el bearer interno `EROS_CODEX_BRIDGE_TOKEN`.
- Desde **Administración → Eros** el operador inicia el proceso de acceso por código de dispositivo. Codex administra la sesión dentro del volumen persistente del puente. No montes credenciales del host ni las guardes en el repositorio.
- El puente ejecuta los turnos sin herramientas MCP. Un cliente de mensajería se registra en **Configuración → Conexiones MCP**. Conserva por separado las credenciales de ese cliente y las de Eros.
- `/live` mide la disponibilidad del proceso. `/health` informa sobre la conexión de Codex. Una lista vacía de herramientas MCP es el estado esperado.
- `POST /turn/start` inicia un turno. `POST /turn/read` reconstruye su estado y `POST /turn/interrupt` permite interrumpirlo. `POST /chat` conserva la interfaz síncrona.

## Configuración

`EROS_CODEX_REQUEST_TIMEOUT_MS` fija el tiempo máximo del turno, con 180000 ms como valor predeterminado. `EROS_CODEX_MODEL` permite seleccionar el modelo. Las variables de la antigua conexión MCP no habilitan acceso a datos. No se necesita modificar la sesión de OpenAI para retirar una conexión de mensajería.

Consulta la [guía de mensajería MCP](../docs/mcp-mensajeria.md) para configurar el conector externo o verificar su separación del puente.
