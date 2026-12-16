import { useState } from 'react'
import type { BlindRow, ReportView, Verdict } from '../model/report'
import Button from '../ui/Button'
import ProgressList from './ProgressList'
import { ClassDot, DayBar, HoursStrip, SectionTitle } from './ReportBars'

function Lead({ report }: { report: ReportView }) {
  const { lead } = report
  return (
    <section className="space-y-2">
      {report.headline && <p className="text-body font-semibold">{report.headline}</p>}
      <div>
        <p className="text-cap text-muted">{lead.label}</p>
        <p className="flex flex-wrap items-baseline gap-x-2">
          <span className="text-big font-semibold tabular-nums">{lead.value}</span>
          {lead.unit && <span className="text-sub text-muted">{lead.unit}</span>}
        </p>
      </div>
      {report.facts.length > 0 && (
        <ul className="text-sub text-muted">
          {report.facts.map((fact) => (
            <li key={fact}>{fact}</li>
          ))}
        </ul>
      )}
    </section>
  )
}

const shownActivities = 8

function Activities({ report }: { report: ReportView }) {
  const [all, setAll] = useState(false)
  if (report.activities.length === 0) return null
  const rows = all ? report.activities : report.activities.slice(0, shownActivities)
  const hidden = report.activities.length - shownActivities
  return (
    <section>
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
        <Button className="-ml-4" onClick={() => setAll(!all)}>
          {all ? 'Свернуть' : `Показать ещё ${hidden}`}
        </Button>
      )}
    </section>
  )
}

const verdictDot: Record<Verdict['key'], string> = { good: 'bg-success', bad: 'bg-danger', tomorrow: 'bg-bright' }

function Verdicts({ verdicts }: { verdicts: Verdict[] }) {
  return (
    <>
      {verdicts.map((v) => (
        <section key={v.key}>
          <h3 className="mb-1 flex items-center gap-2 text-sub font-semibold">
            <span className={`h-2 w-2 rounded-full ${verdictDot[v.key]}`} aria-hidden />
            {v.title}
          </h3>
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
    <section>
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
    </section>
  )
}

export default function DayReport({ report }: { report: ReportView }) {
  return (
    <div data-testid="day-report" className="space-y-6 px-4 pb-4 pt-2">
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
