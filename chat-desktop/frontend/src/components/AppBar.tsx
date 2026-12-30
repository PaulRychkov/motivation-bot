import { EllipsisVertical, Wallet } from 'lucide-react'
import { useState } from 'react'
import type { ThreadRow } from '../model/threads'
import type { Density } from '../model/turns'
import { IconButton } from '../ui/Button'
import Menu, { MenuHeading, MenuItem } from '../ui/Menu'
import ThreadTabs from './ThreadTabs'

interface AppBarProps {
  title: string
  about: string
  density: Density | null
  spent: string | null
  onDensity: (density: Density) => void
  onSpent: () => void
  tabs?: { rows: ThreadRow[]; current: string; onOpen: (id: string) => void }
}

interface MoreMenuProps {
  density: Density | null
  spent: string | null
  others: ThreadRow[]
  onOpen: (id: string) => void
  onDensity: (density: Density) => void
  onSpent: () => void
}

const densities: [Density, string][] = [
  ['short', 'Компактно'],
  ['normal', 'Обычно'],
  ['full', 'Подробно'],
]

function MoreMenu({ density, spent, others, onOpen, onDensity, onSpent }: MoreMenuProps) {
  const [open, setOpen] = useState(false)
  const choose = (action: () => void) => () => {
    action()
    setOpen(false)
  }
  return (
    <div className="relative shrink-0">
      <IconButton icon={EllipsisVertical} label="Ещё" aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen(!open)} className="max-md:!w-11" />
      {others.some((row) => row.unread) && <span aria-hidden className="pointer-events-none absolute right-2 top-2 h-2 w-2 rounded-full bg-bright" />}
      {open && (
        <Menu label="Ещё" onClose={() => setOpen(false)}>
          {others.length > 0 && (
            <>
              <MenuHeading>Разделы</MenuHeading>
              {others.map((row) => (
                <MenuItem key={row.id} label={row.title} value={[row.running ? 'работает' : '', row.unread ? 'новое' : ''].filter(Boolean).join(' · ')} onClick={choose(() => onOpen(row.id))} />
              ))}
            </>
          )}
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

export default function AppBar({ title, about, density, spent, onDensity, onSpent, tabs }: AppBarProps) {
  const [hidden, setHidden] = useState<string[]>([])
  const others = tabs ? tabs.rows.filter((row) => hidden.includes(row.id)) : []
  const onOpen = tabs ? tabs.onOpen : () => undefined
  const menu =
    density !== null || spent !== null || others.length > 0 ? (
      <MoreMenu density={density} spent={spent} others={others} onOpen={onOpen} onDensity={onDensity} onSpent={onSpent} />
    ) : null
  return (
    <header className="relative z-20 shrink-0 border-b border-line bg-surface pt-safe">
      {tabs ? (
        <div className="flex items-center">
          <h1 className="sr-only">{title}</h1>
          <div className="min-w-0 flex-1">
            <ThreadTabs rows={tabs.rows} current={tabs.current} onOpen={tabs.onOpen} onHidden={setHidden} />
          </div>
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
