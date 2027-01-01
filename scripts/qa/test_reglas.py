"""Casos de regresión del índice, sin tocar el checkout de trabajo."""
import copy
import json
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

import reglas as r


class Reglas(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.indice = r.Indice()
        cls.archivos = r.lista_git("ls-files", "-z", "--cached", "--others", "--exclude-standard")

    def test_ventana_desde_todos_los_accesos(self):
        esperadas = {"observaciones", "leads", "eventos", "contactos", "programas", "seguridad"}
        for ruta in ("components/ObservationHistoryModal.tsx", "app/dashboard/events/[id]/page.tsx",
                     "app/dashboard/leads/page.tsx", "app/dashboard/programs/[id]/page.tsx",
                     "components/programs/ProgramParticipantAttendanceSection.tsx"):
            with self.subTest(ruta=ruta):
                areas, docs, pruebas, pendientes = self.indice.seleccionar({"frontend/src/" + ruta}, set())
                self.assertFalse(pendientes)
                self.assertFalse(esperadas - areas)
                self.assertIn("frontend/AGENTS.md", docs)
                self.assertIn("docs/reglas/observaciones.md", docs)
                self.assertIn("frontend/src/components/programs/ObservationHistoryModal.test.tsx", pruebas)

    def test_nombre_compartido_no_confunde_ambitos(self):
        for ruta, incluir, excluir in [
            ("backend/internal/mcp/events_worker.go", "mcp", "eventos"),
            ("backend/internal/whatsapp/private_history_worker.go", "chats", "utilitarios"),
            ("frontend/src/components/meta/Campaigns.tsx", "meta", "difusiones"),
            ("frontend/src/components/settings/CloudTemplateEditor.tsx", "whatsapp-api", "plantillas"),
            (".github/workflows/reglas-clarin.yml", "entrega", "tareas"),
            ("frontend/src/app/dashboard/bots/page.tsx", "agentes-ia", "automatizaciones"),
        ]:
            with self.subTest(ruta=ruta):
                areas = self.indice.directas(ruta)
                self.assertIn(incluir, areas)
                self.assertNotIn(excluir, areas)

    def test_los_controles_tambien_seleccionan_sus_pruebas(self):
        for ruta in ("scripts/qa/control_reglas.py", ".github/workflows/reglas-clarin.yml",
                     ".codex/hooks.json", "docs/reglas/indice.json"):
            with self.subTest(ruta=ruta):
                pruebas = self.indice.seleccionar({ruta}, self.archivos)[2]
                self.assertTrue({"scripts/qa/test_control_reglas.py", "scripts/qa/test_reglas.py",
                                 "scripts/qa/test_gancho_reglas.py", "scripts/qa/test_observaciones.py"}
                                <= pruebas)

    def test_rutas_nuevas_e_ignoradas(self):
        nueva = "frontend/src/components/chat/Nuevo.tsx"
        desconocida = "frontend/src/components/futuro/Nuevo.tsx"
        areas, docs, _, pendientes = self.indice.seleccionar({nueva, desconocida}, set())
        self.assertTrue({"chats", "contactos", "seguridad"} <= areas)
        self.assertIn(r.guia("chat-whatsapp-experience"), docs)
        self.assertEqual(pendientes, {desconocida})
        for ruta in ["backend/internal/a_test.go", "frontend/src/a.test.tsx", "frontend/vendor/lib.ts"]:
            self.assertFalse(r.fuente(ruta))

    def test_cambios_transversales_de_go(self):
        for ruta in ["backend/internal/service/service.go", "backend/internal/repository/repository.go",
                     "backend/internal/api/server.go"]:
            areas = self.indice.seleccionar({ruta}, set())[0]
            self.assertTrue({"leads", "eventos", "contactos", "chats", "dispositivos", "difusiones"} <= areas)
        areas = self.indice.seleccionar({"backend/internal/api/ai_bot_worker.go"}, set())[0]
        self.assertTrue({"agentes-ia", "whatsapp-api", "dispositivos", "chats"} <= areas)

    def test_consumidor_y_dependencia_local_sin_listarlos(self):
        with TemporaryDirectory() as tmp, patch.object(r, "RAIZ", Path(tmp)):
            origen = "frontend/src/components/comun/MiFicha.tsx"
            acceso = "frontend/src/components/programs/Alumno.tsx"
            destino = r.RAIZ / acceso
            destino.parent.mkdir(parents=True)
            for ruta in ("../comun/MiFicha", "@/components/comun/MiFicha"):
                destino.write_text(f'import Ficha from "{ruta}"')
                self.assertIn("programas", self.indice.seleccionar({origen}, {acceso})[0])
            destino.write_text("const chat = import('@/components/chat/ChatPanel')")
            self.assertIn("chats", self.indice.seleccionar({acceso}, {acceso})[0])
            otro = r.RAIZ / "backend/internal/mismo.go"
            otro.parent.mkdir(parents=True)
            otro.write_text('import (\n wa "github.com/naperu/clarin/internal/whatsappcloud"\n)')
            self.assertIn("whatsapp-api", self.indice.seleccionar({"backend/internal/mismo.go"}, set())[0])

    def test_guia_local_en_carpeta_de_destino(self):
        local = "frontend/src/components/chat/AGENTS.md"
        _, docs, _, _ = self.indice.seleccionar(
            {"frontend/src/components/chat/NuevaVista.tsx"}, {local, "frontend/src/app/AGENTS.md"})
        self.assertIn(local, docs)
        self.assertNotIn("frontend/src/app/AGENTS.md", docs)

    def test_referencia_a_otra_regla_borrada(self):
        with TemporaryDirectory() as tmp, patch.object(r, "RAIZ", Path(tmp)):
            archivo = r.RAIZ / "docs/reglas/acceso.md"
            archivo.parent.mkdir(parents=True)
            archivo.write_text("[Contacto](contacto.md#origen) y [Web](https://example.com)")
            self.assertEqual(len(r.verificar_enlaces({"docs/reglas/acceso.md"})), 1)
            (archivo.parent / "contacto.md").write_text("# Origen")
            self.assertEqual(r.verificar_enlaces({"docs/reglas/acceso.md", "docs/reglas/contacto.md"}), [])

    def test_indice_invalido(self):
        with TemporaryDirectory() as tmp:
            fichero = Path(tmp) / "indice.json"
            for cambio in ({"incluir": ["fantasma"]}, {"incluir": ["leads"]},
                           {"pruebas": []}, {"pruebas": ["AGENTS.md"]},
                           {"documento": "../externo.md"}, {"patron": ""}, {"inclur": ["otra"]}):
                reglas = copy.deepcopy(self.indice.reglas)
                reglas["contactos"].update(cambio)
                fichero.write_text(json.dumps(reglas))
                with self.subTest(cambio=cambio), self.assertRaises(ValueError):
                    r.Indice(fichero)
            fichero.write_text('{"a": {}, "a": {}}')
            with self.assertRaisesRegex(ValueError, "repetida"):
                r.Indice(fichero)

    def test_documento_y_prueba_ausentes(self):
        regla = self.indice.reglas["observaciones"]
        for ruta in [regla["documento"], regla["pruebas"][0]]:
            with self.subTest(ruta=ruta):
                errores = self.indice.verificar(self.archivos - {ruta})
                self.assertTrue(any(ruta in err for err in errores), errores)

    def test_presupuesto_de_arranque_y_override(self):
        with TemporaryDirectory() as tmp, patch.object(r, "RAIZ", Path(tmp)):
            datos = {"AGENTS.md": "reglas.py leer y reglas.py verificar\n" + ("á" * 16000),
                     "frontend/AGENTS.md": "x" * 900, "frontend/AGENTS.override.md": "x" * 900}
            for p in (".github/agents/implementacion.agent.md", ".specify/memory/constitution.md",
                      ".github/agents/speckit.tasks.agent.md", ".specify/templates/tasks-template.md"):
                datos[p] = "pruebas obligatorias"
            for ruta, texto in datos.items():
                fichero = r.RAIZ / ruta
                fichero.parent.mkdir(parents=True, exist_ok=True)
                fichero.write_text(texto, encoding="utf8")
            errores = r.verificar_instrucciones(set(datos))
            self.assertTrue(any("exceden" in e for e in errores))
            self.assertTrue(any("oculta" in e for e in errores))

    def test_git_renombre_borrado_y_archivo_sin_seguimiento(self):
        with TemporaryDirectory() as tmp, patch.object(r, "RAIZ", Path(tmp)):
            def git(*args):
                subprocess.run(["git", "-c", "user.name=QA", "-c", "user.email=qa@example.invalid",
                                "-c", "commit.gpgsign=false", *args], cwd=tmp, check=True, capture_output=True)
            git("init", "-q")
            for nombre in ("viejo.ts", "baja.go"):
                (r.RAIZ / nombre).write_text("prueba")
            base = r.RAIZ / r.INDICE
            base.parent.mkdir(parents=True)
            base.write_text(json.dumps(self.indice.reglas))
            git("add", ".")
            git("commit", "-qm", "base")
            git("mv", "viejo.ts", "nombre con espacios.ts")
            (r.RAIZ / "baja.go").unlink()
            (r.RAIZ / "nuevo.ts").write_text("nuevo")
            self.assertEqual(r.diferencia("HEAD"), {"viejo.ts", "nombre con espacios.ts", "baja.go", "nuevo.ts"})
            indice = r.Indice(base)
            prueba = indice.reglas["observaciones"]["pruebas"].pop()
            self.assertTrue(any(prueba in a for a in r.revisar_retiros(indice, "HEAD")))


if __name__ == "__main__":
    unittest.main()
