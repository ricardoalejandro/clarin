import { MM_TO_PX } from '@/lib/fabric/constants'

export const DESIGN_PALETTES = {
  navy: { name: 'Marino y oro', ink: '#142C49', accent: '#BC8B3C', soft: '#F3E8D2', paper: '#FFFDFA' },
  jade: { name: 'Jade', ink: '#103F42', accent: '#269483', soft: '#DFF2EC', paper: '#FBFEFD' },
  clay: { name: 'Terracota', ink: '#522936', accent: '#C05E45', soft: '#FBE5D6', paper: '#FFFAF4' },
  violet: { name: 'Violeta', ink: '#2F255B', accent: '#8164C7', soft: '#EAE4FA', paper: '#FDFCFF' },
}

export type DesignPalette = keyof typeof DESIGN_PALETTES
export const DOCUMENT_DESIGNS = {
  certificate: { name: 'Certificado de participación', format: 'A4 horizontal', width: 297, height: 210, palette: 'navy' },
  record: { name: 'Ficha de inscripción', format: 'A4 vertical', width: 210, height: 297, palette: 'jade' },
  invitation: { name: 'Invitación a evento', format: 'A5 vertical', width: 148, height: 210, palette: 'clay' },
  pass: { name: 'Credencial de acceso', format: 'Tarjeta', width: 85, height: 55, palette: 'violet' },
  diploma: { name: 'Diploma de mérito', format: 'A4 horizontal', width: 297, height: 210, palette: 'jade' },
  talk: { name: 'Ciclo de charlas', format: 'Cuadrado', width: 180, height: 180, palette: 'violet', output: 'square' },
  workshop: { name: 'Taller de cerámica', format: 'Vertical', width: 180, height: 225, palette: 'clay', output: 'portrait' },
  bookfair: { name: 'Feria del libro', format: 'Historia', width: 180, height: 320, palette: 'navy', output: 'story' },
} as const
export type DocumentDesign = keyof typeof DOCUMENT_DESIGNS
export const designIds = Object.keys(DOCUMENT_DESIGNS) as DocumentDesign[]

// Keep the same 2 units/mm scene and export at exactly 3× for these pieces.
// No composer, account preferences or personal data are needed to start.
export function socialDesignSize(id: DocumentDesign) {
  const model = DOCUMENT_DESIGNS[id]
  if (!('output' in model)) return null
  return { format: model.output, width: model.width * MM_TO_PX * 3, height: model.height * MM_TO_PX * 3 }
}

type Point = { x: number; y: number }
type ObjectBase = { left: number; top: number; fill: string; elementName: string; strokeWidth: number }
type LabelOptions = {
  fieldName?: string
  fontFamily?: string
  fontWeight?: 'normal' | 'bold'
  fontStyle?: 'normal' | 'italic'
  textAlign?: 'left' | 'center' | 'right'
  charSpacing?: number
  fill?: string
  elementName?: string
}
export type DesignElement = ObjectBase & (
  | { type: 'Rect'; width: number; height: number; rx: number; ry: number }
  | { type: 'Circle'; radius: number }
  | { type: 'Polygon'; points: Point[] }
  | ({ type: 'DynamicText'; width: number; text: string; fontSize: number; isDynamic: boolean; elementType: 'text' } & LabelOptions)
)

export type DesignChoice = { id: DocumentDesign; palette: DesignPalette }
export const chooseDesign = (id: DocumentDesign): DesignChoice => ({ id, palette: DOCUMENT_DESIGNS[id].palette })

/**
 * Original compositions in the editor's scene units. These are plain V3
 * objects, so opening a design follows the same path as opening a saved file.
 * Only use fields resolved by documentGeneration for a standard contact.
 */
export function buildDocumentDesign({ id, palette }: DesignChoice) {
  const { width, height } = DOCUMENT_DESIGNS[id]
  const { ink, accent, soft, paper } = DESIGN_PALETTES[palette]
  const w = width * MM_TO_PX, h = height * MM_TO_PX
  const objects: DesignElement[] = []
  const fields = new Set<string>()
  const serif = 'Times New Roman'
  const centered = { textAlign: 'center' } as const
  function rect(left: number, top: number, width: number, height: number, fill: string, elementName: string, radius = 0) {
    objects.push({ type: 'Rect', left, top, width, height, fill, strokeWidth: 0, elementName, rx: radius, ry: radius })
  }
  function circle(cx: number, cy: number, radius: number, fill: string, elementName: string) {
    objects.push({ type: 'Circle', left: cx - radius, top: cy - radius, radius, fill, elementName, strokeWidth: 0 })
  }
  function polygon(coords: number[][], fill: string, elementName: string) {
    const left = Math.min(...coords.map(([x]) => x)), top = Math.min(...coords.map(([, y]) => y))
    const points = coords.map(([x, y]) => ({ x: x - left, y: y - top }))
    objects.push({ type: 'Polygon', left, top, points, fill, elementName, strokeWidth: 0 })
  }
  function star(cx: number, cy: number, radius: number, tips: number, ratio: number, fill: string, name: string) {
    polygon(Array.from({ length: tips * 2 }, (_, i) => {
      const angle = i * Math.PI / tips, r = i % 2 ? radius * ratio : radius
      return [cx + r * Math.sin(angle), cy - r * Math.cos(angle)]
    }), fill, name)
  }
  function label(text: string, left: number, top: number, width: number, fontSize: number, opts: LabelOptions = {}) {
    const { fieldName } = opts
    if (fieldName) fields.add(fieldName)
    objects.push({
      type: 'DynamicText', elementType: 'text', elementName: text, text: fieldName ? '{{' + fieldName + '}}' : text,
      left, top, width, fontSize, fill: ink, fontFamily: 'Arial', isDynamic: !!fieldName, strokeWidth: 0, ...opts,
    })
  }

  if (id === 'certificate') {
    const mid = w / 2
    // Four separate rules keep the center of the paper easy to select.
    for (const [inset, size] of [[19, 1], [23, .4]]) {
      rect(inset, inset, w - inset * 2, size, accent, 'Marco superior')
      rect(inset, h - inset - size, w - inset * 2, size, accent, 'Marco inferior')
      rect(inset, inset, size, h - inset * 2, accent, 'Marco izquierdo')
      rect(w - inset - size, inset, size, h - inset * 2, accent, 'Marco derecho')
    }
    for (const flip of [false, true]) {
      const corner = (vertices: number[][]) => flip ? vertices.map(([x, y]) => [w - x, h - y]) : vertices
      polygon(corner([[0, 0], [140, 0], [0, 112]]), ink, 'Esquina')
      polygon(corner([[0, 0], [140, 0], [58, 31]]), accent, 'Pliegue')
      polygon(corner([[0, 0], [58, 31], [0, 112]]), soft, 'Luz del pliegue')
      polygon(corner([[0, 3], [52, 32], [0, 105]]), ink, 'Detalle de esquina')
    }
    star(mid, 63, 24, 24, .88, accent, 'Sello')
    circle(mid, 63, 18.8, paper, 'Filete del sello')
    circle(mid, 63, 17.5, ink, 'Centro del sello')
    star(mid, 63, 11.5, 8, .48, accent, 'Estrella')
    star(mid, 63, 7.5, 4, .4, paper, 'Destello')
    label('CERTIFICADO', 47, 94, w - 94, 40, { ...centered, fontFamily: serif, charSpacing: 110 })
    label('DE PARTICIPACIÓN', 100, 145, w - 200, 10, { ...centered, fontWeight: 'bold', charSpacing: 340 })
    label('Se otorga el presente reconocimiento a', 72, 179, w - 144, 13, { ...centered, fontFamily: serif, fontStyle: 'italic' })
    label('Nombre completo', 40, 201, w - 80, 28, { ...centered, fontFamily: serif, fontStyle: 'italic', fieldName: 'nombre_completo' })
    rect(mid - 130, 245, 119, .7, accent, 'Línea izquierda')
    rect(mid + 11, 245, 119, .7, accent, 'Línea derecha')
    star(mid, 245, 5, 4, .5, accent, 'Ornamento')
    label('Por haber completado satisfactoriamente el programa', 67, 261, w - 134, 11, centered)
    label('Comunicación y liderazgo', 67, 279, w - 134, 17, { ...centered, fontFamily: serif, fontWeight: 'bold' })
    label('Fecha actual', 104, 335, 142, 11, { ...centered, fieldName: 'fecha_actual' })
    for (const [x, caption] of [[104, 'FECHA DE EMISIÓN'], [348, 'DIRECCIÓN ACADÉMICA']] as const) {
      rect(x, 355, 142, .6, accent, 'Línea de firma')
      label(caption, x, 363, 142, 7.3, { ...centered, fontWeight: 'bold', charSpacing: 160 })
    }
  } else if (id === 'record') {
    rect(0, 0, w, 95, ink, 'Cabecera')
    rect(0, 95, w, 4, accent, 'Franja')
    circle(364, 47, 29, accent, 'Círculo de cabecera')
    star(364, 47, 19, 8, .5, paper, 'Emblema')
    label('REGISTRO DE PARTICIPANTES', 28, 20, 288, 8, { fill: soft, fontWeight: 'bold', charSpacing: 180 })
    label('Ficha de inscripción', 27, 38, 302, 27, { fill: paper, fontFamily: serif })
    const section = (top: number, title: string) => {
      rect(28, top, w - 56, 25, soft, 'Fondo de sección', 4)
      label(title, 37, top + 7, w - 74, 9.5, { fontWeight: 'bold', charSpacing: 70 })
    }
    const field = (key: string, title: string, x: number, y: number, width: number) => {
      label(title.toUpperCase(), x, y, width, 7.5, { charSpacing: 110, fontWeight: 'bold' })
      label(title, x, y + 13, width, 11, { fieldName: key })
      rect(x, y + 32, width, .65, accent, 'Línea de ' + title.toLowerCase())
    }
    section(121, '01    Datos personales')
    field('nombre_completo', 'Nombre completo', 29, 159, 362)
    field('dni', 'DNI', 29, 204, 134)
    field('ocupacion', 'Ocupación', 184, 204, 207)
    section(256, '02    Contacto')
    field('telefono', 'Teléfono', 29, 294, 134)
    field('email', 'Correo electrónico', 184, 294, 207)
    field('direccion', 'Dirección', 29, 339, 362)
    section(390, '03    Observaciones')
    for (let i = 0; i < 3; i++) rect(29, 438 + i * 20, 362, .8, soft, 'Renglón')
    field('fecha_actual', 'Fecha de registro', 29, 512, 134)
    rect(216, 544, 175, .65, accent, 'Línea de firma')
    label('FIRMA', 216, 551, 175, 7, { ...centered, charSpacing: 110 })
  } else if (id === 'invitation') {
    rect(0, 0, w, 147, soft, 'Cabecera')
    circle(148, 73, 57, accent, 'Medallón')
    star(148, 73, 49, 18, .56, paper, 'Flor')
    circle(148, 73, 20, ink, 'Centro de la flor')
    star(148, 73, 15, 6, .45, soft, 'Destello')
    label('INVITACIÓN PERSONAL', 24, 169, 248, 8, { ...centered, charSpacing: 225, fontWeight: 'bold' })
    label('Encuentro abierto', 12, 188, 272, 28, { ...centered, fontFamily: serif })
    label('Nombre completo', 20, 237, 256, 16, { ...centered, fieldName: 'nombre_completo', fontFamily: serif, fontStyle: 'italic' })
    label('Te invitamos a compartir una jornada de ideas,', 15, 272, 266, 10, centered)
    label('conversación y nuevos proyectos.', 15, 286, 266, 10, centered)
    rect(122, 320, 52, .9, accent, 'Separador')
    label('24 DE ABRIL   ·   18:00', 24, 342, 248, 10, { ...centered, charSpacing: 100, fontWeight: 'bold' })
    label('Auditorio principal', 20, 366, 256, 11, centered)
  } else if (id === 'pass') {
    rect(0, 0, w, 32, ink, 'Cabecera')
    rect(0, h - 8, w, 8, accent, 'Franja')
    star(151, 16, 10, 8, .51, soft, 'Estrella')
    label('ACCESO GENERAL', 10, 12, 122, 7, { fill: paper, charSpacing: 170, fontWeight: 'bold' })
    label('Nombre completo', 10, 43, 150, 12, { fontWeight: 'bold', fieldName: 'nombre_completo' })
    label('Ocupación', 10, 76, 150, 8, { fieldName: 'ocupacion' })
  } else if (id === 'diploma') {
    rect(0, 0, 122, h, ink, 'Banda lateral')
    rect(122, 0, 5, h, accent, 'Filete de color')
    for (let i = 0; i < 9; i++) {
      const y = 188 + i * 24
      polygon([[0, y], [61, y + 30], [122, y], [122, y + 4], [61, y + 34], [0, y + 4]],
        i === 6 ? paper : accent, 'Trama ' + (i + 1))
    }
    polygon([[41, 82], [81, 82], [81, 148], [61, 134], [41, 148]], accent, 'Cinta')
    circle(61, 81, 39, soft, 'Medalla')
    circle(61, 81, 34, ink, 'Fondo de medalla')
    star(61, 81, 29, 16, .67, accent, 'Roseta')
    star(61, 81, 17, 4, .37, paper, 'Luz')
    label('FORMACIÓN CONTINUA', 165, 50, 360, 10, { fontWeight: 'bold', charSpacing: 275 })
    rect(166, 75, 41, 2.5, accent, 'Acento de título')
    label('Diploma', 163, 90, 380, 60, { fontFamily: serif })
    label('En reconocimiento al mérito de', 166, 177, 370, 14, { fontFamily: serif, fontStyle: 'italic' })
    label('Nombre completo', 165, 203, 399, 24, { fontFamily: serif, fontWeight: 'bold', fieldName: 'nombre_completo' })
    label('por su destacada participación en el ciclo de', 166, 255, 380, 12)
    label('Innovación y desarrollo de proyectos', 166, 275, 385, 16, { fontWeight: 'bold' })
    label('Fecha actual', 166, 336, 148, 12, { fieldName: 'fecha_actual' })
    for (const [x, caption] of [[166, 'FECHA DE EMISIÓN'], [386, 'COORDINACIÓN']] as const) {
      rect(x, 356, 152, .8, accent, 'Línea de firma')
      label(caption, x, 364, 155, 8, { fontWeight: 'bold', charSpacing: 140 })
    }
  } else if (id === 'talk') {
    rect(0, 0, w, h, ink, 'Fondo nocturno')
    const overline = { fontWeight: 'bold' as const, fill: soft, charSpacing: 160 }
    label('CICLO DE CHARLAS', 28, 29, 220, 11, overline)
    circle(272, 98, 58, accent, 'Órbita')
    circle(272, 98, 39, soft, 'Planeta')
    circle(285, 90, 31, ink, 'Eclipse')
    star(310, 58, 22, 4, .28, paper, 'Destello principal')
    star(217, 62, 9, 4, .32, paper, 'Destello')
    label('Ideas', 24, 83, 190, 64, { fill: paper, fontWeight: 'bold', charSpacing: -40 })
    label('en vivo', 24, 144, 307, 64, { fill: paper, fontWeight: 'bold', charSpacing: -40 })
    label('Diseño, cultura y tecnología', 29, 224, 305, 17, { fill: soft })
    rect(29, 267, w - 58, 1.5, accent, 'Divisor')
    label('18 JUN', 28, 287, 144, 22, { fontWeight: 'bold', fill: paper })
    label('19:00 h   /   Auditorio', 163, 295, 170, 14, { fill: paper, textAlign: 'right' })
  } else if (id === 'workshop') {
    rect(0, 0, w, 249, soft, 'Pared')
    circle(180, 147, 100, paper, 'Luz natural')
    circle(265, 74, 31, accent, 'Sol')
    circle(228, 166, 39, ink, 'Asa exterior')
    circle(228, 166, 26, paper, 'Asa interior')
    circle(171, 175, 72, accent, 'Cuerpo de la jarra')
    polygon([[137, 91], [205, 91], [201, 130], [141, 130]], accent, 'Cuello')
    rect(129, 82, 84, 15, ink, 'Borde de la jarra', 7)
    rect(123, 227, 96, 22, accent, 'Base de la jarra', 4)
    for (let i = 0; i < 7; i++) {
      const x = 115 + 16 * i
      polygon([[x, 189], [x + 8, 160], [x + 16, 189]], paper, 'Esmalte ' + (i + 1))
    }
    rect(112, 194, 118, 3, ink, 'Banda de esmalte')
    star(65, 104, 19, 4, .35, ink, 'Destello')
    star(87, 76, 9, 4, .35, accent, 'Reflejo')
    rect(0, 249, w, 3, ink, 'Mesa')
    label('TALLER PRESENCIAL', 27, 279, 308, 11, { ...centered, charSpacing: 220, fontWeight: 'bold' })
    label('Cerámica', 9, 301, 342, 50, { ...centered, fontFamily: serif, fontStyle: 'italic' })
    label('Modela y pinta tu primera pieza', 20, 363, 320, 15, centered)
    label('12 DE JULIO    /    10:00 H', 22, 407, 316, 11, { ...centered, fontWeight: 'bold', charSpacing: 110 })
  } else if (id === 'bookfair') {
    rect(0, 0, w, h, ink, 'Fondo de la historia')
    rect(0, 0, w, 11, accent, 'Franja superior')
    rect(0, h - 11, w, 11, accent, 'Franja inferior')
    label('ENTRADA LIBRE', 28, 96, w - 56, 12, { ...centered, fontWeight: 'bold', fill: soft, charSpacing: 255 })
    label('Feria', 12, 122, w - 24, 70, { ...centered, fill: paper, fontFamily: serif })
    label('del libro', 12, 181, w - 24, 67, { ...centered, fill: paper, fontFamily: serif, fontStyle: 'italic' })
    star(54, 172, 18, 4, .29, accent, 'Estrella izquierda')
    star(299, 143, 11, 4, .33, paper, 'Estrella derecha')
    star(283, 166, 5, 4, .33, accent, 'Destello')
    for (const side of [-1, 1]) {
      const leaf = (points: number[][]) => points.map(([x, y]) => [180 + side * x, y])
      polygon(leaf([[0, 340], [126, 310], [126, 397], [0, 420]]), accent, 'Tapa')
      polygon(leaf([[0, 332], [114, 304], [114, 386], [0, 415]]), paper, 'Página exterior')
      polygon(leaf([[0, 322], [99, 287], [99, 377], [0, 412]]), soft, 'Página intermedia')
      polygon(leaf([[0, 319], [78, 271], [78, 361], [0, 409]]), paper, 'Página interior')
      for (let line = 0; line < 5; line++) {
        const y = 325 + line * 12
        polygon(leaf([[11, y], [66, y - 34], [66, y - 32], [11, y + 2]]), accent, 'Línea de lectura')
      }
    }
    label('Del 7 al 10 de agosto', 22, 452, w - 44, 23, { ...centered, fill: paper, fontWeight: 'bold' })
    label('Plaza Mayor   ·   10:00 a 19:00 h', 16, 492, w - 32, 16, { ...centered, fill: soft })
  }
  return {
    page_width: width, page_height: height,
    page_orientation: width > height ? 'landscape' as const : 'portrait' as const,
    canvas_json: { version: 3, fabricJson: { objects }, background: { color: paper } },
    fields_used: Array.from(fields),
  }
}
