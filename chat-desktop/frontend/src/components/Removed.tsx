import { ChevronRight } from 'lucide-react'
import { useState } from 'react'
import { clock } from '../format'
import type { Message } from '../types'
import { metaOf } from './MessageMeta'

interface RemovedProps {
  message: Message
  note: string | undefined
  showTime: boolean
  onWhy?: (runId: string) => void
}

export default function Removed({ message, note, showTime, onWhy }: RemovedProps) {
  const [shown, setShown] = useState(false)
  return (
    <div data-testid="bot" className="flex flex-col items-start">
      <button type="button" aria-expanded={shown} onClick={() => setShown(!shown)} className="focus-ring press relative z-10 -mx-1 -my-2.5 flex min-h-11 max-w-full items-center gap-1.5 rounded-ctl px-1 text-left text-[13px] leading-5 text-muted">
        <span>Сообщение удалено{showTime && <span className="tabular-nums"> · {clock(message.created_at)}</span>}</span>
        <ChevronRight size={16} aria-hidden className={`shrink-0 transition-transform duration-200 ${shown ? 'rotate-90' : ''}`} />
      </button>
      {shown && (
        <div className="mt-3 flow-root max-w-[92%] rounded-pop bg-fill px-3 py-2 md:max-w-[85%]">
          <p className="whitespace-pre-wrap break-words text-body text-soft md:text-chat">{message.content?.trim()}</p>
          {metaOf({ message, note, showTime: false, before: false, onBefore: () => undefined, onWhy })}
        </div>
      )}
    </div>
  )
}
