/** Montag bis Sonntag der Woche, in der das Datum liegt. */
export function weekOf(date: Date): Date[] {
  const monday = date.getDate() - (date.getDay() + 6) % 7
  return Array.from({ length: 7 }, (_, index) => new Date(date.getFullYear(), date.getMonth(), monday + index))
}

/** Alle Wochen, die der Monat berührt, beginnend am Montag. */
export function monthGrid(date: Date): Date[] {
  const [first] = weekOf(new Date(date.getFullYear(), date.getMonth(), 1))
  const last = weekOf(new Date(date.getFullYear(), date.getMonth() + 1, 0))[6]
  const days: Date[] = []
  for (let day = first; day <= last; day = new Date(day.getFullYear(), day.getMonth(), day.getDate() + 1)) days.push(day)
  return days
}
