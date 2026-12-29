import { ChevronRight } from 'lucide-react'
import { cost } from '../format'
import type { Usage } from '../types'

export default function UsageLine({ usage, onOpen }: { usage: Usage; onOpen: () => void }) {
  return (
    <button type="button" data-testid="usage-line" onClick={onOpen} className="focus-ring press flex min-h-14 w-full items-center gap-3 px-4 text-left md:px-4">
      <span className="min-w-0 flex-1 text-sub">Потрачено сегодня</span>
      <span className="text-sub font-semibold tabular-nums">{cost(usage.today.cost_usd)}</span>
      <ChevronRight size={18} className="shrink-0 text-muted" aria-hidden />
    </button>
  )
}
