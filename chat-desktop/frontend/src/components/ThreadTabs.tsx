import { LoaderCircle } from 'lucide-react'
import { useEffect, useRef } from 'react'
import type { ThreadRow } from '../model/threads'

interface ThreadTabsProps {
  rows: ThreadRow[]
  current: string
  onOpen: (id: string) => void
}

export default function ThreadTabs({ rows, current, onOpen }: ThreadTabsProps) {
  const chosen = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    chosen.current?.scrollIntoView({ inline: 'center', block: 'nearest' })
  }, [current])
  return (
    <div role="tablist" aria-label="Потоки" className="no-bar fade-end flex gap-2 overflow-x-auto px-4">
      {rows.map((row) => {
        const selected = row.id === current
        return (
          <button
            key={row.id}
            ref={selected ? chosen : undefined}
            type="button"
            role="tab"
            aria-selected={selected}
            onClick={() => onOpen(row.id)}
            className="focus-ring relative inline-flex h-12 shrink-0 items-center gap-2 px-2 text-sub font-medium"
          >
            <span className={selected ? 'text-ink' : 'text-muted'}>{row.title}</span>
            {row.running && <LoaderCircle size={14} className="animate-spin text-accent" role="img" aria-label="работает" />}
            {row.unread && <span data-testid="fresh" role="img" aria-label="новое" className="h-2 w-2 rounded-full bg-bright" />}
            {selected && <span className="absolute inset-x-2 bottom-0 h-[3px] rounded-full bg-accent" aria-hidden />}
          </button>
        )
      })}
    </div>
  )
}
