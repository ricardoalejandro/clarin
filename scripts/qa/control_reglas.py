"""Controles locales de Clarín para el índice de Git y las revisiones que se envían."""
from __future__ import annotations

import argparse
import os
from pathlib import Path
import re
import shlex
import subprocess
import sys
from tempfile import TemporaryDirectory

ARCHIVOS = ("control_reglas.py", "reglas.py", "observaciones.py")
GANCHOS = ("pre-commit", "pre-push")
ORIGEN = Path(__file__).resolve().parent


def git(*args):
    return subprocess.check_output(["git", *args]).decode("utf8", "surrogateescape").rstrip("\n")


def opcion(*args):
    consulta = subprocess.run(["git", "config", *args], stdout=subprocess.PIPE, text=True)
    if consulta.returncode == 1:
        return None
    consulta.check_returncode()
    return consulta.stdout.rstrip("\n")


def programa(directorio, evento):
    control = shlex.quote(str(directorio / "control_reglas.py"))
    return f'#!/bin/sh\nexec python3 -I -B {control} {evento}\n'.encode()


def configurar(accion):
    # No ocultar ganchos globales, gestionados por otra herramienta o de otros worktrees.
    raiz = Path(git("rev-parse", "--show-toplevel")).resolve()
    if ORIGEN != raiz / "scripts/qa":
        raise ValueError("Ejecuta el instalador del propio proyecto desde su copia de trabajo.")
    destino = Path(git("rev-parse", "--absolute-git-dir")) / "clarin-reglas"
    scope = "--worktree" if opcion("--bool", "extensions.worktreeConfig") == "true" else "--local"
    ruta = opcion("--get", "core.hooksPath")
    if ruta is not None and (ruta != str(destino) or opcion(scope, "--get", "core.hooksPath") != ruta):
        raise ValueError("Ya existe un core.hooksPath ajeno. Se conserva la configuración actual.")
    if destino.is_symlink():
        raise ValueError("El directorio de controles debe ser privado de Git.")
    if any((ORIGEN / n).is_symlink() for n in ARCHIVOS):
        raise ValueError("Los controles deben proceder de archivos locales sin enlaces.")
    contenido = {n: (ORIGEN / n).read_bytes() for n in ARCHIVOS}
    contenido.update({n: programa(destino, n) for n in GANCHOS})
    if destino.exists():
        if (set(p.name for p in destino.iterdir()) != set(contenido)
                or any(p.is_symlink() or not p.is_file() for p in destino.iterdir())
                or any((destino / n).read_bytes() != contenido[n] for n in GANCHOS)):
            raise ValueError("Directorio de controles modificado. Revísalo antes de continuar.")
    if accion == "quitar":
        if ruta is None:
            return
        git("config", scope, "--unset", "core.hooksPath")
        if destino.exists():
            for nombre in contenido:
                (destino / nombre).unlink()
            destino.rmdir()
        print("Controles locales retirados.")
        return
    if accion == "instalar" and ruta is None:
        existentes = Path(git("rev-parse", "--git-path", "hooks"))
        if any(not p.name.endswith(".sample") and os.access(p, os.X_OK)
               for p in existentes.glob("*")):
            raise ValueError("Hay ganchos de Git activos. Se conservan sin reemplazarlos.")
        if scope == "--local" and git("worktree", "list", "--porcelain").count("\nworktree "):
            raise ValueError("Configura worktreeConfig antes de instalar en una copia compartida.")
        if not destino.exists():
            with TemporaryDirectory(dir=destino.parent, prefix="preparar-reglas-") as tmp:
                for nombre, datos in contenido.items():
                    archivo = Path(tmp) / nombre
                    archivo.write_bytes(datos)
                    archivo.chmod(0o700 if nombre in GANCHOS else 0o600)
                Path(tmp).rename(destino)
        elif any((destino / n).read_bytes() != datos for n, datos in contenido.items()):
            raise ValueError("Hay otra instalación en el directorio de controles. Revísala primero.")
        git("config", scope, "core.hooksPath", str(destino))
    if opcion("--get", "core.hooksPath") != str(destino):
        raise ValueError("Sin controles locales. Revisa los scripts de QA y ejecuta instalar.")
    if (any((destino / n).read_bytes() != datos for n, datos in contenido.items())
            or any(not os.access(destino / n, os.X_OK) for n in GANCHOS)):
        raise ValueError("Controles distintos de esta copia. Revisa los cambios y usa quitar e instalar.")
    print("Controles locales activos y actualizados · pre-commit y pre-push.")


def resolver(ref):
    consulta = subprocess.run(["git", "rev-parse", "-q", "--verify", "--end-of-options",
                               ref + "^{commit}"], stdout=subprocess.PIPE, text=True)
    return consulta.stdout.strip() if consulta.returncode == 0 else None


def objetivos(evento):
    if evento == "pre-commit":
        yield git("write-tree"), resolver("HEAD")
        return
    for linea in sys.stdin:
        _, actual, destino, anterior = linea.split()
        if not destino.startswith("refs/heads/") or not actual.strip("0"):
            continue
        if not all(re.fullmatch(r"[0-9a-f]{40}|[0-9a-f]{64}", x) for x in (actual, anterior)):
            raise ValueError("Revisión de Git inválida.")
        base = resolver(anterior) if anterior.strip("0") else None
        yield actual, base or resolver("refs/remotes/origin/main") or resolver(actual + "^")


def extraer(arbol, raiz, reglas, rutas):
    # No hacer checkout, ejecutar filtros, extraer enlaces ni ejecutar código del árbol.
    from observaciones import CONEXIONES

    necesarios = {r for origen, destino, *_ in CONEXIONES for r in (origen, destino)}
    necesita_ts = rutas is None or any(
        r.startswith("frontend/src/") and r.endswith((".ts", ".tsx")) for r in rutas
    )
    archivos = set()
    objetos = []
    for entrada in git("ls-tree", "-rz", "--full-tree", arbol).split("\0"):
        if not entrada:
            continue
        meta, ruta = entrada.split("\t", 1)
        modo, _, oid = meta.split()
        if modo not in ("100644", "100755"):
            if reglas.fuente(ruta) or ruta.endswith(".md") or ruta == reglas.INDICE:
                raise ValueError(f"Se esperaba un archivo regular en {ruta!r}")
            continue
        archivos.add(ruta)
        if (ruta in necesarios or reglas.PRUEBA.search(ruta) or ruta.endswith(".md")
                or ruta == reglas.INDICE or ((rutas is None or ruta in rutas) and ruta.endswith(".go"))
                or (necesita_ts and ruta.startswith("frontend/src/") and reglas.fuente(ruta))):
            if Path(ruta).is_absolute() or ".." in Path(ruta).parts:
                raise ValueError("Ruta fuera del repositorio.")
            objetos.append((ruta, oid))
    with subprocess.Popen(["git", "cat-file", "--batch"], stdin=subprocess.PIPE,
                          stdout=subprocess.PIPE) as lector:
        for ruta, oid in objetos:
            lector.stdin.write((oid + "\n").encode())
            lector.stdin.flush()
            ref, tipo, longitud = lector.stdout.readline().split()
            if ref.decode() != oid or tipo != b"blob" or int(longitud) > 16 * 1024 * 1024:
                raise ValueError(f"Objeto de Git inesperado o demasiado grande en {ruta!r}")
            destino = raiz / ruta
            destino.parent.mkdir(parents=True, exist_ok=True)
            destino.write_bytes(lector.stdout.read(int(longitud)))
            if lector.stdout.read(1) != b"\n":
                raise ValueError(f"Lectura incompleta de {ruta!r}")
        lector.stdin.close()
        if lector.wait():
            raise ValueError("No se pudo leer el árbol de Git.")
    return archivos


def controlar(evento):
    # Python aislado solo importa el verificador revisado al instalar, incluso al cambiar de rama.
    sys.path.insert(0, str(ORIGEN))
    import reglas

    os.environ.update(GIT_NO_LAZY_FETCH="1", GIT_NO_REPLACE_OBJECTS="1")
    for arbol, base in objetivos(evento):
        if not git("ls-tree", "--name-only", arbol, "--", reglas.INDICE):
            historial = arbol if evento == "pre-push" else base
            if ((historial and git("log", "-1", "--format=%H", historial, "--", reglas.INDICE))
                    or (base and git("ls-tree", "--name-only", base, "--", reglas.INDICE))):
                raise ValueError("No se puede retirar el índice de reglas.")
            print("Revisión anterior al índice de reglas de Clarín.")
            continue
        with TemporaryDirectory(prefix="clarin-reglas-") as tmp:
            reglas.RAIZ = Path(tmp).resolve()
            rutas = None
            if base:
                cambios = git("diff", "-z", "--name-only", "--no-renames", base, arbol, "--")
                rutas = set(cambios.split("\0")) - {""}
            archivos = extraer(arbol, reglas.RAIZ, reglas, rutas)
            indice = reglas.Indice(reglas.RAIZ / reglas.INDICE)
            errores = indice.verificar(archivos)
            if errores:
                raise ValueError("\n".join(errores))
            areas, docs, pruebas, _ = indice.seleccionar(rutas if rutas is not None else archivos, archivos)
            print(f"Clarín · {evento} · {arbol[:10]} · {', '.join(sorted(areas)) or 'generales'}")
            for doc in sorted(docs):
                print("  -", repr(doc))
            print(f"{len(docs)} guías y {len(pruebas)} pruebas identificadas. Verificación estructural correcta.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("accion", choices=("instalar", "estado", "quitar", *GANCHOS))
    accion = parser.parse_args().accion
    try:
        if accion in GANCHOS:
            controlar(accion)
        else:
            configurar(accion)
    except (KeyError, ValueError, TypeError, OSError, subprocess.CalledProcessError, re.error) as exc:
        sys.exit(f"Control de Clarín · {exc}")
