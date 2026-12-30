import { ChevronRight, CircleX, LoaderCircle } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useNow } from '../hooks/useNow'
import { turnView, visibleRows, type Density, type TurnView } from '../model/turns'
import type { Run } from '../types'
import StepList from './StepRows'

function Line({ turn }: { turn: TurnView }) {
  if (turn.status === 'skipped') {
    return (
      <span data-testid="turn-line" className="clamp-2 min-w-0 break-words">
        {turn.headline}
      </span>
    )
  }
  return (
    <span data-testid="turn-line" className="flex min-w-0">
      <span className="truncate">{turn.headline}</span>
      {turn.time && <span className="shrink-0 whitespace-pre tabular-nums text-muted"> · {turn.time}</span>}
    </span>
  )
}

interface TurnProps {
  run: Run
  density: Density
  answered: boolean
  onOpenStep: (runId: string, stepId: string) => void
}

export default function Turn({ run, density, answered, onOpenStep }: TurnProps) {
  const running = run.status === 'running'
  const failed = run.status === 'failed'
  const now = useNow(running)
  const turn = useMemo(() => turnView(run, now), [run, now])
  const [expanded, setExpanded] = useState(false)
  if (!turn.headline && !turn.hasRows) return null
  const open = expanded || density === 'full'
  const rows = visibleRows(turn, density, expanded, answered)
  const openable = turn.hasRows || turn.detail !== ''
  return (
    <section data-testid="run" aria-label="Ход работы" className="flex flex-col items-start">
      <button type="button" aria-expanded={open} onClick={() => setExpanded(!expanded)} className="focus-ring press relative z-10 -mx-1 -my-2.5 flex min-h-11 min-w-11 max-w-full items-center gap-1.5 rounded-ctl px-1 text-left text-[13px] leading-5 text-muted">
        {running && <LoaderCircle size={14} role="img" aria-label="идёт" className="shrink-0 animate-spin text-accent" />}
        {failed && <CircleX size={16} role="img" aria-label="ошибка" className="shrink-0 text-danger" />}
        <span className={`flex min-w-0 ${failed ? 'text-ink' : ''}`}>
          <Line turn={turn} />
        </span>
        {openable && <ChevronRight size={16} aria-hidden className={`shrink-0 transition-transform duration-200 ${open ? 'rotate-90' : ''}`} />}
      </button>
      {expanded && turn.detail && turn.detail !== turn.headline && (
        <p data-testid="turn-detail" className="mt-3 whitespace-pre-line break-words text-sub text-ink">
          {turn.detail}
        </p>
      )}
      {rows.length > 0 && (
        <div className="mt-3 w-full overflow-hidden rounded-pop border border-line bg-surface">
          <StepList rows={rows} onOpen={(stepId) => onOpenStep(run.id, stepId)} />
        </div>
      )}
      {open && turn.hasRows && <p className="px-1 pb-1 pt-1 text-cap text-muted">{turn.footer}</p>}
    </section>
  )
}
