import type { Permissions } from '../../services/roles'

/** The services accept changes of company settings from administrators only. */
const FOR_EVERYONE = new Set(['locale', 'roles', 'update', 'notifications'])
const FOR_MANAGERS = new Set(['users', 'categories', 'document-layouts'])
const FOR_WRITERS = new Set(['scanner-devices', 'email-accounts'])

export function settingAllowed(pathname: string, { admin, manage, write }: Permissions): boolean {
  const page = pathname.split('/')[2] || 'company'
  return admin || FOR_EVERYONE.has(page) || (manage && FOR_MANAGERS.has(page)) || (write && FOR_WRITERS.has(page))
}
