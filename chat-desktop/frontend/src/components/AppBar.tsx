import { ChevronDown, EllipsisVertical } from 'lucide-react'
import { useState } from 'react'
import { filterTitles, type JournalFilter } from '../model/journal'
import type { Density } from '../model/turns'
import { IconButton } from '../ui/Button'
import Menu, { MenuHeading, MenuItem } from '../ui/Menu'

interface AppBarProps {
  title: string
  about: string
  otherUnread: boolean
  background: boolean
  density: Density
  filter: JournalFilter
  onDensity: (density: Density) => void
  onFilter: (filter: JournalFilter) => void
  onThreads: () => void
}

const densities: [Density, string][] = [
  ['short', 'Компактно'],
  ['normal', 'Обычно'],
  ['full', 'Подробно'],
]

export default function AppBar({ title, about, otherUnread, background, density, filter, onDensity, onFilter, onThreads }: AppBarProps) {
  const [menu, setMenu] = useState(false)
  const choose = (action: () => void) => () => {
    action()
    setMenu(false)
  }
  return (
    <header className="relative z-20 shrink-0 border-b border-line bg-surface pt-safe">
      <div className="flex h-14 items-center gap-1 pl-4 pr-1 md:px-6">
        <button type="button" onClick={onThreads} aria-label={`${title}: потоки`} className="focus-ring press -ml-2 flex h-12 min-w-0 items-center gap-1 rounded-ctl pl-2 pr-1 md:hidden">
          <h1 className="truncate text-title font-semibold">{title}</h1>
          <ChevronDown size={20} className="shrink-0 text-ink" aria-hidden />
          {otherUnread && <span data-testid="other-fresh" role="img" aria-label="есть новое" className="ml-1 h-2 w-2 shrink-0 rounded-full bg-accent" />}
        </button>
        <div className="hidden min-w-0 md:block">
          <h1 className="truncate text-title font-semibold">{title}</h1>
        </div>
        <p className="hidden min-w-0 flex-1 truncate pl-3 text-sub text-muted lg:block">{about}</p>
        <span className="flex-1 lg:hidden" />
        <div className="relative">
          <IconButton icon={EllipsisVertical} label="Ещё" aria-haspopup="menu" aria-expanded={menu} onClick={() => setMenu(!menu)} />
          {menu && (
            <Menu label="Ещё" onClose={() => setMenu(false)}>
              {background ? (
                <>
                  <MenuHeading>Показывать записи</MenuHeading>
                  {(Object.keys(filterTitles) as JournalFilter[]).map((key) => (
                    <MenuItem key={key} label={filterTitles[key]} selected={filter === key} onClick={choose(() => onFilter(key))} />
                  ))}
                </>
              ) : (
                <>
                  <MenuHeading>Журнал работы</MenuHeading>
                  {densities.map(([key, label]) => (
                    <MenuItem key={key} label={label} selected={density === key} onClick={choose(() => onDensity(key))} />
                  ))}
                </>
              )}
            </Menu>
          )}
        </div>
      </div>
    </header>
  )
}
