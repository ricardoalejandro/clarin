"""Seleccionar los acuerdos de Clarín antes de editar y comprobarlos en el PR."""
from __future__ import annotations

import argparse
import json
import os
from pathlib import Path, PurePosixPath
import posixpath
import re
import subprocess
import sys

from observaciones import verificar as verificar_observaciones


RAIZ = Path(__file__).resolve().parents[2]
INDICE = "docs/reglas/indice.json"
PRESUPUESTO = 32 * 1024
PRUEBA = re.compile(r"(?:_test\.go|\.(?:spec|test)\.[cm]?[jt]sx?|/test_[^/]+\.py)$")
PAQUETES_GO = re.compile(
    r'(?m)^\s*(?:[\w.]+\s+)?"github\.com/naperu/clarin/internal/'
    r'(aibot|agentfile|kommo|mcp|metastudio|storage|utilities|whatsapp|whatsappcloud|whiteboard)"'
)
IMPORTACION = re.compile(
    r"""(?:\bfrom\s*|\bimport\s*(?:\(\s*)?)['"]((?:@/|\.{1,2}/)[^'"\n]+)['"]"""
)


def git(*args: str) -> str:
    return subprocess.check_output(["git", *args], cwd=RAIZ).decode("utf-8", "surrogateescape")


def lista_git(*args: str) -> set[str]:
    return set(git(*args).split("\0")) - {""}


def diferencia(base: str) -> set[str]:
    ref = git("rev-parse", "--verify", "--end-of-options", base + "^{commit}").strip()
    inicio = git("merge-base", ref, "HEAD").strip()
    # Sin detectar renombres, ambas rutas cuentan. Incluye índice y árbol de trabajo.
    return (lista_git("diff", "-z", "--name-only", "--no-renames", inicio, "--")
            | lista_git("ls-files", "-z", "--others", "--exclude-standard"))


def unica(pares):
    resultado = {}
    for nombre, valor in pares:
        if nombre in resultado:
            raise ValueError(f"Clave repetida en el índice: {nombre}")
        resultado[nombre] = valor
    return resultado


def guia(nombre: str) -> str:
    return f".codex/skills/clarin-{nombre}/SKILL.md"


def fuente(ruta: str) -> bool:
    return (ruta.startswith(("backend/", "frontend/src/"))
            and ruta.endswith((".go", ".ts", ".tsx"))
            and not ruta.endswith("_test.go") and ".test." not in ruta)


def internos(ruta: str) -> set[str]:
    """Importaciones locales de TS, incluidas las relativas y el alias de src."""
    archivo = RAIZ / ruta
    if not archivo.is_file() or not archivo.resolve().is_relative_to(RAIZ):
        return set()
    resultados = set()
    for nombre in IMPORTACION.findall(archivo.read_text(encoding="utf8")):
        if nombre.startswith("@/"):
            nombre = "frontend/src/" + nombre[2:]
        else:
            nombre = posixpath.join(posixpath.dirname(ruta), nombre)
        resultados.add(posixpath.splitext(posixpath.normpath(nombre))[0]
                       if nombre.endswith((".tsx", ".ts")) else posixpath.normpath(nombre))
    return resultados


def relacionados(rutas: set[str], archivos: set[str]) -> set[str]:
    """Incluye consumidores directos y entradas de módulos compartidos sin recorrer ciclos."""
    objetivos = {posixpath.splitext(p)[0] for p in rutas
                 if p.startswith("frontend/src/") and p.endswith((".ts", ".tsx"))}
    extras = set()
    for ruta in rutas:
        archivo = RAIZ / ruta
        if (ruta.startswith("backend/") and ruta.endswith(".go") and archivo.is_file()
                and archivo.resolve().is_relative_to(RAIZ)):
            for paquete in PAQUETES_GO.findall(archivo.read_text(encoding="utf8")):
                extras.add("backend/internal/" + paquete + "/")
    if not objetivos:
        return extras
    for archivo in archivos:
        if not fuente(archivo) or not archivo.startswith("frontend/src/"):
            continue
        deps = internos(archivo)
        if deps & objetivos:
            extras.add(archivo)
        if archivo in rutas:
            extras.update(dep for dep in deps if dep.startswith("frontend/src/components/"))
    return extras - rutas


class Indice:
    def __init__(self, archivo: Path = RAIZ / INDICE):
        self.reglas = json.loads(archivo.read_text(encoding="utf8"), object_pairs_hook=unica)
        self.patrones = {}
        self.por_archivo = {}
        for nombre, regla in self.reglas.items():
            if not re.fullmatch(r"[a-z][a-z0-9-]*", nombre) or not isinstance(regla, dict):
                raise ValueError(f"Regla inválida: {nombre}")
            doc = regla["documento"]
            if (doc in self.por_archivo or not doc.endswith(".md")
                    or not doc.startswith(("docs/", ".codex/skills/")) or ".." in doc.split("/")):
                raise ValueError(f"Documento repetido o inválido: {doc}")
            if set(regla) - {"documento", "patron", "incluir", "guias", "pruebas"}:
                raise ValueError(f"Campo desconocido en {nombre}")
            for clave in ("incluir", "guias", "pruebas"):
                items = regla.get(clave, [])
                if (not isinstance(items, list) or not all(isinstance(x, str) and x for x in items)
                        or len(items) != len(set(items))):
                    raise ValueError(f"Lista inválida en {nombre}.{clave}")
            if any(not PRUEBA.search(f) for f in regla.get("pruebas", [])):
                raise ValueError(f"Referencia de prueba inválida en {nombre}")
            if nombre not in {"entrega", "procedimientos"} and not regla.get("pruebas"):
                raise ValueError(f"Faltan pruebas de {nombre}")
            self.por_archivo[doc] = nombre
            self.patrones[nombre] = re.compile(regla["patron"])
            if self.patrones[nombre].search(""):
                raise ValueError(f"Patrón vacío en {nombre}")
        for nombre in self.reglas:
            self.dependencias(nombre, ())

    def dependencias(self, nombre, pila):
        if nombre in pila or nombre not in self.reglas:
            raise ValueError("Dependencia circular o ausente: " + " → ".join((*pila, nombre)))
        resultado = {nombre}
        for dep in self.reglas[nombre].get("incluir", []):
            resultado.update(self.dependencias(dep, (*pila, nombre)))
        return resultado

    def directas(self, ruta):
        if ruta in self.por_archivo:
            return {self.por_archivo[ruta]}
        ruta = ruta.lower()
        return {k for k, patron in self.patrones.items() if patron.search(ruta)}

    def seleccionar(self, rutas, archivos):
        docs, pruebas = {"AGENTS.md"}, set()
        guias = {"quality-assurance"}
        areas, pendientes = set(), set()
        for ruta in rutas | relacionados(rutas, archivos):
            for carpeta in PurePosixPath(ruta).parents:
                for nombre in ("AGENTS.override.md", "AGENTS.md"):
                    local = str(carpeta / nombre)
                    if local in archivos:
                        docs.add(local)
                        break
            directas = self.directas(ruta)
            if ruta in rutas and fuente(ruta) and not directas:
                pendientes.add(ruta)
            if ruta.startswith("frontend/"):
                docs.add("frontend/AGENTS.md")
                guias.update(["frontend-development", "interface-design-system"])
            if ruta.startswith("backend/"):
                docs.add("backend/AGENTS.md")
                guias.add("backend-development")
            if ruta.startswith(("frontend/", "backend/")):
                areas.add("seguridad")
            for nombre in directas:
                areas.update(self.dependencias(nombre, ()))
        for nombre in areas:
            regla = self.reglas[nombre]
            docs.add(regla["documento"])
            guias.update(regla.get("guias", []))
            pruebas.update(regla.get("pruebas", []))
        return areas, docs | {guia(x) for x in guias}, pruebas, pendientes

    def verificar(self, archivos):
        errores = []
        # El llamante aporta los archivos existentes del checkout o del árbol exacto de Git.
        fuentes = {x for x in archivos if fuente(x)}
        if not fuentes:
            raise ValueError("No se encontraron fuentes. Comprueba el checkout.")
        pendientes = [f for f in fuentes if not self.directas(f)]
        print(f"Clasificación por ruta: {len(fuentes)-len(pendientes)}/{len(fuentes)} fuentes.")
        errores.extend("Fuente sin regla específica: " + ruta for ruta in sorted(pendientes))
        for nombre, regla in self.reglas.items():
            for ruta in [regla["documento"], *map(guia, regla.get("guias", [])), *regla.get("pruebas", [])]:
                comprobar_archivo(ruta, archivos, errores)
            if not any(self.patrones[nombre].search(p.lower()) for p in archivos):
                errores.append(f"Patrón sin coincidencias: {nombre}")
        for doc in (RAIZ / "docs/reglas").glob("*.md"):
            if doc.relative_to(RAIZ).as_posix() not in self.por_archivo:
                errores.append(f"Documento sin índice: {doc.name}")
        if "observaciones" not in self.reglas or not {"leads", "eventos", "programas", "contactos"}.issubset(
                self.dependencias("observaciones", ())):
            errores.append("OBS-01 no cubre todos sus consumidores")
        errores.extend(verificar_instrucciones(archivos))
        errores.extend(verificar_enlaces(archivos))
        errores.extend(verificar_observaciones(RAIZ))
        return errores


def comprobar_archivo(ruta, archivos, errores):
    path = RAIZ / ruta
    if (ruta not in archivos or not path.is_file() or path.resolve() != path
            or not path.resolve().is_relative_to(RAIZ) or not path.stat().st_size):
        errores.append(f"Falta un archivo local válido: {ruta}")


def verificar_enlaces(archivos):
    errores = []
    for ruta in sorted(archivos):
        if not ruta.endswith(".md") or not (
                ruta in {"AGENTS.md", "frontend/AGENTS.md", "backend/AGENTS.md"}
                or ruta.startswith(("docs/reglas/", "docs/decisiones/", "specs/005-reglas-por-ambito/"))):
            continue
        archivo = RAIZ / ruta
        if not archivo.is_file() or archivo.resolve() != archivo:
            errores.append(f"Falta el documento: {ruta}")
            continue
        texto = archivo.read_text(encoding="utf8")
        for enlace in re.findall(r"\]\(([^)\s]+)\)", texto):
            destino = enlace.split("#", 1)[0]
            if not destino or destino.startswith(("http:", "https:", "mailto:")):
                continue
            normal = posixpath.normpath(posixpath.join(posixpath.dirname(ruta), destino))
            if normal not in archivos:
                errores.append(f"Enlace roto en {ruta}: {destino}")
    return errores


def verificar_instrucciones(archivos):
    errores = []
    guias = {"AGENTS.md", "frontend/AGENTS.md", "backend/AGENTS.md"}
    guias.update(guia(x) for x in ("quality-assurance", "frontend-development",
                                  "interface-design-system", "backend-development"))
    for ruta in guias:
        comprobar_archivo(ruta, archivos, errores)
    for ruta in sorted(archivos):
        if Path(ruta).name not in {"AGENTS.md", "AGENTS.override.md"}:
            continue
        comprobar_archivo(ruta, archivos, errores)
        if Path(ruta).name == "AGENTS.override.md" and (RAIZ / ruta).with_name("AGENTS.md").is_file():
            errores.append(f"El archivo {ruta} oculta AGENTS.md")
        total = 0
        for carpeta in (RAIZ / ruta).parents:
            for nombre in ("AGENTS.override.md", "AGENTS.md"):
                p = carpeta / nombre
                if p.is_file():
                    total += p.stat().st_size
                    break
            if carpeta == RAIZ:
                break
        if total > PRESUPUESTO:
            errores.append(f"Instrucciones de inicio de {ruta} exceden {PRESUPUESTO} bytes")
    for ruta in ("AGENTS.md", ".github/agents/implementacion.agent.md",
                 ".specify/memory/constitution.md", ".github/agents/speckit.tasks.agent.md",
                 ".specify/templates/tasks-template.md"):
        texto = (RAIZ / ruta).read_text(encoding="utf8")
        if ruta == "AGENTS.md" and ("reglas.py leer" not in texto or "reglas.py verificar" not in texto):
            errores.append("Falta el procedimiento de lectura y verificación inicial")
        if re.search(r"tests (?:are )?optional|optional - only if tests|nunca usar archivos de migración", texto, re.I):
            errores.append(f"Instrucción obsoleta en {ruta}")
    return errores


def revisar_retiros(indice, base):
    """Una baja simultánea de la prueba y de su referencia también requiere revisión."""
    ref = git("rev-parse", "--verify", "--end-of-options", base + "^{commit}").strip()
    inicio = git("merge-base", ref, "HEAD").strip()
    if not git("ls-tree", "--name-only", inicio, "--", INDICE).strip():
        return []
    anterior = json.loads(git("show", f"{inicio}:{INDICE}"))
    avisos = []
    for area, regla in anterior.items():
        actual = indice.reglas.get(area)
        if actual is None:
            avisos.append(f"Se retira el área {area}")
            continue
        for campo in ("pruebas", "incluir"):
            for valor in sorted(set(regla.get(campo, [])) - set(actual.get(campo, []))):
                avisos.append(f"Se retira {area}.{campo}: {valor}")
    return avisos


def mostrar(indice, rutas, archivos, completo):
    areas, docs, pruebas, pendientes = indice.seleccionar(rutas, archivos)
    print("Áreas:", ", ".join(sorted(areas)) or "generales")
    for ruta in sorted(docs):
        print("-", ruta)
    for ruta in sorted(pruebas):
        print("+", ruta)
    if completo:
        for ruta in sorted(docs):
            if ruta.endswith("SKILL.md"):
                continue
            path = RAIZ / ruta
            if ruta not in archivos or path.resolve() != path or not path.is_relative_to(RAIZ):
                raise ValueError(f"Documento no válido: {ruta}")
            print(f"\n--- {ruta} ---\n{path.read_text(encoding='utf8')}")
        print("Lee también los procedimientos SKILL.md indicados. Revisa consumidores y permisos.")
    for ruta in sorted(pendientes):
        print("Revisar ruta sin clasificar:", repr(ruta), file=sys.stderr)
    return areas


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    comandos = parser.add_subparsers(dest="accion", required=True)
    leer = comandos.add_parser("leer", help="Consultar reglas para rutas previstas, relativas al directorio actual.")
    leer.add_argument("--resumen", action="store_true")
    leer.add_argument("rutas", nargs="+")
    cambios = comandos.add_parser("cambios", help="Comparar con el ancestro común e incluir cambios locales.")
    cambios.add_argument("--base", default="origin/main")
    comandos.add_parser("verificar", help="Validar el índice y los contratos estructurales.")
    args = parser.parse_args()
    indice = Indice()
    archivos = lista_git("ls-files", "-z", "--cached", "--others", "--exclude-standard")
    if args.accion == "verificar":
        errores = indice.verificar({p for p in archivos if (RAIZ / p).is_file()})
        for error in errores:
            print(error, file=sys.stderr)
        if not errores:
            print("Índice y conexiones de Observaciones verificados. Las pruebas funcionales se ejecutan por separado.")
        return int(bool(errores))
    if args.accion == "leer":
        rutas = {Path(p).resolve().relative_to(RAIZ).as_posix() for p in args.rutas}
        mostrar(indice, rutas, archivos, not args.resumen)
    else:
        rutas = diferencia(args.base)
        print(f"{len(rutas)} rutas modificadas, incluidas bajas y altas.")
        protegidas = [r for r in rutas if r in indice.por_archivo or r == INDICE
                      or r.endswith("AGENTS.md") or r.startswith((".codex/", ".github/workflows/", "scripts/qa/"))
                      or any(r in regla.get("pruebas", []) for regla in indice.reglas.values())]
        for ruta in sorted(protegidas):
            print("Revisión de regla o control:", repr(ruta))
        if INDICE in rutas:
            for aviso in revisar_retiros(indice, args.base):
                print("Requiere revisión:", repr(aviso))
        areas = mostrar(indice, rutas, archivos, False)
        probar = "observaciones" in areas and any(r.startswith("frontend/src/") for r in rutas)
        if os.getenv("GITHUB_OUTPUT"):
            with open(os.environ["GITHUB_OUTPUT"], "a", encoding="utf8") as salida:
                print(f"observaciones={str(probar).lower()}", file=salida)
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (KeyError, ValueError, TypeError, OSError, subprocess.CalledProcessError, re.error) as exc:
        sys.exit(f"No se pudieron validar las reglas: {exc}")
