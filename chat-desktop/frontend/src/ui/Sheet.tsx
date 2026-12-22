import { ChevronLeft } from 'lucide-react'
import { useEffect, useRef, useState, type PointerEvent, type ReactNode } from 'react'
import { useBack } from '../back'
import Button, { IconButton } from './Button'

interface SheetProps {
  title: string
  onClose: () => void
  onBack?: () => void
  footer?: ReactNode
  children: ReactNode
}

const dismissDistance = 96

function useSwipeDown(onClose: () => void) {
  const [shift, setShift] = useState(0)
  const start = useRef<number | null>(null)
  const handlers = {
    onPointerDown: (e: PointerEvent) => {
      if ((e.target as HTMLElement).closest('button')) return
      start.current = e.clientY
      e.currentTarget.setPointerCapture(e.pointerId)
    },
    onPointerMove: (e: PointerEvent) => {
      if (start.current !== null) setShift(Math.max(0, e.clientY - start.current))
    },
    onPointerUp: () => {
      const far = shift > dismissDistance
      start.current = null
      setShift(0)
      if (far) onClose()
    },
    onPointerCancel: () => {
      start.current = null
      setShift(0)
    },
  }
  return { shift, handlers }
}

export default function Sheet({ title, onClose, onBack, footer, children }: SheetProps) {
  const panel = useRef<HTMLDivElement>(null)
  const { shift, handlers } = useSwipeDown(onClose)
  useBack(true, onBack ?? onClose)
  useEffect(() => panel.current?.focus(), [])
  return (
    <div className="fixed inset-0 z-40 flex items-end justify-center">
      <div className="absolute inset-0 animate-fade-in bg-ink/40" onClick={onClose} aria-hidden />
      <div
        ref={panel}
        tabIndex={-1}
        role="dialog"
        aria-modal="true"
        aria-label={title}
        style={shift > 0 ? { transform: `translateY(${shift}px)`, transition: 'none' } : undefined}
        className="relative flex max-h-[70dvh] w-full max-w-[640px] animate-sheet-in flex-col rounded-t-sheet bg-surface shadow-float outline-none transition-transform duration-200 md:mb-8 md:rounded-sheet"
      >
        <div {...handlers} data-testid="sheet-handle" className="shrink-0 touch-none">
          <div className="mx-auto flex h-6 w-16 items-center justify-center" aria-hidden>
            <span className="h-1 w-9 rounded-full bg-mist" />
          </div>
          <div className="flex items-center gap-1 pl-4 pr-2 md:pl-6">
            {onBack && <IconButton icon={ChevronLeft} label="Назад" onClick={onBack} className="-ml-3" />}
            <h2 className="min-w-0 flex-1 truncate text-title font-semibold">{title}</h2>
            <Button onClick={onClose}>Закрыть</Button>
          </div>
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain">{children}</div>
        {footer && <div className="shrink-0 border-t border-line pb-safe">{footer}</div>}
        {!footer && <div className="pb-safe pt-2" />}
      </div>
    </div>
  )
}
