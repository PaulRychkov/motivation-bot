import { ChevronLeft } from 'lucide-react'
import { useEffect, useRef, type ReactNode } from 'react'
import { useBack } from '../back'
import Button, { IconButton } from './Button'

interface SheetProps {
  title: string
  onClose: () => void
  onBack?: () => void
  footer?: ReactNode
  children: ReactNode
}

export default function Sheet({ title, onClose, onBack, footer, children }: SheetProps) {
  const panel = useRef<HTMLDivElement>(null)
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
        className="relative flex max-h-[60dvh] w-full max-w-[640px] animate-sheet-in flex-col rounded-t-sheet bg-surface shadow-float outline-none md:mb-8 md:rounded-sheet"
      >
        <div className="mx-auto mt-2 h-1 w-8 shrink-0 rounded-full bg-mist" aria-hidden />
        <div className="flex shrink-0 items-center gap-1 pl-4 pr-2 md:pl-6">
          {onBack && <IconButton icon={ChevronLeft} label="Назад" onClick={onBack} className="-ml-3" />}
          <h2 className="min-w-0 flex-1 truncate text-body font-semibold">{title}</h2>
          <Button onClick={onClose}>Закрыть</Button>
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain">{children}</div>
        {footer && <div className="shrink-0 border-t border-line pb-safe">{footer}</div>}
        {!footer && <div className="pb-safe pt-2" />}
      </div>
    </div>
  )
}
