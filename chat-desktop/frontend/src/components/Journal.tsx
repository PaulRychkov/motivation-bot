import { useMemo, useState } from 'react'
import { countEntries, journalDays, type JournalFilter } from '../model/journal'
import type { Feed } from '../timeline'
import Button from '../ui/Button'
import JournalEntry from './JournalEntry'
import JournalFilters from './JournalFilters'
import ScrollFeed from './ScrollFeed'

interface JournalProps {
  feed: Feed
  filter: JournalFilter
  onFilter: (filter: JournalFilter) => void
  onOlder: () => Promise<void>
  onOpenStep: (runId: string, stepId: string) => void
}

export default function Journal({ feed, filter, onFilter, onOlder, onOpenStep }: JournalProps) {
  const runs = useMemo(() => Object.values(feed.runs), [feed])
  const days = useMemo(() => journalDays(runs, filter), [runs, filter])
  const counts = useMemo(() => countEntries(runs), [runs])
  const latestReport = useMemo(() => [...runs].filter((r) => r.data?.day_report).sort((a, b) => Date.parse(b.started_at) - Date.parse(a.started_at))[0]?.id, [runs])
  const [toggled, setToggled] = useState<Record<string, boolean>>({})
  const isOpen = (id: string) => toggled[id] ?? id === latestReport
  const entries = days.reduce((sum, d) => sum + d.entries.length, 0)
  return (
    <>
      <JournalFilters value={filter} counts={counts} onChange={onFilter} />
      <ScrollFeed signal={days} count={entries} more={feed.more} onOlder={onOlder} flush>
        {runs.length === 0 && <p className="px-4 py-12 text-center text-sub text-muted">Здесь пока пусто. Записи появятся, когда бот что-то сделает.</p>}
        {runs.length > 0 && entries === 0 && (
          <div className="space-y-2 px-4 py-12 text-center">
            <p className="text-sub text-muted">С таким статусом записей нет.</p>
            <Button variant="tonal" onClick={() => onFilter('all')}>
              Показать всё
            </Button>
          </div>
        )}
        {days.map((day) => (
          <section key={day.key} aria-label={day.title} className="px-3 md:px-6">
            <h3 className="px-1 pb-2 pt-5 text-sub font-semibold text-soft first-letter:uppercase">{day.title}</h3>
            <ul className="overflow-hidden rounded-pop border border-line bg-surface">
              {day.entries.map((entry) => (
                <JournalEntry key={entry.id} entry={entry} open={isOpen(entry.id)} onToggle={() => setToggled({ ...toggled, [entry.id]: !isOpen(entry.id) })} onOpenStep={onOpenStep} />
              ))}
            </ul>
          </section>
        ))}
      </ScrollFeed>
    </>
  )
}
