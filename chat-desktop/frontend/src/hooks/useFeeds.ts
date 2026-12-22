import { useCallback, useEffect, useRef, useState } from 'react'
import { Denied, type Api } from '../api'
import { addPage, applyEvent, emptyFeed, type Feed } from '../timeline'
import type { ChatEvent, Message, Thread, Usage } from '../types'

const summaryDelay = 1_500

const textOf = (e: unknown) => (e instanceof TypeError ? 'Нет связи с ботом' : e instanceof Error ? e.message : String(e))

export function useFeeds(api: Api, onDenied: () => void, current: string) {
  const [threads, setThreads] = useState<Thread[]>([])
  const [usage, setUsage] = useState<Usage | null>(null)
  const [feeds, setFeeds] = useState<Record<string, Feed>>({})
  const [waiting, setWaiting] = useState<Message[]>([])
  const [live, setLive] = useState(false)
  const [problem, setProblem] = useState('')
  const currentRef = useRef(current)
  currentRef.current = current

  const failed = useCallback(
    (e: unknown) => {
      if (e instanceof Denied) onDenied()
      else setProblem(textOf(e))
    },
    [onDenied],
  )
  const loadSummary = useCallback(async () => {
    const [list, spent] = await Promise.all([api.threads(), api.usage()])
    setThreads(list)
    setUsage(spent)
  }, [api])
  const loadThread = useCallback(
    async (thread: string, before?: string) => {
      const page = await api.page(thread, before)
      setFeeds((old) => ({ ...old, [thread]: addPage(old[thread] ?? emptyFeed, page, before !== undefined) }))
    },
    [api],
  )
  const refresh = useCallback(() => {
    Promise.all([loadSummary(), loadThread(currentRef.current)]).then(() => setProblem(''), failed)
  }, [loadSummary, loadThread, failed])

  useEffect(() => {
    let timer = 0
    const onEvent = (event: ChatEvent) => {
      setFeeds((old) => applyEvent(old, event))
      const { message } = event
      if (message?.role === 'user') {
        setWaiting((old) => {
          const index = old.findIndex((w) => w.content === (message.content ?? ''))
          return index < 0 ? old : old.filter((_, i) => i !== index)
        })
      }
      window.clearTimeout(timer)
      timer = window.setTimeout(() => void loadSummary().catch(() => undefined), summaryDelay)
    }
    const leave = api.listen(onEvent, (on) => {
      setLive(on)
      if (on) refresh()
    })
    refresh()
    return () => {
      leave()
      window.clearTimeout(timer)
    }
  }, [api, loadSummary, refresh])

  return { threads, usage, feeds, setFeeds, waiting, setWaiting, live, problem, setProblem, failed, loadThread, refresh }
}
