import '../../styles/modulePage.scss'
import { TaskBoard } from './TaskBoard'

function TasksPage() {
  return (
    <div className="module-ui finance-ui">
      <header className="module-head">
        <div><h1 className="page-title">Aufgaben</h1><p className="module-hint">Wer macht was bis wann? Zuständige bekommen eine Benachrichtigung, sobald ihnen etwas zugewiesen wird und wenn der Termin da ist.</p></div>
      </header>
      <TaskBoard />
    </div>
  )
}

export default TasksPage
