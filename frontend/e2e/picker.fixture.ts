import type { Locator, Page } from '@playwright/test'

/** Wählt im Suchfeld mit Trefferliste den Eintrag, dessen Name genau passt. */
export async function pick(scope: Page | Locator, label: string, name: string) {
  const field = scope.getByRole('combobox', { name: label, exact: true })
  await field.fill(name)
  await scope.getByRole('listbox', { name: `Treffer für ${label}` }).getByRole('option').filter({ hasText: name }).first().click()
}
