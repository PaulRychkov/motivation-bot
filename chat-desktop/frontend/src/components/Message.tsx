import { useState, type ReactNode } from 'react'
import type { Api } from '../api'
import { clock } from '../format'
import { useWide } from '../hooks/useMedia'
import RichText from '../ui/RichText'
import type { Message as MessageData } from '../types'
import Answers from './Answers'
import { metaOf } from './MessageMeta'
import Picture from './Picture'
import Quote, { type Quoted } from './Quote'
import Removed from './Removed'

const originNotes: Partial<Record<MessageData['origin'], string>> = {
  background: 'написал сам',
  button: 'по кнопке',
  form: 'ответ в форме',
}

interface MessageProps {
  api: Api
  message: MessageData
  onWhy?: (runId: string) => void
  showTime?: boolean
  quoted?: Quoted | null
  aside?: ReactNode
  children?: ReactNode
}

function Beside({ aside, mine, className, children }: { aside: ReactNode; mine: boolean; className: string; children: ReactNode }) {
  return (
    <div className={`relative ${className}`}>
      {children}
      {aside && <span className={`absolute top-1/2 -translate-y-1/2 ${mine ? 'right-full mr-1' : 'left-full ml-1'}`}>{aside}</span>}
    </div>
  )
}

export default function Message({ api, message, onWhy, showTime = true, quoted, aside, children }: MessageProps) {
  const mine = message.role === 'user'
  const wide = useWide()
  const [before, setBefore] = useState(false)
  const text = message.content?.trim() ?? ''
  const gone = Boolean(message.deleted_at)
  const note = originNotes[message.origin]
  const photos = message.attachments ?? []
  const answered = (message.buttons ?? []).length > 0 && !gone
  const bubble = !children && (mine ? Boolean(text) : Boolean(text) || answered)
  const room = aside ? 'max-w-[calc(100%-40px)]' : 'max-w-full'
  if (gone && !mine && !children) return <Removed message={message} note={note} showTime={showTime} onWhy={onWhy} />
  const original = message.original_content?.trim()
  const meta = mine ? null : metaOf({ message, note, showTime, before, onBefore: () => setBefore(!before), onWhy })

  return (
    <div data-testid={mine ? 'mine' : 'bot'} className={`flex flex-col gap-1 ${mine ? 'items-end' : 'items-start'}`}>
      {quoted && !bubble && (
        <div className="w-full max-w-[85%] rounded-pop border border-line bg-surface p-1">
          <Quote quoted={quoted} mine={false} />
        </div>
      )}
      {photos.length > 0 && (
        <Beside aside={!bubble && !children ? aside : null} mine={mine} className={bubble ? 'max-w-full' : room}>
          <div className={`flex flex-wrap gap-2 ${mine ? 'justify-end' : ''}`}>
            {photos.map((id) => (
              <Picture key={id} api={api} id={id} />
            ))}
          </div>
        </Beside>
      )}
      {children && (
        <Beside aside={aside} mine={mine} className={`w-full ${aside ? 'max-w-[min(576px,calc(100%-40px))]' : 'max-w-xl'}`}>
          {children}
        </Beside>
      )}
      {bubble && mine && (
        <Beside aside={aside} mine className="max-w-[88%]">
          <div className={`flow-root whitespace-pre-wrap break-words rounded-pop bg-accent px-3 py-2 text-body text-white md:text-chat ${gone ? 'line-through' : ''}`}>
            {quoted && (
              <div className="-mx-1 mb-1">
                <Quote quoted={quoted} mine />
              </div>
            )}
            {text}
            <span data-testid="stamp" className="float-right ml-3 mt-2 text-cap tabular-nums text-white/80">{[note, showTime ? clock(message.created_at) : ''].filter(Boolean).join(' · ')}</span>
          </div>
        </Beside>
      )}
      {bubble && !mine && (
        <Beside aside={aside} mine={false} className="min-w-0 max-w-[92%] md:max-w-[85%]">
          <div className="flow-root rounded-pop border border-line bg-surface px-3 py-2">
            {quoted && (
              <div className="-mx-1 mb-2">
                <Quote quoted={quoted} mine={false} />
              </div>
            )}
            {text ? (
              <RichText text={text} lines={14} perLine={wide ? 80 : 36} tail={meta} className="text-body md:text-chat" />
            ) : null}
            {before && original && <div className="mt-2 whitespace-pre-wrap break-words rounded-ctl bg-fill p-3 text-sub text-ink">Было: {original}</div>}
            <Answers api={api} message={message} />
            {!text && meta}
          </div>
        </Beside>
      )}
    </div>
  )
}
