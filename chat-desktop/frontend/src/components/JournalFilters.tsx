import { useEffect, useRef } from 'react'
import { filterTitles, type JournalFilter } from '../model/journal'
import Chip from '../ui/Chip'

interface JournalFiltersProps {
  value: JournalFilter
  counts: Record<JournalFilter, number>
  onChange: (filter: JournalFilter) => void
}

export default function JournalFilters({ value, counts, onChange }: JournalFiltersProps) {
  const strip = useRef<HTMLDivElement>(null)
  useEffect(() => {
    strip.current?.querySelector('[aria-selected="true"]')?.scrollIntoView({ inline: 'center', block: 'nearest' })
  }, [value])
  return (
    <div className="shrink-0 border-b border-line bg-surface">
      <div ref={strip} role="tablist" aria-label="Показывать записи" className="no-bar fade-end mx-auto flex max-w-[760px] gap-2 overflow-x-auto px-4 md:px-6">
        {(Object.keys(filterTitles) as JournalFilter[]).map((filter) => (
          <Chip
            key={filter}
            role="tab"
            aria-selected={filter === value}
            selected={filter === value}
            onClick={() => onChange(filter)}
            trailing={<span className="tabular-nums text-muted">{counts[filter]}</span>}
          >
            {filterTitles[filter]}
          </Chip>
        ))}
      </div>
    </div>
  )
}
