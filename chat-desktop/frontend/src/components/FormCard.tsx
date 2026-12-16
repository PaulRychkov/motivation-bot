import { Check, Square, SquareCheck } from 'lucide-react'
import { useState } from 'react'
import type { FormButton, FormCard as Card } from '../types'
import DataTable from '../ui/DataTable'

function look(button: FormButton): string {
  if (button.main) return 'bg-accent text-white active:opacity-90'
  if (button.on) return 'bg-tint font-semibold text-ink active:bg-pressed'
  return 'bg-fill text-ink active:bg-pressed'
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
    <div data-testid="form" className="w-full max-w-xl space-y-3 rounded-pop border border-line bg-surface p-3">
      <div className="flex items-start gap-2">
        <h3 className="min-w-0 flex-1 break-words text-body font-semibold">{view.title}</h3>
        {form.status === 'done' && <Check size={20} className="mt-0.5 shrink-0 text-success" aria-label="записано" />}
      </div>
      {view.text && <p className="whitespace-pre-wrap break-words text-sub">{view.text}</p>}
      {view.table && <DataTable head={view.table.head} rows={view.table.rows} total={view.table.total} />}
      {view.note && <p className="whitespace-pre-wrap break-words text-cap text-muted">{view.note}</p>}
      {(view.rows ?? []).length > 0 && (
        <div className="space-y-2">
          {(view.rows ?? []).map((row, r) => (
            <div key={r} className="flex gap-2">
              {row.map((button) => (
                <button
                  key={button.act}
                  type="button"
                  aria-pressed={button.on}
                  disabled={busy === button.act}
                  onClick={() => void press(button.act)}
                  className={`focus-ring flex min-h-12 min-w-0 flex-1 items-center justify-center gap-2 rounded-ctl px-3 text-sub transition-colors duration-100 md:min-h-10 ${look(button)} ${busy === button.act ? 'opacity-60' : ''}`}
                >
                  {button.on === true && <SquareCheck size={18} className="shrink-0 text-accent" aria-hidden />}
                  {button.on === false && <Square size={18} className="shrink-0 text-soft" aria-hidden />}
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
