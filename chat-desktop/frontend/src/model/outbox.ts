import { keepStored, readStored } from '../store'
import type { Message } from '../types'

export interface Outgoing {
  id: string
  text: string
  attachments: string[]
  replyTo: string | null
  at: string
  sentAt: string | null
  failed: boolean
  skip: string[]
}

const outboxKey = 'chat_outbox'
const serverDrift = 30_000
const deviceDrift = 120_000
const acceptedKept = 10 * 60_000

const ownIds = (messages: Message[]) => messages.filter((m) => m.role === 'user').map((m) => m.id)

export function outgoing(text: string, attachments: string[], replyTo: string | null, held: Message[], now = new Date()): Outgoing {
  const at = now.toISOString()
  const id = `waiting-${at}-${Math.random().toString(36).slice(2, 8)}`
  return { id, text, attachments, replyTo, at, sentAt: null, failed: false, skip: ownIds(held) }
}

export function again(copy: Outgoing, held: Message[], now = new Date()): Outgoing {
  return { ...copy, at: now.toISOString(), sentAt: null, failed: false, skip: [...new Set([...copy.skip, ...ownIds(held)])] }
}

export const asMessage = (copy: Outgoing): Message => ({
  id: copy.id,
  role: 'user',
  content: copy.text,
  origin: 'dialog',
  run_id: null,
  attachments: copy.attachments,
  reply_to_id: copy.replyTo,
  created_at: copy.at,
})

function echoes(message: Message, copy: Outgoing): boolean {
  if (message.role !== 'user' || message.origin !== 'dialog' || copy.skip.includes(message.id)) return false
  if ((message.content ?? '') !== copy.text || (message.attachments ?? []).join() !== copy.attachments.join()) return false
  if (message.reply_to_id && message.reply_to_id !== copy.replyTo) return false
  const earliest = copy.sentAt ? Date.parse(copy.sentAt) - serverDrift : Date.parse(copy.at) - deviceDrift
  return Date.parse(message.created_at) >= earliest
}

const doubt = (copy: Outgoing) => (copy.sentAt ? 0 : copy.failed ? 2 : 1)

export function settle(copies: Outgoing[], messages: Message[]): Outgoing[] {
  if (copies.length === 0) return copies
  const ordered = [...messages].sort((a, b) => Date.parse(a.created_at) - Date.parse(b.created_at))
  const taken = new Set<string>()
  const arrived = new Set<string>()
  for (const copy of [...copies].sort((a, b) => doubt(a) - doubt(b))) {
    const twin = ordered.find((m) => !taken.has(m.id) && echoes(m, copy))
    if (!twin) continue
    taken.add(twin.id)
    arrived.add(copy.id)
  }
  if (arrived.size === 0) return copies
  return copies.filter((c) => !arrived.has(c.id)).map((c) => ({ ...c, skip: [...c.skip, ...taken] }))
}

export const revive = (copies: Outgoing[], now = Date.now()): Outgoing[] =>
  copies.filter((c) => !c.sentAt || now - Date.parse(c.sentAt) < acceptedKept).map((c) => (c.sentAt ? c : { ...c, failed: true }))

export const readOutbox = () => revive(readStored<Outgoing[]>(outboxKey, []))

export const keepOutbox = (copies: Outgoing[]) => keepStored(outboxKey, copies.length > 0 ? copies : null)
