"""Contexto orientativo para Codex. No decide permisos ni guarda el parche."""
import json
from pathlib import Path
import re
import subprocess
import sys

RAIZ = Path(__file__).resolve().parents[2]
AVISO = (
    "Clarín · Antes de analizar, proponer o editar, incluso en solo lectura o para un TXT, "
    "consulta AGENTS.md y ejecuta desde la raíz python3 -B scripts/qa/reglas.py leer "
    "<rutas del producto>. Lee las reglas y cada SKILL.md indicado."
)
PENDIENTE = "No se pudo resumir todo el cambio. " + AVISO
CABECERA = re.compile(r"^\*\*\* (?:(?:Add|Update|Delete) File|Move to): (.+)$", re.M)
# El resumen incluye solamente rutas internas de guías y pruebas existentes.
REFERENCIA = re.compile(r"[-+] ([\w@./+\[\]-]+)")


def relativa(cwd: Path, nombre: str) -> str | None:
    texto = nombre
    if sys.platform == "win32":
        texto = nombre.replace("\\", "/")
        # Aceptar la unidad del repositorio solo en rutas absolutas locales.
        if re.match(r"^[A-Za-z]:/", texto):
            if texto[:2].casefold() != RAIZ.drive.casefold():
                return None
            texto = texto[2:]
    if not re.fullmatch(r"[\w@./+\[\] -]+", texto) or texto.startswith("//"):
        return None
    try:
        ruta = (cwd / nombre).resolve().relative_to(RAIZ)
    except (ValueError, OSError, RuntimeError):
        return None
    return ruta.as_posix() if ruta.parts else None


def resumen(parche: str, cwd: Path) -> str:
    rutas = {}
    parcial = False
    for nombre in CABECERA.findall(parche.replace("\r\n", "\n")):
        ruta = relativa(cwd, nombre)
        if not ruta:
            parcial = True
        else:
            rutas[ruta] = None
    if not rutas or len(rutas) > 100 or sum(map(len, rutas)) > 24000:
        return PENDIENTE

    lector = RAIZ / "scripts/qa/reglas.py"
    if lector.resolve() != lector:
        return PENDIENTE
    # Ningún comando de la sesión se evalúa. Las rutas son argumentos tras --.
    resultado = subprocess.run(
        [sys.executable, "-E", "-s", "-X", "utf8", "-B", str(lector), "leer", "--resumen", "--", *rutas],
        cwd=RAIZ, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
        encoding="utf-8", timeout=4,
    )
    if resultado.returncode:
        return PENDIENTE
    if resultado.stderr:
        # El selector avisa de rutas sin clasificar. No reenviar el texto del parche.
        parcial = True
    lineas = []
    for linea in resultado.stdout.splitlines():
        referencia = REFERENCIA.fullmatch(linea)
        if referencia:
            ruta = referencia[1]
            if relativa(RAIZ, ruta) == ruta and (RAIZ / ruta).is_file():
                lineas.append(linea)
    if not lineas:
        return PENDIENTE
    lista = "\n".join(dict.fromkeys(lineas))
    if len(lista) > 3600:
        lista = lista[:3600].rpartition("\n")[0]
        parcial = True
    return (PENDIENTE if parcial else AVISO) + "\nGuías (−) y pruebas (+) aplicables\n" + lista


def responder(datos: object) -> dict | None:
    if not isinstance(datos, dict):
        return None
    evento = datos.get("hook_event_name")
    if evento == "SessionStart":
        contexto = AVISO
    elif evento == "PreToolUse" and datos.get("tool_name") == "apply_patch":
        entrada = datos.get("tool_input")
        parche = entrada.get("command") if isinstance(entrada, dict) else None
        try:
            cwd = Path.cwd().resolve()
            if not cwd.is_relative_to(RAIZ):
                return None
            contexto = resumen(parche, cwd) if isinstance(parche, str) else PENDIENTE
        except (OSError, UnicodeError, RuntimeError, subprocess.TimeoutExpired):
            contexto = PENDIENTE
    else:
        return None
    return {"hookSpecificOutput": {"hookEventName": evento, "additionalContext": contexto}}


if __name__ == "__main__":
    try:
        respuesta = responder(json.load(sys.stdin.buffer))
    except (ValueError, RecursionError):
        respuesta = None
    if respuesta:
        print(json.dumps(respuesta))
