'use client'

import { useState } from 'react'
import { focusOverflow } from './focusOverflow'
import { FilePenLine, Save, Trash2 } from 'lucide-react'
import { toolTitle } from './ads'
import { InlineError, Spinner, panel } from './Controls'
import { parseArguments, type AdDraft, type SaveRequest } from './model'
import { StudioDialog, studioPrimary, studioQuiet, studioSecondary } from './StudioDialog'
import { messageFor } from './useStudio'

type Props = {
  draft: AdDraft; busy: boolean; ready: boolean; available: boolean
  submit: (req: SaveRequest) => Promise<void>; edit: (draft: AdDraft) => void; discard: () => void
}

// This panel must work even with no catalog, expired grants or a tool that
// disappeared. OAuth leaves the page, so keep save/discard reachable here.
export function AdRecovery({ draft, busy, ready, available, submit, edit, discard }: Props) {
  const [warning, setWarning] = useState('')
  const [ask, setAsk] = useState(false)
  const args = parseArguments(draft.raw)
  const complete = !!args && !draft.incomplete
  const title = draft.title.trim() || toolTitle(draft.name)
  async function save() {
    if (!complete || !ready || busy) return
    setWarning('')
    try {
      await submit({ id: draft.id, revision: draft.revision, title, provider: 'ads', action: draft.name, arguments: args, review: false })
    } catch (e) { setWarning(messageFor(e)) }
  }
  return <section className={panel + ' mx-auto max-w-4xl space-y-3 p-4 sm:p-6'} aria-label="Borrador pendiente">
    <div className="flex items-start gap-3">
      <span className="grid size-10 shrink-0 place-content-center rounded-xl bg-amber-50 text-amber-800"><FilePenLine size={18} aria-hidden /></span>
      <div className="min-w-0 space-y-1">
        <h2 className="break-words text-[15px] font-semibold text-slate-900">{title}</h2>
        <p className="text-[13px] leading-5 text-slate-600">
          {available ? 'La conexión cambió. Revisa los identificadores y la cuenta publicitaria antes de continuar.' :
            'La herramienta ya no está disponible con esta conexión. Tus cambios siguen en esta pestaña.'}
          {!complete && ' Hay campos sin completar. Conserva una copia antes de descartarlos.'}
        </p>
      </div>
    </div>
    <details className="min-w-0 rounded-xl bg-slate-50 px-3 text-[13px] text-slate-700">
      <summary className="cursor-pointer py-3 font-medium">Ver contenido del borrador</summary>
      <pre ref={focusOverflow} className="focus-visible:outline-emerald-700 focus-visible:-outline-offset-2 max-h-56 overflow-auto whitespace-pre-wrap pb-3 font-mono text-xs [overflow-wrap:anywhere]">
        {draft.raw}{draft.incomplete && '\n\nSin completar\n' + JSON.stringify(draft.incomplete, null, 2)}
      </pre>
    </details>
    <InlineError message={warning} />
    <div className="flex flex-wrap items-center justify-end gap-2">
      <button type="button" disabled={busy} onClick={() => setAsk(true)} className={studioQuiet + ' text-rose-700'}>
        <Trash2 size={16} aria-hidden />{draft.dirty ? 'Descartar cambios' : 'Cerrar borrador'}</button>
      {complete && ready && draft.dirty && <button type="button" className={available ? studioSecondary : studioPrimary} disabled={busy}
        onClick={() => void save()}>{busy ? <Spinner /> : <Save size={16} aria-hidden />}Guardar sin publicar</button>}
      {available && <button type="button" disabled={busy} className={studioPrimary}
        onClick={() => edit({ ...draft, needsReview: false })}>Revisar en el editor</button>}
    </div>
    {ask && <StudioDialog title={draft.dirty ? '¿Descartar los cambios locales?' : '¿Cerrar el borrador?'} busy={busy} onClose={() => setAsk(false)}
      footer={<><button className={studioQuiet} type="button" disabled={busy} onClick={() => setAsk(false)}>Volver</button>
        <button className={studioPrimary + ' !bg-rose-700'} type="button" disabled={busy} onClick={discard}>{draft.dirty ? 'Descartar' : 'Cerrar'}</button></>}>
      <p className="text-sm leading-6 text-slate-700">Se cerrará la copia de esta pestaña. Las versiones que guardaste en Actividad seguirán allí.</p>
    </StudioDialog>}
  </section>
}
