'use client'

import { useCallback, useEffect, useRef, useState } from 'react'
import { apiPost } from '@/lib/api'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import { readSignupEvent, type SignupResult } from '@/lib/cloudCoexistence'

declare global {
  interface Window {
    FB?: {
      init: (options: Record<string, unknown>) => void
      login: (callback: (response: { authResponse?: { code?: string }; status?: string }) => void, options: Record<string, unknown>) => void
    }
  }
}

type Setup = {
  app_id?: string
  configuration_id?: string
  graph_version: string
  ready: boolean
}

let sdk: Promise<void> | undefined
function getSDK() {
  if (window.FB) return Promise.resolve()
  if (sdk) return sdk
  sdk = new Promise<void>((resolve, reject) => {
    const script = document.createElement('script')
    const timeout = window.setTimeout(() => fail(), 15000)
    const fail = () => {
      window.clearTimeout(timeout)
      script.remove()
      sdk = undefined
      reject(new Error('No se pudo cargar Meta. Comprueba la conexión y los permisos del navegador.'))
    }
    script.async = true
    script.crossOrigin = 'anonymous'
    script.src = 'https://connect.facebook.net/es_LA/sdk.js'
    script.onerror = fail
    script.onload = () => {
      if (!window.FB) return fail()
      window.clearTimeout(timeout)
      resolve()
    }
    document.body.appendChild(script)
  })
  return sdk
}

type Attempt = {
  scope: string
  account: string
  contacts: boolean
  history: boolean
  code?: string
  session?: Extract<SignupResult, { type: 'success' }>
  timer?: number
  saving?: boolean
  listening?: boolean
}
type SignupNotice = { type: 'success' | 'error'; text: string }

export function useCloudSignup(account: string, setup: Setup | null, finish: (notice: SignupNotice) => void) {
  const [library, setLibrary] = useState<'idle' | 'loading' | 'ready' | 'error'>('idle')
  const [connecting, setConnecting] = useState(false)
  // Load the SDK only after the operator opens the setup dialog. FB.login
  // must run synchronously from the following click, including in Safari.
  const prepare = useCallback(() => {
    if (window.FB) { setLibrary('ready'); return }
    setLibrary('loading')
    void getSDK().then(() => setLibrary('ready'), () => setLibrary('error'))
  }, [])
  const [saving, setSaving] = useState(false)
  const active = useRef<Attempt | null>(null)
  const finishRef = useRef(finish)
  useEffect(() => { finishRef.current = finish }, [finish])
  const reset = useCallback(() => {
    window.clearTimeout(active.current?.timer)
    active.current = null
    setConnecting(false)
    setSaving(false)
  }, [])
  const current = useCallback((attempt: Attempt) => active.current === attempt && attempt.scope === getAuthScope() &&
    !isAuthIdentityChanging() && attempt.account === account, [account])
  const fail = useCallback((message: string) => {
    reset()
    finishRef.current({ type: 'error', text: message })
  }, [reset])
  const complete = useCallback(async (attempt: Attempt) => {
    if (!current(attempt) || attempt.saving || !attempt.session || !attempt.code) return
    attempt.saving = true
    window.clearTimeout(attempt.timer)
    setSaving(true)
    const { waba_id, phone_number_id, business_id } = attempt.session
    const response = await apiPost<{ warning?: string; sync_warning?: string }>('/api/whatsapp-api/embedded-signup/complete', {
      account_id: account, code: attempt.code, waba_id, phone_number_id, business_id,
      coexistence: true, sync_contacts: attempt.contacts, sync_history: attempt.history,
    })
    if (!current(attempt)) return
    if (!response.success) return fail(response.error || 'No se pudo completar la conexión. Revisa el estado del número.')
    reset()
    const warnings = [response.data?.warning, response.data?.sync_warning].filter(Boolean)
    finishRef.current({ type: 'success', text: warnings.join(' ') || 'WhatsApp Business y Clarín ya comparten este número.' })
  }, [account, current, fail, reset])

  useEffect(() => {
    const listener = (event: MessageEvent) => {
      const attempt = active.current
      if (!attempt?.listening || attempt.saving || !current(attempt)) return
      const result = readSignupEvent(event.origin, event.data)
      if (!result) return
      if (result.type === 'cancelled') return fail('Se canceló la conexión en Meta.')
      if (result.type !== 'success') return fail('Meta no confirmó el número. Revisa los permisos y vuelve a intentarlo.')
      if (attempt.session) return
      attempt.session = result
      void complete(attempt)
    }
    window.addEventListener('message', listener)
    const unsubscribe = subscribeAuthScope(reset)
    return () => {
      window.removeEventListener('message', listener)
      unsubscribe()
      reset()
    }
  }, [complete, current, fail, reset])

  const start = (contacts: boolean, history: boolean) => {
    if (!setup?.ready || !setup.app_id || !setup.configuration_id || !account || active.current || isAuthIdentityChanging()) return
    const attempt: Attempt = { account, contacts, history, scope: getAuthScope() }
    active.current = attempt
    setConnecting(true)
    try {
      if (!current(attempt)) return
      if (!window.FB) throw new Error('Meta no está disponible.')
      window.FB.init({ appId: setup.app_id, autoLogAppEvents: false, xfbml: false, version: setup.graph_version })
      attempt.listening = true
      attempt.timer = window.setTimeout(() => {
        if (current(attempt) && !attempt.saving) fail('Se agotó el tiempo para autorizar la conexión con Meta.')
      }, 10 * 60_000)
      window.FB.login(response => {
        if (!current(attempt) || attempt.saving) return
        if (!response.authResponse?.code) return fail('Meta no autorizó la conexión. Comprueba que puedes abrir ventanas emergentes.')
        attempt.code = response.authResponse.code
        void complete(attempt)
      }, {
        config_id: setup.configuration_id,
        response_type: 'code',
        override_default_response_type: true,
        extras: { setup: {}, featureType: 'whatsapp_business_app_onboarding', sessionInfoVersion: '3' },
      })
    } catch (error) {
      if (current(attempt)) fail(error instanceof Error ? error.message : 'No se pudo abrir Meta.')
    }
  }

  return { connecting, saving, library, prepare, start, cancel: reset }
}
