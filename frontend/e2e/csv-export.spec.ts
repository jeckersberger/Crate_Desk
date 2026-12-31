import { expect, test } from '@playwright/test'
import { generateCSV } from '../src/utils/csvExport'

test('CSV-Export entschärft Formeln und lässt Zahlen und Telefonnummern unverändert', () => {
  const cells = (values: string[]) => generateCSV([{ key: 'v', label: 'Wert' }], values.map(v => ({ v }))).split('\r\n').slice(1)
  expect(cells(['=1+1', '@SUM(A1)', '+cmd|x', '-HYPERLINK(1)', '\t=1'])).toEqual(["'=1+1", "'@SUM(A1)", "'+cmd|x", "'-HYPERLINK(1)", "'\t=1"])
  expect(cells(['-12,50', '+49 911 123-45', '1.234,56', 'Müller-Lüdenscheidt', ''])).toEqual(['-12,50', '+49 911 123-45', '1.234,56', 'Müller-Lüdenscheidt', ''])
  expect(cells(['=A;"b"'])).toEqual([`"'=A;""b"""`])
})
