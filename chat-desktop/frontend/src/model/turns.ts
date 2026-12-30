import { clock, cost, ruDates, stepsWord, took, tokensTotal, tokensWord } from '../format'
import type { Run } from '../types'
import { kindTitle } from './names'
import { stepRow, type StepRow } from './steps'
import { plainText } from './text'

export type Density = 'short' | 'normal' | 'full'

export interface TurnView {
  runId: string
  status: Run['status']
  headline: string
  time: string
  detail: string
  rows: StepRow[]
  footer: string
  hasRows: boolean
}

export const spent = (run: Run, now: number) => Math.max(0, (run.finished_at ? Date.parse(run.finished_at) : now) - Date.parse(run.started_at))

const wholeSeconds = (ms: number) => {
  const seconds = Math.floor(ms / 1000)
  return seconds < 60 ? `${seconds} с` : took(seconds * 1000)
}

const clauseEnd = /[:.!?](?:\s|$)|\n/

const firstClause = (text: string) => text.split(clauseEnd)[0].trim()

const capitalized = (text: string) => text.charAt(0).toUpperCase() + text.slice(1)

function doingLine(rows: StepRow[]): string {
  return rows.length > 0 ? rows[rows.length - 1].title : 'Читаю сообщение'
}

function failure(run: Run, rows: StepRow[]): { headline: string; detail: string } {
  const result = plainText(run.result ?? '')
  const bad = rows.find((r) => r.failed)
  const detail = result || (bad ? bad.summary || bad.title : '')
  const headline = firstClause(detail)
  return { headline: headline || 'Не получилось ответить', detail: capitalized(detail.slice(headline.length).replace(/^[:.!?\s]+/, '')) }
}

function doneLine(rows: StepRow[], elapsed: number): string {
  const bad = rows.filter((r) => r.failed).length
  const steps = bad > 0 ? `${rows.length - bad} из ${rows.length} шагов` : stepsWord(rows.length)
  return `${steps} · ${took(elapsed)}`
}

function lineOf(run: Run, rows: StepRow[], elapsed: number): { headline: string; time?: string; detail?: string } {
  if (run.status === 'running') return { headline: doingLine(rows), time: wholeSeconds(elapsed) }
  if (run.status === 'failed') return { ...failure(run, rows), time: clock(run.finished_at ?? run.started_at) }
  const result = plainText(run.result ?? '')
  if (run.status === 'skipped' && result) return { headline: result }
  return { headline: rows.length === 0 ? '' : doneLine(rows, elapsed) }
}

export function turnView(run: Run, now: number): TurnView {
  const rows = (run.steps ?? []).map(stepRow)
  const elapsed = spent(run, now)
  const { headline, time = '', detail = '' } = lineOf(run, rows, elapsed)
  const footer = [
    stepsWord(rows.length),
    tokensTotal(run) > 0 ? tokensWord(tokensTotal(run)) : '',
    run.cost_usd > 0 ? cost(run.cost_usd) : '',
    took(elapsed),
  ]
    .filter(Boolean)
    .join(' · ')
  return { runId: run.id, status: run.status, headline, time, detail, rows, footer, hasRows: rows.length > 0 }
}

export function visibleRows(turn: TurnView, density: Density, expanded: boolean, answered: boolean): StepRow[] {
  if (expanded || density === 'full') return turn.rows
  if (density === 'short' || answered || turn.status === 'running') return []
  return turn.rows.filter((r) => r.sideEffect && !r.failed)
}

export function runTitle(run: Run): string {
  const title = run.title?.trim() ?? ''
  const kind = kindTitle(run.kind)
  if (/[а-яё]/i.test(title)) return ruDates(title)
  const date = /(\d{4}-\d{2}-\d{2})/.exec(`${run.kind} ${title}`)?.[1]
  const base = kind ?? 'Работа бота'
  return date ? `${base} ${ruDates(date)}` : base
}
