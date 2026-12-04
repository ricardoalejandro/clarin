import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { fileURLToPath } from 'node:url'
import { chromium } from 'playwright'

const origin = new URL(process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:3011')
assert.ok(['localhost', '127.0.0.1'].includes(origin.hostname))
const browser = await chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || undefined })
try {
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, bypassCSP: true, serviceWorkers: 'block' })
  const page = await context.newPage()
  const report = message => { if (process.env.CHAT_BENCH_DEBUG) console.error(message) }
  page.on('pageerror', error => report(error.message))
  report('Chromium ready')
  if (!process.env.PLAYWRIGHT_BASE_URL) {
    const frontend = fileURLToPath(new URL('../frontend/', import.meta.url))
    const require = createRequire(new URL('../frontend/package.json', import.meta.url))
    const esbuild = require('esbuild')
    const tailwind = require('tailwindcss')
    const postcss = require('postcss')
    const { outputFiles } = await esbuild.build({
      absWorkingDir: frontend, write: false, bundle: true, minify: true, target: 'es2022', jsx: 'automatic', outdir: 'dist',
      define: { 'process.env.NODE_ENV': '"production"', 'process.env.NEXT_PUBLIC_API_URL': '""' },
      stdin: { resolveDir: frontend, loader: 'tsx', contents: "import {createRoot} from 'react-dom/client'; import Chats from './src/app/dashboard/chats/page'; createRoot(document.getElementById('root')).render(<Chats/>);" },
    })
    const css = await postcss([tailwind({ content: [frontend + 'src/components/chat/**/*.{tsx,ts}', frontend + 'src/app/dashboard/chats/page.tsx'] })]).process('@tailwind base; @tailwind components; @tailwind utilities;', { from: undefined })
    report('Production ChatsPage and styles compiled')
    await page.route('**/dashboard/chats', route => route.fulfill({ contentType: 'text/html', body: '<!DOCTYPE html><meta charset="utf-8"><link rel="stylesheet" href="/bench.css"><div id="root" style="display:flex;height:100vh"></div><script src="/bench.js"></script>' }))
    await page.route('**/bench.css', route => route.fulfill({ contentType: 'text/css', body: css.css }))
    const script = Buffer.from(outputFiles.find(f => f.path.endsWith('.js')).contents)
    await page.route('**/bench.js', route => route.fulfill({ contentType: 'application/javascript', body: script }))
  }
  page.setDefaultTimeout(15000)
  const devices = Array.from({ length: 20 }, (_, i) => ({
    id: 'line-' + i, name: 'Canal QA ' + String(i).padStart(2, '0'), status: 'connected', provider: 'whatsapp_web',
    runtime_capabilities: { can_start_chat: true, can_check_whatsapp: true },
  }))
  const chats = devices.map((device, i) => ({
    id: 'chat-' + i, jid: 'peer-' + i + '@s.whatsapp.net', name: 'Conversación QA ' + i, device_id: device.id,
    last_message: 'Prueba', unread_count: 0, last_message_at: new Date(Date.UTC(2025, 0, i + 1)).toISOString(),
  }))
  const sends = []
  let catalogs = 0
  await context.addCookies([{ name: 'auth-token', value: 'local-qa', url: origin.origin, httpOnly: true }])
  await context.addInitScript(() => {
    localStorage.setItem('token', 'local-qa')
    localStorage.setItem('clarin:last_activity_at', String(Date.now()))
    localStorage.setItem('clarin:auth_refreshed_at', String(Date.now()))
  })
  await page.routeWebSocket('**/ws**', socket => socket.onMessage(() => {}))
  await page.route('**/api/**', async route => {
    const url = new URL(route.request().url())
    let body = { success: true }
    if (url.pathname === '/api/me') {
      body = { ...body, user: { id: 'agent', account_id: 'account', username: 'qa', is_admin: true, permissions: ['chats'] }, accounts: [] }
    } else if (url.pathname === '/api/devices') {
      catalogs++
      body.devices = devices
    } else if (url.pathname === '/api/chats') {
      await new Promise(resolve => setTimeout(resolve, 200))
      const selected = url.searchParams.getAll('device_ids')
      body.chats = chats.filter(chat => !selected.length || selected.includes(chat.device_id))
      body.total = body.chats.length
    } else if (url.pathname === '/api/messages/send') {
      const payload = route.request().postDataJSON()
      sends.push(payload)
      body.message = { ...payload, id: 'persisted', message_id: 'provider', message_type: 'text', status: 'sent', is_from_me: true, timestamp: new Date().toISOString() }
    } else if (url.pathname.match(/^\/api\/chats\/chat-\d+$/)) {
      body.chat = chats.find(chat => url.pathname.endsWith('/' + chat.id))
      body.device = devices.find(device => device.id === body.chat.device_id)
    } else {
      Object.assign(body, { messages: [], settings: {}, notifications: [], quick_replies: [], stickers: [], total: 0 })
    }
    await route.fulfill({ json: body })
  })
  await page.goto(new URL('/dashboard/chats', origin).href, { waitUntil: 'domcontentloaded', timeout: 180000 })
  report('Chats page loaded')
  await page.locator('[data-chat-row-id]').first().waitFor({ timeout: 150000 })
  const cold = [], warm = []
  const selector = page.locator('[data-chat-list-header] button[aria-haspopup=listbox]').first()
  async function measure(device, expected) {
    await selector.click()
    const option = page.getByRole('option', { name: new RegExp('^' + device.name) })
    const result = await option.evaluate((element, id) => new Promise((resolve, reject) => {
      const timeout = setTimeout(() => reject(new Error('First frame with scoped rows timed out')), 10000)
      element.addEventListener('click', () => {
        const started = performance.now()
        function frame() {
          const rows = document.querySelectorAll('[data-chat-row-id]')
          if (rows.length === 1 && rows[0].dataset.chatRowId === id && rows[0].getBoundingClientRect().height > 0) {
            clearTimeout(timeout)
            requestAnimationFrame(() => resolve(performance.now() - started))
          } else requestAnimationFrame(frame)
        }
        requestAnimationFrame(frame)
      }, { once: true, capture: true })
      element.click()
    }), expected)
    await page.getByRole('option', { name: /^Todos los dispositivos/ }).click()
    await page.waitForFunction(() => document.querySelectorAll('[data-chat-row-id]').length > 1)
    return result
  }
  for (let i = 0; i < devices.length; i++) {
    cold.push(await measure(devices[i], chats[i].id))
    warm.push(await measure(devices[i], chats[i].id))
    report('Completed line ' + i)
  }
  const last = devices.at(-1)
  await selector.click()
  await page.getByRole('option', { name: new RegExp('^' + last.name) }).click()
  await page.keyboard.press('Escape')
  await page.getByRole('button', { name: 'Conversación con ' + chats.at(-1).name }).click()
  const editor = page.locator('[contenteditable=true][role=textbox]').last()
  await editor.fill('Prueba local')
  const [sent] = await Promise.all([
    page.waitForResponse(res => res.url().endsWith('/api/messages/send')),
    page.getByRole('button', { name: 'Enviar mensaje', exact: true }).click(),
  ])
  const { message } = await sent.json()
  assert.equal(message.status, 'sent')
  assert.equal(message.chat_id, chats.at(-1).id)
  assert.equal(message.device_id, last.id)
  await page.getByText('Prueba local', { exact: true }).last().waitFor()
  assert.equal(sends.length, 1)
  assert.equal(sends[0].device_id, last.id)
  assert.equal(sends[0].chat_id, chats.at(-1).id)
  assert.ok(sends[0].client_operation_id)
  assert.equal(catalogs, 1)
  const p95 = times => Number([...times].sort((a, b) => a - b)[Math.ceil(times.length * .95) - 1].toFixed(1))
  console.log(JSON.stringify({ browser: browser.version(), entry: process.env.PLAYWRIGHT_BASE_URL ? 'dashboard' : 'compiled ChatsPage', samplesPerMode: devices.length, simulatedApiMs: 200, coldP95Ms: p95(cold), warmP95Ms: p95(warm), catalogRequests: catalogs, confirmedTarget: true }))
  assert.ok(p95(cold) < 1000)
  assert.ok(p95(warm) < 150)
} finally {
  await browser.close()
}
