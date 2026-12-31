import { fetchFile, listOf } from './finance'
import { wireReader, wireRequest } from './moduleWire'

export const DATEV_CHARTS = { skr03: 'SKR03', skr04: 'SKR04' } as const
export type DatevChart = keyof typeof DATEV_CHARTS

/** Angaben der Steuerberatung für den Buchungsstapel. */
export interface DatevSettings {
  configured: boolean
  consultant_number: number
  client_number: number
  fiscal_year_start_month: number
  account_length: number
  chart_of_accounts: DatevChart
  collective_account: number
  next_account: number
}
/** Ohne next_account zählt der Dienst selbst weiter. */
export type DatevSettingsInput = Omit<DatevSettings, 'configured' | 'next_account'> & { next_account?: number }

export interface DatevDebtor { customer_id: string; customer_name: string; account_number: number | null }

const DATEV = '/api/v1/invoices/datev'

function parseSettings(raw: unknown): DatevSettings {
  const read = wireReader(raw, 'DATEV-Einstellungen')
  return {
    configured: read.flag('configured'), consultant_number: read.number('consultant_number'), client_number: read.number('client_number'),
    fiscal_year_start_month: read.number('fiscal_year_start_month'), account_length: read.number('account_length'),
    chart_of_accounts: read.oneOf('chart_of_accounts', DATEV_CHARTS), collective_account: read.number('collective_account'), next_account: read.number('next_account'),
  }
}

function parseDebtor(raw: unknown): DatevDebtor {
  const read = wireReader(raw, 'Debitorennummern')
  return { customer_id: read.id('customer_id'), customer_name: read.text('customer_name'), account_number: read.optional('account_number', read.number) }
}

export const datevApi = {
  settings: () => wireRequest('get', `${DATEV}/settings`, parseSettings),
  saveSettings: (settings: DatevSettingsInput) => wireRequest('put', `${DATEV}/settings`, parseSettings, settings),
  debtors: () => wireRequest('get', `${DATEV}/debtors`, listOf(parseDebtor, 'Debitorennummern')),
  saveDebtor: (customerId: string, account: number) => wireRequest('put', `${DATEV}/debtors/${customerId}`, parseDebtor, { account_number: account }),
  export: (from: string, to: string) => fetchFile('/api/v1/invoices/datev-export', { from, to }),
}

/** Debitoren sind eine Stelle länger als Sachkonten und beginnen mit 1 bis 6. */
export const debtorRange = (length: number) => ({ first: 10 ** length, last: 7 * 10 ** length - 1 })

/** Längere Sachkonten hängen Nullen an, kürzere streichen sie, wie in DATEV. */
export const rescaleAccount = (account: number, from: number, to: number) => to >= from ? account * 10 ** (to - from) : Math.ceil(account / 10 ** (from - to))

/** Beginnjahr des Wirtschaftsjahres, in dem der Tag liegt. */
export const fiscalYear = (day: string, startMonth: number) => Number(day.slice(0, 4)) - (Number(day.slice(5, 7)) < startMonth ? 1 : 0)
