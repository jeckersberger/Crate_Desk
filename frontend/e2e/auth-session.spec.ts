import { test, expect, type Page } from '@playwright/test'
import { createHash } from 'node:crypto'

// Ohne HTTPS gibt der Browser künstlichen Testseiten keinen Zugriff auf die Programmdateien; die App selbst prüft http-address.spec.
test.skip(!!process.env.E2E_HTTP, 'braucht eine sichere Adresse')

const tenantA = '0c6a593d-f172-4d54-88be-a2608cfdf64c'
const tenantB = '36b3b6e4-e062-46fd-8505-52ae778fc6fe'
const userA = '4e0db0a2-7fe1-4369-b216-8080161ae10d'
const userB = '831388f5-118a-4183-b915-b673c5138ac3'
const project = '79a11691-c9bb-412f-8b7e-ad300ce68f42'
const equipment = '87fb1cc5-22c6-4361-adde-5ed6cf8b7f75'
const queueA = `rental-write:${tenantA}:${userA}:${project}`
const queueB = `rental-write:${tenantB}:${userB}:${project}`
const token = (tenant: string, sub: string, revision = 1) =>
  `fixture.${Buffer.from(JSON.stringify({ tenant_id: tenant, sub, revision })).toString('base64')}.fixture`
const a = token(tenantA, userA)
const rotated = token(tenantA, userA, 2)
const b = token(tenantB, userB)

type Harness = {
  api: typeof import('../src/services/api')['api']
  auth: typeof import('../src/stores/authStore')['useAuthStore']
  rental: typeof import('../src/services/projectRental')['projectRental']
  outcomes: Record<string, string>
}

async function fixture(page: Page) {
  // Load the real services/store without app navigation side effects. Vite serves
  // their actual browser modules; HTTP routes below control only server timing.
  await page.route('**/auth-session-test', route => route.fulfill({ contentType: 'text/html', body: '<html><body>Session regression</body></html>' }))
  await page.route('**/api/v1/**', route => route.fulfill({ json: { data: [], error: null } }))
  await page.goto('/auth-session-test')
  await page.evaluate(async ({ a, userA }) => {
    const load = (path: string) => import(path)
    const { api } = await load('/src/services/api.ts')
    const { useAuthStore: auth } = await load('/src/stores/authStore.ts')
    const { projectRental: rental } = await load('/src/services/projectRental.ts')
    await load('/src/services/projectReservations.ts') // its owner interceptor must compose synchronously
    auth.getState().login(a, 'fixture-refresh-a', { id: userA, name: 'A', email: 'a@example.invalid' })
    ;(window as unknown as { sessionHarness: Harness }).sessionHarness = { api, auth, rental, outcomes: {} }
  }, { a, userA })
}

async function start(page: Page, name = 'write', path = '/api/v1/session-probe') {
  await page.evaluate(({ name, path }) => {
    const h = (window as unknown as { sessionHarness: Harness }).sessionHarness
    void h.api.post(path, { test: name }).then(() => { h.outcomes[name] = 'accepted' }, () => { h.outcomes[name] = 'rejected' })
  }, { name, path })
}
async function outcome(page: Page, name = 'write') {
  await expect.poll(() => page.evaluate(name => (window as unknown as { sessionHarness: Harness }).sessionHarness.outcomes[name], name)).toBe('rejected')
}
async function loginB(page: Page) {
  await page.evaluate(({ b, userB }) => {
    const h = (window as unknown as { sessionHarness: Harness }).sessionHarness
    h.auth.getState().login(b, 'fixture-refresh-b', { id: userB, name: 'B', email: 'b@example.invalid' })
  }, { b, userB })
}
async function stillB(page: Page) {
  expect(await page.evaluate(({ b, userB, tenantB }) => {
    const state = (window as unknown as { sessionHarness: Harness }).sessionHarness.auth.getState()
    return state.token === b && state.refreshToken === 'fixture-refresh-b' && state.user?.id === userB && state.tenantId === tenantB && state.isAuthenticated
  }, { b, userB, tenantB })).toBe(true)
  expect(new URL(page.url()).pathname).toBe('/auth-session-test')
}
function barrier() {
  let release!: () => void
  const promise = new Promise<void>(resolve => { release = resolve })
  return { promise, release }
}

test('normal token rotation is singleflight and preserves write payloads', async ({ page }) => {
  await fixture(page)
  const refresh = barrier()
  let refreshCount = 0
  let initialCount = 0
  const accepted: string[] = []
  await page.route('**/api/v1/auth/refresh', async route => {
    refreshCount++
    expect(route.request().postDataJSON().refresh_token === 'fixture-refresh-a').toBe(true)
    await refresh.promise
    await route.fulfill({ json: { data: { access_token: rotated, refresh_token: 'fixture-refresh-a2' }, error: null } })
  })
  await page.route('**/api/v1/session-probe', async route => {
    if (route.request().headers().authorization === `Bearer ${a}`) {
      initialCount++
      return route.fulfill({ status: 401, json: {} })
    }
    expect(route.request().headers().authorization === `Bearer ${rotated}`).toBe(true)
    accepted.push(route.request().postDataJSON().test)
    return route.fulfill({ json: { data: { accepted: true }, error: null } })
  })
  await start(page, 'first'); await start(page, 'second')
  await expect.poll(() => initialCount).toBe(2)
  await expect.poll(() => refreshCount).toBe(1)
  refresh.release()
  await expect.poll(() => accepted.length).toBe(2)
  expect(accepted.sort()).toEqual(['first', 'second'])
  expect(refreshCount).toBe(1)
  expect(await page.evaluate(rotated => {
    const s = (window as unknown as { sessionHarness: Harness }).sessionHarness.auth.getState()
    return s.token === rotated && s.refreshToken === 'fixture-refresh-a2'
  }, rotated)).toBe(true)
})

for (const refreshStatus of [200, 401]) {
  test(`refresh ${refreshStatus} after account switch cannot replace or logout new account`, async ({ page }) => {
    await fixture(page)
    const pending = barrier()
    let refreshing = false
    let writes = 0
    await page.route('**/api/v1/session-probe', route => { writes++; return route.fulfill({ status: 401, json: {} }) })
    await page.route('**/api/v1/auth/refresh', async route => {
      refreshing = true
      await pending.promise
      await route.fulfill({ status: refreshStatus, json: { data: { access_token: rotated, refresh_token: 'fixture-refresh-a2' }, error: null } })
    })
    await start(page)
    await expect.poll(() => refreshing).toBe(true)
    await loginB(page)
    pending.release()
    await outcome(page)
    await stillB(page)
    expect(writes).toBe(1)
  })
}

for (const [refreshStatus, staysSignedIn] of [[401, false], [429, true], [503, true]] as const) {
  test(`refresh answered with ${refreshStatus} ${staysSignedIn ? 'keeps' : 'ends'} the session`, async ({ page }) => {
    await fixture(page)
    await page.route('**/api/v1/session-probe', route => route.fulfill({ status: 401, json: {} }))
    await page.route('**/api/v1/auth/refresh', route => route.fulfill({ status: refreshStatus, json: { data: null, error: { code: 'X', message: 'x' } } }))
    if (!staysSignedIn) {
      await start(page)
      await page.waitForURL('**/login')
      return
    }
    await start(page)
    await outcome(page)
    expect(await page.evaluate(a => {
      const state = (window as unknown as { sessionHarness: Harness }).sessionHarness.auth.getState()
      return state.isAuthenticated && state.token === a && state.refreshToken === 'fixture-refresh-a'
    }, a)).toBe(true)
  })
}

test('refresh after logout cannot restore the old session', async ({ page }) => {
  await fixture(page)
  const pending = barrier()
  let refreshing = false
  await page.route('**/api/v1/session-probe', route => route.fulfill({ status: 401, json: {} }))
  await page.route('**/api/v1/auth/refresh', async route => {
    refreshing = true; await pending.promise
    await route.fulfill({ json: { access_token: rotated, refresh_token: 'fixture-refresh-a2' } })
  })
  await start(page); await expect.poll(() => refreshing).toBe(true)
  await page.evaluate(() => (window as unknown as { sessionHarness: Harness }).sessionHarness.auth.getState().logout())
  pending.release(); await outcome(page)
  expect(await page.evaluate(() => {
    const state = (window as unknown as { sessionHarness: Harness }).sessionHarness.auth.getState()
    return !state.token && !state.refreshToken && !state.isAuthenticated
  })).toBe(true)
})

test('late 401 captures the original session before an immediate login switch', async ({ page }) => {
  await fixture(page)
  const pending = barrier()
  let refreshCount = 0
  const sentAsA: boolean[] = []
  await page.route('**/api/v1/session-probe', async route => {
    sentAsA.push(route.request().headers().authorization === `Bearer ${a}`)
    await pending.promise; await route.fulfill({ status: 401, json: {} })
  })
  await page.route('**/api/v1/auth/refresh', route => { refreshCount++; return route.fulfill({ status: 401, json: {} }) })
  await page.evaluate(({ b, userB }) => {
    const h = (window as unknown as { sessionHarness: Harness }).sessionHarness
    void h.api.post('/api/v1/session-probe').then(() => { h.outcomes.write = 'accepted' }, () => { h.outcomes.write = 'rejected' })
    h.auth.getState().login(b, 'fixture-refresh-b', { id: userB, name: 'B', email: 'b@example.invalid' })
  }, { b, userB })
  await expect.poll(() => sentAsA.length).toBe(1)
  pending.release(); await outcome(page); await stillB(page)
  expect(sentAsA).toEqual([true]); expect(refreshCount).toBe(0)
})

test('logout and login into the same account invalidate an earlier refresh', async ({ page }) => {
  await fixture(page)
  const pending = barrier()
  let refreshing = false
  await page.route('**/api/v1/session-probe', route => route.fulfill({ status: 401, json: {} }))
  await page.route('**/api/v1/auth/refresh', async route => {
    refreshing = true; await pending.promise
    await route.fulfill({ json: { access_token: rotated, refresh_token: 'fixture-refresh-a2' } })
  })
  await start(page); await expect.poll(() => refreshing).toBe(true)
  await page.evaluate(({ a, userA }) => {
    const state = (window as unknown as { sessionHarness: Harness }).sessionHarness.auth.getState()
    state.logout(); state.login(a, 'new-login-refresh', { id: userA, name: 'A', email: 'a@example.invalid' })
  }, { a, userA })
  pending.release(); await outcome(page)
  expect(await page.evaluate(a => {
    const state = (window as unknown as { sessionHarness: Harness }).sessionHarness.auth.getState()
    return state.token === a && state.refreshToken === 'new-login-refresh' && state.isAuthenticated
  }, a)).toBe(true)
})

for (const response of ['success', 'refresh'] as const) {
  test(`material ${response} after account switch retains original queue and never settles new owner`, async ({ page }) => {
    await fixture(page)
    const pending = barrier()
    let waiting = false
    let writes = 0
    await page.route(`**/api/v1/projects/${project}/equipment/${equipment}`, async route => {
      writes++
      expect(route.request().headers().authorization === `Bearer ${a}`).toBe(true)
      if (response === 'refresh') return route.fulfill({ status: 401, json: {} })
      waiting = true; await pending.promise
      return route.fulfill({ status: 204 })
    })
    await page.route('**/api/v1/auth/refresh', async route => {
      waiting = true; await pending.promise
      await route.fulfill({ json: { access_token: rotated, refresh_token: 'fixture-refresh-a2' } })
    })
    await page.evaluate(({ project, equipment }) => {
      const h = (window as unknown as { sessionHarness: Harness }).sessionHarness
      void h.rental.release(project, equipment).then(() => { h.outcomes.write = 'accepted' }, () => { h.outcomes.write = 'rejected' })
    }, { project, equipment })
    await expect.poll(() => waiting).toBe(true)
    await loginB(page)
    // Deliberately use the same operation ID so settling the current account's
    // queue would be observable, rather than hidden by UUID mismatch.
    await page.evaluate(({ queueA, queueB }) => localStorage.setItem(queueB, localStorage.getItem(queueA)!), { queueA, queueB })
    pending.release(); await outcome(page); await stillB(page)
    const queues = await page.evaluate(({ queueA, queueB }) => [queueA, queueB].map(key => !!localStorage.getItem(key)), { queueA, queueB })
    expect(queues).toEqual([true, true]); expect(writes).toBe(1)
  })
}

test('material token rotation keeps owner and validates original tenant event ID', async ({ page }) => {
  await fixture(page)
  const v5 = (namespace: string, name: string) => {
    const bytes = createHash('sha1').update(Buffer.from(namespace.replace(/-/g, ''), 'hex')).update(name).digest().subarray(0, 16)
    bytes[6] = (bytes[6] & 15) | 80; bytes[8] = (bytes[8] & 63) | 128
    const hex = bytes.toString('hex'); return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
  }
  const keys: string[] = []
  await page.route('**/api/v1/auth/refresh', route => route.fulfill({ json: { access_token: rotated, refresh_token: 'fixture-refresh-a2' } }))
  await page.route('**/api/v1/scanner/checkout', route => {
    const key = route.request().headers()['idempotency-key']; keys.push(key)
    if (keys.length === 1) return route.fulfill({ status: 401, json: {} })
    const id = v5('6ba7b812-9dad-11d1-80b4-00c04fd430c8', tenantA + ':' + v5(key, 'item:0'))
    return route.fulfill({ json: { data: [{ id, project_id: project, equipment_id: equipment, quantity: 1, action: 'checkout' }], error: null } })
  })
  await page.evaluate(async ({ project, equipment }) => {
    const h = (window as unknown as { sessionHarness: Harness }).sessionHarness
    await h.rental.move(project, equipment, 'checkout', 1, 'serviceable', '')
  }, { project, equipment })
  expect(keys.length).toBe(2); expect(keys[0] === keys[1]).toBe(true)
  expect(await page.evaluate(queueA => localStorage.getItem(queueA) === null, queueA)).toBe(true)
})

test('older refresh cannot overwrite a newer token pair in the same session', async ({ page }) => {
  await fixture(page)
  const pending = barrier()
  let refreshing = false
  const newest = token(tenantA, userA, 3)
  await page.route('**/api/v1/session-probe', route => route.fulfill({ status: route.request().headers().authorization === `Bearer ${newest}` ? 200 : 401, json: {} }))
  await page.route('**/api/v1/auth/refresh', async route => {
    refreshing = true; await pending.promise
    await route.fulfill({ json: { access_token: rotated, refresh_token: 'fixture-refresh-a2' } })
  })
  await start(page); await expect.poll(() => refreshing).toBe(true)
  await page.evaluate(newest => {
    const state = (window as unknown as { sessionHarness: Harness }).sessionHarness.auth.getState()
    state.rotateTokens(state.sessionId, state.token, state.refreshToken, newest, 'newest-refresh')
  }, newest)
  pending.release()
  await expect.poll(() => page.evaluate(() => (window as unknown as { sessionHarness: Harness }).sessionHarness.outcomes.write)).toBe('accepted')
  expect(await page.evaluate(newest => {
    const state = (window as unknown as { sessionHarness: Harness }).sessionHarness.auth.getState()
    return state.token === newest && state.refreshToken === 'newest-refresh'
  }, newest)).toBe(true)
})

test('new session refresh runs independently while old session refresh is pending', async ({ page }) => {
  await fixture(page)
  const oldPending = barrier()
  let oldRefreshing = false
  let newRefreshes = 0
  const rotatedB = token(tenantB, userB, 2)
  await page.route('**/api/v1/session-probe', route => route.fulfill({ status: route.request().headers().authorization === `Bearer ${rotatedB}` ? 200 : 401, json: {} }))
  await page.route('**/api/v1/auth/refresh', async route => {
    if (route.request().postDataJSON().refresh_token === 'fixture-refresh-a') {
      oldRefreshing = true; await oldPending.promise
      return route.fulfill({ status: 401, json: {} })
    }
    newRefreshes++
    return route.fulfill({ json: { access_token: rotatedB, refresh_token: 'fixture-refresh-b2' } })
  })
  await start(page, 'old'); await expect.poll(() => oldRefreshing).toBe(true)
  await loginB(page); await start(page, 'new')
  await expect.poll(() => page.evaluate(() => (window as unknown as { sessionHarness: Harness }).sessionHarness.outcomes.new)).toBe('accepted')
  oldPending.release(); await outcome(page, 'old')
  expect(newRefreshes).toBe(1)
  expect(await page.evaluate(rotatedB => {
    const state = (window as unknown as { sessionHarness: Harness }).sessionHarness.auth.getState()
    return state.token === rotatedB && state.refreshToken === 'fixture-refresh-b2' && state.isAuthenticated
  }, rotatedB)).toBe(true)
})
