import { useState } from 'react'
import type { BlindRow, ReportView, Verdict } from '../model/report'
import Button from '../ui/Button'
import ProgressList from './ProgressList'
import { Card, ClassDot, DayBar, HoursStrip, SectionTitle } from './ReportBars'

function Lead({ report }: { report: ReportView }) {
  const { lead } = report
  return (
    <Card>
      {report.headline && <p className="text-body font-semibold">{report.headline}</p>}
      <div className={`flex items-end justify-between gap-4 ${report.headline ? 'mt-3' : ''}`}>
        <div>
          <p className="text-cap text-muted">{lead.label}</p>
          <p className="flex flex-wrap items-baseline gap-x-2">
            <span className="text-big font-semibold tabular-nums">{lead.value}</span>
            {lead.unit && <span className="text-sub text-muted">{lead.unit}</span>}
          </p>
        </div>
      </div>
      {report.facts.length > 0 && (
        <ul className="mt-3 space-y-1 border-t border-line pt-3 text-sub text-soft">
          {report.facts.map((fact) => (
            <li key={fact}>{fact}</li>
          ))}
        </ul>
      )}
    </Card>
  )
}

const shownActivities = 8

function Activities({ report }: { report: ReportView }) {
  const [all, setAll] = useState(false)
  if (report.activities.length === 0) return null
  const rows = all ? report.activities : report.activities.slice(0, shownActivities)
  const hidden = report.activities.length - shownActivities
  return (
    <Card>
      <SectionTitle>Чем занимался</SectionTitle>
      <ul>
        {rows.map((a, i) => (
          <li key={i} className="flex min-h-11 items-center gap-2 border-b border-line text-sub last:border-b-0">
            <ClassDot kind={a.key} />
            <span className="min-w-0 flex-1 py-2">
              <span className="block break-words">{a.name}</span>
              {a.source && <span className="block text-cap text-muted">{a.source}</span>}
            </span>
            <span className="shrink-0 text-right tabular-nums">{a.duration}</span>
          </li>
        ))}
      </ul>
      {hidden > 0 && (
        <Button className="-mb-2 -ml-4 mt-1" onClick={() => setAll(!all)}>
          {all ? 'Свернуть' : `Показать ещё ${hidden}`}
        </Button>
      )}
    </Card>
  )
}

const verdictRail: Record<Verdict['key'], string> = { good: 'border-l-success', bad: 'border-l-danger', tomorrow: 'border-l-bright' }

function Verdicts({ verdicts }: { verdicts: Verdict[] }) {
  return (
    <>
      {verdicts.map((v) => (
        <section key={v.key} className={`rounded-pop border border-l-4 border-line bg-surface p-4 ${verdictRail[v.key]}`}>
          <h3 className="mb-1 text-sub font-semibold">{v.title}</h3>
          {v.lines.length === 1 && <p className="break-words text-body">{v.lines[0]}</p>}
          {v.lines.length > 1 && (
            <ul className="list-disc space-y-1 pl-5 text-body marker:text-muted">
              {v.lines.map((line, i) => (
                <li key={i} className="break-words">
                  {line}
                </li>
              ))}
            </ul>
          )}
        </section>
      ))}
    </>
  )
}

function Blind({ rows }: { rows: BlindRow[] }) {
  if (rows.length === 0) return null
  return (
    <Card>
      <SectionTitle>Чего не видно</SectionTitle>
      <ul className="space-y-3">
        {rows.map((row, i) => (
          <li key={i} className="text-sub">
            <p className="font-medium">{row.what}</p>
            {row.reason && <p className="text-muted">{row.reason}</p>}
            {row.remedy && <p>Что сделать: {row.remedy}</p>}
          </li>
        ))}
      </ul>
    </Card>
  )
}

export default function DayReport({ report }: { report: ReportView }) {
  return (
    <div data-testid="day-report" className="space-y-3 p-3">
      <Lead report={report} />
      <DayBar report={report} />
      <HoursStrip report={report} />
      <Activities report={report} />
      <ProgressList title="Задачи на объём" rows={report.efforts} />
      <ProgressList title="Еда" rows={report.food} />
      <ProgressList title="Из чего оценка" rows={report.scoreParts} />
      <Verdicts verdicts={report.verdicts} />
      <Blind rows={report.blind} />
    </div>
  )
}
