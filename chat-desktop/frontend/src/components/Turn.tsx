import { ChevronDown } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useNow } from '../hooks/useNow'
import { turnView, visibleRows, type Density } from '../model/turns'
import type { Mark as MarkKind } from '../model/steps'
import type { Run } from '../types'
import Mark from '../ui/Mark'
import StepList from './StepRows'

const markOf = (status: Run['status']): MarkKind => (status === 'running' ? 'running' : status === 'failed' ? 'failed' : 'done')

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
    <section data-testid="run" aria-label="Ход работы" className="-mx-4 md:mx-0">
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setExpanded(!expanded)}
        className="focus-ring press flex min-h-12 w-full items-center gap-3 px-4 text-left md:rounded-ctl"
      >
        <Mark mark={markOf(run.status)} />
        <span data-testid="turn-line" className={`min-w-0 flex-1 text-sub ${running || run.status === 'failed' ? 'text-ink' : 'text-soft'}`}>
          {turn.headline}
        </span>
        {turn.hasRows && <ChevronDown size={18} aria-hidden className={`shrink-0 text-muted transition-transform duration-200 ${open ? 'rotate-180' : ''}`} />}
      </button>
      <StepList rows={rows} onOpen={(stepId) => onOpenStep(run.id, stepId)} />
      {open && turn.hasRows && <p className="px-4 pb-2 pl-[52px] text-cap text-muted">{turn.footer}</p>}
    </section>
  )
}
