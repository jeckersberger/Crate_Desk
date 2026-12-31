import { useRef, useState, useEffect, useCallback } from 'react'
import './SignatureCanvas.scss'

// ---------------------------------------------------------------------------
// Types
// ---------------------------------------------------------------------------

interface SignatureCanvasProps {
  onConfirm: (signatureBase64: string) => void
  onCancel: () => void
  width?: number
  height?: number
}

// ---------------------------------------------------------------------------
// Component
// ---------------------------------------------------------------------------

export function SignatureCanvas({
  onConfirm,
  onCancel,
  width = 500,
  height = 200,
}: SignatureCanvasProps) {
  const canvasRef = useRef<HTMLCanvasElement>(null)
  const [isDrawing, setIsDrawing] = useState(false)
  const [hasContent, setHasContent] = useState(false)
  const lastPointRef = useRef<{ x: number; y: number } | null>(null)

  // Initialize canvas with dark background
  const initCanvas = useCallback(() => {
    const canvas = canvasRef.current
    if (!canvas) return
    const ctx = canvas.getContext('2d')
    if (!ctx) return

    // Set canvas size (account for device pixel ratio for sharpness)
    const dpr = window.devicePixelRatio || 1
    canvas.width = width * dpr
    canvas.height = height * dpr
    canvas.style.width = `${width}px`
    canvas.style.height = `${height}px`
    ctx.scale(dpr, dpr)

    // Dark background
    ctx.fillStyle = '#141414'
    ctx.fillRect(0, 0, width, height)

    // Ink settings
    ctx.strokeStyle = '#e2e8f0'
    ctx.lineWidth = 2.5
    ctx.lineCap = 'round'
    ctx.lineJoin = 'round'
  }, [width, height])

  useEffect(() => {
    initCanvas()
  }, [initCanvas])

  // Get point position relative to canvas
  const getPoint = useCallback((e: React.MouseEvent | React.TouchEvent): { x: number; y: number } => {
    const canvas = canvasRef.current!
    const rect = canvas.getBoundingClientRect()
    const scaleX = width / rect.width
    const scaleY = height / rect.height

    if ('touches' in e) {
      const touch = e.touches[0] || e.changedTouches[0]
      return {
        x: (touch.clientX - rect.left) * scaleX,
        y: (touch.clientY - rect.top) * scaleY,
      }
    }
    return {
      x: (e.clientX - rect.left) * scaleX,
      y: (e.clientY - rect.top) * scaleY,
    }
  }, [width, height])

  const startDrawing = useCallback((e: React.MouseEvent | React.TouchEvent) => {
    e.preventDefault()
    const point = getPoint(e)
    lastPointRef.current = point
    setIsDrawing(true)
    setHasContent(true)
  }, [getPoint])

  const draw = useCallback((e: React.MouseEvent | React.TouchEvent) => {
    if (!isDrawing) return
    e.preventDefault()

    const canvas = canvasRef.current
    if (!canvas) return
    const ctx = canvas.getContext('2d')
    if (!ctx) return

    const point = getPoint(e)
    const last = lastPointRef.current

    if (last) {
      ctx.beginPath()
      ctx.moveTo(last.x, last.y)
      ctx.lineTo(point.x, point.y)
      ctx.stroke()
    }

    lastPointRef.current = point
  }, [isDrawing, getPoint])

  const stopDrawing = useCallback(() => {
    setIsDrawing(false)
    lastPointRef.current = null
  }, [])

  const clearCanvas = useCallback(() => {
    initCanvas()
    setHasContent(false)
  }, [initCanvas])

  const handleConfirm = useCallback(() => {
    const canvas = canvasRef.current
    if (!canvas) return
    const base64 = canvas.toDataURL('image/png')
    onConfirm(base64)
  }, [onConfirm])

  return (
    <div className="signature-canvas">
      <p className="signature-canvas__label">
        Unterschrift hier zeichnen
      </p>

      <div className="signature-canvas__wrapper">
        <canvas
          ref={canvasRef}
          className="signature-canvas__canvas"
          onMouseDown={startDrawing}
          onMouseMove={draw}
          onMouseUp={stopDrawing}
          onMouseLeave={stopDrawing}
          onTouchStart={startDrawing}
          onTouchMove={draw}
          onTouchEnd={stopDrawing}
        />
        {!hasContent && (
          <div className="signature-canvas__hint">
            Mit Maus oder Finger zeichnen
          </div>
        )}
      </div>

      <div className="signature-canvas__actions">
        <button
          className="btn btn--secondary"
          onClick={onCancel}
          type="button"
        >
          Abbrechen
        </button>
        <button
          className="btn btn--secondary"
          onClick={clearCanvas}
          type="button"
        >
          Leeren
        </button>
        <button
          className="btn btn--primary"
          onClick={handleConfirm}
          disabled={!hasContent}
          type="button"
        >
          Unterschrift bestätigen
        </button>
      </div>
    </div>
  )
}
