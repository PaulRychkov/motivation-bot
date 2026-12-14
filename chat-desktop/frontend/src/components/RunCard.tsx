import {
  AlertCircle,
  BookOpen,
  Brain,
  CheckCircle2,
  ChevronRight,
  Info,
  ListChecks,
  LoaderCircle,
  MinusCircle,
  Send,
  ShieldCheck,
  Wrench,
  type LucideIcon,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { argsText, clock, cost, firstLine, pretty, tokensText, took } from '../format'
import type { Run, Step } from '../types'

const stepLook: Record<Step['kind'], { icon: LucideIcon; title: string; tone: string }> = {
  model: { icon: Brain, title: 'Модель', tone: 'text-primary-dark' },
  tool: { icon: Wrench, title: 'Инструмент', tone: 'text-ink' },
  skill: { icon: BookOpen, title: 'Навык', tone: 'text-primary-dark' },
  check: { icon: ShieldCheck, title: 'Проверка перед отправкой', tone: 'text-success' },
  message: { icon: Send, title: 'Сообщение', tone: 'text-primary-dark' },
  form: { icon: ListChecks, title: 'Форма', tone: 'text-primary-dark' },
  log: { icon: Info, title: 'Запись', tone: 'text-muted' },
}

function headOf(step: Step): string {
  if (step.kind === 'tool') return `${step.name}(${argsText(step.input)})`
  if (step.kind === 'model') return step.name
  return step.name ? `${stepLook[step.kind].title}: ${step.name}` : stepLook[step.kind].title
}

function LogPart({ title, text, danger }: { title: string; text: string; danger?: boolean }) {
  if (!text.trim()) return null
  return (
    <div>
      <div className={`mb-1 text-xs font-medium ${danger ? 'text-danger' : 'text-muted'}`}>{title}</div>
      <pre className={`log ${danger ? 'text-danger' : ''}`}>{pretty(text)}</pre>
    </div>
  )
}

function StepLine({ step }: { step: Step }) {
  const [open, setOpen] = useState(false)
  const look = stepLook[step.kind] ?? stepLook.log
  const Icon = look.icon
  const glimpse = firstLine(step.error || step.output || step.thinking)
  return (
    <li data-testid="step">
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className="flex w-full items-start gap-2 rounded-xl px-2 py-1.5 text-left transition-colors hover:bg-slate-100"
      >
        <Icon size={15} className={`mt-0.5 shrink-0 ${step.error ? 'text-danger' : look.tone}`} />
        <span className="min-w-0 flex-1">
          <span className="block truncate font-mono text-xs text-ink">{headOf(step)}</span>
          {glimpse && !open && <span className={`block truncate text-xs ${step.error ? 'text-danger' : 'text-muted'}`}>{glimpse}</span>}
        </span>
        <span className="shrink-0 text-right text-[11px] leading-4 text-muted">
          {step.duration_ms > 0 && <span className="block">{took(step.duration_ms)}</span>}
          {step.prompt_tokens > 0 && <span className="block">{tokensText(step)}</span>}
        </span>
        <ChevronRight size={14} className={`mt-0.5 shrink-0 text-muted transition-transform ${open ? 'rotate-90' : ''}`} />
      </button>
      {open && (
        <div className="space-y-2 py-1.5 pl-8 pr-2">
          <div className="text-xs text-muted">
            {look.title} · {clock(step.started_at)}
            {step.prompt_tokens > 0 && ` · токены ${tokensText(step)}`}
            {step.cached_tokens > 0 && `, из кэша ${step.cached_tokens}`}
            {step.cost_usd > 0 && ` · ${cost(step.cost_usd)}`}
          </div>
          <LogPart title="Вход" text={step.input} />
          <LogPart title="Размышления" text={step.thinking} />
          <LogPart title="Ответ" text={step.output} />
          <LogPart title="Ошибка" text={step.error} danger />
        </div>
      )}
    </li>
  )
}

function useNow(active: boolean): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!active) return
    const timer = window.setInterval(() => setNow(Date.now()), 500)
    return () => window.clearInterval(timer)
  }, [active])
  return now
}

function StatusIcon({ status }: { status: Run['status'] }) {
  if (status === 'running') return <LoaderCircle size={16} className="shrink-0 animate-spin text-primary" aria-label="идёт" />
  if (status === 'failed') return <AlertCircle size={16} className="shrink-0 text-danger" aria-label="ошибка" />
  if (status === 'skipped') return <MinusCircle size={16} className="shrink-0 text-muted" aria-label="ничего не сделано" />
  return <CheckCircle2 size={16} className="shrink-0 text-success" aria-label="готово" />
}

export default function RunCard({ run, detailed, background }: { run: Run; detailed: boolean; background: boolean }) {
  const running = run.status === 'running'
  const now = useNow(running)
  const [choice, setChoice] = useState<boolean | null>(null)
  const open = choice ?? (detailed || running)
  const spent = (run.finished_at ? Date.parse(run.finished_at) : now) - Date.parse(run.started_at)
  const steps = run.steps ?? []
  const facts = [
    took(Math.max(0, spent)),
    run.model_calls > 0 && `модель ×${run.model_calls}`,
    run.tool_calls > 0 && `инструменты ×${run.tool_calls}`,
    run.prompt_tokens > 0 && tokensText(run),
    run.cost_usd > 0 && cost(run.cost_usd),
  ].filter(Boolean)
  return (
    <section data-testid="run" className={background ? 'card p-1.5' : 'border-l-2 border-slate-200 pl-1.5'}>
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setChoice(!open)}
        className="flex w-full items-center gap-2 rounded-xl px-2 py-1.5 text-left transition-colors hover:bg-slate-100"
      >
        <StatusIcon status={run.status} />
        <span className="min-w-0 flex-1">
          <span className={`block truncate text-sm ${background ? 'font-medium text-ink' : 'text-muted'}`}>{background ? run.title : 'Ход работы'}</span>
          <span className="block text-xs text-muted">
            {background && `${clock(run.started_at)} · `}
            {facts.join(' · ')}
          </span>
        </span>
        <ChevronRight size={16} className={`shrink-0 text-muted transition-transform ${open ? 'rotate-90' : ''}`} />
      </button>
      {open && steps.length > 0 && (
        <ul className="pb-1">
          {steps.map((step) => (
            <StepLine key={step.id} step={step} />
          ))}
        </ul>
      )}
      {background && run.result && <p className="whitespace-pre-wrap break-words px-2 pb-1.5 pl-8 text-sm text-ink">{run.result}</p>}
    </section>
  )
}
