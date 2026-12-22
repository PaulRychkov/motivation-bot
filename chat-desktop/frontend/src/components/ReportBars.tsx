import type { ReactNode } from 'react'
import { classFill, classRing, type ClassKey, type ReportView } from '../model/report'

export function ClassDot({ kind }: { kind: ClassKey }) {
  return <span className={`h-2 w-2 shrink-0 rounded-full ${classFill[kind]} ${classRing[kind]}`} aria-hidden />
}

export function Card({ children }: { children: ReactNode }) {
  return <section className="rounded-pop border border-line bg-surface p-4">{children}</section>
}

export function SectionTitle({ children }: { children: string }) {
  return <h3 className="mb-3 text-sub font-semibold">{children}</h3>
}

export function DayBar({ report }: { report: ReportView }) {
  const total = report.classes.reduce((sum, c) => sum + c.minutes, 0)
  if (total === 0) return null
  return (
    <Card>
      <SectionTitle>День по классам</SectionTitle>
      <div role="img" aria-label="Распределение дня" className="flex h-3 w-full overflow-hidden rounded-ctl bg-fill">
        {report.classes.map((c) => (
          <span key={c.key} className={classFill[c.key]} style={{ width: `${(c.minutes / total) * 100}%` }} />
        ))}
      </div>
      <ul className="mt-2">
        {report.classes.map((c) => (
          <li key={c.key} className="flex min-h-10 items-center gap-2 text-sub">
            <ClassDot kind={c.key} />
            <span className="min-w-0 flex-1 break-words">{c.title}</span>
            <span className="shrink-0 text-right tabular-nums">{c.duration}</span>
            <span className="w-10 shrink-0 text-right text-cap tabular-nums text-muted">{c.percent}%</span>
          </li>
        ))}
      </ul>
    </Card>
  )
}

export function HoursStrip({ report }: { report: ReportView }) {
  if (report.hours.length === 0) return null
  return (
    <Card>
      <SectionTitle>По часам</SectionTitle>
      <div className="flex h-10 items-end gap-0.5" role="img" aria-label="Часы дня">
        {report.hours.map((h, i) => (
          <span key={i} className="flex h-full min-w-0 flex-1 flex-col-reverse overflow-hidden bg-fill">
            {h.parts.map((p, k) => (
              <span key={k} className={classFill[p.key]} style={{ height: `${p.share * 100}%` }} />
            ))}
          </span>
        ))}
      </div>
      <div className="mt-1 flex gap-0.5 text-cap text-muted" aria-hidden>
        {report.hours.map((h, i) => (
          <span key={i} className="min-w-0 flex-1 overflow-visible whitespace-nowrap">
            {h.shown ? h.label : ''}
          </span>
        ))}
      </div>
    </Card>
  )
}
