import { useMemo } from 'react'
import type { Api } from '../api'
import { dayKey, dayTitle } from '../format'
import { useJump } from '../hooks/useJump'
import type { Outgoing } from '../model/outbox'
import { authorOf, previewOf } from '../model/reply'
import type { Density } from '../model/turns'
import { itemsOf, type Feed, type Item } from '../timeline'
import type { Message as MessageData } from '../types'
import { DayMark, Divider } from './FeedMarks'
import MessageRow from './MessageRow'
import type { Quoted } from './Quote'
import ScrollFeed from './ScrollFeed'
import Turn from './Turn'
import Unsent from './Unsent'

interface TimelineProps {
  api: Api
  feed: Feed
  unsent: Outgoing[]
  sends: number
  density: Density
  anchor: string
  onOlder: () => Promise<void>
  onReply: (message: MessageData) => void
  onRetry: (id: string) => void
  onDiscard: (id: string) => void
  onPress: (form: string, act: string) => Promise<void>
  onOpenStep: (runId: string, stepId: string) => void
  onWhy: (runId: string) => void
}

interface Day {
  key: string
  at: string
  entries: { item: Item; index: number }[]
}

const groupGapMs = 5 * 60_000

function newFrom(items: Item[], anchor: string): number {
  if (!anchor) return -1
  const index = items.findIndex((item) => Date.parse(item.at) > Date.parse(anchor) && item.message?.role !== 'user')
  return index > 0 ? index : -1
}

const sideOf = (item: Item) => (item.message?.role === 'user' ? 'user' : 'assistant')

const quiet = (item: Item) => Boolean(item.run) || (Boolean(item.message?.deleted_at) && item.message?.role !== 'user')

function gapAbove(before: Item, after: Item): string {
  if (quiet(after)) return quiet(before) ? 'mt-5' : 'mt-3'
  if (before.run?.status === 'failed') return 'mt-3'
  return sideOf(before) === sideOf(after) && together(before, after) ? 'mt-0.5' : 'mt-3'
}

const together = (before: Item, after: Item) => dayKey(before.at) === dayKey(after.at) && Date.parse(after.at) - Date.parse(before.at) < groupGapMs

function sameGroup(before: Item | undefined, after: Item | undefined): boolean {
  if (!before?.message || !after?.message) return false
  if (before.message.role !== after.message.role || before.message.form || after.message.form) return false
  return together(before, after)
}

function answeredRuns(items: Item[]): Set<string> {
  return new Set(items.flatMap(({ message }) => (message?.role === 'assistant' && message.run_id && !message.deleted_at ? [message.run_id] : [])))
}

function daysOf(items: Item[]): Day[] {
  const days: Day[] = []
  items.forEach((item, index) => {
    const key = dayKey(item.at)
    const last = days[days.length - 1]
    if (last?.key === key) last.entries.push({ item, index })
    else days.push({ key, at: item.at, entries: [{ item, index }] })
  })
  return days
}

export default function Timeline({ api, feed, unsent, sends, density, anchor, onOlder, onReply, onRetry, onDiscard, onPress, onOpenStep, onWhy }: TimelineProps) {
  const items = useMemo(() => itemsOf(feed), [feed])
  const days = useMemo(() => daysOf(items), [items])
  const fresh = useMemo(() => newFrom(items, anchor), [items, anchor])
  const answered = useMemo(() => answeredRuns(items), [items])
  const shown = useMemo(() => new Map(items.flatMap((item) => (item.message ? [[item.message.id, item.message] as const] : []))), [items])
  const { lit, jump } = useJump()
  const signal = useMemo(() => [items, unsent], [items, unsent])

  const quoteOf = (id: string | null | undefined): Quoted | null => {
    if (!id) return null
    const original = shown.get(id)
    if (!original) return { author: '', preview: 'Сообщение выше' }
    return { author: authorOf(original.role), preview: previewOf(original), onJump: () => jump(id) }
  }

  return (
    <ScrollFeed signal={signal} count={items.length + unsent.length} stick={sends} more={feed.more} onOlder={onOlder}>
      {items.length === 0 && unsent.length === 0 && <p className="py-12 text-center text-sub text-muted">Здесь пока пусто. Напиши сообщение, чтобы начать.</p>}
      {days.map((day) => (
        <section key={day.key} aria-label={dayTitle(day.at)}>
          <DayMark>{dayTitle(day.at)}</DayMark>
          {day.entries.map(({ item, index }) => {
            const last = !sameGroup(item, items[index + 1])
            const { message, run } = item
            return (
              <div key={message?.id ?? run?.id}>
                {index === fresh && <Divider>Новое</Divider>}
                <div
                  data-message={message?.id}
                  data-lit={(message && message.id === lit) || undefined}
                  className={`-mx-3 px-3 transition-colors duration-300 data-[lit]:bg-pressed md:-mx-6 md:px-6 ${index === 0 || index === fresh ? '' : gapAbove(items[index - 1], item)}`}
                >
                  {run && <Turn run={run} density={density} answered={answered.has(run.id)} onOpenStep={onOpenStep} />}
                  {message && (
                    <MessageRow api={api} message={message} quoted={quoteOf(message.reply_to_id)} showTime={last} onReply={onReply} onPress={onPress} onWhy={onWhy} />
                  )}
                </div>
              </div>
            )
          })}
        </section>
      ))}
      {unsent.map((copy) => (
        <Unsent key={copy.id} api={api} copy={copy} quoted={quoteOf(copy.replyTo)} onRetry={onRetry} onDiscard={onDiscard} />
      ))}
    </ScrollFeed>
  )
}
