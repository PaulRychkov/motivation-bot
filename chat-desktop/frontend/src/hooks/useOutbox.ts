import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { Denied, Refused, type Api } from '../api'
import { again, keepOutbox, outgoing, readOutbox, settle, type Outgoing } from '../model/outbox'
import type { Feed } from '../timeline'

interface OutboxDeps {
  api: Api
  feed: Feed | undefined
  failed: (e: unknown) => void
  delivered: () => void
}

export function useOutbox({ api, feed, failed, delivered }: OutboxDeps) {
  const [copies, setCopies] = useState(readOutbox)
  const [sends, setSends] = useState(0)
  const held = feed?.messages
  const heldRef = useRef(held)
  heldRef.current = held
  const copiesRef = useRef(copies)
  copiesRef.current = copies

  useEffect(() => keepOutbox(copies), [copies])
  useLayoutEffect(() => {
    if (held) setCopies((old) => settle(old, Object.values(held)))
  }, [held, copies])

  const change = useCallback((id: string, part: Partial<Outgoing>) => setCopies((old) => old.map((c) => (c.id === id ? { ...c, ...part } : c))), [])
  const discard = useCallback((id: string) => setCopies((old) => old.filter((c) => c.id !== id)), [])

  const deliver = useCallback(
    async (copy: Outgoing): Promise<boolean> => {
      setSends((n) => n + 1)
      try {
        const { sent_at } = await api.send(copy.text, copy.attachments, copy.replyTo)
        change(copy.id, { sentAt: sent_at })
        delivered()
        return true
      } catch (e) {
        if (e instanceof Refused) {
          discard(copy.id)
          failed(e)
          return false
        }
        change(copy.id, { failed: true })
        if (e instanceof Denied) failed(e)
        return true
      }
    },
    [api, change, delivered, discard, failed],
  )

  const send = useCallback(
    (text: string, attachments: string[], replyTo: string | null) => {
      const copy = outgoing(text, attachments, replyTo, Object.values(heldRef.current ?? {}))
      setCopies((old) => [...old, copy])
      return deliver(copy)
    },
    [deliver],
  )
  const retry = useCallback(
    (id: string) => {
      const found = copiesRef.current.find((c) => c.id === id && c.failed)
      if (!found) return
      const next = again(found, Object.values(heldRef.current ?? {}))
      change(id, next)
      void deliver(next)
    },
    [change, deliver],
  )

  return { unsent: copies, sends, send, retry, discard }
}
