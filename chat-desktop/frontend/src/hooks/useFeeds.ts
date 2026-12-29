import { useCallback, useEffect, useRef, useState } from 'react'
import { Denied, unreachable, type Api } from '../api'
import { cachedFeeds, cachedThreads, keepDialog, keepThreads } from '../model/cache'
import { addPage, applyEvent, emptyFeed, type Feed } from '../timeline'
import type { ChatEvent, Usage } from '../types'

const summaryDelay = 1_500

const textOf = (e: unknown) => (unreachable(e) ? 'Нет связи с ботом' : e instanceof Error ? e.message : String(e))

export function useFeeds(api: Api, onDenied: () => void, current: string) {
  const [threads, setThreads] = useState(cachedThreads)
  const [usage, setUsage] = useState<Usage | null>(null)
  const [feeds, setFeeds] = useState(cachedFeeds)
  const [live, setLive] = useState(false)
  const [problem, setProblem] = useState('')
  const currentRef = useRef(current)
  currentRef.current = current
  const feedsRef = useRef(feeds)
  feedsRef.current = feeds

  const failed = useCallback(
    (e: unknown) => {
      if (e instanceof Denied) onDenied()
      else setProblem(textOf(e))
    },
    [onDenied],
  )
  const loadFailed = useCallback(
    (thread: string, e: unknown) => {
      if (!unreachable(e) || !feedsRef.current[thread]) failed(e)
    },
    [failed],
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
    const thread = currentRef.current
    Promise.all([loadSummary(), loadThread(thread)]).then(
      () => setProblem(''),
      (e) => loadFailed(thread, e),
    )
  }, [loadSummary, loadThread, loadFailed])

  const dialogFeed: Feed | undefined = feeds.dialog
  useEffect(() => {
    if (dialogFeed) keepDialog(dialogFeed)
  }, [dialogFeed])
  useEffect(() => keepThreads(threads), [threads])

  useEffect(() => {
    let timer = 0
    const onEvent = (event: ChatEvent) => {
      setFeeds((old) => applyEvent(old, event))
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

  return { threads, usage, feeds, setFeeds, live, problem, setProblem, failed, loadFailed, loadThread, refresh }
}
