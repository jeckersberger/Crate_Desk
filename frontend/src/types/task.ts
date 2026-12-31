export const TASK_STATUS_LABELS = { open: 'Offen', in_progress: 'In Arbeit', done: 'Erledigt' } as const
export const TASK_PRIORITY_LABELS = { high: 'Hoch', normal: 'Normal', low: 'Niedrig' } as const
export const TASK_VIEW_LABELS = { mine: 'Meine', open: 'Alle', overdue: 'Überfällig', done: 'Erledigt' } as const

export type TaskStatus = keyof typeof TASK_STATUS_LABELS
export type TaskPriority = keyof typeof TASK_PRIORITY_LABELS
export type TaskView = keyof typeof TASK_VIEW_LABELS

export interface Task {
  id: string
  title: string
  description: string
  status: TaskStatus
  priority: TaskPriority
  assignee_id: string | null
  assignee_name: string
  /** Kalendertag oder leer. */
  due_date: string
  /** Uhrzeit "HH:MM" oder leer, wenn der ganze Tag Zeit ist. */
  due_time: string
  overdue: boolean
  project_id: string | null
  project_name: string
  customer_id: string | null
  customer_name: string
  equipment_id: string | null
  equipment_name: string
  created_by_name: string
  completed_by_name: string
  completed_at: string | null
  revision: number
  created_at: string
  can_edit: boolean
  can_delete: boolean
}

export interface TaskInput {
  title: string
  description: string
  status: TaskStatus
  priority: TaskPriority
  assignee_id: string | null
  due_date: string
  due_time: string
  project_id: string | null
  customer_id: string | null
  equipment_id: string | null
}

export interface TaskFilter { view: TaskView; project_id?: string; q?: string; /** Fällig von/bis, Kalendertage einschließlich. */ from?: string; to?: string; page: number; per_page: number }
export interface UserName { id: string; name: string }
