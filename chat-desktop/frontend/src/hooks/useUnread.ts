import { useCallback, useEffect, useState } from 'react'
import { isFresh } from '../model/threads'
import type { Thread } from '../types'

const seenKey = 'chat_seen'

function readSeen(): Record<string, string> {
  try {
    return JSON.parse(window.localStorage.getItem(seenKey) ?? '{}') as Record<string, string>
  } catch {
    return {}
  }
}

export function useUnread(threads: Thread[], current: string) {
  const [seen, setSeen] = useState(readSeen)
  const [anchors, setAnchors] = useState<Record<string, string>>({})

  useEffect(() => {
    setAnchors((old) => ({ ...old, [current]: seen[current] ?? '' }))
  }, [current])

  const lastOfCurrent = threads.find((t) => t.id === current)?.last_at ?? null
  useEffect(() => {
    if (!lastOfCurrent) return
    setSeen((old) => {
      if (old[current] === lastOfCurrent) return old
      const next = { ...old, [current]: lastOfCurrent }
      window.localStorage.setItem(seenKey, JSON.stringify(next))
      return next
    })
  }, [current, lastOfCurrent])

  const fresh = useCallback((thread: Thread) => thread.id !== current && isFresh(thread, seen), [current, seen])
  return { fresh, anchor: anchors[current] ?? '' }
}
