export interface WorkflowStep {
  name: string
  description: string
  /** Zuständige Person: wird benachrichtigt, sobald der Schritt an der Reihe ist, und darf ihn dann abhaken. */
  notify_user_id: string | null
  notify_user_name: string
}

export type WorkflowStepInput = Omit<WorkflowStep, 'notify_user_name'>

export interface WorkflowDefinitionInput {
  name: string
  description: string
  steps: WorkflowStepInput[]
}

export interface WorkflowDefinition {
  id: string
  name: string
  description: string
  steps: WorkflowStep[]
  is_active: boolean
  instance_count: number
}

export interface WorkflowTemplate {
  name: string
  description: string
  steps: WorkflowStep[]
}

export const workflowStatusLabels = {
  active: 'Läuft',
  completed: 'Abgeschlossen',
  cancelled: 'Abgebrochen',
  rejected: 'Abgelehnt', // nur Altdaten
}
export type WorkflowStatus = keyof typeof workflowStatusLabels

export type WorkflowAction = 'complete' | 'reopen' | 'cancel'

export interface WorkflowHistoryEntry {
  id: string
  step: number
  /** Auch Werte früherer Versionen, deshalb kein fester Typ. */
  action: string
  performed_by_name: string
  comment: string
  created_at: string
}

export interface WorkflowInstance {
  id: string
  definition_id: string
  definition_name: string
  reference_label: string
  steps: WorkflowStep[]
  /** Index des nächsten offenen Schritts. */
  current_step: number
  status: WorkflowStatus
  revision: number
  notes: string
  started_by_name: string
  started_at: string
  completed_at: string | null
  /** Nur in der Einzelansicht gefüllt. */
  actions: WorkflowHistoryEntry[]
}

export interface WorkflowStartInput {
  definition_id: string
  reference_type: 'project' | ''
  reference_id: string | null
  reference_label: string
  notes: string
}
