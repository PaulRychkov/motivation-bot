import type { ProgressRow } from '../model/report'
import { SectionTitle } from './ReportBars'

export default function ProgressList({ title, rows }: { title: string; rows: ProgressRow[] }) {
  if (rows.length === 0) return null
  return (
    <section>
      <SectionTitle>{title}</SectionTitle>
      <ul className="space-y-3">
        {rows.map((row, i) => (
          <li key={i}>
            <div className="flex items-baseline gap-2 text-sub">
              <span className="min-w-0 flex-1 break-words font-medium">{row.title}</span>
              <span className="shrink-0 tabular-nums">{row.value}</span>
            </div>
            <div className="mt-1 h-1 overflow-hidden rounded-full bg-fill" role="progressbar" aria-label={row.title} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(row.ratio * 100)}>
              <div className="h-full bg-bright" style={{ width: `${row.ratio * 100}%` }} />
            </div>
            {row.detail && <p className="mt-1 text-sub text-muted">{row.detail}</p>}
          </li>
        ))}
      </ul>
    </section>
  )
}
