"""OBS-01. Comprueba las conexiones TSX estáticas, sin instalar el frontend.

Revisa imports ES y atributos explícitos de componentes JSX. La visibilidad,
los permisos efectivos y el comportamiento al pulsar requieren pruebas de UI.
"""
from pathlib import Path
import posixpath
import re
import sys

SRC = "frontend/src/"
LEADS = SRC + "app/dashboard/leads/page.tsx"
EVENTOS = SRC + "app/dashboard/events/[id]/page.tsx"
PROGRAMAS = SRC + "app/dashboard/programs/[id]/page.tsx"
DIALOGO = SRC + "components/ObservationHistoryModal.tsx"
LISTA = SRC + "components/crm-detail/ObservationListPreview.tsx"
PANEL = SRC + "components/LeadDetailPanel.tsx"
MOVIL = SRC + "components/ProgramParticipantMobileDetail.tsx"
ASISTENCIA = SRC + "components/programs/ProgramParticipantAttendanceSection.tsx"

# Origen, módulo importado, exportación y atributos de una misma instancia.
# En Programas hay dos diálogos con ámbitos diferentes en la misma página.
CONEXIONES = [
    (LEADS, LISTA, "ObservationListPreview", {"onHistory"}),
    (LEADS, LISTA, "ObservationListHistory", {"leadId"}),
    (EVENTOS, LISTA, "ObservationListPreview", {"onHistory"}),
    (EVENTOS, LISTA, "ObservationListHistory", {"participantId", "eventId"}),
    (LISTA, DIALOGO, "default", {"isOpen", "observations"}),
    (LEADS, PANEL, "default", {"lead"}),
    (PANEL, DIALOGO, "default", {"leadId", "isOpen"}),
    (PROGRAMAS, DIALOGO, "default", {"programParticipantId", "isOpen"}),
    (PROGRAMAS, DIALOGO, "default", {"attendanceContext", "protectDraftOnClose", "isOpen"}),
    (PROGRAMAS, ASISTENCIA, "default", {"programId", "participantId"}),
    (ASISTENCIA, DIALOGO, "default", {"attendanceContext", "isOpen"}),
    (MOVIL, DIALOGO, "default", {"programParticipantId", "isOpen"}),
]

# Extraer imports y ocultar comentarios y cadenas antes de buscar JSX.
_TEXTO = re.compile(
    r"""\bimport\s+(?P<nombres>[\w$*,\s{}]+?)\s+from\s+['"](?P<ruta>[^'"\n]+)['"]"""
    r"""|//[^\n]*|/\*[\s\S]*?\*/|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'|`(?:\\.|[^`\\])*`"""
)
_TOKEN = re.compile(r"[{}>]|[\w$-]+")
_ANULADO = re.compile(r"\s*=\s*\{\s*(?:null|false|undefined)\s*}")


def _analizar(origen: str, texto: str):
    imports = {}

    def extraer(m):
        if m["ruta"] and not re.match(r"type\s", m["nombres"]):
            ruta = m["ruta"]
            if ruta.startswith("@/"):
                ruta = SRC + ruta[2:]
            elif ruta.startswith("."):
                ruta = posixpath.normpath(posixpath.join(posixpath.dirname(origen), ruta))
            modulo = ruta.removesuffix(".tsx") + ".tsx"
            principal, _, otros = m["nombres"].partition("{")
            alias = principal.strip().removesuffix(",").strip()
            if re.fullmatch(r"[\w$]+", alias):
                imports[modulo, "default"] = alias
            for nombre in otros.strip().removesuffix("}").split(","):
                partes = nombre.split()
                if len(partes) == 1 or (len(partes) == 3 and partes[1] == "as"):
                    imports[modulo, partes[0]] = partes[-1]
        return " "

    codigo = _TEXTO.sub(extraer, texto)
    return imports, codigo


def _atributos(codigo: str, alias: str):
    # Ignorar las flechas y nombres internos de expresiones como onClose={() => ...}.
    for inicio in re.finditer(r"<" + re.escape(alias) + r"(?=[\s/>])", codigo):
        nivel = 0
        atributos = set()
        for token in _TOKEN.finditer(codigo, inicio.end()):
            valor = token[0]
            if valor == "{":
                nivel += 1
            elif valor == "}":
                nivel -= 1
            elif not nivel:
                if valor == ">":
                    yield atributos
                    break
                if not _ANULADO.match(codigo, token.end()):
                    atributos.add(valor)


def verificar(root: Path) -> list[str]:
    errores = []
    fuentes = {}
    for ruta in sorted({r for origen, destino, _, _ in CONEXIONES for r in (origen, destino)}):
        try:
            texto = (root / ruta).read_text(encoding="utf-8")
        except (OSError, UnicodeError):
            errores.append(f"OBS-01 · No se pudo leer {ruta}")
            continue
        fuentes[ruta] = _analizar(ruta, texto)

    if DIALOGO in fuentes and not re.search(r"\bexport\s+(?:default\b|\{[^}]*\bas\s+default\b)", fuentes[DIALOGO][1]):
        errores.append(f"OBS-01 · Falta la exportación por defecto del diálogo en {DIALOGO}")

    for origen, destino, nombre, atributos in CONEXIONES:
        if origen not in fuentes or destino not in fuentes:
            continue
        imports, codigo = fuentes[origen]
        alias = imports.get((destino, nombre))
        if not alias or not any(atributos <= props for props in _atributos(codigo, alias)):
            errores.append(
                f"OBS-01 · {origen} debe importar y usar en JSX {nombre} de {destino} "
                f"con {', '.join(sorted(atributos))}. Revisa el acceso al historial compartido."
            )
    return errores


if __name__ == "__main__":
    fallos = verificar(Path(__file__).resolve().parents[2])
    if fallos:
        sys.exit("\n".join(fallos))
    print("OBS-01 · Conexiones de Observaciones verificadas en el código fuente.")
