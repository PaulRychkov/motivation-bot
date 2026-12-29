import { CircleAlert, Copy, RotateCw, Trash2 } from 'lucide-react'
import type { Api } from '../api'
import { copyText } from '../clipboard'
import { asMessage, type Outgoing } from '../model/outbox'
import Button from '../ui/Button'
import Gestures from './Gestures'
import Message from './Message'
import type { Quoted } from './Quote'

interface UnsentProps {
  api: Api
  copy: Outgoing
  quoted: Quoted | null
  onRetry: (id: string) => void
  onDiscard: (id: string) => void
}

export default function Unsent({ api, copy, quoted, onRetry, onDiscard }: UnsentProps) {
  const message = asMessage(copy)
  if (!copy.failed) {
    return (
      <div data-testid="sending" className="mt-3 opacity-60">
        <Message api={api} message={message} quoted={quoted} />
      </div>
    )
  }
  const actions = [
    { label: 'Повторить', icon: RotateCw, run: () => onRetry(copy.id) },
    ...(copy.text ? [{ label: 'Скопировать', icon: Copy, run: () => void copyText(copy.text) }] : []),
    { label: 'Удалить', icon: Trash2, run: () => onDiscard(copy.id) },
  ]
  return (
    <div data-testid="unsent" className="mt-3">
      <Gestures actions={actions}>{() => <Message api={api} message={message} quoted={quoted} />}</Gestures>
      <div className="flex items-center justify-end gap-1 text-sub text-danger">
        <CircleAlert size={16} className="shrink-0" aria-hidden />
        <span>Не отправлено</span>
        <Button onClick={() => onRetry(copy.id)}>Повторить</Button>
      </div>
    </div>
  )
}
