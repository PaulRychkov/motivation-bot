import { keepStored, readStored } from '../store'
import type { Feed } from '../timeline'
import type { Message, Thread } from '../types'

const dialogKey = 'chat_dialog'
const threadsKey = 'chat_threads'

export const cachedSize = 40

export function cachedFeeds(): Record<string, Feed> {
  const kept = readStored<Message[]>(dialogKey, [])
  if (kept.length === 0) return {}
  const messages = Object.fromEntries(kept.map((m) => [m.id, m]))
  return { dialog: { messages, runs: {}, since: null, more: false, stale: kept.map((m) => m.id) } }
}

export function keepDialog(feed: Feed): void {
  const last = Object.values(feed.messages)
    .sort((a, b) => Date.parse(a.created_at) - Date.parse(b.created_at))
    .slice(-cachedSize)
  keepStored(dialogKey, last)
}

export const cachedThreads = () => readStored<Thread[]>(threadsKey, [])

export function keepThreads(threads: Thread[]): void {
  if (threads.length > 0) keepStored(threadsKey, threads.map((t) => ({ ...t, running: false })))
}
