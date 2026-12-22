import { TriangleAlert } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { clock, cost, modelName, pretty, took, tokensLine } from '../format'
import { stepRow, stepTitle } from '../model/steps'
import { errorText, labelled } from '../model/readable'
import { hasCyrillic } from '../model/names'
import type { LabelledValue, Run, Step } from '../types'
import Chip from '../ui/Chip'
import Mark from '../ui/Mark'
import RichText from '../ui/RichText'

export function Facts({ lines }: { lines: LabelledValue[] }) {
  if (lines.length === 0) return null
  return (
    <dl className="space-y-1">
      {lines.map((line, i) => (
        <div key={i} className="grid grid-cols-[112px_minmax(0,1fr)] gap-x-3 text-sub md:grid-cols-[120px_minmax(0,1fr)]">
          <dt className="text-muted">{line.label}</dt>
          <dd className="min-w-0 whitespace-pre-line break-words">{line.value}</dd>
        </div>
      ))}
    </dl>
  )
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="space-y-2 rounded-pop border border-line bg-surface p-4">
      <h3 className="text-sub font-semibold">{title}</h3>
      {children}
    </section>
  )
}

function Raw({ step }: { step: Step }) {
  const blocks: [string, string | undefined][] = [
    ['Запрос', step.input],
    ['Ответ', step.output],
    ['Ошибка', step.raw_error || step.error],
  ]
  return (
    <div className="space-y-3">
      {blocks
        .filter(([, text]) => text?.trim())
        .map(([title, text]) => (
          <div key={title}>
            <div className="mb-1 text-cap text-muted">{title}</div>
            <pre className="max-h-80 overflow-auto whitespace-pre-wrap break-words rounded-ctl bg-fill p-3 font-mono text-mono">{pretty(text ?? '')}</pre>
          </div>
        ))}
      {step.truncated && <p className="text-cap text-muted">Текст обрезан при записи.</p>}
    </div>
  )
}

function factsOf(step: Step): LabelledValue[] {
  const lines: LabelledValue[] = [{ label: 'Время', value: clock(step.started_at) }]
  if (step.duration_ms > 0) lines.push({ label: 'Длительность', value: took(step.duration_ms) })
  const model = modelName(step.model || (step.kind === 'model' ? step.name : ''))
  if (model) lines.push({ label: 'Модель', value: model })
  if ((step.attempts ?? 1) > 1) lines.push({ label: 'Запросов', value: String(step.attempts) })
  if (step.prompt_tokens > 0 || step.completion_tokens > 0) lines.push({ label: 'Токены', value: tokensLine(step) })
  if (step.cost_usd > 0) lines.push({ label: 'Стоимость', value: cost(step.cost_usd) })
  return lines
}

function answerText(step: Step): string {
  const output = (step.output ?? '').replace(/(^|\n)→ .*$/, '').trim()
  return step.kind === 'model' && hasCyrillic(output) ? output : ''
}

export default function StepDetails({ step, run }: { step: Step; run: Run }) {
  const [shown, setShown] = useState<'thinking' | 'raw' | null>(null)
  const row = stepRow(step)
  const request = step.request?.length ? step.request : labelled(step.input)
  const response = step.response?.length ? step.response : labelled(step.output)
  const answer = answerText(step)
  const hasRaw = [step.input, step.output, step.raw_error, step.error].some((text) => text?.trim())
  const toggle = (what: 'thinking' | 'raw') => setShown(shown === what ? null : what)
  return (
    <div data-testid="step-details" className="space-y-3 p-3">
      <div className="flex items-start gap-3 px-1 pb-1 pt-2">
        <Mark mark={row.mark} />
        <div className="min-w-0 flex-1">
          <h2 className="break-words text-body font-semibold">{stepTitle(step)}</h2>
          {row.summary && <p className="text-sub text-muted">{row.summary}</p>}
          <p className="text-cap text-muted">{run.title}</p>
        </div>
      </div>
      {step.error?.trim() && (
        <div className="flex items-start gap-3 rounded-pop border border-danger/30 bg-danger/10 p-4">
          <TriangleAlert size={20} className="mt-0.5 shrink-0 text-danger" aria-hidden />
          <p className="min-w-0 break-words text-sub text-ink">{errorText(step.error)}</p>
        </div>
      )}
      <Section title="Сведения">
        <Facts lines={factsOf(step)} />
      </Section>
      {request.length > 0 && (
        <Section title="Запрос">
          <Facts lines={request} />
        </Section>
      )}
      {(response.length > 0 || answer) && (
        <Section title="Ответ">
          <Facts lines={response} />
          {answer && <RichText text={answer} lines={10} className="text-sub" />}
        </Section>
      )}
      <div className="flex flex-wrap gap-2">
        {step.thinking?.trim() && (
          <Chip tone="outline" selected={shown === 'thinking'} aria-pressed={shown === 'thinking'} onClick={() => toggle('thinking')}>
            Размышления
          </Chip>
        )}
        {hasRaw && (
          <Chip tone="outline" selected={shown === 'raw'} aria-pressed={shown === 'raw'} onClick={() => toggle('raw')}>
            Как есть
          </Chip>
        )}
      </div>
      {shown === 'thinking' && (
        <section className="rounded-pop border border-line bg-surface p-4">
          <pre lang="en" className="max-h-96 overflow-auto whitespace-pre-wrap break-words text-sub">{step.thinking}</pre>
        </section>
      )}
      {shown === 'raw' && (
        <section className="rounded-pop border border-line bg-surface p-4">
          <Raw step={step} />
        </section>
      )}
    </div>
  )
}
