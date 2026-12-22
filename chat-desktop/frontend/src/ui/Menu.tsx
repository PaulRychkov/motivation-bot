import { Check, type LucideIcon } from 'lucide-react'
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
        className="absolute right-0 top-full z-40 mt-1 w-72 max-w-[calc(100vw-16px)] animate-fade-in rounded-pop border border-line bg-surface py-2 shadow-float"
      >
        {children}
      </div>
    </>
  )
}

export function MenuHeading({ children }: { children: ReactNode }) {
  return <div className="px-4 pb-1 pt-2 text-cap font-medium text-muted">{children}</div>
}

interface MenuItemProps {
  label: string
  selected?: boolean
  icon?: LucideIcon
  value?: string
  testId?: string
  onClick: () => void
}

export function MenuItem({ label, selected, icon: Icon, value, testId, onClick }: MenuItemProps) {
  const choice = selected !== undefined
  return (
    <button
      type="button"
      role={choice ? 'menuitemradio' : 'menuitem'}
      aria-checked={choice ? selected : undefined}
      data-testid={testId}
      onClick={onClick}
      className={`focus-ring press flex min-h-12 w-full items-center gap-3 px-4 text-left text-body md:min-h-10 md:text-sub ${selected ? 'font-semibold' : ''}`}
    >
      {Icon && <Icon size={20} className="shrink-0 text-muted" aria-hidden />}
      <span className="min-w-0 flex-1">{label}</span>
      {value && <span className="shrink-0 text-sub font-semibold tabular-nums text-soft">{value}</span>}
      {selected && <Check size={20} className="shrink-0 text-accent" aria-hidden />}
    </button>
  )
}
