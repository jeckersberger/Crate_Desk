import type { Page, Route } from '@playwright/test'
export const tenant = '0c6a593d-f172-4d54-88be-a2608cfdf64c', actor = '4e0db0a2-7fe1-4369-b216-8080161ae10d'
export const smtp = () => ({ host: 'smtp.example.invalid', port: 587, username: 'mailer', sender_name: 'Testdaten Lager', sender_email: 'sender@example.invalid', bcc_email: '', tls_mode: 'starttls', password_set: true, revision: 4, configured: true })
export async function settingsFixture(page: Page, mode = '') {
  const saves: Record<string, unknown>[] = [], tests: Record<string, unknown>[] = [], generic: { key: string; value: unknown }[] = []
  let config = smtp(), lost = false
  const receipts = new Map<string, unknown>(), values = new Map<string, unknown>([['email.signature', { text: 'Testdaten Signatur' }], ['modules.enabled', ['warehouse', 'projects']]])
  await page.addInitScript(({ tenant, actor, mode }) => { localStorage.setItem('cratedesk_onboarding_done', 'true'); if (!localStorage.getItem('auth-storage')) localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: { token: `fixture.${btoa(JSON.stringify({ tenant_id: tenant, sub: actor, role: mode === 'viewer' ? 'viewer' : 'admin' }))}.fixture`, tenantId: tenant, refreshToken: 'fixture', isAuthenticated: true, user: { id: actor, name: 'Testdaten Administration', email: 'admin@example.invalid' } } })) }, { tenant, actor, mode })
  const handler = async (route: Route) => {
    const r = route.request(), path = new URL(r.url()).pathname, reply = (data: unknown) => route.fulfill({ json: { data, error: null } })
    if (path.endsWith('/setup/status')) return reply({ is_completed: true })
    if (path.endsWith('/config/smtp')) {
      if (r.method() === 'GET') return mode === 'read-error' ? route.fulfill({ status: 500, json: { error: { message: 'Fixture unavailable' } } }) : reply(config)
      const c = r.postDataJSON(); saves.push(c)
      if (c.expected_revision !== config.revision) return route.fulfill({ status: 409, json: { error: { code: 'CONFLICT', message: 'Konfiguration wurde geändert.' } } })
      const { expected_revision, password_action, password, ...fields } = c; void password
      config = { ...config, ...fields, revision: expected_revision + 1, password_set: password_action === 'keep' ? config.password_set : password_action === 'replace' }; return reply(config)
    }
    if (path.endsWith('/smtp-test')) {
      const c = r.postDataJSON(); tests.push(c)
      if (!receipts.has(c.operation_id)) receipts.set(c.operation_id, { operation_id: c.operation_id, tenant_id: tenant, actor_id: mode === 'wrong-receipt' ? tenant : actor, revision: c.expected_revision, to: c.to, status: ['unknown', 'failure'].includes(mode) ? mode : 'accepted', code: mode === 'unknown' ? 'acceptance_unknown' : mode === 'failure' ? 'connection_failed' : 'accepted_by_smtp', attempted_at: '2026-09-28T12:00:00Z' })
      if (mode === 'lost' && !lost) { lost = true; return route.abort('failed') }
      return reply(receipts.get(c.operation_id))
    }
    if (path.includes('/config/')) {
      const key = decodeURIComponent(path.split('/').at(-1)!)
      if (r.method() === 'PUT') { const body = r.postDataJSON(); generic.push({ key, value: body }); values.set(key, body.value); return route.fulfill({ status: 204 }) }
      return reply({ key, tenant_id: tenant, value: values.has(key) ? values.get(key) : {} })
    }
    return reply([])
  }
  await page.route('**/api/v1/**', handler); await page.goto('/settings/email')
  return { saves, tests, generic, handler, update: (c: Partial<ReturnType<typeof smtp>>) => { config = { ...config, ...c } } }
}
