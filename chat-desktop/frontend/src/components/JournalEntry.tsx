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
    <div className="border-b border-line pb-3">
      {report ? <DayReport report={report} /> : run.result && <RichText text={run.result} lines={12} perLine={44} className="pb-3 pl-[52px] pr-4 text-sub" />}
      <StepList rows={rows} onOpen={(stepId) => onOpenStep(run.id, stepId)} />
      {rows.length > 0 && <p className="pl-[52px] pr-4 pt-1 text-cap text-muted">{turn.footer}</p>}
    </div>
  )
}

export default function JournalEntry({ entry, open, onToggle, onOpenStep }: JournalEntryProps) {
  const caption = [entry.word, entry.repeatsText, entry.stepsText].filter(Boolean).join(' · ')
  return (
    <Row
      testId="run"
      leading={<Mark mark={markOf(entry.status)} />}
      title={<span className="clamp-2 block break-words font-medium">{entry.title}</span>}
      text={entry.result ? <span className="clamp-2 block break-words">{entry.result}</span> : undefined}
      caption={caption}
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
