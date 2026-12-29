import { Copy, Reply } from 'lucide-react'
import type { ReactNode } from 'react'
import type { Api } from '../api'
import { copyText, selectionWithin } from '../clipboard'
import { copyableText } from '../model/reply'
import type { Message as MessageData } from '../types'
import FormCard from './FormCard'
import Gestures, { type Action } from './Gestures'
import Message from './Message'
import type { Quoted } from './Quote'

interface MessageRowProps {
  api: Api
  message: MessageData
  quoted: Quoted | null
  showTime: boolean
  onReply: (message: MessageData) => void
  onPress: (form: string, act: string) => Promise<void>
  onWhy: (runId: string) => void
}

export default function MessageRow({ api, message, quoted, showTime, onReply, onPress, onWhy }: MessageRowProps) {
  const { form } = message
  const body = (aside?: ReactNode) => (
    <Message api={api} message={message} onWhy={onWhy} showTime={showTime} quoted={quoted} aside={aside}>
      {form ? <FormCard form={form} onPress={(act) => onPress(form.id, act)} /> : undefined}
    </Message>
  )
  if (message.deleted_at) return body()
  const reply = () => onReply(message)
  const text = copyableText(message)
  const copy: Action = { label: 'Скопировать', icon: Copy, run: (row) => void copyText(selectionWithin(row) || text) }
  const actions: Action[] = [{ label: 'Ответить', icon: Reply, run: reply }, ...(text ? [copy] : [])]
  return (
    <Gestures actions={actions} onReply={reply}>
      {body}
    </Gestures>
  )
}
