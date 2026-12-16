import { grouped, ruDates } from '../format'
import type { LabelledValue } from '../types'
import { hasCyrillic } from './names'

const fieldLabels: Record<string, string> = {
  date: 'Дата',
  day: 'День',
  from: 'С',
  to: 'По',
  text: 'Текст',
  title: 'Название',
  name: 'Название',
  query: 'Запрос',
  status: 'Статус',
  done: 'Выполнено',
  minutes: 'Минуты',
  duration: 'Длительность',
  kind: 'Вид',
  limit: 'Сколько',
  weight: 'Вес',
  calories: 'Калории',
  meal: 'Приём пищи',
  dish: 'Блюдо',
  grams: 'Граммы',
  reps: 'Повторы',
  sets: 'Подходы',
  exercise: 'Упражнение',
  note: 'Заметка',
  reason: 'Причина',
  count: 'Количество',
  total: 'Всего',
  tasks: 'Задачи',
  sessions: 'Сессии',
  items: 'Записи',
  events: 'События',
  messages: 'Сообщения',
  goal: 'Цель',
  value: 'Значение',
  topic: 'Тема',
  project: 'Проект',
  time: 'Время',
  start: 'Начало',
  end: 'Конец',
}

const identifier = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

const isIdentifierKey = (key: string) => key === 'id' || key.endsWith('_id') || key.endsWith('Id')

function readableValue(value: unknown): string | null {
  if (typeof value === 'boolean') return value ? 'да' : 'нет'
  if (typeof value === 'number') return grouped(value)
  if (typeof value === 'string') {
    const text = value.trim()
    if (!text || identifier.test(text)) return null
    return ruDates(text.length > 160 ? `${text.slice(0, 159)}…` : text)
  }
  if (Array.isArray(value)) {
    if (value.length === 0) return 'нет'
    const words = value.filter((v): v is string => typeof v === 'string' && !identifier.test(v))
    if (words.length === value.length && value.length <= 3) return words.map((w) => ruDates(w)).join(', ')
    return `${value.length} шт.`
  }
  return null
}

export function labelled(raw: string | undefined): LabelledValue[] {
  if (!raw) return []
  let parsed: unknown
  try {
    parsed = JSON.parse(raw)
  } catch {
    return []
  }
  if (Array.isArray(parsed)) return [{ label: 'Найдено', value: String(parsed.length) }]
  if (!parsed || typeof parsed !== 'object') return []
  const lines: LabelledValue[] = []
  for (const [key, value] of Object.entries(parsed as Record<string, unknown>)) {
    const label = fieldLabels[key]
    if (!label || isIdentifierKey(key)) continue
    const text = readableValue(value)
    if (text !== null) lines.push({ label, value: text })
  }
  return lines
}

export function argument(raw: string | undefined, key: string): string | undefined {
  if (!raw) return undefined
  try {
    const value = (JSON.parse(raw) as Record<string, unknown>)[key]
    return typeof value === 'string' && value ? value : undefined
  } catch {
    return undefined
  }
}

export function errorText(raw: string | undefined): string {
  const text = (raw ?? '').trim()
  if (!text) return ''
  if (hasCyrillic(text)) {
    const line = text.split('\n')[0].trim()
    const short = line.length > 160 ? `${line.slice(0, 159)}…` : line
    return short.charAt(0).toUpperCase() + short.slice(1)
  }
  if (/429|rate|limit/i.test(text)) return 'Модель отвечает слишком часто'
  if (/timeout|deadline|timed out/i.test(text)) return 'Не дождался ответа'
  if (/\b5\d\d\b/.test(text)) return 'Сервис вернул ошибку'
  return 'Не вышло: ошибка сервиса'
}

export function countOf(raw: string | undefined): number | null {
  if (!raw) return null
  try {
    const parsed = JSON.parse(raw) as unknown
    if (Array.isArray(parsed)) return parsed.length
    if (parsed && typeof parsed === 'object') {
      const lists = Object.values(parsed as Record<string, unknown>).filter(Array.isArray)
      if (lists.length === 1) return (lists[0] as unknown[]).length
    }
  } catch {
    return null
  }
  return null
}
