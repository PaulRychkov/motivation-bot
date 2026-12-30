import { LoaderCircle } from 'lucide-react'
import { useLayoutEffect, useRef, useState } from 'react'
import { fittingTabs } from '../model/tabs'
import type { ThreadRow } from '../model/threads'

const short: Record<string, string> = { plan: 'План', body: 'Спорт' }
const labelOf = (row: ThreadRow) => short[row.id] ?? row.title
const tabBox = 'inline-flex h-12 min-w-11 shrink-0 items-center justify-center px-1 text-sub font-medium'

interface ThreadTabsProps {
  rows: ThreadRow[]
  current: string
  onOpen: (id: string) => void
  onHidden: (ids: string[]) => void
}

export default function ThreadTabs({ rows, current, onOpen, onHidden }: ThreadTabsProps) {
  const list = useRef<HTMLDivElement>(null)
  const ruler = useRef<HTMLDivElement>(null)
  const [shown, setShown] = useState<string[] | null>(null)

  useLayoutEffect(() => {
    const measure = () => {
      if (!list.current || !ruler.current) return
      const widths = Array.from(ruler.current.children, (tab) => tab.getBoundingClientRect().width)
      const fit = fittingTabs(widths, list.current.getBoundingClientRect().width, rows.findIndex((row) => row.id === current))
      const ids = fit.map((i) => rows[i].id)
      setShown((held) => (held?.join() === ids.join() ? held : ids))
    }
    measure()
    const watch = new ResizeObserver(measure)
    if (list.current) watch.observe(list.current)
    for (const tab of Array.from(ruler.current?.children ?? [])) watch.observe(tab)
    return () => watch.disconnect()
  }, [rows, current])

  const visible = shown ? rows.filter((row) => shown.includes(row.id)) : rows
  const hidden = rows.filter((row) => !visible.includes(row)).map((row) => row.id)
  const whole = hidden.length === 0
  useLayoutEffect(() => onHidden(hidden), [hidden.join()])

  return (
    <div className="relative max-w-[480px] px-1">
      <div ref={ruler} aria-hidden className="invisible absolute inset-x-1 top-0 flex h-0 overflow-hidden">
        {rows.map((row) => (
          <span key={row.id} className={tabBox}>
            {labelOf(row)}
          </span>
        ))}
      </div>
      <div ref={list} role="tablist" aria-label="Потоки" className={`flex overflow-hidden ${whole ? 'justify-between' : 'justify-start'}`}>
        {visible.map((row) => {
          const selected = row.id === current
          return (
            <button key={row.id} type="button" role="tab" aria-selected={selected} aria-label={row.title} onClick={() => onOpen(row.id)} className={`focus-ring relative ${tabBox}`}>
              <span className={`relative whitespace-nowrap ${selected ? 'text-ink' : 'text-muted'}`}>
                {labelOf(row)}
                {row.unread && <span data-testid="fresh" role="img" aria-label="новое" className="absolute -right-1 -top-0.5 h-1.5 w-1.5 rounded-full bg-bright" />}
                {row.running && <LoaderCircle size={10} className="absolute -bottom-2 left-1/2 -translate-x-1/2 animate-spin text-accent" role="img" aria-label="работает" />}
              </span>
              {selected && <span className="absolute inset-x-1 bottom-0 h-[3px] rounded-full bg-accent" aria-hidden />}
            </button>
          )
        })}
      </div>
    </div>
  )
}
