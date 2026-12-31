import { api } from './api'
import { wireList, wireReader, wireRequest } from './moduleWire'
import {
  workflowStatusLabels,
  type WorkflowAction, type WorkflowDefinition, type WorkflowDefinitionInput, type WorkflowHistoryEntry,
  type WorkflowInstance, type WorkflowStartInput, type WorkflowStep, type WorkflowTemplate,
} from '../types/workflow'

const DEFINITIONS = '/api/v1/workflow-definitions'
const INSTANCES = '/api/v1/workflow-instances'

function parseStep(raw: unknown): WorkflowStep {
  const r = wireReader(raw, 'Schritt')
  return {
    name: r.text('name'), description: r.text('description'),
    notify_user_id: r.optional('notify_user_id', r.id), notify_user_name: r.optional('notify_user_name', r.text) ?? '',
  }
}
function parseTemplate(raw: unknown): WorkflowTemplate {
  const r = wireReader(raw, 'Vorlage')
  return { name: r.text('name'), description: r.text('description'), steps: r.list('steps', parseStep) }
}
function parseDefinition(raw: unknown): WorkflowDefinition {
  const r = wireReader(raw, 'Definition')
  return { ...parseTemplate(raw), id: r.id('id'), is_active: r.flag('is_active'), instance_count: r.number('instance_count') }
}
function parseHistory(raw: unknown): WorkflowHistoryEntry {
  const r = wireReader(raw, 'Verlauf')
  return { id: r.id('id'), step: r.number('step'), action: r.text('action'), performed_by_name: r.text('performed_by_name'), comment: r.text('comment'), created_at: r.time('created_at') }
}
function parseInstance(raw: unknown): WorkflowInstance {
  const r = wireReader(raw, 'Ablauf')
  return {
    id: r.id('id'), definition_id: r.id('definition_id'), definition_name: r.text('definition_name'), reference_label: r.text('reference_label'),
    steps: r.list('steps', parseStep), current_step: r.number('current_step'), status: r.oneOf('status', workflowStatusLabels), revision: r.number('revision'),
    notes: r.text('notes'), started_by_name: r.text('started_by_name'), started_at: r.time('started_at'), completed_at: r.optional('completed_at', r.time),
    actions: r.list('actions', parseHistory),
  }
}

export const workflowService = {
  definitions: () => wireList(DEFINITIONS, 'Definitionen', parseDefinition),
  saveDefinition: (input: WorkflowDefinitionInput, id?: string) => id
    ? wireRequest('put', `${DEFINITIONS}/${id}`, parseDefinition, input)
    : wireRequest('post', DEFINITIONS, parseDefinition, input),
  setActive: (id: string, is_active: boolean) => wireRequest('put', `${DEFINITIONS}/${id}`, parseDefinition, { is_active }),
  templates: async (): Promise<WorkflowTemplate[]> => {
    const { data } = await api.get<unknown>('/api/v1/workflow-templates')
    if (!Array.isArray(data)) throw new Error('Die Vorlagen konnten nicht gelesen werden.')
    return data.map(parseTemplate)
  },
  createFromTemplate: (template_name: string) => wireRequest('post', `${DEFINITIONS}/from-template`, parseDefinition, { template_name }),

  instances: () => wireList(INSTANCES, 'Abläufe', parseInstance),
  instance: (id: string) => wireRequest('get', `${INSTANCES}/${id}`, parseInstance),
  start: (input: WorkflowStartInput) => wireRequest('post', INSTANCES, parseInstance, input),
  act: (current: WorkflowInstance, action: WorkflowAction, comment: string) =>
    wireRequest('post', `${INSTANCES}/${current.id}/action`, parseInstance, { action, comment: comment.trim(), expected_revision: current.revision }),
  notifyAgain: (id: string) => wireRequest('post', `${INSTANCES}/${id}/notify`, parseInstance),
}
