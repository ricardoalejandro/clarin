# Decisión 003 · Evidencia antes de la fusión

**Motivo.** Una guía orienta al agente. Un fallo se detecta cuando existe una comprobación que reproduce el caso. Queremos una señal rápida en cada PR sin compilar todo el producto en GitHub.

**Decisión.** En cada PR ejecutar el [flujo de reglas](../../.github/workflows/reglas-clarin.yml) con permisos de lectura. Verificar instrucciones, rutas, dependencias, pruebas enlazadas, configuración y conexiones del piloto. Si se toca código de interfaz y el selector detecta Observaciones, añadir dos conjuntos de Vitest. Conservar las pruebas funcionales de cada capa antes de entregar.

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
