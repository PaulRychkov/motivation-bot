import { moment, ruDates } from '../format'
import type { Thread } from '../types'
import { statusWord } from './journal'
import { kindTitle } from './names'
import { plainText } from './text'

export interface ThreadRow {
  id: string
  title: string
  line: string
  time: string
  unread: boolean
  running: boolean
  writable: boolean
}

function lastLine(thread: Thread): string {
  const title = (thread.last_title ?? '').trim()
  if (!title) return thread.about
  const shown = /[а-яё]/i.test(title) ? ruDates(plainText(title).replace(/\n/g, ' ')) : (kindTitle(title) ?? '')
  const status = thread.last_status
  const word = status && status !== 'done' ? statusWord({ status, kind: '', thread: thread.id }) : ''
  return [shown, word.toLowerCase()].filter(Boolean).join(' · ') || thread.about
}

export function threadRow(thread: Thread, unread: boolean, now = new Date()): ThreadRow {
  return {
    id: thread.id,
    title: thread.title,
    line: lastLine(thread),
    time: moment(thread.last_at, now),
    unread,
    running: Boolean(thread.running),
    writable: thread.writable,
  }
}

export function isFresh(thread: Thread, seen: Record<string, string>): boolean {
  if (!thread.last_at) return false
  return Date.parse(thread.last_at) > Date.parse(seen[thread.id] ?? '1970-01-01')
}
