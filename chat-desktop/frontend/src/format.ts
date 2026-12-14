import type { Tokens } from './types'

const decimal = (v: number, digits: number) => v.toLocaleString('ru-RU', { minimumFractionDigits: digits, maximumFractionDigits: digits })

export function count(n: number): string {
  if (n < 1000) return String(n)
  if (n < 1_000_000) return `${decimal(n / 1000, n < 10_000 ? 1 : 0)} тыс.`
  return `${decimal(n / 1_000_000, 2)} млн`
}

export function cost(usd: number): string {
  if (usd === 0) return '$0'
  return `$${decimal(usd, usd < 0.01 ? 4 : usd < 1 ? 3 : 2)}`
}

export function took(ms: number): string {
  if (ms < 1000) return `${Math.max(1, Math.round(ms))} мс`
  if (ms < 60_000) return `${decimal(ms / 1000, 1)} с`
  return `${Math.floor(ms / 60_000)} мин ${Math.round((ms % 60_000) / 1000)} с`
}

export const tokensText = (t: Tokens) => `${count(t.prompt_tokens)} → ${count(t.completion_tokens)}`

const clockFormat = new Intl.DateTimeFormat('ru-RU', { hour: '2-digit', minute: '2-digit' })
const dateFormat = new Intl.DateTimeFormat('ru-RU', { day: '2-digit', month: '2-digit' })
const dayFormat = new Intl.DateTimeFormat('ru-RU', { weekday: 'long', day: 'numeric', month: 'long' })

export const clock = (iso: string) => clockFormat.format(new Date(iso))

export const dayKey = (iso: string) => new Date(iso).toDateString()

export function dayTitle(iso: string): string {
  const day = new Date(iso)
  const today = new Date()
  const yesterday = new Date(today)
  yesterday.setDate(today.getDate() - 1)
  if (day.toDateString() === today.toDateString()) return 'Сегодня'
  if (day.toDateString() === yesterday.toDateString()) return 'Вчера'
  return dayFormat.format(day)
}

export function moment(iso: string | null): string {
  if (!iso) return ''
  return dayKey(iso) === new Date().toDateString() ? clock(iso) : dateFormat.format(new Date(iso))
}

export function pretty(text: string): string {
  const trimmed = text.trim()
  if (!/^[[{]/.test(trimmed)) return text
  try {
    return JSON.stringify(JSON.parse(trimmed), null, 2)
  } catch {
    return text
  }
}

function short(value: unknown): string {
  if (Array.isArray(value)) return `[${value.length}]`
  if (value && typeof value === 'object') return '{…}'
  if (typeof value === 'string') return `«${value.length > 48 ? `${value.slice(0, 47)}…` : value}»`
  return String(value)
}

export function argsText(input: string): string {
  try {
    const args = JSON.parse(input || '{}') as Record<string, unknown>
    return Object.entries(args)
      .map(([key, value]) => `${key}: ${short(value)}`)
      .join(', ')
  } catch {
    return input
  }
}

export function firstLine(text: string): string {
  const line =
    text
      .split('\n')
      .find((l) => l.trim() !== '')
      ?.trim() ?? ''
  return line.length > 180 ? `${line.slice(0, 179)}…` : line
}
