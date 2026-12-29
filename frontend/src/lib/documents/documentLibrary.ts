import type { DocumentTemplate } from '@/types/document'
export interface DocumentLibraryPage { templates: DocumentTemplate[]; total: number; has_more: boolean; next_cursor: string }

// The list and the two generators must handle an incomplete success envelope
// just like a failed request, without replacing the last usable page.
export function usableDocumentPage(page: DocumentLibraryPage | null | undefined): page is DocumentLibraryPage {
  return !!page && (page.total == null || (Number.isSafeInteger(page.total) && page.total >= 0)) &&
    (page.next_cursor == null || typeof page.next_cursor === 'string') &&
    Array.isArray(page.templates) && page.templates.every(item =>
      item != null && typeof item.id === 'string' && !!item.id &&
      (item.name == null || typeof item.name === 'string') &&
      (item.description == null || typeof item.description === 'string')
    )
}

export function documentLibraryPath(query = '', cursor = '') { const params = new URLSearchParams({ limit: '50' }); if (query.trim()) params.set('q', query.trim()); if (cursor) params.set('cursor', cursor); return `/api/document-templates?${params}` }
export function mergeDocumentPage(previous: DocumentTemplate[], incoming: DocumentTemplate[]) { const merged = new Map(previous.map(item => [item.id, item])); for (const item of incoming) merged.set(item.id, item); return [...merged.values()] }
export function safeDocumentFilename(name: string) { return (name.normalize('NFKC').replace(/[\\/:*?"<>|\u0000-\u001f]/g, '_').trim().slice(0, 120) || 'plantilla') }
