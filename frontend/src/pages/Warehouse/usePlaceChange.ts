import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { wireError } from '../../services/moduleWire'
import { toast } from '../../utils/toasts'

// Alles, was Namen oder Aktivstatus von Lagern und Plätzen zeigt.
const affected = ['warehouse-tree', 'warehouses', 'warehouse-places', 'stock-list', 'located-stock', 'location-selector']

/** Speichert eine Änderung an Lagern oder Plätzen und lädt danach alle betroffenen Ansichten neu. */
export function usePlaceChange(done: () => void) {
  const client = useQueryClient()
  const [problem, setProblem] = useState('')
  const change = useMutation({
    mutationFn: ({ work }: { work: () => Promise<unknown>; message: string }) => work(),
    onSuccess: async (_result, { message }) => {
      toast.success(message)
      await Promise.all(affected.map(key => client.invalidateQueries({ queryKey: [key] })))
      done()
    },
    onError: error => setProblem(wireError(error)),
  })
  return {
    problem, setProblem, busy: change.isPending,
    save: (message: string, work: () => Promise<unknown>) => { setProblem(''); change.mutate({ work, message }) },
  }
}
