import { ArrowDown, LoaderCircle } from 'lucide-react'
import { Fragment, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import type { Api } from '../api'
import { dayKey, dayTitle } from '../format'
import { itemsOf, type Feed } from '../timeline'
import type { Message } from '../types'
import Bubble from './Bubble'
import FormCard from './FormCard'
import RunCard from './RunCard'

const nearBottom = 80

export default function Timeline({
  api,
  feed,
  waiting,
  dialog,
  detailed,
  onOlder,
  onPress,
}: {
  api: Api
  feed: Feed
  waiting: Message[]
  dialog: boolean
  detailed: boolean
  onOlder: () => Promise<void>
  onPress: (form: string, act: string) => Promise<void>
}) {
  const box = useRef<HTMLDivElement>(null)
  const inner = useRef<HTMLDivElement>(null)
  const stuck = useRef(true)
  const heightBefore = useRef<number | null>(null)
  const [below, setBelow] = useState(false)
  const [loading, setLoading] = useState(false)
  const items = useMemo(() => itemsOf(feed), [feed])

  const toBottom = () => {
    stuck.current = true
    if (box.current) box.current.scrollTop = box.current.scrollHeight
  }
  useLayoutEffect(() => {
    if (!box.current) return
    if (heightBefore.current !== null) {
      box.current.scrollTop += box.current.scrollHeight - heightBefore.current
      heightBefore.current = null
    } else if (stuck.current) toBottom()
  }, [items, waiting])
  useEffect(() => {
    if (!inner.current || !box.current) return
    const watch = new ResizeObserver(() => stuck.current && toBottom())
    watch.observe(inner.current)
    watch.observe(box.current)
    return () => watch.disconnect()
  }, [])

  const onScroll = () => {
    if (!box.current) return
    const { scrollHeight, scrollTop, clientHeight } = box.current
    stuck.current = scrollHeight - scrollTop - clientHeight < nearBottom
    setBelow(!stuck.current)
  }
  const older = async () => {
    heightBefore.current = box.current?.scrollHeight ?? null
    stuck.current = false
    setLoading(true)
    await onOlder()
    setLoading(false)
  }

  return (
    <div className="relative min-h-0 flex-1">
      <div ref={box} onScroll={onScroll} data-testid="timeline" className="h-full overflow-y-auto overscroll-contain px-3 py-4">
        <div ref={inner} className="mx-auto max-w-3xl space-y-3">
          {feed.more && (
            <div className="text-center">
              <button type="button" disabled={loading} onClick={() => void older()} className="btn-ghost py-1.5 text-xs">
                {loading && <LoaderCircle size={14} className="animate-spin" />} Раньше
              </button>
            </div>
          )}
          {items.length === 0 && waiting.length === 0 && <p className="py-10 text-center text-sm text-muted">Здесь пока пусто</p>}
          {items.map((item, i) => (
            <Fragment key={item.message?.id ?? item.run?.id}>
              {(i === 0 || dayKey(items[i - 1].at) !== dayKey(item.at)) && (
                <div className="py-1 text-center text-xs font-medium text-muted first-letter:uppercase">{dayTitle(item.at)}</div>
              )}
              {item.run && <RunCard run={item.run} detailed={detailed} background={!dialog} />}
              {item.message && (
                <Bubble api={api} message={item.message}>
                  {item.message.form ? <FormCard form={item.message.form} onPress={(act) => onPress(item.message.form!.id, act)} /> : undefined}
                </Bubble>
              )}
            </Fragment>
          ))}
          {waiting.map((message) => (
            <div key={message.id} className="opacity-60">
              <Bubble api={api} message={message} />
            </div>
          ))}
        </div>
      </div>
      {below && (
        <button type="button" aria-label="Вниз" onClick={toBottom} className="card absolute bottom-3 right-4 rounded-full p-2.5 text-muted shadow-md hover:text-ink">
          <ArrowDown size={18} />
        </button>
      )}
    </div>
  )
}
