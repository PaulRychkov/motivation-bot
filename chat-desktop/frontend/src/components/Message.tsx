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
  showTime?: boolean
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
    <div className="mt-3 flex flex-col gap-1">
      <div className="flex flex-wrap gap-2">
        {buttons.map((b) => (
          <Button key={b.data} variant="tonal" disabled={sent !== ''} onClick={() => void answer(b.data)} className="flex-1 basis-[40%]">
            {b.text}
          </Button>
        ))}
      </div>
      {problem && <span className="text-cap text-danger">{problem}</span>}
    </div>
  )
}

const inlineAction = 'focus-ring -my-3 inline-flex min-h-12 items-center text-sub font-medium text-accent'

function Footer({ message, note, showTime, onWhy }: { message: MessageData; note: string | undefined; showTime: boolean; onWhy: MessageProps['onWhy'] }) {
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

function Photos({ api, ids, mine }: { api: Api; ids: string[]; mine: boolean }) {
  return (
    <div className={`flex max-w-full flex-wrap gap-2 ${mine ? 'justify-end' : ''}`}>
      {ids.map((id) => (
        <Picture key={id} api={api} id={id} />
      ))}
    </div>
  )
}

export default function Message({ api, message, onWhy, showTime = true, children }: MessageProps) {
  const mine = message.role === 'user'
  const wide = useWide()
  const text = message.content?.trim() ?? ''
  const gone = Boolean(message.deleted_at)
  const note = originNotes[message.origin]
  const photos = message.attachments ?? []
  const answered = (message.buttons ?? []).length > 0 && !gone

  return (
    <div data-testid={mine ? 'mine' : 'bot'} className={`flex flex-col gap-1 ${mine ? 'items-end' : 'items-start'}`}>
      {photos.length > 0 && <Photos api={api} ids={photos} mine={mine} />}
      {children}
      {!children && text && mine && (
        <div className={`max-w-[85%] whitespace-pre-wrap break-words rounded-pop bg-accent px-3 py-2 text-body text-white md:text-chat ${gone ? 'line-through' : ''}`}>
          {text}
          <span className="float-right ml-3 mt-2 text-cap tabular-nums text-white/80">{[note, showTime ? clock(message.created_at) : ''].filter(Boolean).join(' · ')}</span>
        </div>
      )}
      {!children && !mine && (text || answered) && (
        <div className="min-w-0 max-w-[92%] rounded-pop border border-line bg-surface px-3 py-2 md:max-w-[85%]">
          {text && (
            <div className={`text-body md:text-chat ${gone ? 'text-muted line-through' : ''}`}>
              <RichText text={text} lines={14} perLine={wide ? 80 : 36} />
            </div>
          )}
          <Answers api={api} message={message} />
          <Footer message={message} note={note} showTime={showTime} onWhy={onWhy} />
        </div>
      )}
    </div>
  )
}
