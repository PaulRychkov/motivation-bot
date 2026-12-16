import { Fragment, useMemo } from 'react'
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

function newFrom(items: Item[], anchor: string): number {
  if (!anchor) return -1
  const index = items.findIndex((item) => Date.parse(item.at) > Date.parse(anchor) && item.message?.role !== 'user')
  return index > 0 ? index : -1
}

function Divider({ children }: { children: string }) {
  return (
    <div role="separator" className="flex items-center gap-3 py-1 text-cap font-medium text-accent">
      <span className="h-px flex-1 bg-line" />
      {children}
      <span className="h-px flex-1 bg-line" />
    </div>
  )
}

export default function Timeline({ api, feed, waiting, density, anchor, onOlder, onPress, onOpenStep, onWhy }: TimelineProps) {
  const items = useMemo(() => itemsOf(feed), [feed])
  const fresh = useMemo(() => newFrom(items, anchor), [items, anchor])
  return (
    <ScrollFeed signal={[items, waiting]} count={items.length + waiting.length} more={feed.more} onOlder={onOlder}>
      {items.length === 0 && waiting.length === 0 && <p className="py-12 text-center text-sub text-muted">Здесь пока пусто. Напиши сообщение, чтобы начать.</p>}
      {items.map((item, i) => (
        <Fragment key={item.message?.id ?? item.run?.id}>
          {(i === 0 || dayKey(items[i - 1].at) !== dayKey(item.at)) && <div className="py-2 text-center text-cap font-medium text-muted first-letter:uppercase">{dayTitle(item.at)}</div>}
          {i === fresh && <Divider>Новое</Divider>}
          {item.run && <Turn run={item.run} density={density} onOpenStep={onOpenStep} />}
          {item.message && (
            <Message api={api} message={item.message} onWhy={onWhy}>
              {item.message.form ? <FormCard form={item.message.form} onPress={(act) => onPress(item.message.form!.id, act)} /> : undefined}
            </Message>
          )}
        </Fragment>
      ))}
      {waiting.map((message) => (
        <div key={message.id} className="opacity-60">
          <Message api={api} message={message} />
        </div>
      ))}
    </ScrollFeed>
  )
}
