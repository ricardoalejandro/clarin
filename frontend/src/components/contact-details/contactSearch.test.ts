import { afterEach, describe, expect, it, vi } from 'vitest'
import { contactIdFromLink, parseContactSearch, INVALID_CONTACT_LINK, requiresIdentitySearch } from './contactSearch'
import { contactSearchSelection, emptyContactSelection } from './contactSearchSelection'
import { contactFilterParams, emptyContactListFilters } from './contactListFilters'
import { fetchContactExportPages } from './contactExportPages'

const id = '45de67fa-1000-4000-8000-000000000002'
const origin = 'https://clarin.test'
const link = '/dashboard/contacts?contact_id=' + id
const parse = (term: string) => parseContactSearch(term, origin)
afterEach(() => vi.unstubAllEnvs())

describe('Contact identification before requests', () => {
  it('extracts one canonical UUID and discards unrelated parameters', () => {
    vi.stubEnv('NEXT_PUBLIC_APP_URL', 'https://app.example.test/')
    for (const term of [id, id.toUpperCase(), id.replaceAll('-', ''), 'id:' + id, link, origin + link + '&keep=1#part', 'https://app.example.test' + link]) {
      expect(parse(' ' + term + ' ')).toEqual({ query: id, exactId: true })
    }
  })

  it('rejects malformed, ambiguous, foreign and credential-bearing links without forwarding them', () => {
    for (const bad of [
      link + '&contact_id=' + id, link + '&a=1&a=2', link.replace('dashboard', 'x/../dashboard'),
      'https://other.test' + link, 'http://clarin.test' + link, '//clarin.test' + link,
      'https://person@clarin.test' + link, 'https://@clarin.test' + link, 'https://clarin.test:9000' + link,
      link + 'extra', 'javascript:alert(1)', 'data:text/html,body', 'ftp://clarin.test' + link,
    ]) {
      expect(contactIdFromLink(bad, origin)).toBeNull()
      expect(parse(bad)).toEqual({ query: '', error: INVALID_CONTACT_LINK })
    }
  })

  it('does not strip digits, punctuation or meaningful words before the server can classify them', () => {
    for (const term of ['00001234', 'dni:00123456', '2 Mayo 25', '45de67fa', 'nombre:Sin nombre', '@perfil_qa_83', 'persona+curso@example.invalid', '+51 900 000 003', 'línea:Sur']) {
      expect(parse(term)).toEqual({ query: term })
    }
    expect(parse(' ID:45DE67FA-1 ')).toEqual({ query: 'id:45de67fa1' })
    for (const bad of ['id:', 'id:123', 'id:xxxxxxxx', 'id:1234567-8', 'id:' + id + '1', 'a'.repeat(257)]) {
      expect(parse(bad)).toMatchObject({ query: '', error: expect.any(String) })
    }
    expect(parse('sin  NOMBRE')).toEqual({ query: '', absence: 'missingName' })
    expect(parse('Sin TELEFONO')).toEqual({ query: '', absence: 'missingPhone' })
  })

  it('isolates new filters from campaign recipients while retaining original filters', () => {
    const filters = { ...emptyContactListFilters(), tagNames: ['Taller'], deviceId: 'source' }
    expect(requiresIdentitySearch(filters, '')).toBe(false)
    expect(requiresIdentitySearch(filters, 'nombre')).toBe(true)
    expect(requiresIdentitySearch({ ...filters, customFields: [{ field_id: 'color', operator: 'eq', value: 'Azul' }] }, '')).toBe(true)
    const extended = { ...filters, missingName: true, missingPhone: true, chatLineId: 'chat' }
    expect(requiresIdentitySearch(extended, '')).toBe(true)
    expect(Object.fromEntries(contactFilterParams(extended, 'Ana'))).toEqual({
      missing_phone: 'true', missing_name: 'true', chat_line_id: 'chat', device_id: 'source', search: 'Ana', tag_names: 'Taller', tag_mode: 'OR',
    })
  })
})

describe('Related contact selection and direct export', () => {
  it('keeps comparison intent separate from batch IDs, even if the next query includes those IDs', () => {
    let selection = contactSearchSelection(emptyContactSelection(), { type: 'toggle', id: 'A' })
    selection = contactSearchSelection(selection, { type: 'related', id: 'B' })
    selection = contactSearchSelection(selection, { type: 'related', id: 'C' })
    expect([...selection.ids]).toEqual(['A'])
    expect([...selection.compareOnly]).toEqual(['B', 'C'])
    expect(contactSearchSelection(selection, { type: 'all', ids: ['A', 'B', 'C'] })).toBe(selection)
    selection = contactSearchSelection(selection, { type: 'toggle', id: 'C' })
    expect([...selection.ids]).toEqual(['A'])
    selection = contactSearchSelection(selection, { type: 'remove', ids: ['B', 'C'] })
    expect(selection.compareOnly.size).toBe(0)
    selection = contactSearchSelection(selection, { type: 'all', ids: ['A'] })
    expect(contactSearchSelection(selection, { type: 'related', id: 'B' })).toBe(selection)
  })

  it('drops related pagination and rejects a changed direct snapshot, even with an identical total', async () => {
    const query = 'search_mode=identify&search=Ana&include_related=true&related_offset=5&related_limit=5'
    const fetchPage = vi.fn(async (q: string) => {
      const params = new URLSearchParams(q)
      expect(params.get('search')).toBe('Ana')
      expect(Array.from(params.keys()).some(key => key.includes('related'))).toBe(false)
      return params.get('offset') === '0'
        ? { contacts: Array.from({ length: 200 }, (_, i) => ({ id: String(i) })), total: 201, snapshot: 'first' }
        : { contacts: [{ id: 'new' }], total: 201, snapshot: 'second' }
    })
    await expect(fetchContactExportPages(query, fetchPage, () => true, 'first')).rejects.toThrow('La lista cambió')
    expect(fetchPage).toHaveBeenCalledTimes(2)
    await expect(fetchContactExportPages(query, fetchPage, () => true, 'previous')).rejects.toThrow('La lista cambió')
    await expect(fetchContactExportPages(query, async () => ({ contacts: [], total: 0 }), () => true)).rejects.toThrow('servidor')
  })
})
