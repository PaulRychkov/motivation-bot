import { Check, type LucideIcon } from 'lucide-react'
import { useLayoutEffect, useRef, type MouseEvent, type ReactNode } from 'react'
import { useBack } from '../back'

interface MenuProps {
  label: string
  onClose: () => void
  at?: { x: number; y: number }
  focusFirst?: boolean
  children: ReactNode
}

const edge = 8

const within = (wanted: number, size: number, room: number) => `${Math.max(edge, Math.min(wanted, room - size - edge))}px`

export default function Menu({ label, onClose, at, focusFirst, children }: MenuProps) {
  const panel = useRef<HTMLDivElement>(null)
  const pressed = useRef(false)
  useBack(true, onClose)
  useLayoutEffect(() => {
    const el = panel.current
    if (!el || !at) return
    el.style.left = within(at.x, el.offsetWidth, window.innerWidth)
    const below = at.y + edge
    const fits = below + el.offsetHeight <= window.innerHeight - edge
    el.style.top = within(fits ? below : at.y - edge - el.offsetHeight, el.offsetHeight, window.innerHeight)
    if (focusFirst) el.querySelector('button')?.focus()
  }, [at, focusFirst])
  const skipReleaseOfTheOpeningTouch = (e: MouseEvent) => {
    if (e.detail === 0 || pressed.current) return
    e.preventDefault()
    e.stopPropagation()
  }
  const leaveFocusWhereItWas = (e: MouseEvent) => {
    if (at) e.preventDefault()
  }
  const place = at ? 'fixed w-56' : 'absolute right-0 top-full mt-1 w-72'
  return (
    <div
      onPointerDownCapture={() => (pressed.current = true)}
      onClickCapture={skipReleaseOfTheOpeningTouch}
      onMouseDown={leaveFocusWhereItWas}
      onContextMenu={(e) => e.preventDefault()}
    >
      <div className="fixed inset-0 z-30" onClick={onClose} aria-hidden />
      <div ref={panel} role="menu" aria-label={label} className={`${place} z-40 max-w-[calc(100vw-16px)] animate-fade-in rounded-pop border border-line bg-surface py-2 shadow-float`}>
        {children}
      </div>
    </div>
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
