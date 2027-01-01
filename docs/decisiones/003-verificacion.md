# Decisión 003 · Evidencia antes de la fusión

**Motivo.** Una guía orienta al agente. Un fallo se detecta cuando existe una comprobación que reproduce el caso. Queremos una señal rápida en cada PR sin compilar todo el producto en GitHub.

**Decisión.** En cada PR ejecutar el [flujo de reglas](../../.github/workflows/reglas-clarin.yml) con permisos de lectura. Verificar instrucciones, rutas, dependencias, pruebas enlazadas, configuración y conexiones del piloto. Si se toca código de interfaz y el selector detecta Observaciones, añadir dos conjuntos de Vitest. Conservar las pruebas funcionales de cada capa antes de entregar.

## Preparar una copia local de desarrollo

En una base de confianza, revisar [el instalador](../../scripts/qa/control_reglas.py), [el selector](../../scripts/qa/reglas.py) y [el control de Observaciones](../../scripts/qa/observaciones.py). Desde la raíz, con Git, shell POSIX y Python 3.12, ejecutar una vez por copia.

```bash
python3 -I -B scripts/qa/control_reglas.py instalar
python3 -I -B scripts/qa/control_reglas.py estado
```

- La instalación guarda una copia de los tres scripts revisados en el directorio privado de Git. Usa `core.hooksPath` de la copia cuando está habilitado `worktreeConfig` o del repositorio local si solo tiene un árbol de trabajo. Si existe otra ruta o hay controles activos, se detiene sin sustituirlos. El agente sigue ejecutando las comprobaciones de entrega. No cambia la configuración global de Git ni la confianza de Codex.
- Al guardar, `pre-commit` valida el índice preparado. Al enviar, `pre-push` valida la versión final de cada rama enviada, aunque no coincida con la rama abierta. Los borrados de ramas y las etiquetas se excluyen. Una revisión histórica anterior al índice puede seguir usándose. Quitar el índice en una rama que lo tenía da error.
- Ambos leen objetos de Git en un directorio temporal. No ejecutan scripts de la rama inspeccionada, no instalan paquetes ni hacen peticiones a servicios. Verifican la estructura y seleccionan pruebas. Las pruebas de comportamiento se ejecutan por separado.
- Al cambiar el código del verificador, `estado` informa de la diferencia. Tras revisarla, ejecutar `python3 -I -B scripts/qa/control_reglas.py quitar` y repetir la instalación. Para desactivarlo, basta con `quitar`. No usar una revisión ajena sin revisar para administrar los controles.

## Verificación remota

El flujo se activa en ramas `codex/**` y `main`, en PR y en la cola de fusión. Permite ejecución manual cuando está en la rama predeterminada. El control «Reglas de la rama» comprueba el envío. «Reglas y regresiones compartidas» comprueba la integración del PR con su base o el grupo de fusión. La instalación de Vitest se reserva para cambios que afecten al piloto en la integración, en `main` o en una ejecución manual.

Git permite omitir controles locales y los clones nuevos no los heredan. Comprobar el estado remoto para la revisión que se va a fusionar. Si falta el resultado, informar de la limitación y ejecutar localmente las pruebas correspondientes. Una ejecución sin resultados queda pendiente de verificación.

## Reproducir localmente

```bash
python3 -B scripts/qa/reglas.py verificar
python3 -B scripts/qa/reglas.py cambios --base origin/main
python3 -B -m unittest discover -s scripts/qa -p 'test_*reglas.py'
python3 -B -m unittest discover -s scripts/qa -p 'test_observaciones.py'
```

La prueba de Observaciones trabaja en copias temporales. Comprueba que una importación sin uso real en el JSX sea insuficiente, que los accesos mantengan el contexto y que quitar una conexión provoque un fallo. Si se reemplaza un componente o cambia su sintaxis, validar la equivalencia y actualizar el comprobador y sus pruebas dentro del mismo cambio.

## Qué queda fuera

- La cobertura del índice comprende las fuentes Go, TS y TSX de `backend/` y `frontend/src/`, excluidas `_test.go` y `.test.`. Un patrón válido puede ser impreciso. Revisar los ejemplos por área. Los archivos de pruebas y documentación también se pueden consultar.
- La verificación estática no acredita geometría, visibilidad, autorización en ejecución ni interacción real. Las pruebas de navegador, integración y otras comprobaciones siguen dependiendo del alcance. Revisar los cambios que eliminan pruebas, referencias o protecciones. Una alerta de revisión no equivale a una aprobación.
- La comprobación de GitHub solo impide fusionar automáticamente si quien administra el repositorio la hace obligatoria en la rama protegida. Para adoptarla, confirmar primero que funciona en un PR de prueba, seleccionar el control «Reglas y regresiones compartidas» y exigir revisión independiente de cambios de los propios controles. Esta decisión del proyecto no modifica la configuración de GitHub.
