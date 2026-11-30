#!/usr/bin/env node
/** Run only on the VPS, inside the bounded QA workload.
 * Install the repository's locked Playwright tooling in an isolated directory,
 * or set CLARIN_PLAYWRIGHT_MODULE to its absolute module entrypoint.
 * Credentials, cookies, browser traces and screenshots are never printed/saved.
 */
import fs from 'node:fs/promises'
import path from 'node:path'
import { pathToFileURL } from 'node:url'

const ORIGIN = 'https://clarin-preview-179-236-90-70.sslip.io'
const options = {
  envFile: '/root/deploy/clarin/config/validation.env',
  report: '/root/deploy/clarin/logs/browser-verification.json',
}
let stage = 'initialization'
let browser
let context
let authenticated = false
let result = { ok: false }

function requireCheck(condition, code) {
  if (!condition) throw Object.assign(new Error(code), { safeCode: code })
}

async function credentials(file) {
  const details = await fs.lstat(file)
  requireCheck(details.isFile() && details.uid === process.getuid() && !(details.mode & 0o077), 'credential_permissions')
  const values = {}
  for (const line of (await fs.readFile(file, 'utf8')).split(/\r?\n/)) {
    if (!line || line.startsWith('#')) continue
    const separator = line.indexOf('=')
    requireCheck(separator > 0 && !(line.slice(0, separator) in values), 'credential_structure')
    values[line.slice(0, separator)] = line.slice(separator + 1)
  }
  requireCheck(Boolean(values.ADMIN_USER && values.ADMIN_PASSWORD), 'credential_missing')
  requireCheck(values.PUBLIC_URL === ORIGIN, 'wrong_validation_origin')
  return values
}

async function privateReport(file, data) {
  await fs.mkdir(path.dirname(file), { recursive: true, mode: 0o700 })
  const existing = await fs.lstat(file).catch(error => {
    if (error.code === 'ENOENT') return null
    throw error
  })
  requireCheck(!existing || existing.isFile(), 'report_target')
  const temporary = file + '.' + process.pid + '.tmp'
  await fs.writeFile(temporary, JSON.stringify(data, null, 2) + '\n', { mode: 0o600, flag: 'wx' })
  await fs.rename(temporary, file)
}

try {
  requireCheck(process.platform === 'linux', 'run_on_linux_vps_only')
  for (let index = 2; index < process.argv.length; index += 2) {
    const flag = process.argv[index]
    const value = process.argv[index + 1]
    requireCheck(Boolean(value) && ['--env-file', '--report'].includes(flag), 'invalid_arguments')
    options[flag === '--env-file' ? 'envFile' : 'report'] = value
  }
  const secret = await credentials(options.envFile)
  stage = 'browser_tooling'
  const playwright = process.env.CLARIN_PLAYWRIGHT_MODULE
    ? await import(pathToFileURL(path.resolve(process.env.CLARIN_PLAYWRIGHT_MODULE)).href)
    : await import('playwright')
  stage = 'browser_launch'
  browser = await playwright.chromium.launch({
    headless: true,
    timeout: 120_000,
    ...(process.env.CHROMIUM_EXECUTABLE_PATH ? { executablePath: process.env.CHROMIUM_EXECUTABLE_PATH } : {}),
    args: ['--disable-dev-shm-usage', '--renderer-process-limit=2'],
  })
  context = await browser.newContext({
    ignoreHTTPSErrors: false,
    viewport: { width: 1366, height: 900 },
    serviceWorkers: 'block',
  })
  const page = await context.newPage()
  page.setDefaultTimeout(120_000)
  page.setDefaultNavigationTimeout(120_000)
  let javascriptErrors = 0
  let assetErrors = 0
  page.on('pageerror', () => { javascriptErrors += 1 })
  page.on('response', response => {
    const url = new URL(response.url())
    if (url.origin === ORIGIN && url.pathname.startsWith('/_next/') && response.status() >= 400) assetErrors += 1
  })
  stage = 'login_page'
  const securityReady = page.waitForResponse(response =>
    new URL(response.url()).origin === ORIGIN && new URL(response.url()).pathname === '/api/public/security-config').catch(() => null)
  await page.goto(ORIGIN + '/login', { waitUntil: 'domcontentloaded' })
  const security = await securityReady
  requireCheck(security && security.status() === 200 && security.headers()['x-clarin-response'] === '1', 'security_config_unavailable')
  stage = 'login_form'
  await page.getByPlaceholder('usuario o correo', { exact: true }).fill(secret.ADMIN_USER)
  await page.getByPlaceholder('tu contraseña', { exact: true }).fill(secret.ADMIN_PASSWORD)
  const signed = page.waitForResponse(response =>
    new URL(response.url()).origin === ORIGIN && new URL(response.url()).pathname === '/api/auth/login' && response.request().method() === 'POST').catch(() => null)
  const dashboardReady = page.waitForResponse(response =>
    new URL(response.url()).origin === ORIGIN && new URL(response.url()).pathname === '/api/dashboard/summary').catch(() => null)
  await page.getByRole('button', { name: 'Iniciar sesión', exact: true }).click()
  stage = 'login_response'
  const login = await signed
  authenticated = login?.status() === 200
  // LoginScreen parses success itself before a full-page navigation. Chromium
  // may discard that previous document's response body before CDP can read it.
  // Verify the response headers here, then require the actual authenticated
  // dashboard navigation, JSON API payload and visible heading below.
  requireCheck(authenticated && login.headers()['x-clarin-response'] === '1' &&
    (login.headers()['content-type'] || '').includes('application/json'), 'login_rejected')
  stage = 'dashboard_route'
  await page.waitForURL(url => url.origin === ORIGIN && /^\/dashboard(?:\/|$)/.test(url.pathname))
  stage = 'dashboard_api'
  const summary = await dashboardReady
  requireCheck(summary?.status() === 200, 'dashboard_api_status')
  const data = await summary.json()
  requireCheck(data.success === true && data.dashboard && typeof data.dashboard === 'object', 'dashboard_api_payload')
  stage = 'dashboard_render'
  await page.getByRole('heading', { name: 'Resumen de la cuenta', exact: true }).waitFor({ state: 'visible' })
  requireCheck(!(await page.getByRole('heading', { name: 'No pudimos cargar el Dashboard', exact: true }).isVisible()), 'dashboard_error_screen')
  requireCheck(javascriptErrors === 0 && assetErrors === 0, 'browser_runtime_errors')
  result = {
    ok: true,
    checks: {
      tls_verified: true,
      native_ui_login: true,
      dashboard_route: true,
      dashboard_heading_rendered: true,
      dashboard_api_status: summary.status(),
      javascript_errors: javascriptErrors,
      frontend_asset_errors: assetErrors,
    },
  }
} catch (error) {
  // Playwright exception messages can include input values and call logs.
  result = { ok: false, stage, error_type: error?.constructor?.name || 'Error', ...(error?.safeCode ? { code: error.safeCode } : {}) }
} finally {
  if (authenticated && context) {
    try {
      const logout = await context.request.post(ORIGIN + '/api/auth/logout', {
        data: {}, headers: { Origin: ORIGIN }, timeout: 30_000,
      })
      result.session_closed = logout.status() === 200
      if (!result.session_closed) result.ok = false
    } catch {
      result.session_closed = false
      result.ok = false
    }
  }
  await context?.close().catch(() => {})
  await browser?.close().catch(() => {})
}
result.checked = new Date().toISOString()
try {
  await privateReport(options.report, result)
} catch {
  result = { ok: false, stage: 'private_report', error_type: 'ReportWriteError' }
}
console.log(JSON.stringify(result))
process.exitCode = result.ok ? 0 : 1
