import { useCallback, useEffect, useState } from 'react'
import type { Api } from '../api'
import { useBack } from '../back'
import type { Density } from '../model/turns'
import { applyEvent } from '../timeline'
import { useDraft } from './useDraft'
import { useFeeds } from './useFeeds'
import { useOutbox } from './useOutbox'
import { useUnread } from './useUnread'

export const dialog = 'dialog'
const densityKey = 'chat_density'

function readDensity(): Density {
  const stored = window.localStorage.getItem(densityKey)
  return stored === 'short' || stored === 'full' ? stored : 'normal'
}

export function useChat(api: Api, onDenied: () => void) {
  const [current, setCurrent] = useState(dialog)
  const [density, setDensity] = useState(readDensity)
  const feeds = useFeeds(api, onDenied, current)
  const unread = useUnread(feeds.threads, current)
  const draft = useDraft(api)
  const { loadThread, loadFailed, failed, setFeeds, setProblem } = feeds
  const delivered = useCallback(() => setProblem(''), [setProblem])
  const outbox = useOutbox({ api, feed: feeds.feeds[dialog], failed, delivered })

  const answered = draft.reply ? feeds.feeds[dialog]?.messages[draft.reply.id] : undefined
  const { setReply } = draft
  useEffect(() => {
    if (answered?.deleted_at) setReply(null)
  }, [answered?.deleted_at, setReply])

  const open = useCallback(
    (id: string) => {
      setCurrent(id)
      setProblem('')
      loadThread(id).then(
        () => setProblem(''),
        (e) => loadFailed(id, e),
      )
    },
    [loadThread, loadFailed, setProblem],
  )
  useBack(current !== dialog, () => open(dialog))

  const [jumps, setJumps] = useState(0)
  useEffect(() => {
    const showLatest = () => {
      open(dialog)
      setJumps((n) => n + 1)
    }
    window.addEventListener('app-latest', showLatest)
    return () => window.removeEventListener('app-latest', showLatest)
  }, [open])

  const chooseDensity = useCallback((next: Density) => {
    window.localStorage.setItem(densityKey, next)
    setDensity(next)
  }, [])

  const openForm = useCallback(
    async (kind: 'meal' | 'workout') => {
      await api.openForm(kind).then(() => setProblem(''), failed)
      await loadThread(dialog).catch((e) => loadFailed(dialog, e))
    },
    [api, failed, loadFailed, loadThread, setProblem],
  )
  const press = useCallback(
    async (form: string, act: string) => {
      await api.press(form, act).then((card) => {
        setProblem('')
        setFeeds((old) => applyEvent(old, { type: 'form', form: card }))
      }, failed)
    },
    [api, failed, setFeeds, setProblem],
  )

  return { ...feeds, ...unread, ...outbox, jumps, draft, current, open, density, chooseDensity, openForm, press }
}
