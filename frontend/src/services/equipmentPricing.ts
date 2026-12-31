import { api } from './api'
import { parseRentalPrice, type RentalPrice } from './rentalPrices'

export async function calculateEquipmentPrice(id: string, days: number, quantity: number, date: string): Promise<RentalPrice> {
  if (!Number.isSafeInteger(days) || days < 1 || days > 3660 ||
      !Number.isSafeInteger(quantity) || quantity < 1 || quantity > 100_000 ||
      !/^\d{4}-\d{2}-\d{2}$/.test(date) || Number.isNaN(Date.parse(date))) {
    throw new Error('Bitte gültige ganze Tage, eine Stückzahl und ein Datum eingeben.')
  }
  const { data } = await api.post<unknown>(`/api/v1/equipment/${encodeURIComponent(id)}/calculate-price`, { days, quantity, date })
  const price = parseRentalPrice(data)
  if (price.days !== days || price.quantity !== quantity) throw new Error('Die Preisantwort passt nicht zur Anfrage. Bitte erneut berechnen.')
  return price
}
