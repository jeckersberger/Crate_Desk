import { useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { Input } from '../../components/Form/Input'
import { aiApi } from '../../services/ai'
import { apiErrorMessage } from '../../services/apiError'
import { usePermissions } from '../../services/roles'
import { useModuleVisible } from '../../stores/moduleStore'
import { findTopics, HELP_TOPICS, type HelpTopic } from './helpTopics'

const SHOWN = 6

/** Was die KI wissen darf: diese Anleitungen und welche Schritte offen sind, sonst nichts. */
function briefing(topics: HelpTopic[], open: string[]) {
  return [
    'Du hilfst beim Bedienen von CrateDesk, einer Software für Verleihfirmen. Antworte in der Sprache der Frage, kurz und in einfachen Worten, als Schritte.',
    'Stütze dich nur auf die folgenden Anleitungen. Steht etwas nicht darin, sage das und erfinde keine Knöpfe oder Menüs. Du siehst keine Daten der Firma und kannst nichts einstellen.',
    ...topics.map(topic => `${topic.question}\n${topic.steps.map((step, index) => `${index + 1}. ${step}`).join('\n')}`),
    open.length ? `Noch offene Schritte der Einrichtung: ${open.join(', ')}.` : '',
  ].filter(Boolean).join('\n\n')
}

export function GuideHelp({ openSteps }: { openSteps: string[] }) {
  const visible = useModuleVisible(), { admin, write } = usePermissions()
  const [question, setQuestion] = useState(''), [all, setAll] = useState(false)
  const topics = HELP_TOPICS.filter(topic => visible(topic.module)), found = findTopics(topics, question)
  const status = useQuery({ queryKey: ['ai-status'], queryFn: aiApi.status, enabled: visible('ai'), retry: false, staleTime: 5 * 60_000 })
  const ai = visible('ai') && write && status.data?.configured === true
  const ask = useMutation({ mutationFn: (text: string) => aiApi.ask(text, briefing(topics, openSteps)) })
  const shown = all ? found : found.slice(0, SHOWN)
  return (
    <section className="module-card guideHelp" aria-label="Hilfe">
      <h2>Wie geht das?</h2>
      <form onSubmit={event => { event.preventDefault(); if (ai && question.trim()) ask.mutate(question.trim()) }}>
        <Input label="Wobei brauchen Sie Hilfe?" placeholder="Zum Beispiel: Staffelpreise" value={question} maxLength={500} onChange={event => { setQuestion(event.target.value); ask.reset() }} />
        {ai && <button type="submit" className="btn btn--secondary" disabled={!question.trim() || ask.isPending}>{ask.isPending ? 'Antwort wird erstellt…' : 'KI fragen'}</button>}
      </form>
      {ai && <p className="module-hint">An den KI-Anbieter gehen nur Ihre Frage, diese Anleitungen und die offenen Schritte. Bitte keine vertraulichen Daten eingeben.</p>}
      {ask.isError && <p className="module-alert" role="alert">{apiErrorMessage(ask.error, 'Die Frage konnte nicht beantwortet werden.')}</p>}
      {ask.data && <div className="guideAnswer" role="status"><p className="module-text">{ask.data.content}</p><small>Antwort der KI, bitte prüfen.</small></div>}

      {shown.length === 0 && <p className="module-hint">Dazu gibt es keine Anleitung. Versuchen Sie es mit einem anderen Wort.</p>}
      <div className="guideTopics">
        {shown.map(topic => (
          <details key={topic.id} open={question.trim() !== '' && topic === shown[0] ? true : undefined}>
            <summary>{topic.question}</summary>
            <ol>{topic.steps.map(step => <li key={step}>{step}</li>)}</ol>
            <Link to={topic.href}>{topic.link}</Link>
          </details>
        ))}
      </div>
      {found.length > SHOWN && <button type="button" className="btn btn--secondary btn--sm" onClick={() => setAll(!all)}>{all ? 'Weniger zeigen' : `Alle ${found.length} Anleitungen zeigen`}</button>}
      {admin && visible('ai') && status.data?.configured === false && <p className="module-hint">Auf Wunsch beantwortet hier auch eine KI Ihre Fragen. Dafür braucht der Server einen eigenen kostenpflichtigen Zugang (AI_API_KEY). Alles andere funktioniert ohne.</p>}
    </section>
  )
}
