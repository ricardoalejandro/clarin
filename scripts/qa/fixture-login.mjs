// The caller has already verified its disposable lab. Keep the short-lived
// challenge in memory and use only the preferred account returned by login.
export async function completeFixtureLogin(login, select) {
  if (login?.success !== true) throw new Error('QA login failed')
  if (!login.requires_account_selection) {
    if (!login.user?.account_id) throw new Error('Missing QA login identity')
    return login
  }
  const { preferred_account_id: account_id, login_ticket } = login
  if (!login_ticket || !account_id || !login.accounts?.some(item => item.account_id === account_id)) {
    throw new Error('Invalid QA account selection')
  }
  const result = await select({ login_ticket, account_id, incognito: false })
  if (!result?.success || result.user?.account_id !== account_id || result.session?.account_id !== account_id) {
    throw new Error('Unexpected QA account after sign-in')
  }
  return result
}

export async function signInLoopbackFixture(request, backend, credentials) {
  if (!['localhost', '127.0.0.1'].includes(new URL(backend).hostname)) throw new Error('Loopback QA only')
  const post = async (path, data) => {
    const response = await request.post(backend + path, { data, maxRedirects: 0 })
    if (!response.ok()) throw new Error('QA login failed ' + response.status())
    return response.json()
  }
  return completeFixtureLogin(await post('/api/auth/login', { ...credentials, supports_account_selection: true }), data => post('/api/auth/login/select', data))
}
