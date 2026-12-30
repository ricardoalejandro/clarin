'use client'

import { useEffect, useRef, useState } from 'react'
import { ExternalLink, RefreshCw, ShieldCheck } from 'lucide-react'
import { card, primary, secondary } from './BotFields'
import type { AccessInterruption } from './useBotWorkspace'

// Only a top-level navigation can start authentication on some private hosts.
// Keep the original tab (and its unsaved text) alive. Returning only reads.
export function BotAccessRecovery({ attempt, checking, onCheck }: {
  attempt: AccessInterruption; checking: boolean; onCheck: () => Promise<void>
}) {
  const returning = useRef(false)
  const link = useRef<HTMLAnchorElement>(null)
  const [checked, setChecked] = useState(false)
  useEffect(() => { link.current?.focus() }, [])
  useEffect(() => {
    function checkOnReturn() {
      if (!returning.current || checking || document.hidden) return
      returning.current = false
      setChecked(true)
      void onCheck()
    }
    window.addEventListener('focus', checkOnReturn)
    document.addEventListener('visibilitychange', checkOnReturn)
    return () => {
      window.removeEventListener('focus', checkOnReturn)
      document.removeEventListener('visibilitychange', checkOnReturn)
    }
  }, [checking, onCheck])
  const publication = attempt.action === 'activate' || attempt.action === 'pause'
  return <section aria-labelledby="bot-access-title" className={card + ' flex-1 !overflow-y-auto px-4 py-6 text-center'}>
    <div className="m-auto flex w-full max-w-sm flex-col items-center">
      <span className="mb-4 grid h-12 w-12 place-items-center rounded-2xl bg-emerald-50 text-emerald-700"><ShieldCheck aria-hidden size={24} /></span>
      <h2 id="bot-access-title" className="text-lg font-semibold tracking-tight text-slate-900">Recupera el acceso a Clarín</h2>
      <p className="mt-2 text-sm leading-6 text-slate-600">Abre Clarín en otra pestaña, inicia sesión si se te pide y vuelve aquí para continuar.</p>
      {attempt.action !== 'load' && <p className="mt-3 rounded-xl bg-slate-50 px-3 py-2.5 text-xs leading-5 text-slate-600">
        {publication ? 'Comprobaremos si el asistente está activo. La operación no se repetirá.' : 'Actualizaremos los datos sin repetir tu última acción.'}
      </p>}
      <div className="mt-5 flex w-full flex-wrap justify-center gap-2">
        <a ref={link} href="/dashboard/bots" target="_blank" rel="noopener noreferrer" className={primary} onClick={() => { returning.current = true }}>
          Abrir Clarín<ExternalLink aria-hidden size={15} />
        </a>
        <button type="button" disabled={checking} className={secondary} onClick={() => {
          returning.current = false
          setChecked(true)
          void onCheck()
        }}><RefreshCw className={checking ? 'motion-safe:animate-spin' : ''} aria-hidden size={15} />{checking ? 'Comprobando…' : 'Comprobar acceso'}</button>
      </div>
      <p role="status" className="mt-3 text-xs leading-5 text-slate-600">{checking ? 'Verificando el acceso a esta cuenta…' :
        checked ? 'Aún no se pudo verificar el acceso. Comprueba que abriste la misma cuenta.' : ''}</p>
    </div>
  </section>
}
