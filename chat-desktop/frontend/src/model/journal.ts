import { clock, clockSpan, dayKey, dayTitle, plural, stepsWord, withUnit } from '../format'
import type { Run, RunStatus } from '../types'
import { plainText } from './text'
import { runTitle } from './turns'

export type JournalFilter = 'all' | 'done' | 'skipped' | 'failed'

export const filterTitles: Record<JournalFilter, string> = {
  all: 'Всё',
  done: 'Сделано',
  skipped: 'Решил не писать',
  failed: 'Ошибки',
}

export interface JournalEntry {
  id: string
  run: Run
  time: string
  title: string
  result: string
  status: RunStatus
  word: string
  repeats: number
  repeatsText: string
  stepsText: string
}

export interface JournalDay {
  key: string
  title: string
  entries: JournalEntry[]
}

export function statusWord(run: Pick<Run, 'status' | 'kind' | 'thread'>): string {
  if (run.status === 'running') return 'Идёт'
  if (run.status === 'failed') return 'Ошибка'
  if (run.status === 'skipped') {
    if (run.kind === 'self_review') return 'Замечаний нет'
    return run.thread === 'data' ? 'Пропущено' : 'Решил не писать'
  }
  return 'Сделано'
}

function repeatsLabel(kind: string, count: number): string {
  if (count < 2) return ''
  if (kind === 'self_review') return withUnit(count, ['проверка', 'проверки', 'проверок'])
  return `${count} ${plural(count, ['раз', 'раза', 'раз'])}`
}

const resultOf = (run: Run): string => {
  const headline = run.data?.headline?.trim()
  return headline ? headline : plainText(run.result ?? '').replace(/\n/g, ' ')
}

const sameDecision = (a: Run, b: Run) =>
  a.thread === b.thread && a.kind === b.kind && a.status === b.status && a.status !== 'running' && runTitle(a) === runTitle(b) && resultOf(a) === resultOf(b) && !a.data && !b.data

const endOf = (run: Run) => run.last_at ?? run.started_at

function entryOf(run: Run, group: Run[]): JournalEntry {
  const last = group[group.length - 1]
  const repeats = group.reduce((sum, r) => sum + Math.max(1, r.repeats ?? 1), 0)
  const stepCount = run.steps?.length ?? 0
  return {
    id: run.id,
    run,
    time: repeats > 1 ? clockSpan(run.started_at, endOf(last)) : clock(run.started_at),
    title: runTitle(run),
    result: resultOf(run),
    status: run.status,
    word: statusWord(run),
    repeats,
    repeatsText: repeatsLabel(run.kind, repeats),
    stepsText: stepCount > 0 ? stepsWord(stepCount) : '',
  }
}

function mergeRepeats(runs: Run[]): JournalEntry[] {
  const entries: JournalEntry[] = []
  let group: Run[] = []
  const close = () => {
    if (group.length > 0) entries.push(entryOf(group[0], group))
    group = []
  }
  for (const run of runs) {
    if (group.length > 0 && !sameDecision(group[0], run)) close()
    group.push(run)
  }
  close()
  return entries
}

export function matchesFilter(status: RunStatus, filter: JournalFilter): boolean {
  if (filter === 'all') return true
  return status === filter
}

export function journalDays(runs: Run[], filter: JournalFilter, now = new Date()): JournalDay[] {
  const sorted = [...runs].sort((a, b) => Date.parse(a.started_at) - Date.parse(b.started_at))
  const days: JournalDay[] = []
  let key = ''
  let chunk: Run[] = []
  const close = () => {
    const entries = mergeRepeats(chunk).filter((e) => matchesFilter(e.status, filter))
    if (entries.length > 0) days.push({ key, title: dayTitle(chunk[0].started_at, now), entries })
    chunk = []
  }
  for (const run of sorted) {
    if (chunk.length > 0 && dayKey(run.started_at) !== key) close()
    key = dayKey(run.started_at)
    chunk.push(run)
  }
  if (chunk.length > 0) close()
  return days
}

export function countEntries(runs: Run[]): Record<JournalFilter, number> {
  const counts = {} as Record<JournalFilter, number>
  for (const filter of Object.keys(filterTitles) as JournalFilter[]) {
    counts[filter] = journalDays(runs, filter).reduce((sum, day) => sum + day.entries.length, 0)
  }
  return counts
}
