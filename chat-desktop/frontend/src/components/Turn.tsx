import { ChevronDown } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useNow } from '../hooks/useNow'
import { turnView, visibleRows, type Density } from '../model/turns'
import type { Mark as MarkKind } from '../model/steps'
import type { Run } from '../types'
import Mark from '../ui/Mark'
import StepList from './StepRows'

const markOf = (status: Run['status']): MarkKind => (status === 'running' ? 'running' : status === 'failed' ? 'failed' : 'done')

const tones: Record<Run['status'], string> = {
  running: 'bg-tint text-ink ring-bright/40',
  failed: 'bg-danger/10 text-ink ring-danger/30',
  skipped: 'bg-surface text-soft ring-line',
  done: 'bg-surface text-soft ring-line',
}

interface TurnProps {
  run: Run
  density: Density
  onOpenStep: (runId: string, stepId: string) => void
}

export default function Turn({ run, density, onOpenStep }: TurnProps) {
  const running = run.status === 'running'
  const now = useNow(running)
  const turn = useMemo(() => turnView(run, now), [run, now])
  const [expanded, setExpanded] = useState(false)
  if (!turn.headline && !turn.hasRows) return null
  const open = expanded || density === 'full' || running
  const rows = visibleRows(turn, density, open)
  return (
    <section data-testid="run" aria-label="Ход работы" className="flex flex-col items-start">
      <button type="button" aria-expanded={open} onClick={() => setExpanded(!expanded)} className="focus-ring press -my-1 flex min-h-12 max-w-[92%] items-center rounded-pop text-left">
        <span className={`flex min-w-0 items-center gap-2 rounded-pop px-3 py-2 text-sub ring-1 ring-inset ${tones[run.status]}`}>
          <Mark mark={markOf(run.status)} />
          <span data-testid="turn-line" className="min-w-0">
            {turn.headline}
          </span>
          {turn.hasRows && <ChevronDown size={18} aria-hidden className={`shrink-0 text-muted transition-transform duration-200 ${open ? 'rotate-180' : ''}`} />}
        </span>
      </button>
      {rows.length > 0 && (
        <div className="mt-1 w-full overflow-hidden rounded-pop border border-line bg-surface">
          <StepList rows={rows} onOpen={(stepId) => onOpenStep(run.id, stepId)} />
        </div>
      )}
      {open && turn.hasRows && <p className="px-3 pt-1 text-cap text-muted">{turn.footer}</p>}
    </section>
  )
}
