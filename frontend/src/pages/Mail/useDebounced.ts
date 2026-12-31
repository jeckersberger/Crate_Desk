import { useEffect, useState } from 'react'

/** Gibt den Wert erst weiter, wenn er sich eine Weile nicht geändert hat. */
export function useDebounced<T>(value: T, delay = 300): T {
  const [settled, setSettled] = useState(value)
  useEffect(() => {
    const timer = setTimeout(() => setSettled(value), delay)
    return () => clearTimeout(timer)
  }, [value, delay])
  return settled
}
