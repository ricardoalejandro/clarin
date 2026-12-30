import { expect, test, type Page } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { isolatedNativeLogin } from './helpers/isolated-native-login'

const base = 'http://127.0.0.1:13001'
type User = { id: string; account_id: string; username: string; password: string }
type Grant = { user_id: string; access_level: string; can_manage_access: boolean }

test.use({
  serviceWorkers: 'block', trace: 'off', video: 'off', screenshot: 'off',
  storageState: { cookies: [], origins: [] }, viewport: { width: 1440, height: 940 },
})

function localParticipants(): User[] {
  const path = process.env.CLARIN_STORAGE_UI_QA_MANIFEST
  if (!path || process.env.PLAYWRIGHT_BASE_URL !== base) throw Error('Se requiere el laboratorio local de Tareas.')
  try {
    const fixture = JSON.parse(readFileSync(path, 'utf8'))
    const keys = ['admin_a', 'member_a', 'read_only_a']
    const actors = keys.map(key => fixture.actors[key] as User)
    const uuid = /^[a-f0-9]{8}-(?:[a-f0-9]{4}-){3}[a-f0-9]{12}$/i
    if (fixture.kind === 'clarin-storage-ui-qa-v1' && ['seeded', 'ready'].includes(fixture.state) &&
        uuid.test(fixture.run_id) && uuid.test(fixture.accounts.a.id) && actors[0].password &&
        actors.every((user, i) => uuid.test(user.id) && user.account_id === fixture.accounts.a.id &&
          user.username === 'storageqa-' + keys[i] + '-' + fixture.run_id.slice(0, 8))) return actors
  } catch { /* Never include manifest contents in test output. */ }
  throw Error('Se necesitan tres usuarios sintéticos en la misma cuenta del laboratorio.')
}

async function request(page: Page, path: string, method = 'GET', data?: object) {
  const res = await page.request.fetch(base + '/api/' + path, {
    data, method, maxRedirects: 0, headers: { 'X-Requested-With': 'XMLHttpRequest' },
  })
  try {
    const payload = await res.json().catch(() => null)
    if (!res.ok() || !payload?.success) throw Error('Error en la preparación de Tareas · HTTP ' + res.status())
    return payload
  } finally {
    await res.dispose()
  }
}

test('colaborador inicial · acceso previo, cancelación, confirmación y recarga sin duplicados', async ({ page }) => {
  test.skip(process.env.CLARIN_TASKS_LOCAL_QA !== '1', 'Requiere el laboratorio local desechable de Tareas')
  test.setTimeout(120_000)
  const [admin, viewer, outside] = localParticipants()
  await page.route('**/*', route => new URL(route.request().url()).origin === base ? route.continue() : route.abort())
  await isolatedNativeLogin(page, base, admin)
  const { user } = await request(page, 'me')
  if (user.id !== admin.id || user.account_id !== admin.account_id) throw Error('Sesión ajena al laboratorio')
  const name = 'QA Participantes ' + randomUUID()
  const { environment } = await request(page, 'tasks/environments', 'POST', {
    name, icon: 'layers', color: '#0D9488', visibility: 'restricted', operation_id: randomUUID(),
  })
  expect(environment.name).toBe(name)
  const env = 'tasks/environments/' + environment.id
  let created: { path: string; listID: string } | undefined
  try {
    const acl = await request(page, env + '/access')
    const grants = (acl.grants as Grant[]).map(({ user_id, access_level, can_manage_access }) =>
      ({ user_id, access_level, can_manage_access }))
    expect(grants.every(grant => grant.user_id === admin.id)).toBe(true)
    await request(page, env + '/access', 'PUT', {
      expected_access_revision: acl.access_revision, operation_id: randomUUID(),
      grants: [...grants, { user_id: viewer.id, access_level: 'view', can_manage_access: false }],
    })
    const { list } = await request(page, 'tasks/lists', 'POST', {
      environment_id: environment.id, name: 'Plan de trabajo', color: '#0284C7', icon: 'list',
    })
    const { task } = await request(page, 'tasks/', 'POST', {
      list_id: list.id, title: 'Revisar el diploma antes de imprimir', operation_id: randomUUID(),
    })
    const url = 'tasks/' + task.id
    created = { path: url, listID: list.id }
    const collaborators = async () => {
      const result = await request(page, url)
      return (result.task.collaborators ?? result.collaborators ?? []).map((item: { user_id: string }) => item.user_id)
    }
    const writes: number[] = []
    page.on('response', res => {
      if (res.request().method() === 'PUT' && res.url() === base + '/api/' + url + '/collaborators') writes.push(res.status())
    })
    await page.goto(base + '/dashboard/tasks?environment=' + environment.id + '&task=' + task.id, { waitUntil: 'domcontentloaded' })
    const detail = page.locator('[data-task-detail-window]')
    const add = detail.getByRole('button', { name: 'Añadir colaborador' })
    const chips = detail.getByRole('button', { name: /Quitar a / })
    const dialog = page.getByRole('alertdialog', { name: 'Confirmar acceso para participantes' })
    const select = async (candidate: User) => {
      await expect(add).toBeVisible({ timeout: 20_000 })
      await add.click()
      const search = page.getByRole('combobox', { name: 'Buscar por nombre, usuario o rol' })
      const options = page.getByRole('listbox', { name: 'Añadir colaborador' }).getByRole('option')
      await expect(search).toBeFocused()
      await search.fill(candidate.username)
      await expect(options).toHaveCount(1)
      await expect(options.first()).toContainText(candidate.username)
      await search.press('Enter')
    }
    await select(outside)
    await expect(detail.getByRole('alert')).toContainText('«Ver» en el entorno')
    await expect(dialog).toBeHidden()
    await expect(chips).toHaveCount(0)
    await expect(detail.getByRole('button', { name: /Reintentar/ })).toHaveCount(0)
    expect(await collaborators()).toEqual([])
    expect(writes).toEqual([422])

    await select(viewer)
    await expect(dialog).toBeVisible()
    await dialog.getByRole('button', { name: 'Cancelar', exact: true }).click()
    await expect(chips).toHaveCount(0)
    expect(await collaborators()).toEqual([])
    expect(writes).toEqual([422, 409])

    await select(viewer)
    await dialog.getByRole('button', { name: 'Conceder Editar y guardar' }).click()
    await expect.poll(() => writes).toEqual([422, 409, 409, 200])
    expect(await collaborators()).toEqual([viewer.id])
    await page.reload({ waitUntil: 'domcontentloaded' })
    await expect(chips).toHaveCount(1, { timeout: 20_000 })
    expect(await collaborators()).toEqual([viewer.id])
    expect(writes).toEqual([422, 409, 409, 200])
  } finally {
    if (created) {
      const { task } = await request(page, created.path)
      if (task.list_id === created.listID) await request(page, created.path + '/complete', 'POST', {})
    }
    const current = (await request(page, env)).environment
    if (current.name === name && current.id === environment.id) {
      await request(page, env + '/archive', 'POST', { version: current.version, operation_id: randomUUID() })
    }
  }
})
