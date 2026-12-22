import { useMemo } from 'react'
import type { Api } from '../api'
import { dayKey, dayTitle } from '../format'
import type { Density } from '../model/turns'
import { itemsOf, type Feed, type Item } from '../timeline'
import type { Message as MessageData } from '../types'
import FormCard from './FormCard'
import Message from './Message'
import ScrollFeed from './ScrollFeed'
import Turn from './Turn'

interface TimelineProps {
  api: Api
  feed: Feed
  waiting: MessageData[]
  density: Density
  anchor: string
  onOlder: () => Promise<void>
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

function sameGroup(before: Item | undefined, after: Item | undefined): boolean {
  if (!before?.message || !after?.message) return false
  if (before.message.role !== after.message.role || before.message.form || after.message.form) return false
  return dayKey(before.at) === dayKey(after.at) && Date.parse(after.at) - Date.parse(before.at) < groupGapMs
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

function Divider({ children }: { children: string }) {
  return (
    <div role="separator" className="mt-4 flex items-center gap-3 py-1 text-cap font-medium text-accent">
      <span className="h-px flex-1 bg-bright/40" />
      {children}
      <span className="h-px flex-1 bg-bright/40" />
    </div>
  )
}

function DayMark({ children }: { children: string }) {
  return (
    <h3 className="flex justify-center pb-1 pt-3">
      <span className="rounded-full bg-line px-3 py-1 text-cap font-medium text-soft first-letter:uppercase">{children}</span>
    </h3>
  )
}

export default function Timeline({ api, feed, waiting, density, anchor, onOlder, onPress, onOpenStep, onWhy }: TimelineProps) {
  const items = useMemo(() => itemsOf(feed), [feed])
  const days = useMemo(() => daysOf(items), [items])
  const fresh = useMemo(() => newFrom(items, anchor), [items, anchor])
  return (
    <ScrollFeed signal={[items, waiting]} count={items.length + waiting.length} more={feed.more} onOlder={onOlder}>
      {items.length === 0 && waiting.length === 0 && <p className="py-12 text-center text-sub text-muted">Здесь пока пусто. Напиши сообщение, чтобы начать.</p>}
      {days.map((day) => (
        <section key={day.key} aria-label={dayTitle(day.at)}>
          <DayMark>{dayTitle(day.at)}</DayMark>
          {day.entries.map(({ item, index }) => {
            const joined = sameGroup(items[index - 1], item)
            const last = !sameGroup(item, items[index + 1])
            return (
              <div key={item.message?.id ?? item.run?.id}>
                {index === fresh && <Divider>Новое</Divider>}
                <div className={index === 0 || index === fresh ? '' : joined ? 'mt-1' : 'mt-3'}>
                  {item.run && <Turn run={item.run} density={density} onOpenStep={onOpenStep} />}
                  {item.message && (
                    <Message api={api} message={item.message} onWhy={onWhy} showTime={last}>
                      {item.message.form ? <FormCard form={item.message.form} onPress={(act) => onPress(item.message.form!.id, act)} /> : undefined}
                    </Message>
                  )}
                </div>
              </div>
            )
          })}
        </section>
      ))}
      {waiting.map((message) => (
        <div key={message.id} className="mt-3 opacity-60">
          <Message api={api} message={message} />
        </div>
      ))}
    </ScrollFeed>
  )
}
