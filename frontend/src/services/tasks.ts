import { api } from './api'
import { fetchPage, listOf } from './finance'
import { wireReader, wireRequest } from './moduleWire'
import { TASK_PRIORITY_LABELS, TASK_STATUS_LABELS, type Task, type TaskFilter, type TaskInput, type TaskStatus, type UserName } from '../types/task'

const URL = '/api/v1/tasks'
const what = 'Aufgaben'

function parseTask(raw: unknown): Task {
  const read = wireReader(raw, what)
  return {
    id: read.id('id'), title: read.text('title'), description: read.text('description'),
    status: read.oneOf('status', TASK_STATUS_LABELS), priority: read.oneOf('priority', TASK_PRIORITY_LABELS),
    assignee_id: read.optional('assignee_id', read.id), assignee_name: read.text('assignee_name'),
    due_date: read.day('due_date'), due_time: read.text('due_time'), overdue: read.flag('overdue'),
    project_id: read.optional('project_id', read.id), project_name: read.text('project_name'),
    customer_id: read.optional('customer_id', read.id), customer_name: read.text('customer_name'),
    equipment_id: read.optional('equipment_id', read.id), equipment_name: read.text('equipment_name'),
    created_by_name: read.text('created_by_name'), completed_by_name: read.text('completed_by_name'), completed_at: read.optional('completed_at', read.time),
    revision: read.number('revision'), created_at: read.time('created_at'), can_edit: read.flag('can_edit'), can_delete: read.flag('can_delete'),
  }
}

const parseName = (raw: unknown): UserName => {
  const read = wireReader(raw, 'Mitarbeiter')
  return { id: read.id('id'), name: read.text('name') }
}

export const tasksApi = {
  list: ({ project_id, q, ...filter }: TaskFilter) => fetchPage(URL, { ...filter, ...(project_id ? { project_id } : {}), ...(q ? { q } : {}) }, what, parseTask),
  get: (id: string) => wireRequest('get', `${URL}/${id}`, parseTask),
  create: (task: TaskInput) => wireRequest('post', URL, parseTask, task),
  update: (id: string, revision: number, task: TaskInput) => wireRequest('put', `${URL}/${id}`, parseTask, { ...task, expected_revision: revision }),
  setStatus: (task: Pick<Task, 'id' | 'revision'>, status: TaskStatus) => wireRequest('patch', `${URL}/${task.id}/status`, parseTask, { status, expected_revision: task.revision }),
  remove: async (id: string) => { await api.delete(`${URL}/${id}`) },
  /** Nur Namen, keine weiteren Angaben zu den Personen. */
  people: () => wireRequest('get', '/api/v1/users/names', listOf(parseName, 'Mitarbeiter')),
}
