import type { AccessProfile } from './accountMCP'

export const contactToolGroups = [
  {
    title: 'Consultas',
    tools: [
      ['search_contacts', 'Buscar contactos'],
      ['lookup_contacts', 'Consultar por lotes y detectar duplicados'],
      ['get_contact', 'Ver la ficha y sus etiquetas'],
      ['list_contact_tags', 'Consultar el catálogo de etiquetas'],
      ['list_contact_observations', 'Leer observaciones'],
      ['get_contact_google_sync', 'Ver el estado de Google Contacts'],
    ],
  },
  {
    title: 'Cambios',
    tools: [
      ['create_contact', 'Crear contactos'],
      ['update_contact', 'Actualizar contactos'],
      ['create_contact_tag', 'Crear etiquetas'],
      ['set_contact_tags', 'Asignar y quitar etiquetas'],
      ['add_contact_observation', 'Añadir observaciones'],
      ['sync_contact_google', 'Sincronizar con Google Contacts'],
    ],
  },
] as const

export type ContactTool = typeof contactToolGroups[number]['tools'][number][0]
const catalog = contactToolGroups.flatMap(group => [...group.tools])
export function canConfigureContacts(profile: AccessProfile, dot?: boolean) {
  return !dot && (profile === 'read' || profile === 'read_send')
}

export function contactPermissions(tools: readonly string[] = []) {
  return catalog.filter(([id]) => tools.includes(id)).map(([id]) => id)
}

export function contactPermissionsChanged(original: readonly string[], draft: readonly string[]) {
  return original.length !== draft.length || !original.every(id => draft.includes(id))
}

export function contactPermissionCount(tools: readonly string[]) {
  const reads = contactToolGroups[0].tools.filter(([id]) => tools.includes(id)).length
  const writes = contactToolGroups[1].tools.filter(([id]) => tools.includes(id)).length
  return [
    reads === 1 ? '1 consulta' : reads > 1 ? reads + ' consultas' : '',
    writes === 1 ? '1 permiso de cambio' : writes > 1 ? writes + ' permisos de cambio' : '',
  ].filter(Boolean).join(' · ') || 'Sin acceso'
}
