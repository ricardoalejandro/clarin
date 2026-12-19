// Offline geometry and gestures. No application, account or provider is contacted.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { fileURLToPath } from 'node:url'
import { chromium } from 'playwright'

const frontend = fileURLToPath(new URL('../frontend/', import.meta.url))
const require = createRequire(new URL('../frontend/package.json', import.meta.url))
const { outputFiles } = await require('esbuild').build({
  absWorkingDir: frontend, write: false, bundle: true, minify: true, target: 'es2022', jsx: 'automatic', outdir: 'dist',
  define: { 'process.env.NODE_ENV': '"production"', 'process.env.NEXT_PUBLIC_API_URL': '""' },
  stdin: { resolveDir: frontend, loader: 'tsx', contents: `
    import { createRoot } from 'react-dom/client'
    import { useRef, useState } from 'react'
    import { ConversationWindow } from './src/components/chat/ConversationWindow'
    const rows = Array.from({length: 58}, (_, i) => ({
      id: 'item-' + i, message_id: 'photo-' + i, from_jid: 'author', chat_id: 'scope',
      status: 'received', message_type: 'image', media_url: '/api/media/file/synthetic/' + i,
      timestamp: new Date(Date.UTC(2026, 1, 4, 12, 0, i)).toISOString(),
    }))
    const more = Array.from({length: 110}, (_, i) => ({id: 'text-' + i, message_type: 'text'}))
    function Fixture() {
      const ref = useRef(null), viewport = useRef(null)
      const [long, setLong] = useState(false)
      const [target, setTarget] = useState('')
      return <>
        <button onClick={() => setLong(true)}>Historial largo</button>
        <button onClick={() => {setTarget('photo-54'); ref.current?.reveal('photo-54', true)}}>Buscar foto</button>
        <div ref={viewport} style={{height:'calc(100dvh - 44px)', overflowY:'auto', padding:12}}>
          <ConversationWindow ref={ref} rows={long ? [...more, ...rows] : rows} anchor={{current:null}} viewport={viewport} target={target} author="Simulación">
            {(msg, index, album) => <div key={msg.id} data-chat-message-id={msg.id} style={{minHeight:68}}>
              {album?.grid}{album?.detail && <p>{msg.id}</p>}
            </div>}
          </ConversationWindow>
        </div>
      </>
    }
    createRoot(document.getElementById('root')).render(<Fixture/>)
  ` },
})
const globals = readFileSync(frontend + 'src/app/globals.css', 'utf8')
const styles = await require('postcss')([require('tailwindcss')({
  content: [frontend + 'src/components/chat/{ConversationWindow,MediaAlbum,ImageViewer}.tsx'],
})]).process('@tailwind base; @tailwind components; @tailwind utilities;', { from: undefined })
const css = styles.css + globals.slice(globals.indexOf('.app-viewport {'), globals.indexOf('\n.responsive-dialog-backdrop {\n  z-index'))
const browser = await chromium.launch({
  channel: process.env.PLAYWRIGHT_CHANNEL || undefined,
  executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH || undefined,
})
try {
  const page = await browser.newPage({ hasTouch: true, viewport: {width:320,height:640}, reducedMotion:'reduce' })
  page.setDefaultTimeout(6000)
  const errors = []
  page.on('pageerror', error => errors.push(error.message))
  await page.route('**/*', route => {
    const path = new URL(route.request().url()).pathname
    if (path === '/') return route.fulfill({contentType:'text/html',body:'<!doctype html><meta charset="utf-8"><div id="root"></div>'})
    if (path.startsWith('/api/media/file/synthetic/')) return route.fulfill({contentType:'image/svg+xml',body:'<svg xmlns="http://www.w3.org/2000/svg" width="640" height="480"><rect width="640" height="480" fill="#278288"/></svg>'})
    return route.abort()
  })
  await page.goto('http://localhost/')
  await page.addStyleTag({ content: css })
  await page.addScriptTag({ content: outputFiles.find(file => file.path.endsWith('.js')).text })
  const button = name => page.getByRole('button', { name })
  const opener = button(/Ver 55 archivos/)
  const dialog = page.getByRole('dialog')
  for (const width of [320,375,768,1024,1280,1440]) {
    await page.setViewportSize({ width,height:640 })
    await opener.focus()
    await opener.press('Enter')
    await dialog.getByText('4 de 58').waitFor()
    await page.waitForFunction(() => document.activeElement?.getAttribute('role') === 'dialog')
    assert.equal(await dialog.evaluate(node => [...node.querySelectorAll('button')].filter(b => b.offsetWidth).every(b => {
      const r = b.getBoundingClientRect()
      return r.left >= 0 && r.top >= 0 && r.bottom <= innerHeight && r.right <= innerWidth
    })),true)
    await page.keyboard.press('ArrowRight')
    await dialog.getByText('5 de 58').waitFor()
    if (width === 320) {
      const session = await page.context().newCDPSession(page)
      for (const [type,x] of [['touchStart',260],['touchMove',175],['touchMove',60],['touchEnd',null]]) {
        await session.send('Input.dispatchTouchEvent', {type,touchPoints:x ? [{x,y:280}] : []})
      }
      await dialog.getByText('6 de 58').waitFor()
      await session.detach()
    }
    await page.keyboard.press('Escape')
    await dialog.waitFor({state:'detached'})
    assert.equal(await opener.evaluate(node => node === document.activeElement),true)
  }
  await button('Historial largo').click()
  await page.locator('[data-chat-history-window]').waitFor()
  await button('Buscar foto').click()
  await page.getByText('item-54').waitFor()
  assert.equal(await page.getByText('item-54').evaluate(node => node.getBoundingClientRect().bottom <= innerHeight),true)
  assert.deepEqual(errors,[])
  console.log('Album geometry, keyboard, touch, focus and virtual search OK')
} finally {
  await browser.close()
}
