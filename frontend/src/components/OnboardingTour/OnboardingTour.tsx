import { useState, useEffect, useCallback, useRef } from 'react'
import { createPortal } from 'react-dom'
import './OnboardingTour.scss'

const STORAGE_KEY = 'cratedesk_onboarding_done'

interface TourStep {
  target: string
  title: string
  text: string
  position: 'right' | 'bottom' | 'left' | 'top'
}

const STEPS: TourStep[] = [
  {
    target: '.sidebar',
    title: 'Willkommen bei CrateDesk!',
    text: 'Hier findest du die Hauptnavigation. Projekte, Equipment, Kontakte und Finanzen: alles an einem Ort.',
    position: 'right',
  },
  {
    target: '.topbar__search-pill',
    title: 'Blitzschnelle Suche',
    text: 'Drücke Strg+K, um alles zu finden: Equipment, Projekte, Kunden. Oder starte direkt eine Aktion.',
    position: 'bottom',
  },
  {
    target: '.topbar__new-btn',
    title: 'Schnell loslegen',
    text: 'Klicke hier um ein neues Projekt, eine Rechnung oder einen Kontakt anzulegen.',
    position: 'bottom',
  },
  {
    target: '.sidebar__nav-item[href="/scanner"]',
    title: 'Equipment scannen',
    text: 'Scanne Barcodes um Geräte auszugeben oder zurückzunehmen. Auch per Handy-Kamera.',
    position: 'right',
  },
  {
    target: '.sidebar__nav-item[href="/settings"]',
    title: 'Einstellungen',
    text: 'Hier richtest du deine Firma ein, verwaltest Benutzer und konfigurierst Module.',
    position: 'right',
  },
]

function OnboardingTour() {
  const [active, setActive] = useState(false)
  const [step, setStep] = useState(0)
  const [highlight, setHighlight] = useState<DOMRect | null>(null)
  const rafRef = useRef(0)

  // Check on mount whether onboarding is already done
  useEffect(() => {
    if (!localStorage.getItem(STORAGE_KEY)) {
      // Short delay to let the layout render first
      const timer = setTimeout(() => setActive(true), 800)
      return () => clearTimeout(timer)
    }
  }, [])

  const finish = useCallback(() => {
    setActive(false)
    localStorage.setItem(STORAGE_KEY, 'true')
    cancelAnimationFrame(rafRef.current)
  }, [])

  // Position the highlight whenever step changes
  useEffect(() => {
    if (!active) return

    const updatePosition = () => {
      const currentStep = STEPS[step]
      if (!currentStep) return
      const el = document.querySelector(currentStep.target)
      if (el) {
        setHighlight(el.getBoundingClientRect())
      } else {
        setHighlight(null)
      }
      rafRef.current = requestAnimationFrame(updatePosition)
    }

    rafRef.current = requestAnimationFrame(updatePosition)
    return () => cancelAnimationFrame(rafRef.current)
  }, [active, step])

  const handleNext = useCallback(() => {
    if (step < STEPS.length - 1) {
      setStep((s) => s + 1)
    } else {
      finish()
    }
  }, [step, finish])

  const handlePrev = useCallback(() => {
    if (step > 0) setStep((s) => s - 1)
  }, [step])

  if (!active) return null

  const currentStep = STEPS[step]
  const pad = 6 // padding around highlighted element

  // Compute tooltip position
  let tooltipStyle: React.CSSProperties = {}
  if (highlight) {
    const gap = 12
    switch (currentStep.position) {
      case 'right':
        tooltipStyle = {
          top: highlight.top + highlight.height / 2,
          left: highlight.right + gap,
          transform: 'translateY(-50%)',
        }
        break
      case 'bottom':
        tooltipStyle = {
          top: highlight.bottom + gap,
          left: highlight.left + highlight.width / 2,
          transform: 'translateX(-50%)',
        }
        break
      case 'left':
        tooltipStyle = {
          top: highlight.top + highlight.height / 2,
          right: window.innerWidth - highlight.left + gap,
          transform: 'translateY(-50%)',
        }
        break
      case 'top':
        tooltipStyle = {
          bottom: window.innerHeight - highlight.top + gap,
          left: highlight.left + highlight.width / 2,
          transform: 'translateX(-50%)',
        }
        break
    }
  }

  return createPortal(
    <div className="onboarding-tour">
      {/* Dark overlay with cutout */}
      <svg className="onboarding-tour__overlay" viewBox={`0 0 ${window.innerWidth} ${window.innerHeight}`}>
        <defs>
          <mask id="onboarding-mask">
            <rect x="0" y="0" width="100%" height="100%" fill="white" />
            {highlight && (
              <rect
                x={highlight.left - pad}
                y={highlight.top - pad}
                width={highlight.width + pad * 2}
                height={highlight.height + pad * 2}
                rx="8"
                ry="8"
                fill="black"
              />
            )}
          </mask>
        </defs>
        <rect
          x="0" y="0"
          width="100%" height="100%"
          fill="rgba(0,0,0,0.65)"
          mask="url(#onboarding-mask)"
        />
      </svg>

      {/* Highlight border ring */}
      {highlight && (
        <div
          className="onboarding-tour__ring"
          style={{
            top: highlight.top - pad,
            left: highlight.left - pad,
            width: highlight.width + pad * 2,
            height: highlight.height + pad * 2,
          }}
        />
      )}

      {/* Tooltip */}
      <div
        className={`onboarding-tour__tooltip onboarding-tour__tooltip--${currentStep.position}`}
        style={tooltipStyle}
      >
        <div className="onboarding-tour__tooltip-header">
          <h3 className="onboarding-tour__tooltip-title">{currentStep.title}</h3>
          <span className="onboarding-tour__tooltip-step">{step + 1}/{STEPS.length}</span>
        </div>
        <p className="onboarding-tour__tooltip-text">{currentStep.text}</p>
        <div className="onboarding-tour__tooltip-actions">
          <button
            className="onboarding-tour__btn onboarding-tour__btn--skip"
            onClick={finish}
          >
            Überspringen
          </button>
          <div className="onboarding-tour__btn-group">
            {step > 0 && (
              <button
                className="onboarding-tour__btn onboarding-tour__btn--back"
                onClick={handlePrev}
              >
                Zurück
              </button>
            )}
            <button
              className="onboarding-tour__btn onboarding-tour__btn--next"
              onClick={handleNext}
            >
              {step === STEPS.length - 1 ? 'Fertig' : 'Weiter'}
            </button>
          </div>
        </div>
      </div>
    </div>,
    document.body,
  )
}

export default OnboardingTour
