import { firstSentence, plural, ruDates, took } from '../format'
import type { Step, StepKind } from '../types'
import { checkTitles, hasCyrillic, isChangingTool, skillTitles, toolTitle } from './names'
import { argument, countOf, errorText } from './readable'

export type Mark = 'running' | 'done' | 'skipped' | 'failed'

export interface StepRow {
  id: string
  runId: string
  kind: StepKind
  mark: Mark
  title: string
  summary: string
  took: string
  sideEffect: boolean
  failed: boolean
  retries: number
  hasDetails: boolean
}

const isoDate = /^\d{4}-\d{2}-\d{2}$/

function dateWords(step: Step): string | undefined {
  const given = argument(step.input, 'date') ?? argument(step.input, 'day')
  return given && isoDate.test(given) ? ruDates(given) : undefined
}

function modelTitle(step: Step): string {
  return /(^|\n)→ /.test(step.output ?? '') ? 'Решаю, что сделать' : 'Пишу ответ'
}

function skillTitle(step: Step): string {
  const known = skillTitles[step.name] ?? (hasCyrillic(step.name) ? step.name : '')
  return known ? `Открыт навык «${known}»` : 'Открыт навык'
}

function logTitle(step: Step): string {
  if (step.name === 'Ошибка') return 'Сбой: ответ не получился'
  if (step.name === 'Запасной текст') return 'Текст собран кодом, не моделью'
  return hasCyrillic(step.name) ? step.name : 'Запись'
}

export function stepTitle(step: Step): string {
  const given = step.title?.trim()
  if (given) return ruDates(given)
  switch (step.kind) {
    case 'tool':
      return toolTitle(step.name, dateWords(step)) ?? 'Выполняю действие'
    case 'skill':
      return skillTitle(step)
    case 'model':
      return modelTitle(step)
    case 'check':
      return checkTitles[step.name] ?? 'Проверка перед отправкой'
    case 'message':
      return 'Отправил сообщение'
    case 'form':
      return 'Показал форму'
    default:
      return logTitle(step)
  }
}

function fallbackSummary(step: Step): string {
  const output = step.output ?? ''
  if (step.kind === 'tool') {
    const found = countOf(output)
    if (found === null) return ''
    return found === 0 ? 'ничего не нашёл' : `найдено: ${found}`
  }
  if (step.kind === 'skill') return /по словам/.test(output) ? 'подобран по словам сообщения' : ''
  if (step.kind === 'model' || step.kind === 'log') {
    const first = output.trim().startsWith('→') ? '' : firstSentence(output, 120)
    return hasCyrillic(first) ? first : ''
  }
  return ''
}

export function stepSummary(step: Step): string {
  const given = step.summary?.trim()
  if (given) return ruDates(firstSentence(given, 160))
  if (step.error?.trim()) return errorText(step.error)
  return fallbackSummary(step)
}

export const hasStepDetails = (step: Step) =>
  step.details ?? Boolean(step.input || step.output || step.thinking || step.error || step.request?.length || step.response?.length)

export const retriesText = (retries: number) => `запрос повторён ${retries} ${plural(retries, ['раз', 'раза', 'раз'])}`

export function stepRow(step: Step): StepRow {
  const failed = Boolean(step.error?.trim())
  const retries = Math.max(0, (step.attempts ?? 1) - 1)
  const summary = [stepSummary(step), retries > 0 ? retriesText(retries) : ''].filter(Boolean).join(' · ')
  return {
    id: step.id,
    runId: step.run_id,
    kind: step.kind,
    mark: failed ? 'failed' : 'done',
    title: stepTitle(step),
    summary,
    took: step.duration_ms > 0 ? took(step.duration_ms) : '',
    sideEffect: step.side_effect ?? (step.kind === 'tool' && isChangingTool(step.name)),
    failed,
    retries,
    hasDetails: hasStepDetails(step),
  }
}
