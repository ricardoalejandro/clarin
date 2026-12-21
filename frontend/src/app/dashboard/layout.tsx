'use client'

import { useEffect, useLayoutEffect, useState, useRef, useCallback, useMemo, useSyncExternalStore } from 'react'
import { createPortal } from 'react-dom'
import { useRouter, usePathname } from 'next/navigation'
import Link from 'next/link'
import NotificationProvider from '@/components/NotificationProvider'
import { LeadPolicyProvider, LeadModuleUnavailable, useAccountLeadPolicy } from '@/components/LeadPolicyProvider'
import { isLeadModulePath } from '@/lib/leadPolicy'
import ErosAssistant from '@/components/ErosAssistant'
import { erosAvailableForRoute } from '@/lib/programRoutePolicy'
import TaskBadge from '@/components/TaskBadge'
import AccountSwitcher from '@/components/AccountSwitcher'
import { TeamPresenceProvider } from '@/components/chat/TeamPresence'
import ClarinBrandMark from '@/components/branding/ClarinBrandMark'
import { ClarinRuntimeProvider, useClarinRuntime } from '@/components/offline-v5/ClarinRuntimeProvider'
import OfflineConnectionBannerV5 from '@/components/offline-v5/OfflineConnectionBannerV5'
import OfflineRuntimeIndicator from '@/components/offline-v5/OfflineRuntimeIndicator'
import { offlineV5DashboardPathAllowed, runtimeNeedsOfflineUnlock } from '@/components/offline-v5/runtimeState'
import { CHAT_CONVERSATION_ACTIVE_EVENT, ChatMobileChromeProvider } from '@/components/chat/ChatMobileChromeContext'
import { ChatInboxSession } from '@/components/chat/chatInboxSession'
import {
  MobileAppBottomNavigation,
  MobileAppHeader,
  MobileOfflineStatus,
  MobileUnavailableSurface,
} from '@/components/mobile-app/MobileAppChrome'
import { PwaInstallExperience, PwaInstallMenuAction, PwaRuntimeProvider, usePwaRuntime } from '@/components/mobile-app/PwaRuntime'
import { subscribeWebSocket, onServerVersionChange, initIdleTimeout, clearIdleTimeout, tryRefreshTokenOutcome, clearAuthState, isAuthIdleExpired, logoutFromBrowser, markAuthSessionDetected, markAuthTokenRefreshed, invalidateOfflineBeforeIdentityChange, getOnlineSessionNotice, subscribeOnlineSessionNotice, continueOnlineSession, retryOnlineSession } from '@/lib/api'
import { chatSidebarPreferenceKey, dashboardSidebarHeaderState, readChatSidebarCollapsed } from '@/lib/dashboardSidebarState'
import {
  DashboardFocusEnterButton,
  DashboardFocusProvider,
  DashboardFocusRestoreBar,
  DashboardFocusSidebar,
  useDashboardFocus,
} from '@/components/dashboard-focus/DashboardFocus'
import { completeAuthIdentityChange, getAuthScope, isAuthIdentityChanging } from '@/lib/authScope'
import { verifiedSessionDenial } from '@/lib/onlineSession'
import { fetchAuthCookie } from '@/lib/authCookieLock'
import { canUseUtilities, isUtilitiesPath, UTILITIES_HREF, UTILITIES_PERMISSION } from '@/components/utilities/catalog'
import { effectiveUtilitiesNavigation, useUtilitiesWorkspacePreferences, UtilitiesWorkspacePreferencesProvider } from '@/lib/utilitiesWorkspacePreferences'
import { browserOfflineV5Client } from '@/offline-v5/client'
import { useChangelog } from './useChangelog'
import { shouldToggleErosFromKeyboard } from '@/lib/dashboardKeyboard'
import {
  availableMobileAppModules,
  canUseMobileAppModule,
  firstMobileAppHref,
  isAllowedMobileAppPath,
  mobileAppModuleForPath,
} from '@/lib/mobileApp'
import {
  MessageSquare,
  Settings,
  LogOut,
  Menu,
  X,
  LayoutDashboard,
  Contact,
  PanelLeftClose,
  PanelLeftOpen,
  Tags,
  Shield,
  BookOpenCheck,
  Workflow,
  CalendarCheck,
  Radio,
  ClipboardList,
  ListChecks,
  Sparkles,
  Files,
  Database,
  Handshake,
  RefreshCw,
  FileText,
  Bot,
  AlertTriangle,
  CreditCard,
  Smartphone,
  BarChart3,
  CloudCog,
  PenTool,
  Wrench,
} from 'lucide-react'

interface User {
  id: string
  username: string
  display_name: string
  is_admin: boolean
  is_super_admin: boolean
  role: string
  account_id: string
  account_name: string
  plan?: string
  subscription_status?: string
  subscription_active?: boolean
  subscription_reason?: string
  subscription_days_left?: number | null
  permissions?: string[]
  kommo_enabled?: boolean
}

function subscriptionLabel(status?: string) {
  const labels: Record<string, string> = {
    trialing: 'Prueba',
    active: 'Activa',
    past_due: 'Pago pendiente',
    grace: 'Periodo de gracia',
    suspended: 'Suspendida',
    canceled: 'Cancelada',
    incomplete: 'Incompleta',
  }
  return labels[status || ''] || status || 'Sin suscripción'
}

function CollapsedSidebarExpandButton({ onExpand }: { onExpand: () => void }) {
  const [tooltipOpen, setTooltipOpen] = useState(false)
  const buttonRef = useRef<HTMLButtonElement>(null)
  const rect = buttonRef.current?.getBoundingClientRect()
  return <>
    <button ref={buttonRef} type="button" onClick={onExpand} onMouseEnter={() => setTooltipOpen(true)} onMouseLeave={() => setTooltipOpen(false)} onFocus={() => setTooltipOpen(true)} onBlur={() => setTooltipOpen(false)} aria-label="Expandir menú" aria-expanded="false" aria-describedby={tooltipOpen ? 'dashboard-sidebar-expand-tooltip' : undefined} className="hidden h-10 w-10 items-center justify-center rounded-xl border border-slate-700/70 bg-slate-900/25 text-slate-300 shadow-sm outline-none transition hover:border-slate-600 hover:bg-slate-700/70 hover:text-white focus-visible:ring-2 focus-visible:ring-emerald-400 lg:flex"><PanelLeftOpen className="h-[18px] w-[18px]" /></button>
    {tooltipOpen && rect && typeof document !== 'undefined' && createPortal(<div id="dashboard-sidebar-expand-tooltip" role="tooltip" style={{ left: rect.right + 10, top: rect.top + rect.height / 2, transform: 'translateY(-50%)' }} className="pointer-events-none fixed z-[230] whitespace-nowrap rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs font-semibold text-white shadow-xl">Expandir menú</div>, document.body)}
  </>
}

function CompactDashboardFocusEntry() {
  const focus = useDashboardFocus()
  if (!focus?.available || focus.hidden || focus.specializedOwnerActive) return null
  return <div className="hidden shrink-0 justify-center border-b border-slate-700/50 py-1 lg:flex"><DashboardFocusEnterButton /></div>
}

function OnlineSessionBlock({ checking }: { checking: boolean }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const retry = useRef<HTMLButtonElement>(null)
  useLayoutEffect(() => {
    const element = dialog.current
    if (element && !element.open) element.showModal()
    return () => { element?.close() }
  }, [])
  useEffect(() => { if (!checking) retry.current?.focus() }, [checking])
  return <dialog ref={dialog} onCancel={event => event.preventDefault()} aria-labelledby="online-session-check-title" className="m-auto w-[calc(100%_-_2rem)] max-w-sm rounded-2xl border border-slate-200 bg-white p-5 text-slate-900 shadow-sm backdrop:bg-slate-50">
    <h1 id="online-session-check-title" className="text-base font-semibold">{checking ? 'Verificando tu sesión' : 'Sesión en pausa'}</h1>
    <p role="status" className="mt-3 text-sm text-slate-600">{checking ? 'Un momento mientras Clarin confirma el estado de tu sesión.' : 'Clarin no pudo comprobar tu sesión. Revisa tu conexión y vuelve a intentarlo.'}</p>
    {!checking && <button ref={retry} type="button" onClick={() => void retryOnlineSession()} className="mt-3 min-h-11 rounded-xl bg-emerald-700 px-4 text-sm font-semibold text-white hover:bg-emerald-800">Reintentar</button>}
  </dialog>
}

export default function DashboardLayout({
  children,
}: {
  children: React.ReactNode
}) {
  return (
    <PwaRuntimeProvider>
      <ClarinRuntimeProvider>
        <DashboardLayoutContent>{children}</DashboardLayoutContent>
      </ClarinRuntimeProvider>
    </PwaRuntimeProvider>
  )
}

function DashboardLayoutContent({
  children,
}: {
  children: React.ReactNode
}) {
  const router = useRouter()
  const pathname = usePathname()
  const erosAvailable = erosAvailableForRoute(pathname)
  const { snapshot: offlineRuntime, isOffline, activity: registerOfflineActivity, requireOnline } = useClarinRuntime()
  const { ready: pwaReady, mobileApp: mobileAppMode } = usePwaRuntime()
  const sessionNotice = useSyncExternalStore(subscribeOnlineSessionNotice, getOnlineSessionNotice, () => 'none' as const)
  const sessionBlocked = !isOffline && (sessionNotice === 'checking' || sessionNotice === 'unavailable')
  const [identity, setIdentity] = useState<{ user: User; scope: string; sessionScope?: string } | null>(null)
  const user = identity?.user ?? null
  // Bind the owner to the generation that actually passed /me. A render after
  // another tab changes accounts must never re-label an old owner as current.
  const chatOwner = useMemo(() => identity && ({
    id: identity.user.id, account_id: identity.user.account_id,
    scope: identity.scope, sessionScope: identity.sessionScope,
  }), [identity])
  const leadPolicy = useAccountLeadPolicy(user?.account_id, isOffline)
  const [accountCount, setAccountCount] = useState(1)
  const [startup, setStartup] = useState<'checking' | 'ready' | 'unavailable'>('checking')
  const [sessionAttempt, setSessionAttempt] = useState(0)
  const [sidebarOpen, setSidebarOpen] = useState(false)
  const [sidebarCollapsed, setSidebarCollapsed] = useState(false)
  const utilitiesWorkspace = useUtilitiesWorkspacePreferences(user?.id, user?.account_id)
  const chatsSidebarKey = chatSidebarPreferenceKey(user?.account_id, user?.id)
  const [chatSidebarCollapsed, setChatSidebarCollapsed] = useState(true)
  const effectiveSidebarCollapsed = pathname === '/dashboard/chats'
    ? chatSidebarCollapsed
    : effectiveUtilitiesNavigation(isUtilitiesPath(pathname), sidebarCollapsed, utilitiesWorkspace.preferences)
  useLayoutEffect(() => {
    setChatSidebarCollapsed(readChatSidebarCollapsed(chatsSidebarKey))
    const sync = (event: StorageEvent) => {
      if (event.key === chatsSidebarKey || event.key === null) setChatSidebarCollapsed(readChatSidebarCollapsed(chatsSidebarKey))
    }
    window.addEventListener('storage', sync)
    return () => window.removeEventListener('storage', sync)
  }, [chatsSidebarKey])
  const [updateAvailable, setUpdateAvailable] = useState(false)
  const [serverVersion, setServerVersion] = useState<string | null>(null)
  const { changelog, open: loadChangelog, close: closeChangelog } = useChangelog(isOffline)
  const showChangelog = changelog !== null
  const [isErosOpen, setIsErosOpen] = useState(false)
  useEffect(() => { if (!erosAvailable) setIsErosOpen(false) }, [erosAvailable])
  const [chatComposerKeyboardOpen, setChatComposerKeyboardOpen] = useState(false)
  const [chatComposerAccessoryOpen, setChatComposerAccessoryOpen] = useState(false)
  const [chatConversationActive, setChatConversationActive] = useState(false)
  const chatMobileChromeContextValue = useMemo(() => ({
    setComposerAccessoryOpen: setChatComposerAccessoryOpen,
    setConversationActive: setChatConversationActive,
  }), [])
  const chatKeyboardSessionRef = useRef(false)
  const clientVersion = process.env.NEXT_PUBLIC_BUILD_VERSION || 'dev'

  useEffect(() => {
    if (!runtimeNeedsOfflineUnlock(offlineRuntime)) return
    clearIdleTimeout()
    router.replace('/login?offline_resume=1')
  }, [offlineRuntime, router])

  useEffect(() => {
    if (!isOffline || offlineV5DashboardPathAllowed(pathname, offlineRuntime.authorizedModules)) return
    router.replace('/dashboard')
  }, [isOffline, offlineRuntime.authorizedModules, pathname, router])

  useEffect(() => {
    const handleConversationActive = (event: Event) => {
      const detail = (event as CustomEvent<{ active?: boolean }>).detail
      setChatConversationActive(Boolean(detail?.active))
    }
    window.addEventListener(CHAT_CONVERSATION_ACTIVE_EVENT, handleConversationActive)
    return () => window.removeEventListener(CHAT_CONVERSATION_ACTIVE_EVENT, handleConversationActive)
  }, [])

  useEffect(() => {
    if (pathname !== '/dashboard/chats') {
      chatKeyboardSessionRef.current = false
      setChatComposerKeyboardOpen(false)
      setChatComposerAccessoryOpen(false)
      setChatConversationActive(false)
      return
    }

    const viewport = window.visualViewport
    const coarsePointer = window.matchMedia('(pointer: coarse)')
    let baselineHeight = Math.max(window.innerHeight, viewport?.height || 0)
    let frame = 0
    let orientationTimer = 0

    const isComposerTarget = (target: EventTarget | null) =>
      target instanceof HTMLElement && target.dataset.chatKeyboardTarget === 'true'

    const isPhoneLayout = () => window.innerWidth < 768 || (
      coarsePointer.matches && Math.min(window.screen.width, window.screen.height) <= 600
    )

    const updateKeyboardState = () => {
      if (frame) window.cancelAnimationFrame(frame)
      frame = window.requestAnimationFrame(() => {
        const activeComposer = isComposerTarget(document.activeElement)
        if (activeComposer) chatKeyboardSessionRef.current = true

        const visibleHeight = viewport?.height || window.innerHeight
        const viewportInset = Math.max(0, window.innerHeight - visibleHeight - (viewport?.offsetTop || 0))
        const baselineLoss = Math.max(0, baselineHeight - visibleHeight)
        const keyboardAmount = Math.max(viewportInset, baselineLoss)

        if (keyboardAmount < 72) {
          chatKeyboardSessionRef.current = false
          baselineHeight = Math.max(window.innerHeight, visibleHeight)
        }

        setChatComposerKeyboardOpen(
          isPhoneLayout() && chatKeyboardSessionRef.current && keyboardAmount > 96,
        )
      })
    }

    const handleFocusIn = (event: FocusEvent) => {
      if (isComposerTarget(event.target)) {
        chatKeyboardSessionRef.current = true
        baselineHeight = Math.max(baselineHeight, window.innerHeight, viewport?.height || 0)
      }
      updateKeyboardState()
    }

    const handleOrientationChange = () => {
      chatKeyboardSessionRef.current = false
      setChatComposerKeyboardOpen(false)
      if (orientationTimer) window.clearTimeout(orientationTimer)
      orientationTimer = window.setTimeout(() => {
        baselineHeight = Math.max(window.innerHeight, viewport?.height || 0)
        updateKeyboardState()
      }, 250)
    }

    document.addEventListener('focusin', handleFocusIn)
    window.addEventListener('resize', updateKeyboardState, { passive: true })
    window.addEventListener('orientationchange', handleOrientationChange, { passive: true })
    viewport?.addEventListener('resize', updateKeyboardState, { passive: true })
    viewport?.addEventListener('scroll', updateKeyboardState, { passive: true })
    updateKeyboardState()

    return () => {
      if (frame) window.cancelAnimationFrame(frame)
      if (orientationTimer) window.clearTimeout(orientationTimer)
      document.removeEventListener('focusin', handleFocusIn)
      window.removeEventListener('resize', updateKeyboardState)
      window.removeEventListener('orientationchange', handleOrientationChange)
      viewport?.removeEventListener('resize', updateKeyboardState)
      viewport?.removeEventListener('scroll', updateKeyboardState)
      chatKeyboardSessionRef.current = false
    }
  }, [pathname])

  // Ctrl+I to toggle Eros in the complete dashboard only.
  useEffect(() => {
    if (mobileAppMode || isOffline || !erosAvailable) return
    const handleKeyDown = (e: KeyboardEvent) => {
      if (!shouldToggleErosFromKeyboard(e)) return
      e.preventDefault()
      setIsErosOpen(prev => !prev)
    }
    document.addEventListener('keydown', handleKeyDown)
    return () => document.removeEventListener('keydown', handleKeyDown)
  }, [isOffline, mobileAppMode, erosAvailable])

  useEffect(() => {
    if (!isOffline) return
    let lastActivityAt = 0
    const register = () => {
      const now = Date.now()
      if (now - lastActivityAt < 10_000) return
      lastActivityAt = now
      registerOfflineActivity()
    }
    const onVisibility = () => { if (document.visibilityState === 'visible') register() }
    window.addEventListener('pointerdown', register, { passive: true })
    window.addEventListener('keydown', register)
    document.addEventListener('visibilitychange', onVisibility)
    register()
    return () => {
      window.removeEventListener('pointerdown', register)
      window.removeEventListener('keydown', register)
      document.removeEventListener('visibilitychange', onVisibility)
    }
  }, [isOffline, registerOfflineActivity])

  useEffect(() => {
    const saved = localStorage.getItem('sidebar_collapsed')
    if (saved === 'true') setSidebarCollapsed(true)
  }, [])

  const toggleSidebarCollapsed = () => {
    if (pathname === '/dashboard/chats') {
      const next = !chatSidebarCollapsed
      setChatSidebarCollapsed(next)
      try {
        if (chatsSidebarKey) localStorage.setItem(chatsSidebarKey, String(next))
      } catch { /* Keep the current choice in memory if storage is unavailable. */ }
      return
    }
    if (isUtilitiesPath(pathname)) {
      utilitiesWorkspace.updatePreferences({ navigationCollapsed: !effectiveSidebarCollapsed })
      return
    }
    const next = !sidebarCollapsed
    setSidebarCollapsed(next)
    localStorage.setItem('sidebar_collapsed', String(next))
  }

  useEffect(() => {
    const controller = new AbortController()
    const { signal } = controller
    let retryTimer: ReturnType<typeof setTimeout> | undefined
    let retries = 0
    setStartup('checking')

    // Bound the whole verification, including a stalled response body. A network
    // failure is not evidence of expiry and must not clear another tab's session.
    const unavailable = () => {
      if (signal.aborted) return
      clearTimeout(retryTimer)
      clearTimeout(deadline)
      controller.abort()
      setStartup('unavailable')
    }
    const deadline = setTimeout(unavailable, 15_000)
    const scheduleRetry = () => {
      if (signal.aborted) return
      if (retries >= 2) return unavailable()
      retries++
      retryTimer = setTimeout(checkAuth, 2_000)
    }

    const checkAuth = async () => {
      if (signal.aborted) return
      try {
        // A different tab may be committing a new login. If it never finishes,
        // require a fresh sign-in without reviving or clearing the old identity.
        if (!isOffline && isAuthIdentityChanging()) {
          if (retries < 2) return scheduleRetry()
          window.location.replace('/login')
          return
        }
        if (!isOffline && isAuthIdleExpired()) {
          await logoutFromBrowser('idle')
          return
        }

        const scope = getAuthScope()
        const stale = () => signal.aborted || (!isOffline && getAuthScope() !== scope)
        let refreshed = false
        const refresh = async () => {
          let reason = 'expired'
          const returning = Boolean(localStorage.getItem('token'))
          const outcome = await tryRefreshTokenOutcome({ onDenied: value => { reason = value } })
          if (signal.aborted) return false
          if (outcome === 'expired') {
            // A rejected refresh can already have invalidated its identity.
            if (!stale()) clearAuthState()
            router.replace(returning ? `/login?reason=${reason}` : '/login')
            return false
          }
          if (stale() || outcome === 'unavailable') {
            scheduleRetry()
            return false
          }
          refreshed = true
          return true
        }
        if (!isOffline && !localStorage.getItem('token') && !(await refresh())) return

        while (!signal.aborted) {
          if (stale()) return scheduleRetry()
          const requestedAt = Date.now()
          const res = await fetch('/api/me', { credentials: 'include', signal })
          if (stale()) return scheduleRetry()
          if (!res.ok) {
            if (isOffline || ![401, 403, 404].includes(res.status)) return scheduleRetry()
            const denial = await res.json().catch(() => null)
            if (stale() || !verifiedSessionDenial(res, denial)) return scheduleRetry()
            if (!refreshed) {
              if (!(await refresh())) return
              continue
            }
            if (res.status === 401 && denial.code !== 'session_idle_expired') return scheduleRetry()
            clearAuthState()
            router.replace(denial.code === 'session_idle_expired' ? '/login?reason=idle' : '/login?reason=expired')
            return
          }
          const data = await res.json()
          if (stale() || !data?.success || !data.user) return scheduleRetry()
          if (!isOffline && data.session && data.session.account_id !== data.user.account_id) return scheduleRetry()
          if (!isOffline && !markAuthSessionDetected(data.session, requestedAt)) return scheduleRetry()
          localStorage.setItem('kommo_enabled', String(data.user.kommo_enabled || false))
          if (isOffline) clearIdleTimeout()
          else initIdleTimeout()
          setIdentity({ user: data.user, scope, sessionScope: data.session?.scope })
          setAccountCount(Math.max(1, Number(data.account_count) || 1))
          clearTimeout(deadline)
          setStartup('ready')
          return
        }
      } catch {
        scheduleRetry()
      }
    }

    void checkAuth()
    return () => {
      clearTimeout(deadline)
      clearTimeout(retryTimer)
      controller.abort()
      clearIdleTimeout()
    }
  }, [isOffline, router, sessionAttempt])

  // Version detection — WebSocket + header interception + polling fallback
  const checkForUpdate = useCallback((newVersion: string) => {
    if (clientVersion !== 'dev' && newVersion !== clientVersion) {
      setServerVersion(newVersion)
      const dismissed = sessionStorage.getItem('dismissed_version')
      if (dismissed !== newVersion) {
        setUpdateAvailable(true)
      }
    }
  }, [clientVersion])

  useEffect(() => {
    if (isOffline) return
    // 1. Listen for version changes from API response headers
    const unsubHeader = onServerVersionChange(checkForUpdate)

    // 2. Listen for WebSocket version_update events
    const unsubWS = subscribeWebSocket((data: any) => {
      if (data?.event === 'version_update' && data?.data?.version) {
        checkForUpdate(data.data.version)
      }
    })

    // 3. Polling fallback — check /api/version every 5 minutes
    const pollInterval = setInterval(async () => {
      try {
        const res = await fetch('/api/version')
        if (res.ok) {
          const json = await res.json()
          if (json.version) checkForUpdate(json.version)
        }
      } catch { /* ignore */ }
    }, 5 * 60 * 1000)

    return () => {
      unsubHeader()
      unsubWS()
      clearInterval(pollInterval)
    }
  }, [checkForUpdate, isOffline])

  const changelogDialog = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const dialog = changelogDialog.current
    if (!showChangelog || !dialog) return
    const trigger = document.activeElement
    dialog.querySelector('button')?.focus()
    const handler = (e: KeyboardEvent) => {
      if (e.key === 'Tab') {
        const buttons = Array.from(dialog.querySelectorAll('button'))
        const index = buttons.findIndex(button => button === document.activeElement)
        const next = index < 0 ? 0 : (index + (e.shiftKey ? -1 : 1) + buttons.length) % buttons.length
        e.preventDefault()
        buttons[next]?.focus()
      }
      if (e.key === 'Escape') {
        e.stopPropagation()
        e.preventDefault()
        closeChangelog()
      }
    }
    document.addEventListener('keydown', handler, true)
    return () => {
      document.removeEventListener('keydown', handler, true)
      if (trigger instanceof HTMLElement && trigger.isConnected) trigger.focus({ preventScroll: true })
    }
  }, [showChangelog, closeChangelog])

  const dismissUpdate = () => {
    setUpdateAvailable(false)
    if (serverVersion) sessionStorage.setItem('dismissed_version', serverVersion)
  }

  const openChangelog = () => {
    if (requireOnline('Consultar novedades de la versión')) void loadChangelog()
  }

  const handleLogout = async () => {
    // An aborted logout keeps the online session and its timers intact.
    if (isOffline) {
      try {
        await browserOfflineV5Client.lock()
        clearAuthState()
        router.push('/login')
      } catch {
        window.alert('No se pudo bloquear la copia offline. Cierra las otras pestañas de Clarin y vuelve a intentarlo.')
      }
      return
    }
    try { await logoutFromBrowser('manual') }
    catch { window.alert('No se pudo bloquear la copia offline anterior. Cierra las otras pestañas de Clarin y vuelve a intentar cerrar sesión.') }
  }

  const handleSwitchAccount = async (accountId: string, incognito?: boolean): Promise<string | null> => {
    if (isOffline) return 'Para proteger la separación entre cuentas, cierra esta sesión offline e ingresa de nuevo para elegir otra cuenta autorizada.'
    let transitionScope: string | undefined
    try {
      transitionScope = await invalidateOfflineBeforeIdentityChange()
      const res = await fetchAuthCookie('/api/auth/switch-account', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ account_id: accountId, incognito }),
        credentials: 'include',
        signal: AbortSignal.timeout(10_000),
      }, transitionScope || getAuthScope())
      const data = await res.json()
      if (getAuthScope() !== transitionScope) return 'La sesión cambió durante la operación. Revisa la cuenta actual.'
      if (data.success) {
        markAuthTokenRefreshed(data.session)
        const scope = completeAuthIdentityChange()
        localStorage.setItem('kommo_enabled', String(data.user.kommo_enabled || false))
        setIdentity({ user: data.user, scope, sessionScope: data.session?.scope })
        window.location.href = '/dashboard'
        return null
      }
      if (getAuthScope() === transitionScope) {
        completeAuthIdentityChange()
        setSessionAttempt(value => value + 1)
      }
      return data.error || 'No se pudo cambiar de cuenta.'
    } catch {
      if (getAuthScope() === transitionScope) {
        completeAuthIdentityChange()
        // A lost response might have already changed the shared cookies.
        setSessionAttempt(value => value + 1)
      }
      return 'No se pudo cambiar de cuenta. Revisa tu conexión e inténtalo de nuevo.'
    }
  }

  // Module permission map: route prefix → permission key
  const MODULE_PERMS: Record<string, string> = {
	'/dashboard/chat-api': 'chats',
    '/dashboard/chats': 'chats',
    '/dashboard/contacts': 'contacts',
    '/dashboard/programs': 'programs',
    '/dashboard/automations': 'automations',
    '/dashboard/bots': 'bots',
    '/dashboard/devices': 'devices',
    '/dashboard/leads': 'leads',
    '/dashboard/events': 'events',
    '/dashboard/broadcasts': 'broadcasts',
    '/dashboard/surveys': 'surveys',
    '/dashboard/dynamics': 'dynamics',
    '/dashboard/tasks': 'tasks',
    '/dashboard/whiteboards': 'whiteboards',
    '/dashboard/documents': 'documents',
    '/dashboard/reports': 'reports',
    '/dashboard/tags': 'tags',
    '/dashboard/settings': 'settings',
    [UTILITIES_HREF]: UTILITIES_PERMISSION,
  }

  function hasPermission(href: string): boolean {
    if (!user) return false
    if (isLeadModulePath(href) && !leadPolicy.leadsEnabled) return false
    if (href === '/dashboard/storage') return true
    if (user.is_admin || user.is_super_admin) return true
    const module = MODULE_PERMS[href]
    if (!module) return true // Dashboard and Admin (no module restriction)
    const perms = user.permissions || []
    return perms.includes('*') || perms.includes(module)
  }

  const navItems = [
    { href: '/dashboard', icon: LayoutDashboard, label: 'Dashboard', desc: 'Panel principal' },
    { href: '/dashboard/reports', icon: BarChart3, label: 'Reportería', desc: 'WhatsApp por grupos' },
    { href: '/dashboard/chats', icon: MessageSquare, label: 'Chats', desc: 'Conversaciones WhatsApp' },
    { href: '/dashboard/chat-api', icon: CloudCog, label: 'Chat API', desc: 'Canal oficial de Meta' },
    { href: '/dashboard/contacts', icon: Contact, label: 'Contactos', desc: 'Directorio de contactos' },
    { href: '/dashboard/programs', icon: BookOpenCheck, label: 'Programas', desc: 'Programas educativos' },
    { href: '/dashboard/automations', icon: Workflow, label: 'Automatizaciones', desc: 'Flujos automáticos' },
    { href: '/dashboard/bots', icon: Bot, label: 'Bots', desc: 'Respuestas conversacionales' },
    { href: '/dashboard/devices', icon: Smartphone, label: 'Dispositivos', desc: 'Canales WhatsApp' },
    { href: '/dashboard/leads', icon: Handshake, label: 'Leads', desc: 'Prospectos y oportunidades' },
    { href: '/dashboard/events', icon: CalendarCheck, label: 'Eventos', desc: 'Gestión de eventos' },
    { href: '/dashboard/broadcasts', icon: Radio, label: 'Difusión', desc: 'Mensajes masivos' },
    { href: '/dashboard/surveys', icon: ClipboardList, label: 'Encuestas', desc: 'Formularios y encuestas' },
    { href: '/dashboard/tasks', icon: ListChecks, label: 'Tareas', desc: 'Pendientes y seguimiento' },
    { href: '/dashboard/whiteboards', icon: PenTool, label: 'Pizarras', desc: 'Lienzos visuales colaborativos' },
    { href: '/dashboard/dynamics', icon: Sparkles, label: 'Dinámicas', desc: 'Actividades interactivas' },
    { href: '/dashboard/documents', icon: Files, label: 'Plantillas', desc: 'Editor de plantillas' },
    { href: '/dashboard/tags', icon: Tags, label: 'Etiquetas', desc: 'Organización por etiquetas' },
    { href: '/dashboard/storage', icon: Database, label: 'Almacenamiento', desc: 'Archivos y espacio' },
    { href: UTILITIES_HREF, icon: Wrench, label: 'Utilitarios', desc: 'Edita, convierte y verifica datos' },
    { href: '/dashboard/settings', icon: Settings, label: 'Configuración', desc: 'Ajustes del sistema' },
    ...(user?.is_super_admin ? [{ href: '/dashboard/admin', icon: Shield, label: 'Admin', desc: 'Administración global' }] : []),
  ].filter(item => hasPermission(item.href) && (!isOffline || offlineV5DashboardPathAllowed(item.href, offlineRuntime.authorizedModules)))

  const mobileModules = user
    ? availableMobileAppModules(user).filter(module => !isOffline || offlineRuntime.authorizedModules.includes(module.key))
    : []
  const mobileModule = mobileAppModuleForPath(pathname)
  const mobileDefaultHref = isOffline ? mobileModules[0]?.href || '' : user ? firstMobileAppHref(user) : ''
  const subscriptionRecoveryPath = Boolean(
    user?.subscription_active === false && pathname?.startsWith('/dashboard/settings'),
  )
  const mobilePathAllowed = user
    ? isOffline
      ? Boolean(mobileModule && offlineRuntime.authorizedModules.includes(mobileModule.key))
      : isAllowedMobileAppPath(pathname, user, { allowSubscriptionRecovery: subscriptionRecoveryPath })
    : false
  const mobilePermissionDenied = Boolean(
    user && mobileModule && !canUseMobileAppModule(user, mobileModule),
  )

  useEffect(() => {
    if (!pwaReady || !mobileAppMode || !user || pathname !== '/dashboard') return
    const destination = mobileDefaultHref
    if (destination) router.replace(destination)
  }, [mobileAppMode, mobileDefaultHref, pathname, pwaReady, router, user])

  // When mobile overlay is open, always show expanded (not collapsed)
  const isCollapsed = effectiveSidebarCollapsed && !sidebarOpen
  const sidebarHeader = dashboardSidebarHeaderState(effectiveSidebarCollapsed, sidebarOpen)

  if (startup === 'unavailable') {
    return (
      <main className="flex min-h-dvh items-center justify-center bg-slate-50 p-5">
        <section aria-labelledby="session-recovery" className="w-full max-w-sm rounded-2xl border border-slate-200 bg-white p-6 text-center shadow-sm">
          <ClarinBrandMark label="Clarín" className="mx-auto h-10 w-10 rounded-xl" />
          <h1 id="session-recovery" className="mt-4 text-lg font-semibold text-slate-900">No pudimos verificar tu sesión</h1>
          <p role="alert" className="mt-2 text-sm leading-6 text-slate-600">
            {isOffline ? 'Vuelve a intentar abrir tu copia local.' : 'Revisa tu conexión y vuelve a intentarlo. También puedes iniciar sesión de nuevo.'}
          </p>
          <div className="mt-5 flex flex-wrap justify-center gap-2">
            <button type="button" onClick={() => setSessionAttempt(value => value + 1)} className="inline-flex min-h-11 items-center justify-center gap-2 rounded-xl bg-emerald-700 px-4 text-sm font-semibold text-white hover:bg-emerald-800">
              <RefreshCw aria-hidden="true" className="h-4 w-4" /> Reintentar
            </button>
            {!isOffline && <a href="/login?reauth=1" className="inline-flex min-h-11 items-center justify-center rounded-xl border border-slate-200 px-4 text-sm font-semibold text-slate-700 hover:bg-slate-50">Iniciar sesión</a>}
          </div>
        </section>
      </main>
    )
  }

  if (startup === 'checking' || !pwaReady || (mobileAppMode && pathname === '/dashboard' && Boolean(mobileDefaultHref))) {
    return (
      <div className="h-screen flex items-center justify-center bg-slate-50">
        <div className="flex flex-col items-center gap-3">
          <ClarinBrandMark label="Clarín" className="h-10 w-10 rounded-xl" />
          <div role="status" aria-label="Abriendo Clarín" className="motion-safe:animate-spin rounded-full h-6 w-6 border-2 border-emerald-200 border-t-emerald-600" />
        </div>
      </div>
    )
  }

  if (!user) return null

  const subscriptionBlocked = !isOffline && user.subscription_active === false && !pathname?.startsWith('/dashboard/settings')
  const mobileNoModules = mobileAppMode && mobileModules.length === 0 && !(!isOffline && pathname === '/dashboard/storage')
  const mobilePathUnavailable = mobileAppMode && !mobileNoModules && pathname !== '/dashboard' && !mobilePathAllowed

  if (subscriptionBlocked) {
    return (
      <NotificationProvider accountId={user.account_id} mobileAppMode={mobileAppMode}>
        {sessionBlocked && <OnlineSessionBlock checking={sessionNotice === 'checking'} />}
        <div className="min-h-screen bg-slate-950 flex items-center justify-center p-4">
          <div className="w-full max-w-xl bg-slate-900 border border-slate-800 rounded-2xl shadow-2xl shadow-black/30 p-6 sm:p-8 text-center">
            <div className="mb-5 flex items-center justify-center gap-2.5">
              <ClarinBrandMark className="h-8 w-8 rounded-lg" />
              <span className="text-sm font-bold text-white">Clarin</span>
            </div>
            <div className="w-14 h-14 bg-amber-500/10 border border-amber-500/20 rounded-2xl flex items-center justify-center mx-auto mb-5">
              <AlertTriangle className="w-7 h-7 text-amber-300" />
            </div>
            <h1 className="text-2xl font-bold text-white tracking-tight">Suscripción requiere atención</h1>
            <p className="text-slate-400 text-sm mt-3 leading-relaxed">
              Tu cuenta {user.account_name || 'actual'} está en estado {subscriptionLabel(user.subscription_status)}. Para proteger la operación, las funciones del CRM quedan pausadas hasta reactivar el plan.
            </p>
            <div className="mt-6 grid sm:grid-cols-2 gap-3 text-left">
              <div className="bg-slate-950 border border-slate-800 rounded-xl p-4">
                <p className="text-xs text-slate-500 uppercase tracking-wider">Plan</p>
                <p className="text-sm font-semibold text-slate-100 mt-1">{user.plan || 'Sin plan'}</p>
              </div>
              <div className="bg-slate-950 border border-slate-800 rounded-xl p-4">
                <p className="text-xs text-slate-500 uppercase tracking-wider">Estado</p>
                <p className="text-sm font-semibold text-amber-300 mt-1">{subscriptionLabel(user.subscription_status)}</p>
              </div>
            </div>
            <div className="mt-7 flex flex-col sm:flex-row gap-3 justify-center">
              <Link href="/dashboard/settings" className="inline-flex items-center justify-center gap-2 bg-emerald-500 hover:bg-emerald-400 text-slate-950 px-4 py-2.5 rounded-xl text-sm font-bold transition-all shadow-lg shadow-emerald-500/20">
                <CreditCard className="w-4 h-4" />
                Ver configuración
              </Link>
              <button onClick={handleLogout} className="inline-flex items-center justify-center gap-2 bg-slate-800 hover:bg-slate-700 text-slate-200 px-4 py-2.5 rounded-xl text-sm font-semibold transition-all border border-slate-700">
                <LogOut className="w-4 h-4" />
                Cerrar sesión
              </button>
            </div>
          </div>
        </div>
      </NotificationProvider>
    )
  }

  return (
    <UtilitiesWorkspacePreferencesProvider value={utilitiesWorkspace}>
    <DashboardFocusProvider scopeKey={JSON.stringify([user.id, user.account_id, pathname])} enabled={!mobileAppMode}>
    <LeadPolicyProvider value={leadPolicy}>
    <NotificationProvider accountId={user.account_id} mobileAppMode={mobileAppMode}>
    <ChatInboxSession.Provider value={chatOwner}>
    <ChatMobileChromeProvider value={chatMobileChromeContextValue}>
    <TeamPresenceProvider key={`${user.account_id}:${user.id}`} user={user} enabled={!isOffline && !sessionBlocked && !subscriptionBlocked}>
    {sessionBlocked && <OnlineSessionBlock checking={sessionNotice === 'checking'} />}
    {!isOffline && !sessionBlocked && sessionNotice !== 'none' && typeof document !== 'undefined' && createPortal(
      <aside aria-label="Aviso de sesión" className="fixed inset-x-3 bottom-[max(5rem,env(safe-area-inset-bottom))] z-[400] ml-auto flex max-w-sm flex-wrap items-center gap-2 rounded-2xl border border-amber-200 bg-white p-3 shadow-lg sm:inset-x-5">
        <p role="status" className="min-w-0 flex-1 text-sm text-slate-700">{sessionNotice === 'continue-error' ? 'No se pudo renovar la sesión. Inténtalo de nuevo.' : 'Tu sesión está por cerrarse por inactividad.'}</p>
        <button type="button" disabled={sessionNotice === 'continuing'} onClick={() => void continueOnlineSession()} className="min-h-11 shrink-0 rounded-xl bg-emerald-700 px-3 text-sm font-semibold text-white hover:bg-emerald-800 disabled:opacity-60">{sessionNotice === 'continuing' ? 'Verificando…' : 'Continuar sesión'}</button>
      </aside>, document.body,
    )}
    <div className="app-viewport bg-slate-50 flex overflow-hidden">
      {/* Mobile sidebar overlay */}
      {!mobileAppMode && sidebarOpen && (
        <div
          className="fixed inset-0 bg-black/30 backdrop-blur-sm z-30 lg:hidden"
          onClick={() => setSidebarOpen(false)}
        />
      )}

      {/* Sidebar */}
      {!mobileAppMode && <DashboardFocusSidebar className={`
        fixed lg:static inset-y-0 left-0 z-40
        ${isCollapsed ? 'lg:w-[68px]' : 'lg:w-60'} w-64
        bg-slate-800/95 backdrop-blur-md border-r border-slate-700/50
        transform transition-all duration-200 ease-in-out
        ${sidebarOpen ? 'translate-x-0' : '-translate-x-full lg:translate-x-0'}
        flex flex-col shadow-xl shadow-slate-900/20
        pt-[env(safe-area-inset-top)] pb-[env(safe-area-inset-bottom)] lg:pt-0 lg:pb-0
      `}>
        {/* Brand and desktop collapse control */}
        <div data-dashboard-sidebar-header data-collapsed={sidebarHeader.compact ? 'true' : 'false'} className={`h-14 flex items-center ${sidebarHeader.compact ? 'justify-center px-2' : 'justify-between px-4'} border-b border-slate-700/50 shrink-0`}>
          {sidebarHeader.showBrand && <Link href="/dashboard" aria-label="Ir al inicio de Clarin" className="flex items-center gap-2.5 overflow-hidden group">
            <ClarinBrandMark data-dashboard-brand-mark className="h-8 w-8 shrink-0 rounded-lg shadow-lg shadow-emerald-500/25 transition-all duration-200 group-hover:shadow-emerald-500/40" />
            <span className="font-bold text-lg text-white whitespace-nowrap tracking-tight">Clarin</span>
          </Link>}
          {sidebarHeader.showExpandControl && <CollapsedSidebarExpandButton onExpand={toggleSidebarCollapsed} />}
          {sidebarHeader.showCollapseControl && <div className="flex shrink-0 items-center gap-0.5"><DashboardFocusEnterButton /><button onClick={() => setSidebarOpen(false)} className="lg:hidden flex h-11 w-11 items-center justify-center hover:bg-slate-700 rounded-lg transition-colors" aria-label="Cerrar menú"><X className="w-5 h-5 text-slate-400" /></button><button onClick={toggleSidebarCollapsed} className="hidden rounded-lg p-1.5 text-slate-500 transition-all duration-200 hover:bg-slate-700/60 hover:text-slate-300 lg:flex" title="Colapsar menú" aria-label="Colapsar menú" aria-expanded="true"><PanelLeftClose className="h-[18px] w-[18px]" /></button></div>}
        </div>

        {sidebarHeader.compact && <CompactDashboardFocusEntry />}

        {/* Navigation */}
        <nav className={`${isCollapsed ? 'px-2 py-3' : 'px-2.5 py-3'} space-y-0.5 flex-1 overflow-y-auto`}>
          {navItems.map((item) => {
            const isActive = pathname === item.href ||
              (item.href !== '/dashboard' && pathname.startsWith(item.href))

            return (
              <Link
                key={item.href}
                href={item.href}
                aria-label={item.label}
                onClick={() => setSidebarOpen(false)}
                className={`
                  group/nav relative flex min-h-11 lg:min-h-0 items-center ${isCollapsed ? 'justify-center px-2' : 'gap-3 px-3'} py-2 rounded-lg transition-all duration-200 text-[13px]
                  ${isActive
                    ? 'bg-emerald-500/15 text-emerald-400 font-semibold shadow-sm shadow-emerald-500/10'
                    : 'text-slate-400 hover:bg-slate-700/50 hover:text-slate-200'
                  }
                `}
              >
                <item.icon className={`w-[18px] h-[18px] shrink-0 transition-transform duration-200 group-hover/nav:scale-110 ${isActive ? 'text-emerald-400' : ''}`} />
                {!isCollapsed && <span className="truncate">{item.label}</span>}
                {!isCollapsed && item.href === '/dashboard/tasks' && <TaskBadge />}
                {!isCollapsed && isActive && <div className="ml-auto w-1.5 h-1.5 rounded-full bg-emerald-400 animate-pulse" />}
                {isCollapsed && (
                  <div className="absolute left-full ml-3 px-3 py-2 bg-slate-900 rounded-lg shadow-xl shadow-black/30 opacity-0 invisible group-hover/nav:opacity-100 group-hover/nav:visible transition-all duration-150 pointer-events-none z-50 whitespace-nowrap border border-slate-700/50">
                    <p className="text-sm font-medium text-white">{item.label}</p>
                    {'desc' in item && <p className="text-[11px] text-slate-400 mt-0.5">{(item as any).desc}</p>}
                    <div className="absolute top-1/2 -left-1 -translate-y-1/2 w-2 h-2 bg-slate-900 rotate-45 border-l border-b border-slate-700/50" />
                  </div>
                )}
              </Link>
            )
          })}
        </nav>

        {/* Installation stays optional and never changes the complete dashboard. */}
        {!isOffline && <PwaInstallMenuAction compact={isCollapsed} onInvoked={() => setSidebarOpen(false)} />}

        {/* Eros launcher stays visible without exposing the mascot while closed. */}
        {!isOffline && erosAvailable && <div className={`shrink-0 border-t border-slate-700/50 ${isCollapsed ? 'p-2' : 'px-2.5 py-2'}`}>
          <button
            type="button"
            onClick={() => { if (requireOnline('Abrir Eros')) setIsErosOpen(true) }}
            aria-label="Abrir Eros"
            aria-keyshortcuts="Control+I Meta+I"
            className={`w-full min-h-11 lg:min-h-0 flex items-center ${isCollapsed ? 'justify-center p-2' : 'gap-2.5 px-3 py-2'} rounded-lg border border-emerald-500/20 bg-emerald-500/10 text-emerald-300 transition-all hover:border-emerald-400/40 hover:bg-emerald-500/15 hover:text-emerald-200 focus:outline-none focus-visible:ring-2 focus-visible:ring-emerald-400/60`}
            title={isOffline ? 'Eros necesita conexión' : isCollapsed ? 'Abrir Eros (Ctrl+I)' : undefined}
          >
            <Sparkles className="h-[18px] w-[18px] shrink-0" aria-hidden="true" />
            {!isCollapsed && (
              <>
                <span className="flex-1 text-left text-[13px] font-semibold">Eros</span>
                <span className="text-[10px] text-emerald-400/70">Ctrl+I</span>
              </>
            )}
          </button>
        </div>}

        {/* Account name / switcher */}
        <div className={`shrink-0 border-t border-slate-700/50 ${isCollapsed ? 'p-2' : 'px-2.5 py-2'}`}>
          <AccountSwitcher currentAccount={{ id: user.account_id, name: user.account_name || 'Cuenta' }} accountCount={isOffline ? 1 : accountCount} collapsed={isCollapsed} isSuperAdmin={user.is_super_admin} onSwitch={handleSwitchAccount} />
        </div>

        {/* User section */}
        <div className={`shrink-0 ${isCollapsed ? 'p-2' : 'px-2.5 py-3'} border-t border-slate-700/50`}>
          {isCollapsed ? (
            <div className="flex flex-col items-center gap-2">
              <div className="w-9 h-9 bg-emerald-500/15 rounded-lg flex items-center justify-center ring-1 ring-emerald-500/20">
                <span className="text-emerald-400 font-semibold text-sm">
                  {user.display_name?.charAt(0) || user.username.charAt(0).toUpperCase()}
                </span>
              </div>
              <button
                onClick={handleLogout}
                title="Cerrar Sesión"
                className="p-1.5 text-slate-500 hover:text-red-400 hover:bg-red-500/10 rounded-lg transition-all duration-200"
              >
                <LogOut className="w-4 h-4" />
              </button>
            </div>
          ) : (
            <div className="flex items-center gap-2.5">
              <div className="w-9 h-9 bg-emerald-500/15 rounded-lg flex items-center justify-center shrink-0 ring-1 ring-emerald-500/20">
                <span className="text-emerald-400 font-semibold text-sm">
                  {user.display_name?.charAt(0) || user.username.charAt(0).toUpperCase()}
                </span>
              </div>
              <div className="flex-1 min-w-0">
                <p className="font-medium text-slate-200 truncate text-sm leading-tight">
                  {user.display_name || user.username}
                </p>
                <p className="text-[11px] text-slate-500 truncate">
                  {user.is_super_admin ? 'Super Admin' : user.is_admin ? 'Admin' : user.role || 'Usuario'}
                </p>
              </div>
              <button
                onClick={handleLogout}
                title="Cerrar Sesión"
                className="p-1.5 text-slate-500 hover:text-red-400 hover:bg-red-500/10 rounded-lg transition-all duration-200 shrink-0"
              >
                <LogOut className="w-4 h-4" />
              </button>
            </div>
          )}
        </div>

        {/* Version */}
        {!isOffline && <div className={`shrink-0 ${isCollapsed ? 'px-2 pb-2' : 'px-2.5 pb-3'}`}>
          <button
            onClick={openChangelog}
            title="Ver changelog"
            className={`w-full flex items-center ${isCollapsed ? 'justify-center' : 'gap-1.5 px-2.5'} py-1 rounded-md hover:bg-slate-700/50 transition-all duration-200 group`}
          >
            <FileText className="w-3 h-3 text-slate-600 group-hover:text-slate-400 shrink-0" />
            {!isCollapsed && (
              <span className="text-[10px] text-slate-600 group-hover:text-slate-400 font-mono truncate">
                v{clientVersion}
              </span>
            )}
          </button>
        </div>}
      </DashboardFocusSidebar>}

      {/* Main content */}
      <div className="flex-1 flex flex-col min-w-0 min-h-0">
        {/* Update available banner */}
        {updateAvailable && (
          <div className="bg-gradient-to-r from-emerald-500 to-teal-500 text-white pl-[max(0.75rem,env(safe-area-inset-left))] pr-[max(0.75rem,env(safe-area-inset-right))] sm:px-4 pt-[max(0.5rem,env(safe-area-inset-top))] pb-2 flex flex-col items-stretch gap-2 sm:flex-row sm:items-center sm:justify-between shrink-0 shadow-sm">
            <div className="flex min-w-0 items-center gap-2 text-sm">
              <RefreshCw className="w-4 h-4" />
              <span className="min-w-0 truncate font-medium">Nueva versión disponible</span>
              {serverVersion && <span className="min-w-0 truncate text-emerald-100 text-xs">v{serverVersion}</span>}
            </div>
            <div className="flex items-center justify-end gap-2">
              <button
                onClick={openChangelog}
                className="text-xs text-emerald-100 hover:text-white underline underline-offset-2 transition-colors"
              >
                Ver cambios
              </button>
              <button
                onClick={() => window.location.reload()}
                className="min-h-9 px-3 py-1 bg-white/20 hover:bg-white/30 rounded-md text-xs font-medium transition-colors"
              >
                Actualizar
              </button>
              <button
                onClick={dismissUpdate}
                className="flex h-9 w-9 items-center justify-center hover:bg-white/20 rounded transition-colors"
                aria-label="Descartar actualización"
              >
                <X className="w-3.5 h-3.5" />
              </button>
            </div>
          </div>
        )}

        {mobileAppMode ? (
          <MobileAppHeader
            user={user}
            accountCount={accountCount}
            activeLabel={mobileModule?.label || (pathname === '/dashboard/storage' ? 'Almacenamiento' : subscriptionRecoveryPath ? 'Configuración' : 'Clarin móvil')}
            storageAvailable={!isOffline}
            version={clientVersion}
            hidden={chatConversationActive || chatComposerKeyboardOpen || chatComposerAccessoryOpen}
            onSwitchAccount={handleSwitchAccount}
            onLogout={handleLogout}
          />
        ) : (
          /* Top bar - mobile only */
          <header data-testid="dashboard-mobile-header" className={`${updateAvailable ? 'h-14' : 'h-[calc(3.5rem+env(safe-area-inset-top))] pt-[env(safe-area-inset-top)]'} ${chatComposerKeyboardOpen || chatComposerAccessoryOpen ? 'hidden' : 'flex'} items-center border-b border-slate-200/80 bg-white pl-[max(0.75rem,env(safe-area-inset-left))] pr-[max(0.75rem,env(safe-area-inset-right))] sm:px-4 lg:hidden shrink-0`}>
            <button
              onClick={() => setSidebarOpen(true)}
              className="flex h-11 w-11 items-center justify-center hover:bg-slate-100 rounded-lg transition-colors"
              aria-label="Abrir menú"
            >
              <Menu className="w-5 h-5 text-slate-600" />
            </button>
            <div className="ml-3 flex items-center gap-2 flex-1">
              <ClarinBrandMark className="h-6 w-6 rounded-md" />
              <span className="font-semibold text-slate-800 text-sm">Clarin</span>
            </div>
            {!isOffline && erosAvailable && <button
              type="button"
              onClick={() => { if (requireOnline('Abrir Eros')) setIsErosOpen(true) }}
              className="flex h-11 w-11 items-center justify-center rounded-lg text-emerald-600 transition-colors hover:bg-emerald-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500/50"
              aria-label="Abrir Eros"
            >
              <Sparkles className="h-5 w-5" aria-hidden="true" />
            </button>}
          </header>
        )}

        {mobileAppMode && !isOffline && <MobileOfflineStatus />}
        {user && <OfflineConnectionBannerV5 key={`${user.id}:${user.account_id}`} userId={user.id} accountId={user.account_id} username={user.username} />}
        <OfflineRuntimeIndicator />

        <DashboardFocusRestoreBar />

        {/* Page content */}
        <main className={`flex-1 flex flex-col overflow-hidden min-h-0 ${
          mobileNoModules || mobilePathUnavailable || pathname === '/dashboard/chats' || pathname === '/dashboard/chat-api' || pathname === '/dashboard/tasks' || isUtilitiesPath(pathname) || pathname?.startsWith('/dashboard/documents') || pathname?.startsWith('/dashboard/whiteboards') ? 'p-0' : mobileAppMode ? 'p-3 sm:p-4 lg:p-5' : 'p-3 pb-[max(0.75rem,env(safe-area-inset-bottom))] sm:p-4 lg:p-5'
        } ${(chatComposerKeyboardOpen || chatComposerAccessoryOpen) && !updateAvailable ? 'pt-[env(safe-area-inset-top)]' : ''}`}>
          {mobileNoModules ? (
            <MobileUnavailableSurface returnHref="" noModules />
          ) : mobilePathUnavailable ? (
            <MobileUnavailableSurface returnHref={mobileDefaultHref} permissionDenied={mobilePermissionDenied} />
          ) : isUtilitiesPath(pathname) && (!user || !canUseUtilities(user)) ? (
            <MobileUnavailableSurface returnHref="/dashboard" permissionDenied />
          ) : isLeadModulePath(pathname) && !leadPolicy.leadsEnabled ? <LeadModuleUnavailable state={leadPolicy} /> : children}
        </main>

        {mobileAppMode && (
          <MobileAppBottomNavigation
            modules={mobileModules}
            pathname={pathname}
            hidden={chatConversationActive || chatComposerKeyboardOpen || chatComposerAccessoryOpen || subscriptionRecoveryPath}
          />
        )}
      </div>

      {/* In docked mode Eros is a real flex sibling and the CRM yields space to it. */}
      {!mobileAppMode && !isOffline && <ErosAssistant isOpenProp={erosAvailable && isErosOpen} onClose={() => setIsErosOpen(false)} />}

    </div>

    {/* Changelog Modal */}
    {showChangelog && (
      <div className="responsive-dialog-backdrop fixed inset-0 bg-black/40 backdrop-blur-sm z-50 flex items-center justify-center">
        <div ref={changelogDialog} role="dialog" aria-modal="true" aria-label="Novedades" className="responsive-dialog-panel bg-white rounded-2xl shadow-2xl w-full max-w-2xl max-h-[80vh] flex flex-col overflow-hidden" onClick={e => e.stopPropagation()}>
          {/* Header */}
          <div className="flex shrink-0 items-center justify-between gap-3 px-4 pb-4 pt-[max(1rem,env(safe-area-inset-top))] sm:px-6 sm:py-5 border-b border-slate-100">
            <div className="flex min-w-0 flex-wrap items-center gap-2 sm:gap-3">
              <h2 className="text-lg font-bold text-slate-800">Novedades</h2>
              <span className="inline-flex items-center gap-1.5 px-3 py-1 bg-emerald-50 border border-emerald-200 rounded-full">
                <span className="w-1.5 h-1.5 bg-emerald-500 rounded-full animate-pulse" />
                <span className="break-all text-xs font-semibold text-emerald-700 font-mono">v{clientVersion}</span>
              </span>
            </div>
            <button onClick={closeChangelog} className="flex h-11 w-11 shrink-0 items-center justify-center hover:bg-slate-100 rounded-lg transition-colors" title="Cerrar (Esc)" aria-label="Cerrar novedades">
              <X className="w-5 h-5 text-slate-400" />
            </button>
          </div>
          {/* Body */}
          <div className="min-h-0 flex-1 overflow-y-auto px-4 pt-4 pb-[max(1rem,env(safe-area-inset-bottom))] sm:px-6 sm:py-5">
            {changelog.phase === 'error' ? (
              <div role="alert" className="flex flex-col items-center gap-3 py-8 text-center text-sm text-slate-600">
                No se pudieron cargar las novedades.
                <button type="button" onClick={openChangelog} className="min-h-11 rounded-xl bg-emerald-700 px-4 font-medium text-white hover:bg-emerald-800">
                  Reintentar
                </button>
              </div>
            ) : changelog.phase === 'ready' && !changelog.sections.length ? (
              <p role="status" className="py-8 text-center text-sm text-slate-600">Aún no hay novedades publicadas.</p>
            ) : changelog.phase === 'ready' ? (
              <div className="space-y-6">
                {(() => {
                  const badgeColors: Record<string, string> = {
                    '✨': 'bg-blue-50 text-blue-600 border-blue-100',
                    '🐛': 'bg-red-50 text-red-600 border-red-100',
                    '💄': 'bg-purple-50 text-purple-600 border-purple-100',
                    '⚡': 'bg-amber-50 text-amber-600 border-amber-100',
                    '🔧': 'bg-slate-50 text-slate-600 border-slate-200',
                  }
                  return changelog.sections.map((dateSection, di) => (
                    <div key={di}>
                      <div className="flex items-center gap-2 mb-4">
                        <div className="w-2 h-2 bg-slate-300 rounded-full" />
                        <h3 className="text-sm font-bold text-slate-700">{dateSection.date}</h3>
                        <div className="flex-1 border-t border-slate-100" />
                      </div>
                      <div className="space-y-4 pl-2">
                        {dateSection.builds.map((build, bi) => (
                          <div key={bi} className="bg-slate-50/50 rounded-xl border border-slate-100 overflow-hidden">
                            <div className="px-4 py-2.5 border-b border-slate-100 bg-white">
                              <h4 className="text-xs font-semibold text-emerald-600">{build.title}</h4>
                            </div>
                            <div className="px-4 py-2.5 space-y-1.5">
                              {build.items.map((item, ii) => (
                                <div key={ii} className="flex items-start gap-2.5">
                                  {item.emoji ? (
                                    <span className={`text-[10px] px-1.5 py-0.5 rounded-md shrink-0 mt-0.5 border ${badgeColors[item.emoji] || 'bg-slate-50 text-slate-500 border-slate-200'}`}>{item.emoji}</span>
                                  ) : (
                                    <span className="w-1.5 h-1.5 bg-slate-300 rounded-full shrink-0 mt-2" />
                                  )}
                                  <span className="text-sm text-slate-600 leading-relaxed">{item.text}</span>
                                </div>
                              ))}
                            </div>
                          </div>
                        ))}
                      </div>
                    </div>
                  ))
                })()}
              </div>
            ) : (
              <div role="status" className="flex items-center justify-center py-12">
                <span className="sr-only">Cargando novedades</span>
                <div className="motion-safe:animate-spin rounded-full h-6 w-6 border-2 border-emerald-200 border-t-emerald-600" />
              </div>
            )}
          </div>
        </div>
      </div>
    )}

    {!mobileAppMode && !showChangelog && <PwaInstallExperience />}

    </TeamPresenceProvider>
    </ChatMobileChromeProvider>
    </ChatInboxSession.Provider>
    </NotificationProvider>
    </LeadPolicyProvider>
    </DashboardFocusProvider>
    </UtilitiesWorkspacePreferencesProvider>
  )
}
