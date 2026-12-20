import { useState, type ReactNode } from 'react'
import type { Api } from '../api'
import { clock } from '../format'
import { useWide } from '../hooks/useMedia'
import Button from '../ui/Button'
import RichText from '../ui/RichText'
import type { Message as MessageData } from '../types'
import Picture from './Picture'

const originNotes: Partial<Record<MessageData['origin'], string>> = {
  background: 'написал сам',
  button: 'по кнопке',
  form: 'ответ в форме',
}

interface MessageProps {
  api: Api
  message: MessageData
  onWhy?: (runId: string) => void
  children?: ReactNode
}

function Answers({ api, message }: { api: Api; message: MessageData }) {
  const [sent, setSent] = useState('')
  const [problem, setProblem] = useState('')
  const buttons = message.buttons ?? []
  if (buttons.length === 0 || message.deleted_at) return null
  const answer = async (data: string) => {
    setSent(data)
    setProblem('')
    try {
      await api.answer(data)
    } catch {
      setSent('')
      setProblem('Не отправилось, нажми ещё раз')
    }
  }
  return (
    <div className="flex flex-col gap-1">
      <div className="flex flex-wrap gap-2">
        {buttons.map((b) => (
          <Button key={b.data} variant="tonal" disabled={sent !== ''} onClick={() => void answer(b.data)}>
            {b.text}
          </Button>
        ))}
      </div>
      {problem && <span className="text-cap text-danger">{problem}</span>}
    </div>
  )
}

function Marks({ message }: { message: MessageData }) {
  const before = message.original_content?.trim()
  if (message.deleted_at) return <span className="text-cap text-muted">бот удалил</span>
  if (!message.edited_at) return null
  return (
    <details className="text-cap text-muted">
      <summary className="focus-ring inline-flex min-h-8 cursor-pointer list-none items-center text-accent">исправлено</summary>
      {before && <div className="mt-1 max-w-xl whitespace-pre-wrap rounded-ctl bg-fill p-3 text-sub text-ink">Было: {before}</div>}
    </details>
  )
}

export default function Message({ api, message, onWhy, children }: MessageProps) {
  const mine = message.role === 'user'
  const wide = useWide()
  const [timeShown, setTimeShown] = useState(false)
  const text = message.content?.trim() ?? ''
  const gone = Boolean(message.deleted_at)
  const note = originNotes[message.origin]
  const photos = message.attachments ?? []
  const why = !mine && message.origin === 'background' && message.run_id && onWhy

  return (
    <div data-testid={mine ? 'mine' : 'bot'} className={`flex flex-col gap-1 ${mine ? 'items-end' : 'items-start'}`}>
      {photos.length > 0 && (
        <div className={`flex max-w-full flex-wrap gap-2 ${mine ? 'justify-end' : ''}`}>
          {photos.map((id) => (
            <Picture key={id} api={api} id={id} />
          ))}
        </div>
      )}
      {children ??
        (text &&
          (mine ? (
            <button type="button" onClick={() => setTimeShown(!timeShown)} className={`max-w-[85%] whitespace-pre-wrap break-words rounded-pop bg-tint px-3 py-2 text-left text-body text-ink md:text-chat ${gone ? 'line-through' : ''}`}>
              {text}
            </button>
          ) : (
            <div onClick={() => setTimeShown(!timeShown)} className={`w-full min-w-0 text-body md:text-chat ${gone ? 'text-muted line-through' : ''}`}>
              <RichText text={text} lines={14} perLine={wide ? 80 : 40} />
            </div>
          )))}
      {!mine && <Answers api={api} message={message} />}
      <div className={`flex flex-wrap items-center gap-x-3 ${mine ? 'px-1' : ''}`}>
        {timeShown && <span className="text-cap text-muted">{[clock(message.created_at), note].filter(Boolean).join(' · ')}</span>}
        <Marks message={message} />
        {why && (
          <Button className="-ml-4" onClick={() => why(message.run_id as string)}>
            Почему написал
          </Button>
        )}
      </div>
    </div>
  )
}
