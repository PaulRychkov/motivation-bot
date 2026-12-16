import { clock, cost, dayTitle, took, tokensLine } from '../format'
import { statusWord } from '../model/journal'
import { reportView } from '../model/report'
import { stepRow } from '../model/steps'
import { runTitle, spent } from '../model/turns'
import type { Mark as MarkKind } from '../model/steps'
import type { Run } from '../types'
import Mark from '../ui/Mark'
import RichText from '../ui/RichText'
import DayReport from './DayReport'
import { Facts } from './StepDetails'
import StepList from './StepRows'

const markOf = (status: Run['status']): MarkKind => (status === 'running' ? 'running' : status === 'failed' ? 'failed' : status === 'skipped' ? 'skipped' : 'done')

export default function RunDetails({ run, onOpenStep }: { run: Run; onOpenStep: (stepId: string) => void }) {
  const report = reportView(run)
  const rows = (run.steps ?? []).map(stepRow)
  const facts = [
    { label: 'Когда', value: `${dayTitle(run.started_at)}, ${clock(run.started_at)}` },
    { label: 'Длительность', value: took(spent(run, Date.now())) },
    ...(run.prompt_tokens > 0 ? [{ label: 'Токены', value: tokensLine(run) }] : []),
    ...(run.cost_usd > 0 ? [{ label: 'Стоимость', value: cost(run.cost_usd) }] : []),
  ]
  return (
    <div data-testid="run-details" className="pb-6">
      <div className="flex items-start gap-3 px-4 py-4 md:px-6">
        <Mark mark={markOf(run.status)} />
        <div className="min-w-0 flex-1">
          <h2 className="break-words text-body font-semibold">{runTitle(run)}</h2>
          <p className="text-sub text-muted">{statusWord(run)}</p>
        </div>
      </div>
      {report ? <DayReport report={report} /> : run.result && <RichText text={run.result} lines={12} perLine={44} className="px-4 pb-4 text-sub md:px-6" />}
      <div className="px-4 pb-4 md:px-6">
        <Facts lines={facts} />
      </div>
      {rows.length > 0 && (
        <>
          <h3 className="px-4 pb-1 text-cap font-medium text-muted md:px-6">Шаги</h3>
          <StepList rows={rows} onOpen={onOpenStep} />
        </>
      )}
    </div>
  )
}
