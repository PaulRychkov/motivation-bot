import type { Tokens } from './types'

const decimal = (v: number, digits: number) => v.toLocaleString('ru-RU', { minimumFractionDigits: digits, maximumFractionDigits: digits })

export const grouped = (n: number) => Math.round(n).toLocaleString('ru-RU')

export function plural(n: number, forms: [string, string, string]): string {
  const last = Math.abs(n) % 100
  const unit = last % 10
  if (last > 10 && last < 20) return forms[2]
  if (unit === 1) return forms[0]
  if (unit >= 2 && unit <= 4) return forms[1]
  return forms[2]
}

export const withUnit = (n: number, forms: [string, string, string]) => `${grouped(n)} ${plural(n, forms)}`

export const stepsWord = (n: number) => withUnit(n, ['шаг', 'шага', 'шагов'])
export const tokensWord = (n: number) => withUnit(n, ['токен', 'токена', 'токенов'])

export function took(ms: number): string {
  if (ms < 1000) return `${Math.max(1, Math.round(ms))} мс`
  if (ms < 10_000) {
    const tenths = Math.round(ms / 100)
    return tenths % 10 === 0 ? `${tenths / 10} с` : `${decimal(tenths / 10, 1)} с`
  }
  if (ms < 60_000) return `${Math.round(ms / 1000)} с`
  if (ms < 3_600_000) {
    const minutes = Math.floor(ms / 60_000)
    const seconds = Math.round((ms % 60_000) / 1000)
    return seconds === 0 ? `${minutes} мин` : `${minutes} мин ${seconds} с`
  }
  return minutesText(Math.round(ms / 60_000))
}

export function minutesText(minutes: number): string {
  const whole = Math.max(0, Math.round(minutes))
  const hours = Math.floor(whole / 60)
  const rest = whole % 60
  if (hours === 0) return `${rest} мин`
  return rest === 0 ? `${hours} ч` : `${hours} ч ${rest} мин`
}

export function cost(usd: number): string {
  if (!usd) return '$0'
  return `$${decimal(usd, usd < 0.01 ? 4 : usd < 1 ? 3 : 2)}`
}

export const tokensTotal = (t: Pick<Tokens, 'prompt_tokens' | 'completion_tokens'>) => (t.prompt_tokens || 0) + (t.completion_tokens || 0)

export function tokensLine(t: Tokens): string {
  const parts = [`вход ${grouped(t.prompt_tokens || 0)}`, `выход ${grouped(t.completion_tokens || 0)}`]
  if (t.cached_tokens > 0) parts.push(`из кэша ${grouped(t.cached_tokens)}`)
  if ((t.reasoning_tokens ?? 0) > 0) parts.push(`размышления ${grouped(t.reasoning_tokens ?? 0)}`)
  return parts.join(' · ')
}

const clockFormat = new Intl.DateTimeFormat('ru-RU', { hour: '2-digit', minute: '2-digit' })
const longDate = new Intl.DateTimeFormat('ru-RU', { day: 'numeric', month: 'long' })
const longDateYear = new Intl.DateTimeFormat('ru-RU', { day: 'numeric', month: 'long', year: 'numeric' })
const shortDate = new Intl.DateTimeFormat('ru-RU', { day: 'numeric', month: 'short' })

export const clock = (iso: string) => clockFormat.format(new Date(iso))

export const dayKey = (iso: string) => new Date(iso).toDateString()

export function dateWords(day: Date, now = new Date()): string {
  return (day.getFullYear() === now.getFullYear() ? longDate : longDateYear).format(day)
}

export function dayTitle(iso: string, now = new Date()): string {
  const day = new Date(iso)
  const yesterday = new Date(now)
  yesterday.setDate(now.getDate() - 1)
  if (day.toDateString() === now.toDateString()) return 'Сегодня'
  if (day.toDateString() === yesterday.toDateString()) return 'Вчера'
  return dateWords(day, now)
}

export function moment(iso: string | null | undefined, now = new Date()): string {
  if (!iso) return ''
  const day = new Date(iso)
  if (day.toDateString() === now.toDateString()) return clock(iso)
  const yesterday = new Date(now)
  yesterday.setDate(now.getDate() - 1)
  return day.toDateString() === yesterday.toDateString() ? 'вчера' : shortDate.format(day)
}

export function clockSpan(from: string, to: string | null | undefined): string {
  if (!to || clock(from) === clock(to)) return clock(from)
  return `${clock(from)}–${clock(to)}`
}

export function ruDates(text: string, now = new Date()): string {
  return text.replace(/\b(\d{4})-(\d{2})-(\d{2})\b/g, (whole, y: string, m: string, d: string) => {
    const day = new Date(Number(y), Number(m) - 1, Number(d))
    return Number.isNaN(day.getTime()) ? whole : dateWords(day, now)
  })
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

export function modelName(id: string | undefined): string {
  if (!id) return ''
  const last = id.split('/').pop() ?? id
  return last.replace(/:free$/, '')
}

export function firstSentence(text: string, limit = 140): string {
  const line =
    text
      .split('\n')
      .find((l) => l.trim() !== '')
      ?.trim() ?? ''
  return line.length > limit ? `${line.slice(0, limit - 1).trimEnd()}…` : line
}
