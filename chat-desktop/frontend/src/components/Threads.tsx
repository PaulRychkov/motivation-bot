import { CalendarCheck, Database, Dumbbell, Eye, MessageCircle, Workflow, type LucideIcon } from 'lucide-react'
import { cost, count, moment, tokensText } from '../format'
import type { Thread, Usage } from '../types'

const icons: Record<string, LucideIcon> = { dialog: MessageCircle, plan: CalendarCheck, watch: Eye, body: Dumbbell, data: Database }

const iconOf = (id: string) => icons[id] ?? Workflow

interface Props {
  threads: Thread[]
  current: string
  fresh: (thread: Thread) => boolean
  onOpen: (id: string) => void
}

const Dot = () => <span data-testid="fresh" className="h-2 w-2 shrink-0 rounded-full bg-primary" aria-label="новое" />

export function ThreadList({ threads, current, fresh, onOpen }: Props) {
  return (
    <nav className="space-y-1" aria-label="Чаты">
      {threads.map((thread) => {
        const Icon = iconOf(thread.id)
        const chosen = thread.id === current
        return (
          <button
            key={thread.id}
            type="button"
            title={`${thread.about}. За 30 дней запусков: ${thread.runs}`}
            aria-current={chosen}
            onClick={() => onOpen(thread.id)}
            className={`flex w-full items-center gap-2.5 rounded-xl px-3 py-2.5 text-left transition-colors ${chosen ? 'bg-primary/10 text-primary-dark' : 'hover:bg-slate-100'}`}
          >
            <Icon size={18} className="shrink-0" />
            <span className="min-w-0 flex-1">
              <span className="block truncate text-sm font-medium">{thread.title}</span>
              <span className="block truncate text-xs text-muted">
                {thread.runs > 0 ? `${cost(thread.cost_usd)} · ${tokensText(thread)}` : 'пока пусто'}
              </span>
            </span>
            <span className="flex shrink-0 flex-col items-end gap-1 text-xs text-muted">
              {moment(thread.last_at)}
              {!chosen && fresh(thread) && <Dot />}
            </span>
          </button>
        )
      })}
    </nav>
  )
}

export function ThreadTabs({ threads, current, fresh, onOpen }: Props) {
  return (
    <nav className="no-bar flex gap-1.5 overflow-x-auto px-3 pb-2" aria-label="Чаты">
      {threads.map((thread) => {
        const Icon = iconOf(thread.id)
        const chosen = thread.id === current
        return (
          <button
            key={thread.id}
            type="button"
            aria-current={chosen}
            onClick={() => onOpen(thread.id)}
            className={`flex shrink-0 items-center gap-1.5 rounded-xl px-3 py-1.5 text-sm ${chosen ? 'bg-primary/10 font-medium text-primary-dark' : 'text-muted'}`}
          >
            <Icon size={15} /> {thread.title}
            {!chosen && fresh(thread) && <Dot />}
          </button>
        )
      })}
    </nav>
  )
}

export function UsageCard({ usage }: { usage: Usage }) {
  const line = (title: string, period: Usage['today']) => (
    <div className="flex items-baseline justify-between gap-2">
      <span className="text-muted">{title}</span>
      <span className="tabular-nums">
        {tokensText(period)} · <span className="font-medium">{cost(period.cost_usd)}</span>
      </span>
    </div>
  )
  return (
    <details data-testid="usage" className="rounded-xl border border-slate-200 p-3 text-xs">
      <summary className="cursor-pointer list-none space-y-1">
        {line('Сегодня', usage.today)}
        {line('За месяц', usage.month)}
      </summary>
      <div className="mt-2 space-y-1.5 border-t border-slate-100 pt-2 text-muted">
        <div>
          Обращений к модели: {count(usage.today.model_calls)} сегодня, {count(usage.month.model_calls)} за месяц
        </div>
        {(usage.models ?? []).map((m) => (
          <div key={m.model}>
            <div className="truncate font-mono text-[11px] text-ink">{m.model}</div>
            {count(m.model_calls)} обращений · {tokensText(m)} · {cost(m.cost_usd)}
          </div>
        ))}
      </div>
    </details>
  )
}
