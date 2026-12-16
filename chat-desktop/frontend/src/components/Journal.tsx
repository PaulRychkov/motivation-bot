import { useMemo, useState } from 'react'
import { filterTitles, journalDays, type JournalFilter } from '../model/journal'
import type { Feed } from '../timeline'
import Button from '../ui/Button'
import Segmented from '../ui/Segmented'
import JournalEntry from './JournalEntry'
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
  const latestReport = useMemo(() => [...runs].filter((r) => r.data?.day_report).sort((a, b) => Date.parse(b.started_at) - Date.parse(a.started_at))[0]?.id, [runs])
  const [toggled, setToggled] = useState<Record<string, boolean>>({})
  const isOpen = (id: string) => toggled[id] ?? id === latestReport
  const entries = days.reduce((sum, d) => sum + d.entries.length, 0)
  const options = (Object.keys(filterTitles) as JournalFilter[]).map((value) => ({ value, title: filterTitles[value] }))
  return (
    <>
      <div className="hidden shrink-0 border-b border-line px-6 py-2 md:block">
        <Segmented label="Показывать записи" value={filter} options={options} onChange={onFilter} />
      </div>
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
          <section key={day.key} aria-label={day.title}>
            <h3 className="px-4 pb-1 pt-6 text-cap font-medium text-muted first-letter:uppercase md:px-6">{day.title}</h3>
            <ul>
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
