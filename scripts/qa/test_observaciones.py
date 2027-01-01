"""Ensayos aislados del contrato de Observaciones, sin editar el árbol de trabajo."""
import tempfile
import unittest
from pathlib import Path

from observaciones import (
    ASISTENCIA, DIALOGO, EVENTOS, LEADS, LISTA, MOVIL, PANEL, PROGRAMAS,
    _analizar, verificar,
)

RAIZ = Path(__file__).resolve().parents[2]


class VentanaCompartida(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.copia = Path(tmp.name)
        for ruta in (ASISTENCIA, DIALOGO, EVENTOS, LEADS, LISTA, MOVIL, PANEL, PROGRAMAS):
            destino = self.copia / ruta
            destino.parent.mkdir(parents=True, exist_ok=True)
            destino.write_bytes((RAIZ / ruta).read_bytes())

    def test_clarin_conserva_las_entradas(self):
        self.assertEqual(verificar(self.copia), [])

    def test_desconexion_con_import_intacto_y_restauracion(self):
        for ruta, modulo, nombre in (
            (LEADS, LISTA, "ObservationListHistory"), (EVENTOS, LISTA, "ObservationListHistory"),
            (LEADS, LISTA, "ObservationListPreview"), (EVENTOS, LISTA, "ObservationListPreview"),
            (LEADS, PANEL, "default"), (PROGRAMAS, ASISTENCIA, "default"),
            (LISTA, DIALOGO, "default"), (PANEL, DIALOGO, "default"),
            (MOVIL, DIALOGO, "default"), (ASISTENCIA, DIALOGO, "default"),
        ):
            with self.subTest(ruta=ruta, modulo=modulo, nombre=nombre):
                archivo = self.copia / ruta
                original = archivo.read_text(encoding="utf-8")
                imports, _ = _analizar(ruta, original)
                etiqueta = imports[modulo, nombre]
                editado = original.replace("<" + etiqueta, "<DialogoAislado")
                archivo.write_text(editado, encoding="utf-8")
                self.assertTrue(any(ruta in e for e in verificar(self.copia)))
                archivo.write_text(original, encoding="utf-8")
        self.assertEqual(verificar(self.copia), [])

    def test_programa_y_asistencia_requieren_contextos_distintos(self):
        archivo = self.copia / PROGRAMAS
        original = archivo.read_text(encoding="utf-8")
        for campo in ("attendanceContext", "programParticipantId", "protectDraftOnClose"):
            with self.subTest(campo=campo):
                archivo.write_text(original.replace(campo, "desconectado"), encoding="utf-8")
                self.assertTrue(any(campo in e for e in verificar(self.copia)))

    def test_alias_relativos_y_comentarios(self):
        archivo = self.copia / MOVIL
        uso = '<Historial programParticipantId={id} onClose={() => cerrar()} isOpen />'
        inicio = 'import Historial from "./ObservationHistoryModal"\n'
        archivo.write_text(inicio + uso, encoding="utf-8")
        self.assertEqual(verificar(self.copia), [])
        for texto in (inicio + "/* " + uso + " */", "// " + inicio + uso,
                      inicio + repr(uso), inicio + uso.replace("Historial", "HistorialLocal"),
                      inicio.replace("./", "@/ajeno/") + uso,
                      inicio + uso.replace("isOpen", "isOpen={false}")):
            with self.subTest(texto=texto):
                archivo.write_text(texto, encoding="utf-8")
                self.assertTrue(any(MOVIL in e for e in verificar(self.copia)))

    def test_alias_de_exportacion_nombrada(self):
        (self.copia / EVENTOS).write_text("""
            import {
              ObservationListHistory as Historial,
              ObservationListPreview as Resumen
            } from '@/components/crm-detail/ObservationListPreview'
            const resumen = <Resumen onHistory={abrir} />
            const historial = <Historial participantId={id} eventId={evento} />
        """, encoding="utf-8")
        self.assertEqual(verificar(self.copia), [])

    def test_archivo_ausente(self):
        (self.copia / DIALOGO).unlink()
        self.assertTrue(any(DIALOGO in e for e in verificar(self.copia)))

    def test_dialogo_sin_exportacion(self):
        (self.copia / DIALOGO).write_text("// export default function Dialogo() {}", encoding="utf-8")
        self.assertTrue(any(DIALOGO in e for e in verificar(self.copia)))


if __name__ == "__main__":
    unittest.main()
