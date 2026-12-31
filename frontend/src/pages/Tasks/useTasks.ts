import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { wireError } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import { tasksApi } from '../../services/tasks'
import { displayCalendarDate } from '../../services/projectReads'
import type { Task, TaskInput, TaskStatus } from '../../types/task'
import { toast } from '../../utils/toasts'

/** Auswahl "Zuständig"; die bisherige Person bleibt wählbar, auch wenn ihr Konto inzwischen gesperrt ist. */
export function usePeople(current?: Pick<Task, 'assignee_id' | 'assignee_name'>) {
  const { write } = usePermissions()
  const query = useQuery({ queryKey: ['user-names'], queryFn: tasksApi.people, enabled: write, staleTime: 5 * 60_000 })
  const options = (query.data ?? []).map(person => ({ value: person.id, label: person.name }))
  if (current?.assignee_id && !options.some(option => option.value === current.assignee_id)) options.push({ value: current.assignee_id, label: current.assignee_name || 'Unbekannte Person' })
  return { options, problem: query.error ? wireError(query.error) : undefined }
}

export function useTaskChanges() {
  const client = useQueryClient()
  const refresh = () => client.invalidateQueries({ queryKey: ['tasks', 'list'] })
  const status = useMutation({
    mutationFn: ({ task, next }: { task: Task; next: TaskStatus }) => tasksApi.setStatus(task, next),
    onSuccess: task => { toast.success(task.status === 'done' ? 'Aufgabe erledigt' : 'Aufgabe wieder geöffnet') },
    onError: error => { toast.error(wireError(error)) },
    // Auch nach einem Fehler neu laden: Meist hat jemand anderes die Aufgabe geändert.
    onSettled: refresh,
  })
  const save = useMutation({
    mutationFn: ({ task, input }: { task?: Task; input: TaskInput }) => task ? tasksApi.update(task.id, task.revision, input) : tasksApi.create(input),
    onSuccess: (_, { task }) => { toast.success(task ? 'Aufgabe gespeichert' : 'Aufgabe angelegt'); return refresh() },
  })
  const remove = useMutation({ mutationFn: tasksApi.remove, onSuccess: () => { toast.success('Aufgabe gelöscht'); return refresh() } })
  return { status, save, remove }
}

export const dueText = (task: Pick<Task, 'due_date' | 'due_time'>) =>
  task.due_date ? `${displayCalendarDate(task.due_date)}${task.due_time ? `, ${task.due_time} Uhr` : ''}` : 'Ohne Termin'
