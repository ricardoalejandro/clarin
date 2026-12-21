import assert from 'node:assert/strict'
import { test } from 'node:test'
import { completeFixtureLogin, signInLoopbackFixture } from './fixture-login.mjs'

const direct = { success: true, user: { account_id: 'fixture' }, session: { account_id: 'fixture' } }
const challenge = { success: true, requires_account_selection: true, preferred_account_id: 'fixture', login_ticket: 'temporary', accounts: [{ account_id: 'fixture' }] }

test('accepts ordinary fixture users without a second login step', async () => {
  assert.equal(await completeFixtureLogin(direct, assert.fail), direct)
})

test('selects only the advertised fixture account, without replaying credentials', async () => {
  const paths = []
  const request = { post: async (url, { data }) => {
    const { pathname } = new URL(url)
    paths.push(pathname)
    if (paths.length > 1) assert.deepEqual(data, { login_ticket: 'temporary', account_id: 'fixture', incognito: false })
    return { ok: () => true, json: async () => paths.length === 1 ? challenge : direct }
  } }
  assert.equal(await signInLoopbackFixture(request, 'http://127.0.0.1:1234', { username: 'fixture' }), direct)
  assert.deepEqual(paths, ['/api/auth/login', '/api/auth/login/select'])
})

test('rejects other hosts, invalid account selection and mismatched sessions', async () => {
  await assert.rejects(signInLoopbackFixture({}, 'https://example.invalid', {}), /Loopback/)
  await assert.rejects(completeFixtureLogin({ ...challenge, accounts: [] }, assert.fail), /Invalid QA account/)
  await assert.rejects(completeFixtureLogin(challenge, async () => ({ ...direct, session: { account_id: 'other' } })), /Unexpected QA account/)
})
