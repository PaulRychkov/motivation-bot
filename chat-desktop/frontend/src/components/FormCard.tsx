import { Check, Square, SquareCheck } from 'lucide-react'
import { useState } from 'react'
import type { FormButton, FormCard as Card, FormTable } from '../types'

function Table({ table }: { table: FormTable }) {
  const cell = (index: number) => (index === 0 ? 'text-left' : 'text-right tabular-nums whitespace-nowrap')
  return (
    <div className="overflow-x-auto rounded-xl border border-slate-200">
      <table className="w-full text-sm">
        <thead className="bg-slate-50 text-xs text-muted">
          <tr>
            {table.head.map((title, i) => (
              <th key={i} className={`px-2.5 py-1.5 font-medium ${cell(i)}`}>
                {title}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {table.rows.map((row, r) => (
            <tr key={r} className="border-t border-slate-100">
              {row.map((value, i) => (
                <td key={i} className={`px-2.5 py-1.5 ${cell(i)}`}>
                  {value}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
        {table.total && (
          <tfoot className="border-t border-slate-200 bg-slate-50 font-medium">
            <tr>
              {table.total.map((value, i) => (
                <td key={i} className={`px-2.5 py-1.5 ${cell(i)}`}>
                  {value}
                </td>
              ))}
            </tr>
          </tfoot>
        )}
      </table>
    </div>
  )
}

function look(button: FormButton): string {
  if (button.main) return 'bg-primary text-white hover:bg-primary-dark'
  if (button.on) return 'border border-primary bg-primary/10 text-primary-dark'
  return 'border border-slate-200 bg-surface text-ink hover:border-primary'
}

export default function FormCard({ form, onPress }: { form: Card; onPress: (act: string) => Promise<void> }) {
  const [busy, setBusy] = useState<string | null>(null)
  const { view } = form
  const press = async (act: string) => {
    setBusy(act)
    await onPress(act)
    setBusy(null)
  }
  return (
    <div data-testid="form" className="card w-full max-w-xl space-y-2.5 p-3.5">
      <div className="flex items-start gap-2">
        <h3 className="flex-1 text-sm font-semibold">{view.title}</h3>
        {form.status === 'done' && <Check size={16} className="mt-0.5 text-success" aria-label="записано" />}
      </div>
      {view.text && <p className="whitespace-pre-wrap text-sm">{view.text}</p>}
      {view.table && <Table table={view.table} />}
      {view.note && <p className="whitespace-pre-wrap text-xs text-muted">{view.note}</p>}
      {(view.rows ?? []).length > 0 && (
        <div className="space-y-1.5">
          {(view.rows ?? []).map((row, r) => (
            <div key={r} className="flex gap-1.5">
              {row.map((button) => (
                <button
                  key={button.act}
                  type="button"
                  aria-pressed={button.on}
                  disabled={busy !== null}
                  onClick={() => void press(button.act)}
                  className={`flex min-h-9 min-w-0 flex-1 items-center justify-center gap-1.5 rounded-xl px-2 py-1.5 text-sm transition-colors ${look(button)} ${busy === button.act ? 'opacity-60' : ''}`}
                >
                  {button.on === true && <SquareCheck size={15} className="shrink-0" />}
                  {button.on === false && <Square size={15} className="shrink-0 text-muted" />}
                  <span className="min-w-0 break-words">{button.text}</span>
                </button>
              ))}
            </div>
          ))}
        </div>
      )}
    </div>
  )
}
