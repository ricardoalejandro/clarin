import type { Page } from '@playwright/test'

export const cloudTestAccount = '20000000-0000-4000-8000-000000000008'
export const cloudTestUser = '20000000-0000-4000-8000-000000000009'

export async function studioSession(page: Page, base: string) {
  await page.context().addCookies([{ name: 'auth-token', value: 'synthetic-session', url: base, httpOnly: true, sameSite: 'Lax' }])
  await page.addInitScript(() => {
    localStorage.setItem('token', 'cookie-session')
    localStorage.setItem('clarin:auth_refreshed_at', String(Date.now()))
    localStorage.setItem('clarin:last_activity_at', String(Date.now()))
    localStorage.setItem('clarin:pwa-install-dismissed-until', String(Date.now() + 86400000))
  })
  await page.routeWebSocket('**/ws**', socket => socket.onMessage(() => {}))
  const actor = {
    id: cloudTestUser, username: 'sofia', display_name: 'Sofía Vega', account_id: cloudTestAccount,
    account_name: 'Estudio Nube', is_admin: true, is_super_admin: false, role: 'admin', is_active: true,
    permissions: ['chats', 'settings', 'devices', 'integrations', 'contacts'], subscription_status: 'active', subscription_active: true,
  }
  const session = { scope: 'studio', account_id: cloudTestAccount, idle_timeout_minutes: 180, server_now: new Date().toISOString(),
    idle_expires_at: new Date(Date.now() + 10_800_000).toISOString(), absolute_expires_at: new Date(Date.now() + 86_400_000).toISOString() }
  await page.route('**/api/**', route => route.fulfill({ json: { success: true, user: actor, accounts: [
    { account_id: actor.account_id, account_name: actor.account_name, role: actor.role, is_default: true },
  ], session, devices: [], account: { id: actor.account_id, name: actor.account_name } } }))
}

export async function officialWhatsApp(page: Page, base: string, long = false) {
  await studioSession(page, base)
  const channel = { id: 'line-1', phone: '+1 650 555 0100', name: 'Estudio Nube', status: 'connected', api_display_phone: '+1 650 555 0100', api_sending_enabled: true, api_templates_enabled: true }
  const templates: Record<string, unknown>[] = []
  const mutations: { path: string; data: Record<string, unknown> }[] = []
  const date = (minutes: number) => new Date(Date.now() + minutes * 60000).toISOString()
  const chats = ['Clara Soto', 'Manuel Prieto', 'Abril Rivera', 'Daniel Ortiz', 'Ariana Flores'].map((name, index) => ({
    id: 'chat-' + index, account_id: cloudTestAccount, device_id: channel.id, device_name: channel.name,
    jid: index === 1 ? 'cloud.abcdef@bsuid' : '1650555010' + (index + 1) + '@s.whatsapp.net',
    contact_name: name, name, last_message: ['¿Me confirman la hora de mi taller?', 'Muchas gracias, nos vemos el jueves.', 'Ya envié los documentos.', '¿Quedan plazas para enero?', 'Perfecto, gracias.'][index],
    last_message_at: date(-index * 22 - 1), customer_service_window_expires_at: date(1438 - index * 22), unread_count: 0,
  }))
  const threads = chats.map((chat, index) => {
    const texts = index === 0 ? ['¡Hola! Me inscribí en el taller de fotografía.', '¡Hola, Clara! Sí, tenemos tu inscripción.', chat.last_message] : [chat.last_message]
    if (long && index === 0) texts.unshift(...Array.from({ length: 100 }, (_, id) => 'Mensaje anterior ' + id))
    return texts.map((body, i) => ({
      id: chat.id + '-' + i, chat_id: chat.id, message_id: 'wamid.' + chat.id + i, timestamp: date((i - texts.length) * 2),
      is_from_me: i === texts.length - 2, is_read: true, message_type: 'text', provider: 'whatsapp_cloud_api',
      status: i === texts.length - 2 ? 'read' : 'received', body,
    }))
  })
  const items = ['smb_app_state_sync', 'history'].map((kind, index) => ({
    kind, lifecycle: 'connected', state: index === 0 ? 'complete' : 'idle', device_id: channel.id,
    deadline: date(360), progress: index === 0 ? 100 : 0, received: index === 0 ? 238 : 0, skipped: 0, errors: 0, pending: 0,
  }))
  let hold: Promise<void> | undefined
  await page.route('**/api/{whatsapp-api,chat-api}/**', async route => {
    const req = route.request()
    const url = new URL(req.url())
    const path = url.pathname
    const edge = path.split('/').at(-1)
    const reply = (body: object) => route.fulfill({ json: { success: true, ...body } })
    if (req.method() !== 'GET') {
      const data = req.postDataJSON()
      mutations.push({ data, path })
      if (edge === 'submit') templates.push({ ...data, id: 'template-1', status: 'pending', updated_at: date(0), device_id: channel.id })
      if (edge === 'import') items[1].state = 'accepted'
      if (edge === 'send') {
        await hold
        const index = chats.findIndex(chat => chat.id === data.chat_id)
        const id = String(threads[index].length + 1)
        const message = { ...threads[index][0], timestamp: date(0), id: 'new-' + id, message_id: 'wamid.out-' + id, body: data.body, is_from_me: true, status: 'sent' }
        threads[index].push(message)
        chats[index].last_message = message.body
        chats[index].last_message_at = message.timestamp
        return reply({ message })
      }
      return reply({})
    }
    if (edge === 'configuration') return reply({ configuration: {
      ready: true, app_id: '1000001', configuration_id: '1000002', graph_version: 'v27.0', webhook_url: 'https://example.org/api/whatsapp/cloud/webhook',
      webhook_verify_configured: true, webhook_signature_configured: true, token_encryption_configured: true, missing: [],
    } })
    if (edge === 'overview') return reply({ overview: { approved_templates: 0, template_count: templates.length, open_window_count: 5, webhook_event_count: 12 } })
    if (edge === 'connections' || edge === 'channels') return reply({ channels: [channel] })
    if (edge === 'templates') return reply({ templates })
    if (edge === 'coexistence') return reply({ sync: items })
    if (edge === 'windows') return reply({ windows: chats.map(item => ({ ...item, chat_id: item.id, can_reply: true })) })
    if (edge === 'chats') {
      const found = chats.filter(c => c.name.toLowerCase().includes((url.searchParams.get('search') || '').toLowerCase()))
      return reply({ chats: found, total: found.length })
    }
    if (edge === 'messages') {
      const list = threads[chats.findIndex(chat => chat.id === path.split('/').at(-2))]
      const end = Math.max(0, list.length - Number(url.searchParams.get('offset')))
      return reply({ messages: list.slice(Math.max(0, end - Number(url.searchParams.get('limit'))), end) })
    }
    return reply({ events: [] })
  })
  return { mutations, pauseReply: () => {
    let release!: () => void
    hold = new Promise(resolve => { release = resolve })
    return release
  } }
}
