# Medición de CPU del anfitrión

El guardián lee los ocho primeros contadores de la fila agregada `cpu` de
`/proc/stat` del anfitrión cada segundo de reloj monotónico. Acepta intervalos
de 0,95 a 1,10 s. Para cada intervalo, `T` es la suma de sus ocho deltas y
`B = T − Δidle − Δiowait`. El campo `cpu` mide `100 × B / T`, la CPU usada
según Hostinger e incluye `steal`. Al 55 % se congela la tarea y al 60 % se
detiene. Un contador inválido o una medición vencida también detiene el trabajo.
La reanudación exige un minuto continuo por debajo del 40 % y una cuota menor.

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
