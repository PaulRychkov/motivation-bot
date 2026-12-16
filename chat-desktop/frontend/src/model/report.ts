import { grouped, minutesText, withUnit } from '../format'
import type { BlindLine, DayReport, EffortLine, FoodLine, Run } from '../types'

export type ClassKey = 'productive' | 'sport' | 'neutral' | 'away' | 'distraction' | 'unknown'

export const classTitles: Record<ClassKey, string> = {
  productive: 'Продуктивно',
  sport: 'Спорт',
  neutral: 'Нейтрально',
  away: 'Не за экраном',
  distraction: 'Отвлечения',
  unknown: 'Без данных',
}

export const classFill: Record<ClassKey, string> = {
  productive: 'bg-bright',
  sport: 'bg-light',
  neutral: 'bg-mist',
  away: 'bg-pressed',
  distraction: 'bg-danger',
  unknown: 'bg-line',
}

export const classRing: Record<ClassKey, string> = {
  productive: '',
  sport: '',
  neutral: '',
  away: 'ring-1 ring-inset ring-mist',
  distraction: '',
  unknown: 'ring-1 ring-inset ring-mist',
}

const classOrder = Object.keys(classTitles) as ClassKey[]

export interface ClassRow {
  key: ClassKey
  title: string
  duration: string
  percent: number
  minutes: number
}

export interface HourCell {
  label: string
  shown: boolean
  parts: { key: ClassKey; share: number }[]
}

export interface ActivityRow {
  name: string
  source: string
  duration: string
  key: ClassKey
}

export interface ProgressRow {
  title: string
  value: string
  ratio: number
  detail: string
}

export interface Verdict {
  key: 'good' | 'bad' | 'tomorrow'
  title: string
  lines: string[]
}

export interface BlindRow {
  what: string
  reason: string
  remedy: string
}

export interface Lead {
  label: string
  value: string
  unit: string
}

export interface ReportView {
  headline: string
  lead: Lead
  hasScore: boolean
  facts: string[]
  classes: ClassRow[]
  hours: HourCell[]
  activities: ActivityRow[]
  efforts: ProgressRow[]
  food: ProgressRow[]
  scoreParts: ProgressRow[]
  verdicts: Verdict[]
  blind: BlindRow[]
}

const known = (value: string | undefined): ClassKey => (value && Object.prototype.hasOwnProperty.call(classTitles, value) ? (value as ClassKey) : 'unknown')

const oneDecimal = (n: number) => n.toLocaleString('ru-RU', { minimumFractionDigits: 0, maximumFractionDigits: 1 })

const capital = (text: string) => (text ? text.charAt(0).toUpperCase() + text.slice(1) : text)

const wakeSources: Record<string, string> = {
  sleep: 'по данным сна',
  activity: 'по первой активности',
  plan: 'по плану',
}

const share = (done: number, goal: number) => (goal > 0 ? Math.min(1, Math.max(0, done / goal)) : 0)

const bullet = /^[-–—•*]\s+/

export const verdictLines = (text: string | undefined) =>
  (text ?? '')
    .split(/\r?\n/)
    .map((line) => line.trim().replace(bullet, ''))
    .filter((line) => line !== '')

function leadOf(report: DayReport): Lead {
  if (typeof report.score === 'number') return { label: 'Оценка дня', value: oneDecimal(report.score), unit: 'из 10' }
  const target = report.target_minutes ?? 0
  return {
    label: 'Полезное время, без оценки',
    value: minutesText(report.productive_minutes ?? 0),
    unit: target > 0 ? `из ${minutesText(target)}` : '',
  }
}

function factsOf(report: DayReport): string[] {
  const facts: string[] = []
  if (report.wake) {
    const source = report.wake_source ? wakeSources[report.wake_source] : ''
    facts.push(`Подъём в ${report.wake}${source ? ` ${source}` : ''}`)
  }
  if (report.work_from && report.work_to) facts.push(`Работа с ${report.work_from} до ${report.work_to}`)
  if (report.preliminary) facts.push('Отчёт предварительный')
  if (report.coverage_percent !== undefined) facts.push(`Данных за ${report.coverage_percent}% дня`)
  return facts
}

const effortRow = (e: EffortLine): ProgressRow => ({
  title: e.title,
  value: `${minutesText(e.done_minutes)} из ${minutesText(e.goal_minutes)}`,
  ratio: e.closed ? 1 : share(e.done_minutes, e.goal_minutes),
  detail: e.closed ? 'Закрыто' : '',
})

function foodRows(food: FoodLine | null | undefined): ProgressRow[] {
  if (!food) return []
  const meals = withUnit(food.meals, ['приём пищи', 'приёма пищи', 'приёмов пищи'])
  const kcalGoal = food.kcal_goal ?? 0
  const proteinGoal = food.protein_goal ?? 0
  return [
    { title: 'Калории', value: kcalGoal > 0 ? `${grouped(food.kcal)} из ${grouped(kcalGoal)} ккал` : `${grouped(food.kcal)} ккал`, ratio: share(food.kcal, kcalGoal), detail: meals },
    { title: 'Белок', value: proteinGoal > 0 ? `${grouped(food.protein)} из ${grouped(proteinGoal)} г` : `${grouped(food.protein)} г`, ratio: share(food.protein, proteinGoal), detail: '' },
  ]
}

const blindRow = (b: BlindLine): BlindRow => ({ what: capital(b.what), reason: b.reason ?? '', remedy: b.remedy ?? '' })

export function reportView(run: Run): ReportView | null {
  const report = run.data?.day_report
  if (!report) return null
  const classes = (report.classes ?? [])
    .map((c): ClassRow => ({ key: known(c.class), title: c.title ? capital(c.title) : classTitles[known(c.class)], duration: minutesText(c.minutes), percent: c.percent ?? 0, minutes: c.minutes }))
    .filter((c) => c.minutes > 0)
    .sort((a, b) => classOrder.indexOf(a.key) - classOrder.indexOf(b.key))
  const hours = (report.hours ?? []).map((h, index): HourCell => {
    const parts = (h.parts ?? []).map((p) => ({ key: known(p.class), share: Math.min(1, p.minutes / 60) }))
    return { label: h.from.slice(0, 2), shown: index % 3 === 0, parts }
  })
  const verdicts = (
    [
      { key: 'good', title: 'Хорошо', lines: verdictLines(run.data?.good) },
      { key: 'bad', title: 'Плохо', lines: verdictLines(run.data?.bad) },
      { key: 'tomorrow', title: 'Завтра', lines: verdictLines(run.data?.tomorrow) },
    ] as Verdict[]
  ).filter((v) => v.lines.length > 0)
  return {
    headline: run.data?.headline?.trim() ?? '',
    lead: leadOf(report),
    hasScore: typeof report.score === 'number',
    facts: factsOf(report),
    classes,
    hours,
    activities: (report.activities ?? []).filter((a) => a.minutes > 0).map((a) => ({ name: a.name, source: a.source ?? '', duration: minutesText(a.minutes), key: known(a.class) })),
    efforts: (report.efforts ?? []).map(effortRow),
    food: foodRows(report.food),
    scoreParts: (report.score_parts ?? []).map((p) => ({ title: p.title, value: `${oneDecimal(p.points)} из ${oneDecimal(p.max)}`, ratio: share(p.points, p.max), detail: p.detail ?? '' })),
    verdicts,
    blind: (report.blind ?? []).map(blindRow),
  }
}
