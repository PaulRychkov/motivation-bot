import { clock } from '../format'
import type { Message } from '../types'

const action = 'focus-ring relative -my-3.5 inline-flex min-h-11 min-w-11 shrink-0 items-center justify-center text-cap text-accent'

interface MetaProps {
  message: Message
  note: string | undefined
  showTime: boolean
  before: boolean
  onBefore: () => void
  onWhy?: (runId: string) => void
}

export function metaOf({ message, note, showTime, before, onBefore, onWhy }: MetaProps) {
  const edited = !message.deleted_at && Boolean(message.edited_at)
  const why = message.origin === 'background' && message.run_id && onWhy
  if (!edited && !why && !note && !showTime) return null
  return (
    <span data-testid="stamp" className="float-right ml-3 mt-1.5 flex max-w-full flex-wrap items-center justify-end gap-x-2 gap-y-0.5 text-cap font-normal tabular-nums text-muted">
      {(edited || note || why) && (
        <span className="flex min-w-0 items-center justify-end gap-x-2">
          {edited && (
            <button type="button" aria-expanded={before} onClick={onBefore} className={action}>
              исправлено
            </button>
          )}
          {note && <span className="min-w-0">{note}</span>}
          {why && (
            <button type="button" aria-label="Почему написал" onClick={() => why(message.run_id as string)} className={action}>
              почему?
            </button>
          )}
        </span>
      )}
      {showTime && <span>{clock(message.created_at)}</span>}
    </span>
  )
}
