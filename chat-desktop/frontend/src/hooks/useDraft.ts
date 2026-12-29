import { useCallback, useEffect, useState } from 'react'
import type { Api } from '../api'
import type { Reply } from '../model/reply'
import { keepStored, readStored } from '../store'
import { usePhotos } from './usePhotos'

export { photoLimit, type Photo } from './usePhotos'

export type Send = (text: string, attachments: string[], replyTo: string | null) => Promise<boolean>

interface Kept {
  text: string
  reply: Reply | null
}

const draftKey = 'chat_draft'

const readDraft = () => readStored<Kept>(draftKey, { text: '', reply: null })

export function useDraft(api: Api) {
  const { uploaded, take, putBack, forget, ...shots } = usePhotos(api)
  const [text, setText] = useState(() => readDraft().text)
  const [reply, setReply] = useState(() => readDraft().reply)
  const [busy, setBusy] = useState(false)
  const { photos, say } = shots

  useEffect(() => keepStored(draftKey, text || reply ? { text, reply } : null), [text, reply])

  const submit = useCallback(
    async (send: Send): Promise<boolean> => {
      const body = text.trim()
      if (busy || (body === '' && photos.length === 0)) return false
      setBusy(true)
      const ids = await uploaded(photos).catch(() => null)
      setBusy(false)
      if (!ids) {
        say('Фото не загрузилось: нажми на него, чтобы повторить, или убери')
        return false
      }
      take(photos)
      setText((now) => (now === text ? '' : now))
      setReply((now) => (now === reply ? null : now))
      if (await send(body, ids, reply?.id ?? null)) {
        forget(photos)
        return true
      }
      putBack(photos)
      setText((now) => (now === '' ? body : `${body}\n${now}`))
      setReply((now) => now ?? reply)
      return false
    },
    [busy, forget, photos, putBack, reply, say, take, text, uploaded],
  )

  return { ...shots, text, setText, reply, setReply, busy, submit }
}

export type Draft = ReturnType<typeof useDraft>
