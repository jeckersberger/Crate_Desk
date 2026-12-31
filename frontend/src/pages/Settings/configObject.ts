import type { ConfigValue } from '../../services/configValues'

export type ConfigObject = { [key: string]: ConfigValue }

/** Object stored under a key; a key that was never saved reads as an empty object. */
export function asObject(value: ConfigValue | undefined): ConfigObject {
  return typeof value === 'object' && value !== null && !Array.isArray(value) ? value : {}
}
export const asText = (value: ConfigValue | undefined): string => typeof value === 'string' ? value : ''
