import { useState } from 'react'
import { clock } from '../format'
import type { Message } from '../types'

const inlineAction = 'focus-ring -my-3 inline-flex min-h-12 items-center text-sub font-medium text-accent'

interface FooterProps {
  message: Message
  note: string | undefined
  showTime: boolean
  onWhy?: (runId: string) => void
}

export default function MessageFooter({ message, note, showTime, onWhy }: FooterProps) {
  const [before, setBefore] = useState(false)
  const original = message.original_content?.trim()
  const why = message.origin === 'background' && message.run_id && onWhy
  const stamp = [note, showTime ? clock(message.created_at) : ''].filter(Boolean).join(' · ')
  return (
    <>
      <div className="mt-1 flex flex-wrap items-center justify-between gap-x-4">
        <span className="flex flex-wrap items-center gap-x-4">
          {message.deleted_at && <span className="text-cap text-muted">бот удалил</span>}
          {!message.deleted_at && message.edited_at && (
            <button type="button" aria-expanded={before} onClick={() => setBefore(!before)} className={inlineAction}>
              исправлено
            </button>
          )}
          {why && (
            <button type="button" onClick={() => why(message.run_id as string)} className={inlineAction}>
              Почему написал
            </button>
          )}
        </span>
        {stamp && <span className="ml-auto text-cap tabular-nums text-muted">{stamp}</span>}
      </div>
      {before && original && <div className="mt-2 whitespace-pre-wrap break-words rounded-ctl bg-fill p-3 text-sub text-ink">Было: {original}</div>}
    </>
  )
}
