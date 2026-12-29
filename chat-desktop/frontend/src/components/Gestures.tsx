import { Reply, type LucideIcon } from 'lucide-react'
import { useRef, useState, type ReactNode } from 'react'
import { useGestures, swipeReach, type Point } from '../hooks/useGestures'
import { useMedia } from '../hooks/useMedia'
import { IconButton } from '../ui/Button'
import Menu, { MenuItem } from '../ui/Menu'

export interface Action {
  label: string
  icon: LucideIcon
  run: (row: Element | null) => void
}

interface GesturesProps {
  actions: Action[]
  onReply?: () => void
  children: (aside: ReactNode) => ReactNode
}

function Arrow({ shift }: { shift: number }) {
  const armed = -shift >= swipeReach
  return (
    <span
      data-testid="reply-arrow"
      aria-hidden
      style={{ opacity: Math.min(1, -shift / swipeReach) }}
      className={`absolute right-3 top-1/2 md:right-6 flex h-9 w-9 -translate-y-1/2 items-center justify-center rounded-full ${armed ? 'bg-accent text-white' : 'bg-tint text-accent'}`}
    >
      <Reply size={20} />
    </span>
  )
}

export default function Gestures({ actions, onReply, children }: GesturesProps) {
  const [menu, setMenu] = useState<(Point & { fromInside: boolean }) | null>(null)
  const row = useRef<HTMLDivElement>(null)
  const fine = useMedia('(hover: hover) and (pointer: fine)')
  const open = (at: Point) => setMenu({ ...at, fromInside: row.current?.contains(document.activeElement) ?? false })
  const { shift, handlers } = useGestures(open, onReply)
  const aside = fine && onReply && (
    <IconButton
      icon={Reply}
      label="Ответить"
      onMouseDown={(e) => e.preventDefault()}
      onClick={onReply}
      className="opacity-0 group-hover/row:opacity-100 focus-visible:opacity-100"
    />
  )
  return (
    <>
      <div
        ref={row}
        data-lit={menu ? true : undefined}
        className="group/row relative -mx-3 touch-pan-y px-3 transition-colors duration-300 data-[lit]:bg-pressed md:-mx-6 md:px-6 [-webkit-touch-callout:none] [@media(pointer:coarse)]:select-none"
        {...handlers}
      >
        {shift < 0 && <Arrow shift={shift} />}
        <div style={shift ? { transform: `translateX(${shift}px)` } : undefined} className={shift ? '' : 'transition-transform duration-150'}>
          {children(aside)}
        </div>
      </div>
      {menu && (
        <Menu label="Действия с сообщением" at={menu} focusFirst={menu.fromInside} onClose={() => setMenu(null)}>
          {actions.map(({ label, icon, run }) => (
            <MenuItem
              key={label}
              label={label}
              icon={icon}
              onClick={() => {
                setMenu(null)
                run(row.current)
              }}
            />
          ))}
        </Menu>
      )}
    </>
  )
}
