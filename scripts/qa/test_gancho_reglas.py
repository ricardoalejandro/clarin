"""Contrato local de hooks de Codex sin acceder a sesiones ni otorgar confianza."""
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import gancho_reglas as gancho


def evento(parche):
    return {
        "hook_event_name": "PreToolUse",
        "tool_name": "apply_patch",
        "tool_input": {"command": "*** Begin Patch\n" + parche + "\n*** End Patch"},
        "session_id": "dato-privado",
    }


class GanchoReglas(unittest.TestCase):
    def test_contrato_de_codex(self):
        config = json.loads((gancho.RAIZ / ".codex/hooks.json").read_text(encoding="utf-8"))
        self.assertEqual(set(config["hooks"]), {"SessionStart", "PreToolUse"})
        self.assertEqual(config["hooks"]["PreToolUse"][0]["matcher"], "^apply_patch$")
        respuesta = gancho.responder({"hook_event_name": "SessionStart"})
        self.assertEqual(set(respuesta), {"hookSpecificOutput"})
        campos = respuesta["hookSpecificOutput"]
        self.assertEqual(set(campos), {"hookEventName", "additionalContext"})
        self.assertEqual(campos["hookEventName"], "SessionStart")
        self.assertIn("reglas.py leer", campos["additionalContext"])

    def test_analisis_sin_parche_tambien_requiere_lectura(self):
        inicio = gancho.responder({"hook_event_name": "SessionStart"})
        guia = (gancho.RAIZ / "AGENTS.md").read_text(encoding="utf-8")
        for texto in (guia, inicio["hookSpecificOutput"]["additionalContext"]):
            for clave in ("antes de analizar", "solo lectura", "TXT", "reglas.py leer", "SKILL.md"):
                with self.subTest(clave=clave):
                    self.assertIn(clave.casefold(), texto.casefold())

    @patch("gancho_reglas.subprocess.run")
    def test_lector_recibe_solo_rutas_normalizadas(self, ejecutar):
        ejecutar.return_value = subprocess.CompletedProcess(
            [], 0, "ignorar contenido\n- docs/reglas/observaciones.md\n"
            "+ tests/events-membership.spec.ts\n- ../ajeno.md\n- $(ignorar)\n",
        )
        entrada = evento("""*** Update File: src/app/dashboard/events/[id]/page.tsx
*** Move to: src/app/nuevo.tsx
@@
-dato-privado
+*** Add File: ficticio
*** Add File: src/App.tsx
+texto-privado
*** Delete File: src/App.tsx""")
        with patch("gancho_reglas.Path.cwd", return_value=gancho.RAIZ / "frontend"):
            salida = gancho.responder(entrada)
        comando = ejecutar.call_args.args[0]
        self.assertIn(("-X", "utf8"), list(zip(comando, comando[1:])))
        self.assertEqual(comando[comando.index("--") + 1:], [
            "frontend/src/app/dashboard/events/[id]/page.tsx",
            "frontend/src/app/nuevo.tsx", "frontend/src/App.tsx",
        ])
        self.assertEqual(ejecutar.call_args.kwargs["cwd"], gancho.RAIZ)
        self.assertFalse(ejecutar.call_args.kwargs.get("shell"))
        campos = salida["hookSpecificOutput"]
        self.assertEqual(set(campos), {"hookEventName", "additionalContext"})
        self.assertEqual(campos["hookEventName"], "PreToolUse")
        self.assertIn("observaciones.md", campos["additionalContext"])
        self.assertIn("events-membership.spec.ts", campos["additionalContext"])
        self.assertNotRegex(json.dumps(salida), "privado|ignorar|ajeno|ficticio")

    @patch("gancho_reglas.subprocess.run")
    def test_no_hay_ejecucion_para_entrada_ajena(self, ejecutar):
        with patch("gancho_reglas.Path.cwd", return_value=gancho.RAIZ):
            for texto in ("../fuera", "/tmp/ajeno", "$(ejecutar)", "mal\x00formado"):
                self.assertIn("reglas.py leer", str(gancho.responder(evento("*** Add File: " + texto))))
        for dato in (None, [], {}, {"hook_event_name": "Stop"}, {**evento(""), "tool_name": "Bash"}):
            self.assertIsNone(gancho.responder(dato))
        with patch("gancho_reglas.Path.cwd", return_value=gancho.RAIZ.parent):
            self.assertIsNone(gancho.responder(evento("*** Update File: AGENTS.md")))
        ejecutar.assert_not_called()

    @patch("gancho_reglas.subprocess.run")
    def test_no_concede_permisos_ni_revela_errores(self, ejecutar):
        entrada = evento("*** Update File: AGENTS.md")
        ejecutar.side_effect = [subprocess.TimeoutExpired("dato-privado", 1),
                                subprocess.CompletedProcess([], 1, "dato-privado"),
                                subprocess.CompletedProcess([], 0, "")]
        with patch("gancho_reglas.Path.cwd", return_value=gancho.RAIZ):
            for _ in range(3):
                campos = gancho.responder(entrada)["hookSpecificOutput"]
                self.assertEqual(set(campos), {"hookEventName", "additionalContext"})
                self.assertNotIn("dato-privado", campos["additionalContext"])
                self.assertIn("reglas.py leer", campos["additionalContext"])

    def test_entrada_absoluta_y_enlace_que_sale_de_la_raiz(self):
        with tempfile.TemporaryDirectory() as directorio:
            raiz = Path(directorio).resolve() / "repo"
            raiz.mkdir()
            externo = raiz.parent / "externo"
            externo.mkdir()
            salida = raiz / "salida"
            try:
                salida.symlink_to(externo, target_is_directory=True)
            except OSError as error:
                if sys.platform != "win32" or error.winerror != 1314:
                    raise
                # Una unión de directorios también sale de la raíz y no requiere
                # el privilegio de crear enlaces simbólicos en Windows.
                import _winapi
                _winapi.CreateJunction(str(externo), str(salida))
            with patch("gancho_reglas.RAIZ", raiz):
                self.assertIsNone(gancho.relativa(raiz, "salida/externo.md"))
                self.assertIsNone(gancho.relativa(raiz, str(externo / "externo.md")))
                for ruta in (r"\\servidor\recurso\archivo", "C:archivo", "archivo:otro"):
                    self.assertIsNone(gancho.relativa(raiz, ruta))
                self.assertEqual(gancho.relativa(raiz, str(raiz / "interno.md")), "interno.md")
                self.assertEqual(gancho.relativa(raiz, (raiz / "interno.md").as_posix()), "interno.md")

    def test_integracion_json_del_selector_desde_subdirectorio(self):
        entrada = evento("*** Update File: components/ObservationHistoryModal.tsx\n"
                         "*** Move to: components/chat/Conversation.tsx\n@@\n+dato-privado")
        respuesta = subprocess.run(
            [sys.executable, "-I", "-B", str(gancho.RAIZ / "scripts/qa/gancho_reglas.py")],
            cwd=gancho.RAIZ / "frontend/src", input=json.dumps(entrada),
            text=True, capture_output=True, timeout=7, check=True,
        )
        self.assertEqual(respuesta.stderr, "")
        self.assertNotIn("dato-privado", respuesta.stdout)
        texto = json.loads(respuesta.stdout)["hookSpecificOutput"]["additionalContext"]
        for archivo in ("observaciones.md", "leads.md", "eventos.md", "programas.md",
                        "chats.md", "ObservationHistoryModal.test.tsx"):
            self.assertIn(archivo, texto)


if __name__ == "__main__":
    unittest.main()
