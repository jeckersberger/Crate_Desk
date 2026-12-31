import { useState, type FormEvent } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { aiApi, type AIAnswer, type AssetProposal } from '../../services/ai'
import { apiErrorMessage } from '../../services/apiError'
import { usePermissions } from '../../services/roles'
import './AI.scss'

const PROPOSAL_FIELDS: Array<[keyof AssetProposal, string]> = [['name', 'Name'], ['manufacturer', 'Hersteller'], ['model', 'Modell'], ['category', 'Kategorie'], ['description', 'Beschreibung']]

function QuestionCard() {
  const [question, setQuestion] = useState('')
  const [history, setHistory] = useState<Array<{ question: string; answer: AIAnswer }>>([])
  const ask = useMutation({
    mutationFn: (text: string) => aiApi.ask(text),
    onSuccess: (answer, text) => { setHistory(previous => [...previous, { question: text, answer }]); setQuestion('') },
  })
  const submit = (event: FormEvent) => { event.preventDefault(); if (question.trim()) ask.mutate(question.trim()) }
  return (
    <section className="aiPage__card">
      <h2>Frage stellen</h2>
      <p>Jede Frage wird einzeln an den KI-Anbieter geschickt. Er sieht weder Ihre Projekte noch Kunden oder Bestände. Bitte keine vertraulichen Daten eingeben.</p>
      {history.map((entry, index) => (
        <article key={index} className="aiPage__exchange">
          <strong>{entry.question}</strong>
          <p>{entry.answer.content}</p>
          <small>{entry.answer.model}</small>
        </article>
      ))}
      <form onSubmit={submit}>
        <label htmlFor="ai-question">Ihre Frage</label>
        <textarea id="ai-question" rows={3} maxLength={18000} value={question} onChange={event => setQuestion(event.target.value)} />
        {ask.isError && <p className="aiPage__error" role="alert">{apiErrorMessage(ask.error, 'Die Frage konnte nicht beantwortet werden.')}</p>}
        <button type="submit" className="btn btn--primary" disabled={ask.isPending || !question.trim()}>{ask.isPending ? 'Antwort wird erstellt…' : 'Senden'}</button>
      </form>
    </section>
  )
}

function AssetCard() {
  const [description, setDescription] = useState('')
  const describe = useMutation({ mutationFn: (text: string) => aiApi.describeAsset(text) })
  const submit = (event: FormEvent) => { event.preventDefault(); if (description.trim()) describe.mutate(description.trim()) }
  return (
    <section className="aiPage__card">
      <h2>Gerätedaten aus Text</h2>
      <p>Aus einer freien Beschreibung entsteht ein Vorschlag für die Stammdaten. Es wird nichts gespeichert; bitte jede Angabe prüfen.</p>
      <form onSubmit={submit}>
        <label htmlFor="ai-asset">Beschreibung des Geräts</label>
        <textarea id="ai-asset" rows={3} maxLength={18000} value={description} onChange={event => setDescription(event.target.value)} />
        {describe.isError && <p className="aiPage__error" role="alert">{apiErrorMessage(describe.error, 'Der Vorschlag konnte nicht erstellt werden.')}</p>}
        <button type="submit" className="btn btn--primary" disabled={describe.isPending || !description.trim()}>{describe.isPending ? 'Vorschlag wird erstellt…' : 'Vorschlag erstellen'}</button>
      </form>
      {describe.data && (
        <dl className="aiPage__proposal">
          {PROPOSAL_FIELDS.map(([key, label]) => <div key={key}><dt>{label}</dt><dd>{describe.data[key] || 'Keine Angabe'}</dd></div>)}
        </dl>
      )}
    </section>
  )
}

export default function AIPage() {
  const { write } = usePermissions()
  const status = useQuery({ queryKey: ['ai-status'], queryFn: aiApi.status })
  const configured = status.data?.configured === true
  return (
    <div className="aiPage">
      <header><h1>KI-Assistent</h1><p>Hilfe beim Formulieren und beim Anlegen von Geräten.</p></header>
      {status.isLoading && <p>Stand des KI-Dienstes wird geladen…</p>}
      {status.isError && <p className="aiPage__error" role="alert">{apiErrorMessage(status.error, 'Der KI-Dienst ist nicht erreichbar.')} <button type="button" className="btn" onClick={() => void status.refetch()}>Erneut prüfen</button></p>}
      {status.data && (
        <section className="aiPage__card">
          <h2>{configured ? 'KI-Zugang ist eingerichtet' : 'KI-Zugang ist nicht eingerichtet'}</h2>
          <p>{configured ? `Modell: ${status.data.model}` : 'Der Betreiber hinterlegt den Zugangsschlüssel auf dem Server (Umgebungsvariable AI_API_KEY). Danach stehen die Funktionen hier bereit.'}</p>
        </section>
      )}
      {configured && (write ? <><QuestionCard /><AssetCard /></> : <p>Ihre Rolle darf KI-Funktionen nicht nutzen.</p>)}
    </div>
  )
}
