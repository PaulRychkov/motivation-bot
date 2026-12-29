import { pageSize } from './api'
import type { ChatEvent, FormCard, Message, Page, Run, Step } from './types'

export interface Feed {
  messages: Record<string, Message>
  runs: Record<string, Run>
  since: string | null
  more: boolean
  stale?: string[]
}

export type Item = { at: string; message: Message; run?: undefined } | { at: string; run: Run; message?: undefined }

export const emptyFeed: Feed = { messages: {}, runs: {}, since: null, more: false }

function withStep(steps: Step[] | undefined, step: Step): Step[] {
  return [...(steps ?? []).filter((s) => s.id !== step.id), step].sort((a, b) => a.seq - b.seq)
}

function mergeRun(old: Run | undefined, next: Run): Run {
  const steps = (next.steps?.length ?? 0) >= (old?.steps?.length ?? 0) ? next.steps : old?.steps
  return { ...next, steps: steps ?? [] }
}

function wholeFrom(page: Page): string | null {
  const edges: string[] = []
  if (page.messages.length >= pageSize) edges.push(page.messages[0].created_at)
  if (page.runs.length >= pageSize) edges.push(page.runs[0].started_at)
  return edges.length > 0 ? edges.reduce((a, b) => (Date.parse(a) > Date.parse(b) ? a : b)) : null
}

const without = <T>(held: Record<string, T>, ids: string[] = []) => Object.fromEntries(Object.entries(held).filter(([id]) => !ids.includes(id)))

export function addPage(feed: Feed, page: Page, older: boolean): Feed {
  const edge = wholeFrom(page)
  const inside = (at: string) => edge === null || Date.parse(at) >= Date.parse(edge)
  const messages = older ? { ...feed.messages } : without(feed.messages, feed.stale)
  const runs = { ...feed.runs }
  for (const m of page.messages) if (inside(m.created_at)) messages[m.id] = m
  for (const r of page.runs) if (inside(r.started_at)) runs[r.id] = mergeRun(runs[r.id], r)
  if (!older && feed.since) return { ...feed, messages, runs, stale: undefined }
  return { messages, runs, since: edge, more: edge !== null }
}

function formOf(feed: Feed, id: string | null | undefined): FormCard | null {
  if (!id) return null
  return Object.values(feed.messages).find((m) => m.form?.id === id)?.form ?? null
}

export function applyEvent(feeds: Record<string, Feed>, event: ChatEvent): Record<string, Feed> {
  const change = (thread: string, edit: (feed: Feed) => Feed) => {
    const feed = feeds[thread]
    return feed ? { ...feeds, [thread]: edit(feed) } : feeds
  }
  const { message, run, step, form } = event
  if (event.type === 'message' && message) {
    return change('dialog', (feed) => ({
      ...feed,
      messages: { ...feed.messages, [message.id]: { ...message, form: message.form ?? formOf(feed, message.form_id) } },
    }))
  }
  if (event.type === 'form' && form) {
    return change('dialog', (feed) => {
      const held = Object.values(feed.messages).filter((m) => m.form_id === form.id && m.role === 'assistant')
      return { ...feed, messages: { ...feed.messages, ...Object.fromEntries(held.map((m) => [m.id, { ...m, form }])) } }
    })
  }
  if (run) {
    return change(run.thread, (feed) => {
      const merged = mergeRun(feed.runs[run.id], run)
      return { ...feed, runs: { ...feed.runs, [run.id]: step ? { ...merged, steps: withStep(merged.steps, step) } : merged } }
    })
  }
  return feeds
}

export function itemsOf(feed: Feed): Item[] {
  const items: Item[] = [
    ...Object.values(feed.messages).filter((m) => !(m.form_id && m.deleted_at)).map((message) => ({ at: message.created_at, message })),
    ...Object.values(feed.runs).map((run) => ({ at: run.started_at, run })),
  ]
  return items.sort((a, b) => Date.parse(a.at) - Date.parse(b.at))
}
