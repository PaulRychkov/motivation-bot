import { useCallback, useState } from 'react'
import type { Api } from '../api'
import { useBack } from '../back'
import type { Density } from '../model/turns'
import { applyEvent } from '../timeline'
import type { Message } from '../types'
import { useDraft } from './useDraft'
import { useFeeds } from './useFeeds'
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
  const { loadThread, failed, setFeeds, setWaiting, setProblem } = feeds

  const open = useCallback(
    (id: string) => {
      setCurrent(id)
      loadThread(id).then(() => setProblem(''), failed)
    },
    [loadThread, failed, setProblem],
  )
  useBack(current !== dialog, () => open(dialog))

  const chooseDensity = useCallback((next: Density) => {
    window.localStorage.setItem(densityKey, next)
    setDensity(next)
  }, [])

  const send = useCallback(
    async (text: string, attachments: string[]) => {
      const now = new Date().toISOString()
      const own: Message = { id: `waiting-${now}`, role: 'user', content: text, origin: 'dialog', run_id: null, attachments, created_at: now }
      setWaiting((old) => [...old, own])
      try {
        await api.send(text, attachments)
        setProblem('')
        return true
      } catch (e) {
        setWaiting((old) => old.filter((w) => w.id !== own.id))
        failed(e)
        return false
      }
    },
    [api, failed, setProblem, setWaiting],
  )
  const openForm = useCallback(
    async (kind: 'meal' | 'workout') => {
      await api.openForm(kind).then(() => setProblem(''), failed)
      await loadThread(dialog).catch(failed)
    },
    [api, failed, loadThread, setProblem],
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

  return { ...feeds, ...unread, draft, current, open, density, chooseDensity, send, openForm, press }
}
