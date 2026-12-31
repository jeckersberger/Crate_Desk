import { Outlet } from 'react-router-dom'
import Sidebar from './Sidebar'
import Header from './Header'
import OnboardingTour from '../OnboardingTour/OnboardingTour'
import { openShortcutsHelp } from '../../hooks/useKeyboardShortcuts'
import './MainLayout.scss'

function ShortcutBar() {
  return (
    <footer className="shortcut-bar" aria-label="Tastenkürzel">
      <span className="shortcut-bar__item">
        <kbd>Ctrl</kbd><kbd>K</kbd> Suchen
      </span>
      <span className="shortcut-bar__sep">&middot;</span>
      <span className="shortcut-bar__item">
        <kbd>Ctrl</kbd><kbd>N</kbd> Neu
      </span>
      <span className="shortcut-bar__sep">&middot;</span>
      <span className="shortcut-bar__item">
        <kbd>G</kbd><kbd>S</kbd> Scanner
      </span>
      <span className="shortcut-bar__sep">&middot;</span>
      <button
        className="shortcut-bar__item shortcut-bar__help-btn"
        onClick={() => openShortcutsHelp()}
        type="button"
      >
        <kbd>?</kbd> Alle Kürzel
      </button>
    </footer>
  )
}

function MainLayout() {
  return (
    <div className="main-layout">
      <Sidebar />
      <div className="main-layout__content">
        <Header />
        <main className="main-layout__main">
          <Outlet />
        </main>
        <ShortcutBar />
      </div>
      <OnboardingTour />
    </div>
  )
}

export default MainLayout
