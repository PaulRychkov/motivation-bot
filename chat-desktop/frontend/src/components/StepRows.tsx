import { ChevronRight } from 'lucide-react'
import type { StepRow } from '../model/steps'
import Mark from '../ui/Mark'
import Row from '../ui/Row'

interface StepListProps {
  rows: StepRow[]
  onOpen: (stepId: string) => void
}

function Trailing({ row }: { row: StepRow }) {
  return (
    <span className="flex shrink-0 items-center gap-1 pt-1 text-cap tabular-nums text-muted">
      {row.took}
      {row.hasDetails && <ChevronRight size={16} aria-hidden />}
    </span>
  )
}

export function StepItem({ row, onOpen }: { row: StepRow; onOpen: (stepId: string) => void }) {
  return (
    <Row
      testId="step"
      leading={<Mark mark={row.mark} />}
      title={<span className="clamp-2 block text-sub font-medium">{row.title}</span>}
      text={row.summary ? <span className="block truncate">{row.summary}</span> : undefined}
      trailing={<Trailing row={row} />}
      onClick={row.hasDetails ? () => onOpen(row.id) : undefined}
    />
  )
}

export default function StepList({ rows, onOpen }: StepListProps) {
  if (rows.length === 0) return null
  return (
    <ul>
      {rows.map((row) => (
        <StepItem key={row.id} row={row} onOpen={onOpen} />
      ))}
    </ul>
  )
}
