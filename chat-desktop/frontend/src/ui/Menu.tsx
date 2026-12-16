import { Check } from 'lucide-react'
import type { ReactNode } from 'react'
import { useBack } from '../back'

export default function Menu({ label, onClose, children }: { label: string; onClose: () => void; children: ReactNode }) {
  useBack(true, onClose)
  return (
    <>
      <div className="fixed inset-0 z-30" onClick={onClose} aria-hidden />
      <div
        role="menu"
        aria-label={label}
        className="absolute right-0 top-full z-40 mt-1 w-72 max-w-[calc(100vw-16px)] animate-fade-in rounded-pop bg-surface py-2 shadow-float"
      >
        {children}
      </div>
    </>
  )
}

export function MenuHeading({ children }: { children: ReactNode }) {
  return <div className="px-4 pb-1 pt-2 text-cap font-medium text-muted">{children}</div>
}

export function MenuItem({ label, selected, onClick }: { label: string; selected?: boolean; onClick: () => void }) {
  return (
    <button
      type="button"
      role="menuitemradio"
      aria-checked={selected ?? false}
      onClick={onClick}
      className={`focus-ring press flex min-h-12 w-full items-center gap-3 px-4 text-left text-body md:min-h-10 md:text-sub ${selected ? 'font-semibold' : ''}`}
    >
      <span className="min-w-0 flex-1">{label}</span>
      {selected && <Check size={20} className="shrink-0 text-accent" aria-hidden />}
    </button>
  )
}
