"""Ejercita los controles instalados en Git, sin red ni cambios en el checkout."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

import observaciones
import reglas


class ControlGit(unittest.TestCase):
    def ejecutar(self, *args, falla=False):
        resultado = subprocess.run(args, cwd=self.repo, env=self.entorno, timeout=15,
                                   capture_output=True, text=True)
        salida = resultado.stdout + resultado.stderr
        self.assertEqual(resultado.returncode != 0, falla, salida)
        return salida

    def git(self, *args, **opciones):
        return self.ejecutar("git", *args, **opciones)

    def control(self, accion, **opciones):
        return self.ejecutar(sys.executable, "-B", "scripts/qa/control_reglas.py", accion, **opciones)

    def escribir(self, ruta, contenido):
        archivo = self.repo / ruta
        archivo.parent.mkdir(parents=True, exist_ok=True)
        archivo.write_text(contenido, encoding="utf8")

    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.repo = Path(tmp.name) / "copia de prueba"
        self.repo.mkdir()
        self.entorno = dict(PATH=os.environ["PATH"], HOME=tmp.name, GIT_CONFIG_NOSYSTEM="1",
                            GIT_CONFIG_GLOBAL=os.devnull, GIT_ALLOW_PROTOCOL="file")
        self.git("init", "-q", "-b", "main")
        self.git("config", "user.name", "QA")
        self.git("config", "user.email", "qa@example.invalid")
        for ruta in ("AGENTS.md", "backend/AGENTS.md", "frontend/AGENTS.md",
                     ".github/agents/implementacion.agent.md", ".github/agents/speckit.tasks.agent.md",
                     ".specify/memory/constitution.md", ".specify/templates/tasks-template.md"):
            self.escribir(ruta, "reglas.py leer y reglas.py verificar")
        for nombre in ("quality-assurance", "backend-development", "frontend-development", "interface-design-system"):
            self.escribir(reglas.guia(nombre), "QA")
        indice = {}
        for area in ("observaciones", "contactos", "leads", "eventos", "programas", "seguridad"):
            doc = f"docs/reglas/{area}.md"
            self.escribir(doc, area)
            indice[area] = dict(documento=doc, patron="^frontend/src/", pruebas=["scripts/qa/test_control_reglas.py"])
        indice["observaciones"]["incluir"] = ["contactos", "leads", "eventos", "programas"]
        self.escribir(reglas.INDICE, json.dumps(indice))
        fuentes = {ruta for origen, destino, *_ in observaciones.CONEXIONES for ruta in (origen, destino)}
        for ruta in fuentes | {"scripts/qa/" + f for f in
                               ("control_reglas.py", "reglas.py", "observaciones.py", "test_control_reglas.py")}:
            (self.repo / ruta).parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(reglas.RAIZ / ruta, self.repo / ruta)
        self.git("add", ".")
        self.git("commit", "-qm", "base")

    def test_instalacion_repetida_y_retiro(self):
        self.control("instalar")
        self.control("instalar")
        self.control("estado")
        self.control("quitar")
        self.escribir(reglas.INDICE, "{}")
        self.git("commit", "-qam", "sin controles")

    def test_respeta_hook_existente(self):
        ruta = ".git/hooks/pre-push"
        self.escribir(ruta, "#!/bin/sh\nexit 0\n")
        (self.repo / ruta).chmod(0o755)
        self.control("instalar", falla=True)
        self.assertEqual((self.repo / ruta).read_text(), "#!/bin/sh\nexit 0\n")
        self.assertFalse((self.repo / ".git/hooks/pre-commit").exists())

    def test_respeta_directorio_personalizado(self):
        self.git("config", "core.hooksPath", "mis-hooks")
        self.control("instalar", falla=True)
        self.assertEqual(self.git("config", "--get", "core.hooksPath").strip(), "mis-hooks")

    def test_worktree_no_afecta_a_la_otra_copia(self):
        self.git("config", "extensions.worktreeConfig", "true")
        self.git("worktree", "add", "-q", "--detach", "../segunda", "HEAD")
        self.control("instalar")
        self.control("estado")
        self.git("-C", "../segunda", "config", "--get", "core.hooksPath", falla=True)
        self.control("quitar")
        self.git("config", "--get", "core.hooksPath", falla=True)

    def test_archivo_nuevo_sin_area_y_enlace_roto(self):
        self.control("instalar")
        self.escribir("backend/sin_regla.go", "package ejemplo")
        self.git("add", "backend/sin_regla.go")
        self.assertIn("Fuente sin regla", self.git("commit", "-qm", "sin regla", falla=True))
        self.git("restore", "--staged", "backend/sin_regla.go")
        self.escribir("docs/reglas/contactos.md", "[manual](manual-del-equipo.txt)")
        self.git("add", "docs/reglas/contactos.md")
        self.assertIn("Enlace roto", self.git("commit", "-qm", "enlace roto", falla=True))
        self.escribir("docs/reglas/manual-del-equipo.txt", "contenido")
        self.git("add", "docs/reglas/manual-del-equipo.txt")
        self.git("commit", "-qm", "enlace corregido")

    def test_commit_solo_valida_lo_preparado(self):
        self.control("instalar")
        self.escribir("memo.md", "válido")
        self.git("add", "memo.md")
        self.escribir(observaciones.DIALOGO, "export const sinDialogo = true")
        self.git("commit", "-qm", "válido")
        self.git("add", observaciones.DIALOGO)
        self.git("restore", "--source=HEAD", "--worktree", "--", observaciones.DIALOGO)
        self.assertIn("OBS-01", self.git("commit", "-qm", "inválido", falla=True))

    def test_no_se_puede_retirar_el_indice_de_una_rama_con_reglas(self):
        self.control("instalar")
        self.git("rm", "--cached", reglas.INDICE)
        self.assertIn("retirar el índice", self.git("commit", "-qm", "sin índice", falla=True))

    def test_otra_rama_no_reemplaza_el_verificador_instalado(self):
        self.control("instalar")
        self.git("switch", "-qc", "otra")
        self.escribir("scripts/qa/reglas.py", 'raise RuntimeError("No ejecutar esta copia")')
        self.git("commit", "-qam", "otro verificador")
        self.assertIn("distintos", self.control("estado", falla=True))

    def test_push_valida_la_revision_enviada_aunque_no_sea_head(self):
        self.git("init", "-q", "--bare", "../remoto.git")
        self.git("remote", "add", "origin", "../remoto.git")
        self.escribir(observaciones.DIALOGO, "export const sinDialogo = true")
        self.git("commit", "-qam", "inválido")
        self.git("branch", "otro")
        self.git("restore", "--source=HEAD^", "--worktree", "--", observaciones.DIALOGO)
        self.git("commit", "-qam", "válido")
        self.control("instalar")
        self.git("push", "origin", "main")
        self.assertIn("OBS-01", self.git("push", "origin", "otro", falla=True))
        self.assertEqual(self.git("ls-remote", "origin", "refs/heads/otro"), "")


if __name__ == "__main__":
    unittest.main()
