import { cost, ruDates, stepsWord, took, tokensTotal, tokensWord } from '../format'
import type { Run } from '../types'
import { kindTitle } from './names'
import { stepRow, type StepRow } from './steps'
import { plainText } from './text'

export type Density = 'short' | 'normal' | 'full'

export interface TurnView {
  runId: string
  status: Run['status']
  headline: string
  rows: StepRow[]
  footer: string
  hasRows: boolean
}

const lowerFirst = (text: string) => (text ? text.charAt(0).toLowerCase() + text.slice(1) : text)

export const spent = (run: Run, now: number) => Math.max(0, (run.finished_at ? Date.parse(run.finished_at) : now) - Date.parse(run.started_at))

const wholeSeconds = (ms: number) => {
  const seconds = Math.floor(ms / 1000)
  return seconds < 60 ? `${seconds} с` : took(seconds * 1000)
}

function runningLine(rows: StepRow[], elapsed: number): string {
  const doing = rows.length > 0 ? rows[rows.length - 1].title : 'Читаю сообщение'
  return `Работаю · ${doing} · ${wholeSeconds(elapsed)}`
}

function failedLine(rows: StepRow[], elapsed: number): string {
  const bad = rows.find((r) => r.failed)
  const reason = bad ? lowerFirst(bad.summary.split(' · ')[0] || bad.title) : 'не завершено'
  if (rows.length === 0 || !bad) return `Ошибка · ${reason} · ${took(elapsed)}`
  return `${rows.length - rows.filter((r) => r.failed).length} из ${rows.length} шагов · ${reason} · ${took(elapsed)}`
}

function doneLine(rows: StepRow[], elapsed: number): string {
  const bad = rows.filter((r) => r.failed).length
  const steps = bad > 0 ? `${rows.length - bad} из ${rows.length} шагов` : stepsWord(rows.length)
  return `Выполнено ${steps} · ${took(elapsed)}`
}

function endedLine(run: Run, rows: StepRow[], elapsed: number): string {
  const result = plainText(run.result ?? '')
  if (run.status === 'failed') return result || failedLine(rows, elapsed)
  if (run.status === 'skipped' && result) return result
  return rows.length === 0 ? '' : doneLine(rows, elapsed)
}

export function turnView(run: Run, now: number): TurnView {
  const rows = (run.steps ?? []).map(stepRow)
  const elapsed = spent(run, now)
  const headline = run.status === 'running' ? runningLine(rows, elapsed) : endedLine(run, rows, elapsed)
  const footer = [
    stepsWord(rows.length),
    tokensTotal(run) > 0 ? tokensWord(tokensTotal(run)) : '',
    run.cost_usd > 0 ? cost(run.cost_usd) : '',
    took(elapsed),
  ]
    .filter(Boolean)
    .join(' · ')
  return { runId: run.id, status: run.status, headline, rows, footer, hasRows: rows.length > 0 }
}

export function visibleRows(turn: TurnView, density: Density, expanded: boolean): StepRow[] {
  if (expanded || density === 'full') return turn.rows
  if (density === 'normal') return turn.rows.filter((r) => r.failed || r.sideEffect)
  return turn.rows.filter((r) => r.failed)
}

export function runTitle(run: Run): string {
  const title = run.title?.trim() ?? ''
  const kind = kindTitle(run.kind)
  if (/[а-яё]/i.test(title)) return ruDates(title)
  const date = /(\d{4}-\d{2}-\d{2})/.exec(`${run.kind} ${title}`)?.[1]
  const base = kind ?? 'Работа бота'
  return date ? `${base} ${ruDates(date)}` : base
}
