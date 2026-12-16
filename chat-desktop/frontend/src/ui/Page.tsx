import { ArrowLeft } from 'lucide-react'
import type { ReactNode } from 'react'
import { useBack } from '../back'
import { IconButton } from './Button'

interface PageProps {
  title: string
  onClose: () => void
  children: ReactNode
  actions?: ReactNode
}

export default function Page({ title, onClose, children, actions }: PageProps) {
  useBack(true, onClose)
  return (
    <div role="dialog" aria-modal="true" aria-label={title} className="fixed inset-0 z-40 flex animate-fade-in flex-col bg-canvas">
      <header className="shrink-0 border-b border-line bg-surface pt-safe">
        <div className="flex h-14 items-center gap-1 px-1">
          <IconButton icon={ArrowLeft} label="Назад" onClick={onClose} />
          <h2 className="min-w-0 flex-1 truncate text-body font-semibold">{title}</h2>
          {actions}
        </div>
      </header>
      <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain pb-safe">{children}</div>
    </div>
  )
}
