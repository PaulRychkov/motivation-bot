import { ChevronDown } from 'lucide-react'
import { useMemo } from 'react'
import type { JournalEntry as Entry } from '../model/journal'
import { reportView } from '../model/report'
import { stepRow, type Mark as MarkKind } from '../model/steps'
import { turnView } from '../model/turns'
import Mark from '../ui/Mark'
import RichText from '../ui/RichText'
import Row from '../ui/Row'
import DayReport from './DayReport'
import StepList from './StepRows'

const markOf = (status: Entry['status']): MarkKind => (status === 'running' ? 'running' : status === 'failed' ? 'failed' : status === 'skipped' ? 'skipped' : 'done')

const dots: Record<Entry['status'], string> = { running: 'bg-bright', done: 'bg-success', skipped: 'bg-mist', failed: 'bg-danger' }

interface JournalEntryProps {
  entry: Entry
  open: boolean
  onToggle: () => void
  onOpenStep: (runId: string, stepId: string) => void
}

function Body({ entry, onOpenStep }: Pick<JournalEntryProps, 'entry' | 'onOpenStep'>) {
  const { run } = entry
  const report = useMemo(() => reportView(run), [run])
  const turn = useMemo(() => turnView(run, Date.now()), [run])
  const rows = (run.steps ?? []).map(stepRow)
  return (
    <div className="border-b border-line bg-canvas pb-3 group-last:border-b-0">
      {report ? <DayReport report={report} /> : run.result && <RichText text={run.result} lines={12} perLine={44} className="px-4 py-3 text-sub" />}
      {rows.length > 0 && (
        <div className="mx-3 overflow-hidden rounded-pop border border-line bg-surface">
          <StepList rows={rows} onOpen={(stepId) => onOpenStep(run.id, stepId)} />
        </div>
      )}
      {rows.length > 0 && <p className="px-4 pt-2 text-cap text-muted">{turn.footer}</p>}
    </div>
  )
}

function Caption({ entry }: { entry: Entry }) {
  const extras = [entry.repeatsText, entry.stepsText].filter(Boolean)
  return (
    <span className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1">
      <span className="inline-flex items-center gap-1.5 rounded-full bg-fill px-2 py-0.5 text-ink">
        <span className={`h-2 w-2 rounded-full ${dots[entry.status]}`} aria-hidden />
        {entry.word}
      </span>
      {extras.map((extra) => (
        <span key={extra}>{extra}</span>
      ))}
    </span>
  )
}

export default function JournalEntry({ entry, open, onToggle, onOpenStep }: JournalEntryProps) {
  return (
    <Row
      testId="run"
      leading={<Mark mark={markOf(entry.status)} />}
      title={<span className="clamp-2 block break-words font-medium">{entry.title}</span>}
      text={entry.result ? <span className="clamp-2 block break-words">{entry.result}</span> : undefined}
      caption={<Caption entry={entry} />}
      trailing={
        <span className="flex shrink-0 items-center gap-1 pt-1 text-cap tabular-nums text-muted">
          {entry.time}
          <ChevronDown size={16} aria-hidden className={`transition-transform duration-200 ${open ? 'rotate-180' : ''}`} />
        </span>
      }
      onClick={onToggle}
      expanded={open}
      below={open ? <Body entry={entry} onOpenStep={onOpenStep} /> : undefined}
    />
  )
}
