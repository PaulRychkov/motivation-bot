import { LoaderCircle } from 'lucide-react'
import type { ThreadRow } from '../model/threads'
import Row from '../ui/Row'

interface ThreadListProps {
  rows: ThreadRow[]
  current: string
  onOpen: (id: string) => void
}

export default function ThreadList({ rows, current, onOpen }: ThreadListProps) {
  return (
    <ul aria-label="Потоки">
      {rows.map((row) => (
        <Row
          key={row.id}
          selected={row.id === current}
          onClick={() => onOpen(row.id)}
          label={row.title}
          title={<span className={`block truncate ${row.unread ? 'font-semibold' : 'font-medium'}`}>{row.title}</span>}
          text={<span className="block truncate">{row.line}</span>}
          trailing={
            <span className={`flex shrink-0 flex-col items-end gap-1 pt-1 text-cap tabular-nums ${row.id === current ? 'text-soft' : 'text-muted'}`}>
              {row.time}
              <span className="flex items-center gap-2">
                {row.running && <LoaderCircle size={14} className="animate-spin text-accent" role="img" aria-label="работает" />}
                {row.unread && <span data-testid="fresh" role="img" aria-label="новое" className="h-2 w-2 rounded-full bg-accent" />}
              </span>
            </span>
          }
        />
      ))}
    </ul>
  )
}
