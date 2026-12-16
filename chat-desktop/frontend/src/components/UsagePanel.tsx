import { ChevronRight } from 'lucide-react'
import { cost, grouped, modelName, tokensWord } from '../format'
import type { Period, Usage } from '../types'
import Row from '../ui/Row'

const periodLine = (period: Pick<Period, 'model_calls' | 'prompt_tokens' | 'completion_tokens'>) => `${grouped(period.model_calls)} обращений · ${tokensWord(period.prompt_tokens + period.completion_tokens)}`

export function UsageLine({ usage, onOpen }: { usage: Usage; onOpen: () => void }) {
  return (
    <button type="button" data-testid="usage-line" onClick={onOpen} className="focus-ring press flex min-h-14 w-full items-center gap-3 px-4 text-left md:px-4">
      <span className="min-w-0 flex-1 text-sub">Потрачено сегодня</span>
      <span className="text-sub font-semibold tabular-nums">{cost(usage.today.cost_usd)}</span>
      <ChevronRight size={18} className="shrink-0 text-muted" aria-hidden />
    </button>
  )
}

export default function UsagePanel({ usage }: { usage: Usage }) {
  return (
    <div data-testid="usage">
      <ul>
        <Row title="Сегодня" text={periodLine(usage.today)} trailing={<span className="pt-0.5 font-semibold tabular-nums">{cost(usage.today.cost_usd)}</span>} />
        <Row title="За месяц" text={periodLine(usage.month)} trailing={<span className="pt-0.5 font-semibold tabular-nums">{cost(usage.month.cost_usd)}</span>} />
      </ul>
      {(usage.models ?? []).length > 0 && (
        <>
          <h3 className="px-4 pb-1 pt-4 text-cap font-medium text-muted">По моделям за месяц</h3>
          <ul>
            {(usage.models ?? []).map((m) => (
              <Row key={m.model} title={<span className="break-words text-sub">{modelName(m.model)}</span>} text={periodLine(m)} trailing={<span className="pt-0.5 text-sub font-semibold tabular-nums">{cost(m.cost_usd)}</span>} />
            ))}
          </ul>
        </>
      )}
    </div>
  )
}
