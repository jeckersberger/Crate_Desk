/** Empty is allowed; otherwise length and check digits (ISO 13616) must match. */
export function ibanProblem(input: string): string {
  const iban = input.replace(/\s/g, '').toUpperCase()
  if (!iban) return ''
  const wrong = 'Die IBAN ist ungültig. Bitte die Ziffern prüfen.'
  if (!/^[A-Z]{2}\d{2}[A-Z0-9]{11,30}$/.test(iban) || (iban.startsWith('DE') && iban.length !== 22)) return wrong
  const digits = (iban.slice(4) + iban.slice(0, 4)).replace(/[A-Z]/g, letter => String(letter.charCodeAt(0) - 55))
  let remainder = 0
  for (const digit of digits) remainder = (remainder * 10 + Number(digit)) % 97
  return remainder === 1 ? '' : wrong
}
