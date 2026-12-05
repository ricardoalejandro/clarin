import { pathToFileURL } from 'node:url'

const { chromium } = await import(pathToFileURL(process.env.CLARIN_PLAYWRIGHT_MODULE).href)
const browser = await chromium.launch({
  executablePath: process.env.CHROMIUM_EXECUTABLE_PATH,
  args: ['--renderer-process-limit=2'],
  timeout: 120_000,
})
try {
  const page = await browser.newPage()
  const frameLoaded = page.waitForEvent('framenavigated', {
    predicate: frame => frame.parentFrame() && new URL(frame.url()).hostname === 'challenges.cloudflare.com',
    timeout: 120_000,
  }).catch(() => null)
  const response = await page.goto('https://clarin.naperu.cloud/login', {
    waitUntil: 'domcontentloaded', timeout: 120_000,
  })
  const visible = response?.ok() && Boolean(await frameLoaded)
  console.log(JSON.stringify({ public_login_page: response?.status(), cloudflare_widget_frame_loaded: visible }))
  if (!visible) process.exitCode = 1
} finally {
  await browser.close()
}
