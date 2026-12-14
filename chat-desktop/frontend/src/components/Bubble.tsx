import { Bell, MousePointerClick } from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { openLink, type Api } from '../api'
import { useBack } from '../back'
import { clock } from '../format'
import type { Message } from '../types'

const linkPattern = /(https?:\/\/[^\s)]+[^\s).,;:!?])/g
const boldPattern = /\*\*([^*\n]+)\*\*/g

function rich(text: string): ReactNode[] {
  return text.split(linkPattern).flatMap((part, i): ReactNode[] => {
    if (i % 2 === 1) {
      return [
        <button key={i} type="button" onClick={() => openLink(part)} className="break-all text-left text-primary-dark underline underline-offset-2">
          {part}
        </button>,
      ]
    }
    return part.split(boldPattern).map((piece, k) => (k % 2 === 1 ? <strong key={`${i}-${k}`}>{piece}</strong> : piece))
  })
}

export function Picture({ api, id }: { api: Api; id: string }) {
  const [src, setSrc] = useState('')
  const [large, setLarge] = useState(false)
  useBack(large, () => setLarge(false))
  useEffect(() => {
    let alive = true
    api.picture(id).then(
      (url) => alive && setSrc(url),
      () => undefined,
    )
    return () => {
      alive = false
    }
  }, [api, id])
  if (!src) return <div className="h-40 w-40 animate-pulse rounded-xl bg-slate-200" />
  return (
    <>
      <button type="button" aria-label="Открыть фото" onClick={() => setLarge(true)}>
        <img src={src} alt="" className="h-40 max-w-full rounded-xl object-cover" />
      </button>
      {large && (
        <button type="button" aria-label="Закрыть фото" onClick={() => setLarge(false)} className="fixed inset-0 z-50 flex items-center justify-center bg-ink/90 p-4">
          <img src={src} alt="" className="max-h-full max-w-full rounded-xl object-contain" />
        </button>
      )}
    </>
  )
}

const originTag: Partial<Record<Message['origin'], { icon: typeof Bell; text: string }>> = {
  background: { icon: Bell, text: 'написал сам' },
  button: { icon: MousePointerClick, text: 'кнопка' },
  form: { icon: MousePointerClick, text: 'ответ в форме' },
}

export default function Bubble({ api, message, children }: { api: Api; message: Message; children?: ReactNode }) {
  const mine = message.role === 'user'
  const gone = Boolean(message.deleted_at)
  const tag = originTag[message.origin]
  const text = message.content?.trim() ?? ''
  const before = message.original_content?.trim()
  return (
    <div data-testid={mine ? 'mine' : 'bot'} className={`flex flex-col gap-1 ${mine ? 'items-end' : 'items-start'}`}>
      {(message.attachments ?? []).length > 0 && (
        <div className="flex max-w-full flex-wrap gap-2">
          {(message.attachments ?? []).map((id) => (
            <Picture key={id} api={api} id={id} />
          ))}
        </div>
      )}
      {children ??
        (text && (
          <div
            className={`max-w-[88%] whitespace-pre-wrap break-words rounded-2xl px-3.5 py-2 text-sm leading-relaxed md:max-w-xl ${
              mine ? 'bg-primary/15 text-ink' : 'border border-slate-200/80 bg-surface shadow-sm'
            } ${gone ? 'text-muted line-through' : ''}`}
          >
            {rich(text)}
          </div>
        ))}
      <div className="flex items-center gap-1.5 px-1 text-[11px] text-muted">
        {tag && (
          <>
            <tag.icon size={11} />
            <span>{tag.text}</span>
            <span>·</span>
          </>
        )}
        <span>{clock(message.created_at)}</span>
        {gone && <span className="text-danger">· бот удалил</span>}
        {!gone && message.edited_at && (
          <details>
            <summary className="cursor-pointer list-none text-primary-dark">· исправлено</summary>
            {before && <div className="mt-1 max-w-xl whitespace-pre-wrap rounded-xl bg-slate-100 p-2 text-xs">Было: {before}</div>}
          </details>
        )}
      </div>
    </div>
  )
}
