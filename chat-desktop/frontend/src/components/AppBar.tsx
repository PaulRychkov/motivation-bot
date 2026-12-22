import { EllipsisVertical, Wallet } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import type { Density } from '../model/turns'
import { IconButton } from '../ui/Button'
import Menu, { MenuHeading, MenuItem } from '../ui/Menu'

interface AppBarProps {
  title: string
  about: string
  density: Density | null
  spent: string | null
  onDensity: (density: Density) => void
  onSpent: () => void
  children?: ReactNode
}

interface MoreMenuProps {
  density: Density | null
  spent: string | null
  onDensity: (density: Density) => void
  onSpent: () => void
}

const densities: [Density, string][] = [
  ['short', 'Компактно'],
  ['normal', 'Обычно'],
  ['full', 'Подробно'],
]

function MoreMenu({ density, spent, onDensity, onSpent }: MoreMenuProps) {
  const [open, setOpen] = useState(false)
  const choose = (action: () => void) => () => {
    action()
    setOpen(false)
  }
  return (
    <div className="relative shrink-0">
      <IconButton icon={EllipsisVertical} label="Ещё" aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen(!open)} />
      {open && (
        <Menu label="Ещё" onClose={() => setOpen(false)}>
          {density !== null && (
            <>
              <MenuHeading>Журнал работы</MenuHeading>
              {densities.map(([key, label]) => (
                <MenuItem key={key} label={label} selected={density === key} onClick={choose(() => onDensity(key))} />
              ))}
            </>
          )}
          {spent !== null && (
            <>
              <MenuHeading>Бот</MenuHeading>
              <MenuItem testId="usage-line" icon={Wallet} label="Расходы" value={spent} onClick={choose(onSpent)} />
            </>
          )}
        </Menu>
      )}
    </div>
  )
}

export default function AppBar({ title, about, density, spent, onDensity, onSpent, children }: AppBarProps) {
  const menu = density !== null || spent !== null ? <MoreMenu density={density} spent={spent} onDensity={onDensity} onSpent={onSpent} /> : null
  return (
    <header className="relative z-20 shrink-0 border-b border-line bg-surface pt-safe">
      {children ? (
        <div className="flex items-center pr-1">
          <h1 className="sr-only">{title}</h1>
          <div className="min-w-0 flex-1">{children}</div>
          {menu}
        </div>
      ) : (
        <div className="flex h-14 items-center gap-1 pl-4 pr-1 md:px-6">
          <div className="min-w-0 flex-1 md:flex md:items-baseline md:gap-3">
            <h1 className="truncate text-title font-semibold">{title}</h1>
            <p className="hidden min-w-0 truncate text-sub text-muted md:block">{about}</p>
          </div>
          {menu}
        </div>
      )}
    </header>
  )
}
