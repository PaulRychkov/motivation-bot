import { useCallback, useEffect, useRef, useState, type MouseEvent, type PointerEvent } from 'react'

export interface Point {
  x: number
  y: number
}

interface Touch extends Point {
  swiping: boolean
}

export const swipeReach = 56

const stretch = 16
const holdFor = 500
const slack = 10

const onControl = (target: EventTarget) => (target as Element).closest('button, a, input, textarea') !== null

export function useGestures(onMenu: (at: Point) => void, onSwipe?: () => void) {
  const [shift, setShift] = useState(0)
  const touch = useRef<Touch | null>(null)
  const timer = useRef(0)
  const used = useRef(false)

  const release = useCallback(() => {
    window.clearTimeout(timer.current)
    touch.current = null
    setShift(0)
  }, [])
  useEffect(() => () => window.clearTimeout(timer.current), [])

  const handlers = {
    onPointerDown: (e: PointerEvent) => {
      used.current = false
      if (e.pointerType === 'mouse' || !e.isPrimary) return
      const at = { x: e.clientX, y: e.clientY }
      touch.current = { ...at, swiping: false }
      window.clearTimeout(timer.current)
      if (onControl(e.target)) return
      timer.current = window.setTimeout(() => {
        used.current = true
        release()
        onMenu(at)
      }, holdFor)
    },
    onPointerMove: (e: PointerEvent) => {
      const from = touch.current
      if (!from) return
      const dx = e.clientX - from.x
      const dy = e.clientY - from.y
      if (!from.swiping) {
        if (Math.abs(dx) < slack && Math.abs(dy) < slack) return
        window.clearTimeout(timer.current)
        if (!onSwipe || -dx <= Math.abs(dy)) {
          touch.current = null
          return
        }
        from.swiping = true
        used.current = true
      }
      setShift(Math.max(-swipeReach - stretch, Math.min(0, dx)))
    },
    onPointerUp: (e: PointerEvent) => {
      const from = touch.current
      const far = from !== null && from.swiping && from.x - e.clientX >= swipeReach
      release()
      if (far) onSwipe?.()
    },
    onPointerCancel: release,
    onClickCapture: (e: MouseEvent) => {
      if (!used.current || e.detail === 0) return
      used.current = false
      e.preventDefault()
      e.stopPropagation()
    },
    onMouseDown: (e: MouseEvent) => {
      if (e.button === 2) e.preventDefault()
    },
    onContextMenu: (e: MouseEvent) => {
      e.preventDefault()
      if (onControl(e.target) && touch.current) return
      release()
      used.current = true
      onMenu({ x: e.clientX, y: e.clientY })
    },
  }
  return { shift, handlers }
}
